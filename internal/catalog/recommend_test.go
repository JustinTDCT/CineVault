package catalog

import "testing"

func TestResolveRecLayout(t *testing.T) {
	ids := func(l RecLayout) (out []string) {
		for _, r := range l.Rows {
			s := r.ID
			if !r.On {
				s += "-"
			}
			out = append(out, s)
		}
		return out
	}
	if got := ids(ResolveRecLayout(nil, "music")); len(got) != 7 || got[0] != "recent" {
		t.Errorf("default %v", got)
	}
	// Saved order kept, unknown rows dropped, missing rows added after
	// their neighbour in the default order.
	saved := &RecLayout{Rows: []RecLayoutRow{{ID: "genres", On: true}, {ID: "nope", On: true}, {ID: "recent", On: false}, {ID: "genres", On: false}}}
	got := ids(ResolveRecLayout(saved, "music"))
	want := []string{"genres", "recent-", "released", "played", "most", "artists", "playlists"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if CheckRecLayout(*saved, "music") == nil {
		t.Error("unknown and repeated rows accepted")
	}
	if CheckRecLayout(RecLayout{Rows: []RecLayoutRow{{ID: "because", On: true}}}, "music") == nil {
		t.Error("a movie row accepted for music")
	}
	if err := CheckRecLayout(RecLayout{Rows: []RecLayoutRow{{ID: "places", On: false}}}, "picture"); err != nil {
		t.Error(err)
	}
	for kind, want := range map[string]bool{"movie": true, "tv": true, "music": true, "musicvideo": true, "book": true, "audiobook": true,
		"comic": true, "adult_movie": true, "personal": false, "adult_clip": false, "picture": false} {
		if HasReleasedRow(kind) != want {
			t.Errorf("HasReleasedRow(%q) = %v", kind, !want)
		}
	}
}
