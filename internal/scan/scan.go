// Package scan walks library folders and records titles, editions and versions.
package scan

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/comic"
	"github.com/JustinTDCT/CineVault/internal/ebook"
	"github.com/JustinTDCT/CineVault/internal/mediainfo"
	"github.com/JustinTDCT/CineVault/internal/picture"
	"github.com/JustinTDCT/CineVault/internal/progress"
)

// KnownVersion is a file already recorded for a library.
type KnownVersion struct {
	ID   int64
	Size int64
	// ReadVersion is the ReadVersions entry the file was last read with.
	ReadVersion int
}

// ReadVersions is, by media type, what the scanner reads from a file. A
// file read with an older version is read again even when it hasn't
// changed. Bump a type's number when the scanner learns to read more from
// it. 1: explicit and clean marks (music, music videos), ComicInfo ages
// (comics), migration 0028.
// Keyed by library kind (personal and adult_clip: 1, home video dates
// and events, migration 0055).
// comic 2: issue release dates (migration 0056).
var ReadVersions = map[string]int{"music": 1, "musicvideo": 1, "comic": 2, catalog.KindPersonal: 1, catalog.KindAdultClip: 1}

// IssueDateStore saves a comic issue's release date from its file (zero:
// the file says none, so a date the file gave before goes, and Comic
// Vine's stays); the database is one.
type IssueDateStore interface {
	SetIssueDate(ctx context.Context, trackID int64, released time.Time, precision string) error
}

// NewVersion is everything recorded about one scanned file.
type NewVersion struct {
	Path        string
	SizeBytes   int64
	Fingerprint string
	Info        mediainfo.Info
	// EpisodeID links a TV file to its episode; 0 for movies. LastEpisode is
	// the last episode number of a multi-episode file, 0 otherwise.
	EpisodeID   int64
	LastEpisode int
	// TrackID links a music file to its track; 0 otherwise.
	TrackID int64
	// PageCount is a comic's number of pages; 0 otherwise.
	PageCount int
	// Explicit: marked explicit (true) or clean (false), nil neither;
	// FileAge: the age rating inside the file (ComicInfo.xml), nil none.
	Explicit *bool
	FileAge  *int
	// ReadVersion is the scanner's ReadVersions entry for the file's kind.
	ReadVersion int
}

// Store is what the scanner needs from the database.
type Store interface {
	EditionTypes(ctx context.Context) ([]catalog.EditionType, error)
	// KnownVersions maps path to the files already recorded for the library.
	KnownVersions(ctx context.Context, libraryID int64) (map[string]KnownVersion, error)
	// FindOrCreateTitle matches on library, name (case-insensitive) and year.
	FindOrCreateTitle(ctx context.Context, libraryID int64, mediaType string, p ParsedName) (int64, error)
	// FindOrCreateEdition sets runtimeSeconds only if the edition has none yet.
	FindOrCreateEdition(ctx context.Context, titleID int64, editionTypeID string, runtimeSeconds int) (int64, error)
	// FindOrCreateEpisode finds a show's episode, creating it (and its season)
	// with the name from the file if it's new.
	FindOrCreateEpisode(ctx context.Context, titleID int64, season, episode int, name string) (int64, error)
	// FindOrCreateTrack finds an album's track by disc, number and name,
	// creating it if it's new.
	FindOrCreateTrack(ctx context.Context, titleID int64, disc, number int, name, artist string) (int64, error)
	// SetBookInfo fills in a book's series, number in the series, narrator
	// and description where they're still empty.
	SetBookInfo(ctx context.Context, titleID int64, series string, index float64, narrator, overview string) error
	// SetFileIDs records the source IDs a title's files carry, for exact
	// lookups.
	SetFileIDs(ctx context.Context, titleID int64, ids FileIDs) error
	// SaveChapters replaces the chapter marks of the file at path.
	SaveChapters(ctx context.Context, path string, chapters []mediainfo.Chapter) error
	// SetGenres sets a title's genres if it has none yet.
	SetGenres(ctx context.Context, titleID int64, genres []string) error
	// UpsertVersion inserts or updates the file by path and clears its missing
	// flag. It never moves a version whose edition the user locked.
	UpsertVersion(ctx context.Context, editionID int64, v NewVersion) error
	// SetMissing marks files as missing (offline) or present again.
	SetMissing(ctx context.Context, ids []int64, missing bool) error
	// FinishScan records a whole scan of the library: when it ended, and
	// the inode of each file it found (path → inode; 0 where the system
	// doesn't say), so space used counts a file reached by two paths once.
	FinishScan(ctx context.Context, libraryID int64, inodes map[string]uint64) error
}

