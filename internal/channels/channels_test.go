package channels

import (
	"testing"
	"time"
)

func films(n int) []Item {
	out := make([]Item, n)
	for i := range out {
		out[i] = Item{VersionID: int64(i + 1), TitleID: int64(i + 1), Seconds: 600, MediaType: "movie", Released: "19" + string(rune('5'+i%5)) + "0"}
	}
	return out
}

func TestShuffleRounds(t *testing.T) {
	items := films(5)
	c := Cursor{Seed: 7}
	seen := map[int64]int{}
	var last int64
	for i := 0; i < 50; i++ {
		it, ok := Next(items, OrderShuffle, &c)
		if !ok {
			t.Fatal("nothing")
		}
		if it.VersionID == last {
			t.Fatalf("same item twice in a row at %d", i)
		}
		last = it.VersionID
		seen[it.VersionID]++
		// Within a round, no repeats until everything has played.
		if (i+1)%5 == 0 {
			for v, n := range seen {
				if n != (i+1)/5 {
					t.Fatalf("after %d: item %d played %d times", i+1, v, n)
				}
			}
		}
	}
	// The same seed gives the same schedule (everyone sees the same).
	a, b := Cursor{Seed: 3}, Cursor{Seed: 3}
	for i := 0; i < 12; i++ {
		x, _ := Next(items, OrderShuffle, &a)
		y, _ := Next(items, OrderShuffle, &b)
		if x.VersionID != y.VersionID {
			t.Fatal("same seed, different order")
		}
	}
	// One item: it just repeats.
	one := Cursor{}
	for i := 0; i < 3; i++ {
		if it, ok := Next(items[:1], OrderShuffle, &one); !ok || it.VersionID != 1 {
			t.Fatal("single item")
		}
	}
	if _, ok := Next(nil, OrderShuffle, &one); ok {
		t.Error("empty channel played something")
	}
}

func eps(show int64, n int, released string) []Item {
	out := make([]Item, n)
	for i := range out {
		out[i] = Item{VersionID: show*100 + int64(i+1), TitleID: show, EpisodeID: show*100 + int64(i+1), Season: 1, Episode: i + 1, Seconds: 1800, MediaType: "tv", Released: released}
	}
	return out
}

func ids(items []Item) []int64 {
	out := make([]int64, len(items))
	for i, it := range items {
		out[i] = it.VersionID
	}
	return out
}

func TestOrders(t *testing.T) {
	items := append(eps(1, 3, "1990"), eps(2, 2, "1985")...)
	items = append(items, Item{VersionID: 9, TitleID: 9, Seconds: 5400, MediaType: "movie", Released: "1988"})
	got := ids(Round(items, OrderEpisodes, 0, 0))
	want := []int64{201, 202, 9, 101, 102, 103}
	if !equal(got, want) {
		t.Errorf("episodes %v, want %v", got, want)
	}
	got = ids(Round(items, OrderRotate, 0, 0))
	want = []int64{201, 9, 101, 202, 102, 103}
	if !equal(got, want) {
		t.Errorf("rotate %v, want %v", got, want)
	}
	if r := Round(items, OrderEpisodes, 0, 0); r[2].Released != "1988" || r[0].Released != "1985" {
		t.Error("release dates not put back")
	}
}

func TestExtendAndNow(t *testing.T) {
	items := films(3)
	items = append(items, Item{VersionID: 99, Seconds: 2}) // too short: skipped
	c := Cursor{Seed: 1}
	start := time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC)
	es := Extend(items, OrderRelease, &c, start, start.Add(time.Hour))
	if len(es) != 6 || !es[1].Start.Equal(start.Add(10*time.Minute)) {
		t.Fatalf("schedule %+v", es)
	}
	for _, e := range es {
		if e.Item.VersionID == 99 {
			t.Error("a 2-second item was scheduled")
		}
	}
	e, into, ok := Now(es, start.Add(25*time.Minute))
	if !ok || e.Start != start.Add(20*time.Minute) || into != 5*time.Minute {
		t.Errorf("now %+v %v %v", e, into, ok)
	}
	if _, _, ok := Now(es, start.Add(-time.Minute)); ok {
		t.Error("something on before the schedule starts")
	}
	// Carrying on from the cursor continues the same sequence.
	more := Extend(items, OrderRelease, &c, es[5].End(), es[5].End().Add(10*time.Minute))
	if len(more) != 1 || more[0].Item.VersionID != es[0].Item.VersionID {
		t.Errorf("continued %+v", more)
	}
}

func TestCheck(t *testing.T) {
	r := Rules{Groups: []Group{{Libraries: []int64{1}, Genres: []string{" Rock "}}}}
	if err := r.Check(); err != nil || r.Order != OrderShuffle || r.Groups[0].Genres[0] != "Rock" {
		t.Errorf("%v %+v", err, r)
	}
	for _, bad := range []Rules{{}, {Groups: []Group{{}}}, {Groups: []Group{{Libraries: []int64{1}, YearFrom: 1990, YearTo: 1980}}},
		{Groups: []Group{{Libraries: []int64{1}}}, Order: "random"}} {
		if bad.Check() == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func equal(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
