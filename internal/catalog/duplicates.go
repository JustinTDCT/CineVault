package catalog

import (
	"sort"
	"time"
)

// The Duplicates page (Duplicates spec): groups of files found to be
// copies of each other from their pHashes, and what the person decided.

// DupFile is one file of a duplicate group, with what's needed to choose
// which to keep.
type DupFile struct {
	VersionID   int64   `json:"version_id"`
	TitleID     int64   `json:"title_id"`
	TitleName   string  `json:"title_name"`
	Year        int     `json:"year,omitempty"`
	MediaType   string  `json:"media_type"`
	LibraryID   int64   `json:"library_id"`
	LibraryName string  `json:"library_name"`
	Edition     string  `json:"edition,omitempty"`
	Season      int     `json:"season,omitempty"`
	Episode     int     `json:"episode,omitempty"`
	Path        string  `json:"path"`
	SizeBytes   int64   `json:"size_bytes"`
	Width       int     `json:"width,omitempty"`
	Height      int     `json:"height,omitempty"`
	HDR         string  `json:"hdr,omitempty"`
	VideoCodec  string  `json:"video_codec,omitempty"`
	Bitrate     int64   `json:"bitrate,omitempty"`
	Duration    float64 `json:"duration_seconds,omitempty"`
	Missing     bool    `json:"missing,omitempty"`
	// Gone: the file is no longer in the library (deleted, or removed by a
	// scan); only its version ID is known.
	Gone bool `json:"gone,omitempty"`
}

// DupFailure is a file a delete couldn't remove, and why.
type DupFailure struct {
	VersionID int64  `json:"version_id"`
	Path      string `json:"path"`
	Error     string `json:"error"`
}

// DupDecision is what the person did with a group.
type DupDecision struct {
	Action    string       `json:"action"` // ignore, merge or delete
	State     string       `json:"state"`  // done or delete_failed
	Keep      int64        `json:"keep_version_id,omitempty"`
	Failures  []DupFailure `json:"failures,omitempty"`
	Note      string       `json:"note,omitempty"`
	DecidedAt time.Time    `json:"decided_at"`
}

// DupGroup is a group of copies (or, for kind "cut", different cuts).
type DupGroup struct {
	Key    string    `json:"key"`
	Kind   string    `json:"kind"`
	Shared float64   `json:"shared,omitempty"`
	Files  []DupFile `json:"files"`
	// Keep is the file suggested to keep: the best (or, for a trimmed
	// group, the longest).
	Keep int64 `json:"keep_version_id"`
	// CanMerge says whether Merge can file them under one title, and if
	// not, why.
	CanMerge   bool         `json:"can_merge"`
	MergeNote  string       `json:"merge_note,omitempty"`
	CanDelete  bool         `json:"can_delete"`
	Decision   *DupDecision `json:"decision,omitempty"`
	VersionIDs []int64      `json:"version_ids"`
}

// DupRun is one Find duplicates.
type DupRun struct {
	ID         int64      `json:"id"`
	LibraryIDs []int64    `json:"library_ids"` // empty: all
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Error      string     `json:"error,omitempty"`
	Files      int        `json:"files"`
	DeepFiles  int        `json:"deep_files"`
	Unhashed   int        `json:"unhashed"`
}

// SuggestKeep picks the file to keep: for a trimmed group the longest
// (the whole film), else the most pixels, then HDR, then the highest
// bitrate, then the biggest file. Files gone or missing come last.
func SuggestKeep(kind string, files []DupFile) int64 {
	if len(files) == 0 {
		return 0
	}
	fs := append([]DupFile(nil), files...)
	better := func(a, b DupFile) bool {
		if a.Gone != b.Gone || a.Missing != b.Missing {
			return !a.Gone && !a.Missing
		}
		if kind == "trimmed" && a.Duration-b.Duration > 2 || kind == "trimmed" && b.Duration-a.Duration > 2 {
			return a.Duration > b.Duration
		}
		if pa, pb := a.Width*a.Height, b.Width*b.Height; pa != pb {
			return pa > pb
		}
		if (a.HDR != "") != (b.HDR != "") {
			return a.HDR != ""
		}
		if a.Bitrate != b.Bitrate {
			return a.Bitrate > b.Bitrate
		}
		if a.SizeBytes != b.SizeBytes {
			return a.SizeBytes > b.SizeBytes
		}
		return a.VersionID < b.VersionID
	}
	sort.SliceStable(fs, func(i, j int) bool { return better(fs[i], fs[j]) })
	return fs[0].VersionID
}

// MergeCheck says whether a group's files can be filed under one title
// with Merge: films and music videos in one library (as Edit → Files),
// pictures never.
func MergeCheck(kind string, files []DupFile) (bool, string) {
	if kind == "picture" {
		return false, "Pictures are each their own item; keep one or delete the others."
	}
	lib, titles := int64(0), map[int64]bool{}
	for _, f := range files {
		if f.Gone {
			continue
		}
		if !MediaTypesWithFileMoves[f.MediaType] {
			return false, "Files can be filed under one title only in film and music video libraries for now."
		}
		if lib != 0 && f.LibraryID != lib {
			return false, "They're in different libraries, so they can't be one title."
		}
		lib = f.LibraryID
		titles[f.TitleID] = true
	}
	if len(titles) < 2 {
		return true, "They're already one title; Merge keeps them as they are."
	}
	return true, ""
}