// FileError is a file the scan skipped, with the reason.
type FileError struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

// Result summarizes a scan.
type Result struct {
	FilesSeen int         `json:"files_seen"`
	Added     int         `json:"added"`
	Updated   int         `json:"updated"`
	Unchanged int         `json:"unchanged"`
	Missing   int         `json:"missing"`
	Errors    []FileError `json:"errors"`
}

// Scanner scans libraries.
type Scanner struct {
	Store  Store
	Prober mediainfo.Prober
	// Comics reads comic archives; nil means a default reader.
	Comics *comic.Reader

	hints       *hintFiles // .plexmatch and .nfo files read during one scan
	readVersion int        // ReadVersions for the library being scanned
}

// upsert saves a file read during this scan, with the scanner's read
// version for its kind.
func (s Scanner) upsert(ctx context.Context, editionID int64, v NewVersion) error {
	v.ReadVersion = s.readVersion
	return s.Store.UpsertVersion(ctx, editionID, v)
}

// VideoExtensions are the file types scanned in movie and TV libraries.
var VideoExtensions = map[string]bool{
	".mkv": true, ".mp4": true, ".m4v": true, ".avi": true, ".mov": true,
	".ts": true, ".m2ts": true, ".webm": true, ".wmv": true, ".mpg": true, ".mpeg": true,
}

// Scan walks every folder of the library and brings the database in line
// with what's on disk. Unchanged files (same path and size) aren't probed again.
func (s Scanner) Scan(ctx context.Context, lib catalog.Library) (Result, error) {
	res := Result{Errors: []FileError{}}
	s.hints = &hintFiles{}
	exts := VideoExtensions
	switch lib.MediaType {
	case "movie", "tv", "musicvideo":
	case "music", "audiobook":
		exts = AudioExtensions
	case "comic":
		exts = comic.Extensions
	case "picture":
		exts = picture.Extensions()
	case "book":
		exts = map[string]bool{}
		for ext := range ebook.Formats {
			exts[ext] = true
		}
	default:
		return res, fmt.Errorf("scanning %s libraries isn't supported yet", lib.MediaType)
	}

	allTypes, err := s.Store.EditionTypes(ctx)
	if err != nil {
		return res, fmt.Errorf("load Edition List: %w", err)
	}
	var types []catalog.EditionType
	defaultEdition := ""
	for _, e := range allTypes {
		if e.AppliesTo(lib.MediaType) {
			types = append(types, e)
			if e.IsDefault {
				defaultEdition = e.ID
			}
		}
	}
	if defaultEdition == "" {
		return res, fmt.Errorf("the Edition List has no default edition for %s", lib.MediaType)
	}

	known, err := s.Store.KnownVersions(ctx, lib.ID)
	if err != nil {
		return res, fmt.Errorf("load known files: %w", err)
	}

	// First find the files, so the second pass can say how far it's got.
	type found struct {
		root, path string
		size       int64
		inode      uint64
	}
	var files []found
	for _, root := range lib.Paths {
		walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			if err != nil {
				res.Errors = append(res.Errors, FileError{Path: path, Error: describe(err)})
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if path != root && strings.HasPrefix(name, ".") {
					return fs.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() || strings.HasPrefix(name, ".") || !exts[strings.ToLower(filepath.Ext(name))] || isSample(name) {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				res.Errors = append(res.Errors, FileError{Path: path, Error: describe(err)})
				return nil
			}
			files = append(files, found{root: root, path: path, size: info.Size(), inode: inodeOf(info)})
			if len(files)%25 == 0 {
				progress.Report(ctx, "Finding files", len(files), 0)
			}
			return nil
		})
		if walkErr != nil {
			return res, walkErr
		}
	}

	s.readVersion = ReadVersions[lib.TheKind()]
	add := s.addFile
	switch lib.MediaType {
	case "movie":
		if k := lib.TheKind(); k == catalog.KindPersonal || k == catalog.KindAdultClip {
			add = s.addHomeVideoFile
		}
	case "tv":
		add = s.addEpisodeFile
	case "musicvideo":
		add = s.addMusicVideoFile
	case "music":
		add = s.addTrackFile
	case "audiobook":
		add = s.addBookFile
	case "book":
		add = s.addEbookFile
	case "comic":
		add = s.addComicFile
	case "picture":
		add = s.addPictureFile
	}
	seen := map[string]bool{}
	inodes := make(map[string]uint64, len(files))
	var unchanged []int64
	for i, f := range files {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		progress.Report(ctx, "Reading files", i, len(files))
		seen[f.path] = true
		inodes[f.path] = f.inode
		res.FilesSeen++
		k, existed := known[f.path]
		if existed && k.Size == f.size && k.ReadVersion >= s.readVersion {
			unchanged = append(unchanged, k.ID)
			res.Unchanged++
			continue
		}
		if err := add(ctx, lib, f.root, types, defaultEdition, f.path, f.size); err != nil {
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			res.Errors = append(res.Errors, FileError{Path: f.path, Error: err.Error()})
			continue
		}
		if existed {
			res.Updated++
		} else {
			res.Added++
		}
	}
	progress.Report(ctx, "Reading files", len(files), len(files))

	var missing []int64
	for path, k := range known {
		if !seen[path] {
			missing = append(missing, k.ID)
		}
	}
	res.Missing = len(missing)
	if err := s.Store.SetMissing(ctx, missing, true); err != nil {
		return res, fmt.Errorf("mark missing files: %w", err)
	}
	if err := s.Store.SetMissing(ctx, unchanged, false); err != nil {
		return res, fmt.Errorf("mark files present: %w", err)
	}
	if err := s.Store.FinishScan(ctx, lib.ID, inodes); err != nil {
		return res, fmt.Errorf("record the scan: %w", err)
	}
	return res, nil
}

