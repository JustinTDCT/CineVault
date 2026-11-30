package analysis

import "testing"

func TestOn(t *testing.T) {
	var none Settings
	if !none.On(Fingerprint) || none.On(Commercials) {
		t.Fatal("defaults: fingerprint on, commercials off")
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
	if r := s.Resolved(); len(r) != len(Tasks) || r[Fingerprint] || !r[PHash] {
		t.Fatalf("resolved %v", r)
	}
	if none.On("nope") {
		t.Fatal("unknown tasks are off")
	}
}

func TestTasks(t *testing.T) {
	seen := map[string]bool{}
	for _, task := range Tasks {
		if seen[task.ID] || len(task.MediaTypes) == 0 {
			t.Fatalf("task %+v", task)
		}
		seen[task.ID] = true
	}
	f, _ := Find(Fingerprint)
	if !f.Built || !f.Applies("music") || f.Applies("movie") {
		t.Fatalf("fingerprint %+v", f)
	}
}
