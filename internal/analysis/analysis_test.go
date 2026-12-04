package analysis

import "testing"

func TestOn(t *testing.T) {
	var none Settings
	if !none.On(Fingerprint) || none.On(Commercials) || !none.On(PHash) || none.On(PHashDeep) {
		t.Fatal("defaults: fingerprint and pHash on, commercials and deep scan off")
	}
	s := Settings{Fingerprint: false}
	if s.On(Fingerprint) {
		t.Fatal("server off")
	}
	if On(s, nil, Fingerprint) || !On(s, Overrides{Fingerprint: true}, Fingerprint) {
		t.Fatal("a library follows the server unless it overrides")
	}
	if On(Settings{}, Overrides{Fingerprint: false}, Fingerprint) {
		t.Fatal("a library can turn it off")
	}
	r := s.Resolved()
	if len(r) != len(Tasks)+1 || r[Fingerprint] || !r[PHash] || r[PHashDeep] {
		t.Fatalf("resolved %v", r)
	}
	if none.On("nope") {
		t.Fatal("unknown tasks are off")
	}
}

// The closest choice wins: library, then its kind, then the server.
func TestLevels(t *testing.T) {
	c := Config{Server: Settings{PHash: true}, Types: TypeOverrides{"movie": {PHash: false, PHashDeep: true}}}
	if c.TypeOn("movie", PHash) || !c.TypeOn("tv", PHash) || !c.TypeOn("movie", PHashDeep) || c.TypeOn("tv", PHashDeep) {
		t.Fatal("kinds")
	}
	if c.LibraryOn("movie", nil, PHash) || !c.LibraryOn("movie", Overrides{PHash: true}, PHash) || c.LibraryOn("tv", Overrides{PHash: false}, PHash) {
		t.Fatal("libraries")
	}
	if got := c.ByType(PHash); len(got) != len(Video) || got["movie"] || !got["tv"] || !got["musicvideo"] {
		t.Fatalf("by type %v", got)
	}
	if got := c.ByType(PHashDeep); !got["movie"] || got["tv"] {
		t.Fatalf("options by type %v", got)
	}
}

func TestTasks(t *testing.T) {
	seen := map[string]bool{}
	for _, task := range Tasks {
		if seen[task.ID] || len(task.MediaTypes) == 0 {
			t.Fatalf("task %+v", task)
		}
		seen[task.ID] = true
		for _, o := range task.Options {
			if seen[o.ID] {
				t.Fatalf("option %s", o.ID)
			}
			seen[o.ID] = true
		}
		if task.Needs != "" {
			n, ok := Find(task.Needs)
			if !ok || !n.Gather {
				t.Fatalf("%s needs %q, which isn't a gather task", task.ID, task.Needs)
			}
		}
	}
	f, _ := Find(Fingerprint)
	if !f.Built || !f.Applies("music") || f.Applies("movie") {
		t.Fatalf("fingerprint %+v", f)
	}
	if task, def, ok := FindChoice(PHashDeep); !ok || def || task.ID != PHash {
		t.Fatalf("deep scan belongs to pHash: %+v %v %v", task, def, ok)
	}
}