func (s Scanner) addFile(ctx context.Context, lib catalog.Library, root string, types []catalog.EditionType, defaultEdition, path string, size int64) error {
	info, err := s.Prober.Probe(ctx, path)
	if err != nil {
		return err
	}
	fp, err := Fingerprint(path)
	if err != nil {
		return fmt.Errorf("fingerprint: %w", describeErr(err))
	}
	p := ParseName(path, types, defaultEdition)
	p = withIDs(p, s.hints.PathIDs(root, path, false))
	if p.Title == "" {
		return errors.New("could not work out a title from the file name")
	}
	titleID, err := s.Store.FindOrCreateTitle(ctx, lib.ID, lib.MediaType, p)
	if err != nil {
		return fmt.Errorf("save title: %w", err)
	}
	editionID, err := s.Store.FindOrCreateEdition(ctx, titleID, p.EditionTypeID, int(info.DurationSeconds+0.5))
	if err != nil {
		return fmt.Errorf("save edition: %w", err)
	}
	if err := s.upsert(ctx, editionID, NewVersion{Path: path, SizeBytes: size, Fingerprint: fp, Info: info}); err != nil {
		return fmt.Errorf("save file: %w", err)
	}
	return nil
}

// addMusicVideoFile records a music video: one title per artist and song,
// with live, acoustic and other versions as its editions.
func (s Scanner) addMusicVideoFile(ctx context.Context, lib catalog.Library, root string, types []catalog.EditionType, defaultEdition, path string, size int64) error {
	p := ParseMusicVideo(root, path, types, defaultEdition)
	if p.Title == "" {
		return errors.New("could not work out the song from the file name; name it like \"Artist - Song.mp4\"")
	}
	info, err := s.Prober.Probe(ctx, path)
	if err != nil {
		return err
	}
	fp, err := Fingerprint(path)
	if err != nil {
		return fmt.Errorf("fingerprint: %w", describeErr(err))
	}
	titleID, err := s.Store.FindOrCreateTitle(ctx, lib.ID, lib.MediaType, p)
	if err != nil {
		return fmt.Errorf("save title: %w", err)
	}
	editionID, err := s.Store.FindOrCreateEdition(ctx, titleID, p.EditionTypeID, int(info.DurationSeconds+0.5))
	if err != nil {
		return fmt.Errorf("save edition: %w", err)
	}
	if err := s.upsert(ctx, editionID, NewVersion{Path: path, SizeBytes: size, Fingerprint: fp, Info: info,
		Explicit: ExplicitMark(p.EditionTypeID, info, path)}); err != nil {
		return fmt.Errorf("save file: %w", err)
	}
	return nil
}

