// Package analysis lists the work CineVault does on files after a scan
// finds them (Settings → Analysis): identifying songs by their sound, and
// the planned video work such as finding duplicates and intros. Each task
// is on or off for the server, and a library can override that.
package analysis

import "slices"

// Task is one kind of file analysis.
type Task struct {
	ID string `json:"id"`
	// MediaTypes are the library kinds it applies to.
	MediaTypes []string `json:"media_types"`
	// Default is whether it's on for a server that hasn't chosen.
	Default bool `json:"default"`
	// Built is false for tasks Settings shows but CineVault doesn't do yet.
	Built bool `json:"built"`
}

// Task IDs.
const (
	Fingerprint   = "fingerprint"    // fpcalc and AcoustID: a song's MusicBrainz recording
	PHash         = "phash"          // perceptual hashes of frames: duplicates in any format
	Intros        = "intros"         // intros, recaps and credits, for skip buttons
	Thumbnails    = "thumbnails"     // seek-bar previews
	ChapterImages = "chapter_images" // a picture for each chapter
	Loudness      = "loudness"       // measured loudness, to even out volume
	Commercials   = "commercials"    // ad breaks in recorded TV
)

var video = []string{"movie", "tv", "musicvideo"}

// Tasks is every task, in the order Settings shows them.
var Tasks = []Task{
	{ID: Fingerprint, MediaTypes: []string{"music", "musicvideo"}, Default: true, Built: true},
	{ID: PHash, MediaTypes: video, Default: true},
	{ID: Intros, MediaTypes: []string{"movie", "tv"}, Default: true},
	{ID: Thumbnails, MediaTypes: video, Default: true},
	{ID: ChapterImages, MediaTypes: []string{"movie", "tv"}, Default: true},
	{ID: Loudness, MediaTypes: []string{"movie", "tv", "music", "musicvideo", "audiobook"}, Default: true},
	// Off by default: it's slow and only recorded TV has commercials.
	{ID: Commercials, MediaTypes: []string{"movie", "tv"}},
}

// Find returns the task with this ID.
func Find(id string) (Task, bool) {
	i := slices.IndexFunc(Tasks, func(t Task) bool { return t.ID == id })
	if i < 0 {
		return Task{}, false
	}
	return Tasks[i], true
}

// Applies says whether the task is for libraries of this kind.
func (t Task) Applies(mediaType string) bool { return slices.Contains(t.MediaTypes, mediaType) }

// Settings is the server's choice per task; a task not in it is at its
// default. Stored as the "analysis" setting.
type Settings map[string]bool

// On says whether the server has the task on.
func (s Settings) On(id string) bool {
	if on, ok := s[id]; ok {
		return on
	}
	t, _ := Find(id)
	return t.Default
}

// Resolved is every task's server value, defaults filled in.
func (s Settings) Resolved() map[string]bool {
	out := make(map[string]bool, len(Tasks))
	for _, t := range Tasks {
		out[t.ID] = s.On(t.ID)
	}
	return out
}

// Overrides is a library's choices; a task not in it follows the server.
// Stored in libraries.analysis.
type Overrides map[string]bool

// On says whether a task runs for a library: its own choice, else the
// server's.
func On(server Settings, lib Overrides, id string) bool {
	if on, ok := lib[id]; ok {
		return on
	}
	return server.On(id)
}
