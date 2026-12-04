// Package analysis lists the work CineVault does on files after a scan
// finds them (Settings → Analysis). Gather tasks collect data in the
// background once files are ingested (perceptual hashes, frames); features
// use that data (finding duplicates, seek-bar previews). Every task runs
// automatically when its Auto switch is on and can also be run on demand;
// a feature whose gather task is off is on demand only.
//
// Each choice is made at three levels, the closest winning: the server,
// each kind of library (Movies, TV…), and each library.
package analysis

import "slices"

// Task is one kind of file analysis.
type Task struct {
	ID string `json:"id"`
	// MediaTypes are the kinds of library it applies to (catalog.Kinds).
	MediaTypes []string `json:"media_types"`
	// Default is whether it's on for a server that hasn't chosen.
	Default bool `json:"default"`
	// Built is false for tasks Settings shows but CineVault doesn't do yet.
	Built bool `json:"built"`
	// Gather is true for tasks that collect data other tasks use.
	Gather bool `json:"gather,omitempty"`
	// Needs is the gather task a feature uses; while that's off, the
	// feature runs only on demand.
	Needs string `json:"needs,omitempty"`
	// Options are sub-choices made like tasks (on or off at each level),
	// such as Deep scan under Gather pHash.
	Options []Option `json:"options,omitempty"`
}

// Option is a sub-choice of a task.
type Option struct {
	ID      string `json:"id"`
	Default bool   `json:"default"`
}

// Task and option IDs.
const (
	Fingerprint = "fingerprint" // fpcalc and AcoustID: a song's MusicBrainz recording
	// PHash gathers perceptual hashes of each video's frames (and later
	// each picture), for duplicates in any format and, later, telling cuts
	// apart.
	PHash = "phash"
	// PHashDeep also hashes a frame every second through the whole video,
	// so copies with the start or end cut off are found. Slower.
	PHashDeep = "phash_deep"
	// Frames gathers pictures from each video for previews, chapter
	// pictures and finding intros and commercials.
	Frames        = "frames"
	Duplicates    = "duplicates"     // find duplicate videos (uses pHash)
	Intros        = "intros"         // intros, recaps and credits, for skip buttons
	Thumbnails    = "thumbnails"     // seek-bar previews
	ChapterImages = "chapter_images" // a picture for each chapter
	Loudness      = "loudness"       // measured loudness, to even out volume
	Commercials   = "commercials"    // ad breaks in recorded TV
)

// Video is the library kinds whose files are videos.
var Video = []string{"movie", "tv", "musicvideo", "personal", "adult_clip", "adult_movie"}

// films are the kinds that are films underneath.
var films = []string{"movie", "personal", "adult_clip", "adult_movie"}

// Tasks is every task, in the order Settings shows them.
var Tasks = []Task{
	{ID: PHash, MediaTypes: Video, Default: true, Built: true, Gather: true, Options: []Option{{ID: PHashDeep}}},
	{ID: Frames, MediaTypes: Video, Default: true, Gather: true},
	{ID: Duplicates, MediaTypes: Video, Default: true, Needs: PHash},
	{ID: Intros, MediaTypes: append([]string{"tv"}, films...), Default: true, Needs: Frames},
	{ID: Thumbnails, MediaTypes: Video, Default: true, Needs: Frames},
	{ID: ChapterImages, MediaTypes: append([]string{"tv"}, films...), Default: true, Needs: Frames},
	// Off by default: it's slow and only recorded TV has commercials.
	{ID: Commercials, MediaTypes: []string{"movie", "tv"}, Needs: Frames},
	{ID: Fingerprint, MediaTypes: []string{"music", "musicvideo"}, Default: true, Built: true},
	{ID: Loudness, MediaTypes: append([]string{"tv", "music", "musicvideo", "audiobook"}, films...), Default: true},
}

// Find returns the task with this ID.
func Find(id string) (Task, bool) {
	i := slices.IndexFunc(Tasks, func(t Task) bool { return t.ID == id })
	if i < 0 {
		return Task{}, false
	}
	return Tasks[i], true
}

// FindChoice returns the task a choice belongs to (a task's own ID, or
// one of its options), and the choice's default.
func FindChoice(id string) (task Task, def bool, ok bool) {
	for _, t := range Tasks {
		if t.ID == id {
			return t, t.Default, true
		}
		for _, o := range t.Options {
			if o.ID == id {
				return t, o.Default, true
			}
		}
	}
	return Task{}, false, false
}

// Applies says whether the task is for libraries of this kind.
func (t Task) Applies(mediaType string) bool { return slices.Contains(t.MediaTypes, mediaType) }

// Settings is the server's choice per task and option; one not in it is
// at its default. Stored as the "analysis" setting.
type Settings map[string]bool

// On says whether the server has the task (or option) on.
func (s Settings) On(id string) bool {
	if on, ok := s[id]; ok {
		return on
	}
	_, def, _ := FindChoice(id)
	return def
}

// Resolved is every task's and option's server value, defaults filled in.
func (s Settings) Resolved() map[string]bool {
	out := make(map[string]bool, len(Tasks))
	for _, t := range Tasks {
		out[t.ID] = s.On(t.ID)
		for _, o := range t.Options {
			out[o.ID] = s.On(o.ID)
		}
	}
	return out
}

// Overrides is a library's (or a kind of library's) choices; one not in it
// follows the level above. Stored in libraries.analysis.
type Overrides map[string]bool

// TypeOverrides is the choices for each kind of library, by media type.
// Stored as the "analysis_types" setting.
type TypeOverrides map[string]Overrides

// Config is the server's choices with those for each kind of library.
type Config struct {
	Server Settings      `json:"server"`
	Types  TypeOverrides `json:"types"`
}

// TypeOn is a choice for a kind of library: its own, else the server's.
func (c Config) TypeOn(mediaType, id string) bool {
	if on, ok := c.Types[mediaType][id]; ok {
		return on
	}
	return c.Server.On(id)
}

// LibraryOn is a choice for a library: its own, else its kind's, else the
// server's.
func (c Config) LibraryOn(mediaType string, lib Overrides, id string) bool {
	if on, ok := lib[id]; ok {
		return on
	}
	return c.TypeOn(mediaType, id)
}

// ByType is a choice for every kind of library a task applies to,
// libraries' own choices aside (for queries: {"movie": true, …}).
func (c Config) ByType(id string) map[string]bool {
	t, _, _ := FindChoice(id)
	out := make(map[string]bool, len(t.MediaTypes))
	for _, m := range t.MediaTypes {
		out[m] = c.TypeOn(m, id)
	}
	return out
}

// On says whether a task runs for a library: its own choice, else the
// server's. Kinds of library aren't considered; use Config.LibraryOn.
func On(server Settings, lib Overrides, id string) bool {
	return Config{Server: server}.LibraryOn("", lib, id)
}