// addTrackFile records a song: its album (a title with its artist and
// edition), its track, and the file as a version of that track.
func (s Scanner) addTrackFile(ctx context.Context, lib catalog.Library, root string, types []catalog.EditionType, defaultEdition, path string, size int64) error {
	info, err := s.Prober.Probe(ctx, path)
	if err != nil {
		return err
	}
	t, ok := ParseTrack(root, path, info, types, defaultEdition)
	if !ok {
		return errors.New("could not work out the song's name from its tags or file name")
	}
	fp, err := Fingerprint(path)
	if err != nil {
		return fmt.Errorf("fingerprint: %w", describeErr(err))
	}
	titleID, err := s.Store.FindOrCreateTitle(ctx, lib.ID, lib.MediaType, t.Album)
	if err != nil {
		return fmt.Errorf("save album: %w", err)
	}
	if ids := (FileIDs{MBReleaseGroup: t.MBReleaseGroup, MBRelease: t.MBRelease}); ids.Any() {
		if err := s.Store.SetFileIDs(ctx, titleID, ids); err != nil {
			return fmt.Errorf("save album IDs: %w", err)
		}
	}
	if t.Genre != "" {
		if err := s.Store.SetGenres(ctx, titleID, splitGenres(t.Genre)); err != nil {
			return fmt.Errorf("save genre: %w", err)
		}
	}
	editionID, err := s.Store.FindOrCreateEdition(ctx, titleID, t.Album.EditionTypeID, 0)
	if err != nil {
		return fmt.Errorf("save edition: %w", err)
	}
	trackID, err := s.Store.FindOrCreateTrack(ctx, titleID, t.Disc, t.Number, t.Name, t.Artist)
	if err != nil {
		return fmt.Errorf("save track: %w", err)
	}
	if err := s.upsert(ctx, editionID, NewVersion{Path: path, SizeBytes: size, Fingerprint: fp, Info: info, TrackID: trackID,
		Explicit: ExplicitMark(t.Album.EditionTypeID, info, path)}); err != nil {
		return fmt.Errorf("save file: %w", err)
	}
	return nil
}

// addBookFile records an audiobook file: the book (a title with its author),
// the file as a part of it, and its chapters.
func (s Scanner) addBookFile(ctx context.Context, lib catalog.Library, root string, types []catalog.EditionType, defaultEdition, path string, size int64) error {
	info, err := s.Prober.Probe(ctx, path)
	if err != nil {
		return err
	}
	b, ok := ParseBook(root, path, info, types, defaultEdition)
	if !ok {
		return errors.New("could not work out the book's title from its tags or file name")
	}
	if opf := s.hints.OPFIDs(filepath.Dir(path)); b.ASIN == "" || b.ISBN == "" {
		if b.ASIN == "" {
			b.ASIN = opf.ASIN
		}
		if b.ISBN == "" {
			b.ISBN = opf.ISBN
		}
	}
	fp, err := Fingerprint(path)
	if err != nil {
		return fmt.Errorf("fingerprint: %w", describeErr(err))
	}
	titleID, err := s.Store.FindOrCreateTitle(ctx, lib.ID, lib.MediaType, b.Book)
	if err != nil {
		return fmt.Errorf("save book: %w", err)
	}
	if err := s.Store.SetBookInfo(ctx, titleID, b.Series, b.SeriesIndex, b.Narrator, b.Overview); err != nil {
		return fmt.Errorf("save book details: %w", err)
	}
	if ids := (FileIDs{ASIN: b.ASIN, ISBN: b.ISBN}); ids.Any() {
		if err := s.Store.SetFileIDs(ctx, titleID, ids); err != nil {
			return fmt.Errorf("save book IDs: %w", err)
		}
	}
	editionID, err := s.Store.FindOrCreateEdition(ctx, titleID, b.Book.EditionTypeID, 0)
	if err != nil {
		return fmt.Errorf("save edition: %w", err)
	}
	partID, err := s.Store.FindOrCreateTrack(ctx, titleID, 1, b.Part, b.PartName, "")
	if err != nil {
		return fmt.Errorf("save part: %w", err)
	}
	if err := s.upsert(ctx, editionID, NewVersion{Path: path, SizeBytes: size, Fingerprint: fp, Info: info, TrackID: partID}); err != nil {
		return fmt.Errorf("save file: %w", err)
	}
	if err := s.Store.SaveChapters(ctx, path, info.Chapters); err != nil {
		return fmt.Errorf("save chapters: %w", err)
	}
	return nil
}

