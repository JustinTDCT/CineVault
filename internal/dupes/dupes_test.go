package dupes

import (
	"math/rand/v2"
	"testing"
)

// film makes n seconds of frames: scenes of 3 to 8 seconds, each a few
// near-identical frames, as a deep scan of a real film looks.
func film(r *rand.Rand, n int) []uint64 {
	out := make([]uint64, 0, n)
	for len(out) < n {
		base := r.Uint64() | 1
		for k := 3 + r.IntN(6); k > 0 && len(out) < n; k-- {
			out = append(out, noisy(r, base, 2))
		}
	}
	return out
}

// noisy flips up to bits bits, as a re-encode does.
func noisy(r *rand.Rand, h uint64, n int) uint64 {
	for i := r.IntN(n + 1); i > 0; i-- {
		h ^= 1 << r.IntN(64)
	}
	if h == 0 {
		h = 1
	}
	return h
}

func reencode(r *rand.Rand, h []uint64) []uint64 {
	out := make([]uint64, len(h))
	for i, x := range h {
		out[i] = noisy(r, x, 5)
	}
	return out
}

// quick takes nine frames from 10% to 90%, as the hasher does.
func quick(deep []uint64) []uint64 {
	q := make([]uint64, 9)
	for i := range q {
		q[i] = deep[len(deep)*(i+1)/10]
	}
	return q
}

func file(id int64, kind string, deep []uint64, withDeep bool) File {
	f := File{VersionID: id, TitleID: id, LibraryID: 1, Kind: kind, Duration: float64(len(deep)), Quick: quick(deep)}
	if withDeep {
		f.Deep, f.DeepStep = deep, 1
	}
	return f
}

func TestFind(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	theatrical := film(r, 1200)
	// The Extended cut: the theatrical with three scenes added.
	var extended []uint64
	extended = append(extended, theatrical[:300]...)
	extended = append(extended, film(r, 90)...)
	extended = append(extended, theatrical[300:700]...)
	extended = append(extended, film(r, 120)...)
	extended = append(extended, theatrical[700:1000]...)
	extended = append(extended, film(r, 60)...)
	extended = append(extended, theatrical[1000:]...)
	// A trimmed re-encode: 40 s off the start, 90 s of credits off the end.
	trimmed := reencode(r, theatrical[40:1110])
	// A busy stretch the re-encode spoilt: those chunks don't match, but
	// the rest still line up at one offset.
	copy(trimmed[400:470], film(r, 70))
	// Two episodes of a show with the same opening.
	intro := film(r, 60)
	ep1 := append(append([]uint64{}, intro...), film(r, 2400)...)
	ep2 := append(append([]uint64{}, intro...), film(r, 2400)...)
	other := film(r, 1200)

	files := []File{
		file(1, "movie", theatrical, true),
		file(2, "movie", reencode(r, theatrical), false), // another quality, no Deep scan
		file(3, "movie", trimmed, true),
		file(4, "movie", reencode(r, extended), true),
		file(5, "movie", other, true),
		file(6, "tv", ep1, true),
		file(7, "tv", ep2, true),
		{VersionID: 8, Kind: "picture", Quick: []uint64{0xdeadbeefcafef00d}},
		{VersionID: 9, Kind: "picture", Quick: []uint64{0xdeadbeefcafef00d ^ 0b101}},
		{VersionID: 10, Kind: "picture", Quick: []uint64{0x0123456789abcdef}},
	}
	got := map[string]Group{}
	for _, g := range Find(files) {
		got[g.Key()] = g
	}
	want := []string{
		"trimmed:1:2:3", // the re-encode and the trimmed copy, one group
		"cut:1:2:3:4",   // the Extended cut: never a copy; listed with every copy of each cut
		"picture:8:9",
	}
	for _, k := range want {
		if _, ok := got[k]; !ok {
			t.Errorf("missing %s; got %v", k, keys(got))
		}
	}
	if len(got) != len(want) {
		t.Errorf("got %v, want %v", keys(got), want)
	}
	if g := got["cut:1:2:3:4"]; g.Shared < 0.8 {
		t.Errorf("the cut shares %.2f", g.Shared)
	}
}

func TestSameVideoByQuickHashes(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	a := film(r, 6000)
	b := reencode(r, a)
	got := Find([]File{file(1, "movie", a, false), file(2, "movie", b, false), file(3, "movie", film(r, 6000), false)})
	if len(got) != 1 || got[0].Key() != "same:1:2" {
		t.Errorf("got %+v", got)
	}
	// A different length isn't compared by quick hashes.
	if got := Find([]File{file(1, "movie", a, false), file(2, "movie", b[:5000], false)}); len(got) != 0 {
		t.Errorf("different lengths: %+v", got)
	}
}

func keys(m map[string]Group) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