// addEbookFile records an ebook. The book's own metadata (EPUB package,
// AZW3 header) comes first; the file name and folders fill the gaps. A file
// whose metadata can't be read is still listed, by its name.
func (s Scanner) addEbookFile(ctx context.Context, lib catalog.Library, root string, types []catalog.EditionType, defaultEdition, path string, size int64) error {
	meta, _ := ebook.Read(path)
	b, ok := ParseEbook(root, path, meta, types, defaultEdition)
	if !ok {
		return errors.New("could not work out the book's title from its file name")
	}
	fp, err := Fingerprint(path)
	if err != nil {
		return fmt.Errorf("fingerprint: %w", describeErr(err))
	}
	titleID, err := s.Store.FindOrCreateTitle(ctx, lib.ID, lib.MediaType, b.Book)
	if err != nil {
		return fmt.Errorf("save book: %w", err)
	}
	if err := s.Store.SetBookInfo(ctx, titleID, b.Series, b.SeriesIndex, "", b.Overview); err != nil {
		return fmt.Errorf("save book details: %w", err)
	}
	if ids := (FileIDs{ASIN: b.ASIN, ISBN: b.ISBN}); ids.Any() {
		if err := s.Store.SetFileIDs(ctx, titleID, ids); err != nil {
			return fmt.Errorf("save book IDs: %w", err)
		}
	}
	editionID, err := s.Store.FindOrCreateEdition(ctx, titleID, b.Book.EditionTypeID, 0)
	if err != nil {
		return fmt.Errorf("save edition: %w", err)
	}
	info := mediainfo.Info{Container: meta.Format}
	if err := s.upsert(ctx, editionID, NewVersion{Path: path, SizeBytes: size, Fingerprint: fp, Info: info}); err != nil {
		return fmt.Errorf("save file: %w", err)
	}
	return nil
}

// addComicFile records a comic issue: the series (a title), the issue (a
// track numbered so 2.5 sorts between 2 and 3) and the file with its pages.
func (s Scanner) addComicFile(ctx context.Context, lib catalog.Library, root string, _ []catalog.EditionType, defaultEdition, path string, size int64) error {
	reader := s.Comics
	if reader == nil {
		reader = &comic.Reader{}
	}
	pages, info, err := reader.Scan(ctx, path)
	if err != nil {
		return err
	}
	if pages == 0 {
		return errors.New("no page images in this comic archive")
	}
	c := ParseComic(root, path, info)
	c.Series.EditionTypeID = defaultEdition
	fp, err := Fingerprint(path)
	if err != nil {
		return fmt.Errorf("fingerprint: %w", describeErr(err))
	}
	titleID, err := s.Store.FindOrCreateTitle(ctx, lib.ID, lib.MediaType, c.Series)
	if err != nil {
		return fmt.Errorf("save series: %w", err)
	}
	if ids := (FileIDs{CVVolume: c.CVVolume, CVIssue: c.CVIssue}); ids.Any() {
		if err := s.Store.SetFileIDs(ctx, titleID, ids); err != nil {
			return fmt.Errorf("save series IDs: %w", err)
		}
	}
	if c.Overview != "" {
		if err := s.Store.SetBookInfo(ctx, titleID, "", 0, "", c.Overview); err != nil {
			return fmt.Errorf("save series details: %w", err)
		}
	}
	editionID, err := s.Store.FindOrCreateEdition(ctx, titleID, defaultEdition, 0)
	if err != nil {
		return fmt.Errorf("save edition: %w", err)
	}
	issueID, err := s.Store.FindOrCreateTrack(ctx, titleID, 1, issueTrack(c.Number), c.Issue, "")
	if err != nil {
		return fmt.Errorf("save issue: %w", err)
	}
	if ds, ok := s.Store.(IssueDateStore); ok {
		if err := ds.SetIssueDate(ctx, issueID, c.Released, c.ReleasedPrecision); err != nil {
			return fmt.Errorf("save issue date: %w", err)
		}
	}
	info2 := mediainfo.Info{Container: strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")}
	v := NewVersion{Path: path, SizeBytes: size, Fingerprint: fp, Info: info2, TrackID: issueID, PageCount: pages}
	if info != nil {
		v.FileAge = ComicAge(info.AgeRating)
	}
	if err := s.upsert(ctx, editionID, v); err != nil {
		return fmt.Errorf("save file: %w", err)
	}
	return nil
}

// splitGenres reads "Rock; Alternative" or "Rock/Alternative".
func splitGenres(s string) []string {
	var out []string
	for _, g := range strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == '/' || r == ',' }) {
		if g = strings.TrimSpace(g); g != "" {
			out = append(out, g)
		}
	}
	return out
}

// addEpisodeFile records a TV episode file. All of a show's files go in its
// default edition for now; per-episode editions come later.
func (s Scanner) addEpisodeFile(ctx context.Context, lib catalog.Library, root string, _ []catalog.EditionType, defaultEdition, path string, size int64) error {
	p, ok := ParseEpisode(root, path)
	if !ok {
		return errors.New("no season and episode number in the file name; name it like \"Show - S01E02 - Title.mkv\"")
	}
	info, err := s.Prober.Probe(ctx, path)
	if err != nil {
		return err
	}
	fp, err := Fingerprint(path)
	if err != nil {
		return fmt.Errorf("fingerprint: %w", describeErr(err))
	}
	p.Show = withIDs(p.Show, s.hints.PathIDs(root, path, true))
	titleID, err := s.Store.FindOrCreateTitle(ctx, lib.ID, lib.MediaType, p.Show)
	if err != nil {
		return fmt.Errorf("save show: %w", err)
	}
	editionID, err := s.Store.FindOrCreateEdition(ctx, titleID, defaultEdition, 0)
	if err != nil {
		return fmt.Errorf("save edition: %w", err)
	}
	episodeID, err := s.Store.FindOrCreateEpisode(ctx, titleID, p.Season, p.Episode, p.Name)
	if err != nil {
		return fmt.Errorf("save episode: %w", err)
	}
	v := NewVersion{Path: path, SizeBytes: size, Fingerprint: fp, Info: info, EpisodeID: episodeID, LastEpisode: p.Last}
	if err := s.upsert(ctx, editionID, v); err != nil {
		return fmt.Errorf("save file: %w", err)
	}
	return nil
}

func isSample(name string) bool {
	n := strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
	return n == "sample" || strings.HasSuffix(n, "-sample") || strings.HasSuffix(n, ".sample")
}

func describe(err error) string { return describeErr(err).Error() }

func describeErr(err error) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return errors.New("folder or file not found")
	case errors.Is(err, fs.ErrPermission):
		return errors.New("permission denied")
	}
	return err
}

// fingerprintChunk is how much of each end of a file is hashed.
const fingerprintChunk = 64 << 10

// Fingerprint identifies a file by its size and a hash of its first and last
// 64 KiB, so a file is recognized after a rename or a move to another drive
// without reading the whole thing.
func Fingerprint(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	size := st.Size()
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(f, fingerprintChunk)); err != nil {
		return "", err
	}
	if size > fingerprintChunk {
		off := size - fingerprintChunk
		if off < fingerprintChunk {
			off = fingerprintChunk
		}
		if _, err := f.Seek(off, io.SeekStart); err != nil {
			return "", err
		}
		if _, err := io.Copy(h, f); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("v1:%d:%s", size, hex.EncodeToString(h.Sum(nil))[:32]), nil
}
