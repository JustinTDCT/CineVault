// Package dupes finds duplicate files from their perceptual hashes
// (internal/phash; the Duplicates spec): the same video at another
// quality, trimmed copies (with Deep scan), different cuts (with Deep
// scan; flagged, never offered for deletion) and duplicate pictures.
//
// Lessons from the owner's earlier tool: a trimmed re-encode must still be
// found (frames are compared with a tolerance, at the offset where they
// line up), and an Extended cut must never be grouped with the theatrical
// as a copy (a copy lines up at one offset all the way through; a cut
// needs several).
package dupes

import (
	"math/bits"
	"sort"
)

// The kinds of group.
const (
	KindSame    = "same"    // the same video, another size, quality or format
	KindTrimmed = "trimmed" // the same video with the start or end cut off
	KindCut     = "cut"     // a different cut: scenes added or taken out
	KindPicture = "picture" // the same picture
)

// Tolerances, as bits out of 64 that two frame hashes may differ by.
const (
	// FrameMatch: two frames show the same picture (re-encodes, another
	// size or aspect crop differ by a few bits; different shots by ~32).
	FrameMatch = 12
	// AnchorMatch is stricter, for finding where two files line up.
	AnchorMatch = 8
	// PictureMatch: two pictures are the same.
	PictureMatch = 6
)

// File is one file's hashes and what it belongs to.
type File struct {
	VersionID int64
	TitleID   int64
	LibraryID int64
	// Kind groups files that can be compared: films (and other movie
	// libraries), shows' episodes, music videos, pictures.
	Kind     string
	Duration float64
	Quick    []uint64 // nine frames from 10% to 90%; a picture's one hash
	Deep     []uint64 // one frame every DeepStep seconds from the start
	DeepStep float64
}

// Group is a set of files that are copies of each other (or, for
// KindCut, cuts of the same film).
type Group struct {
	Kind     string  `json:"kind"`
	Versions []int64 `json:"version_ids"` // sorted
	// Shared is how much of the shorter file the longer one holds (0 to 1),
	// from Deep scans; 0 when compared by the quick hashes alone.
	Shared float64 `json:"shared,omitempty"`
}

// Key identifies a group across runs: its kind and files.
func (g Group) Key() string {
	b := make([]byte, 0, 8+12*len(g.Versions))
	b = append(b, g.Kind...)
	for _, v := range g.Versions {
		b = append(b, ':')
		b = appendInt(b, v)
	}
	return string(b)
}

func appendInt(b []byte, n int64) []byte {
	if n == 0 {
		return append(b, '0')
	}
	var d [20]byte
	i := len(d)
	for n > 0 {
		i--
		d[i] = byte('0' + n%10)
		n /= 10
	}
	return append(b, d[i:]...)
}

// Distance is how many bits two hashes differ by; 64 when either is blank.
func Distance(a, b uint64) int {
	if a == 0 || b == 0 {
		return 64
	}
	return bits.OnesCount64(a ^ b)
}

// Find groups the files: pairs found the same are joined into groups (a
// copy of a copy is in the same group); cuts are grouped apart.
func Find(files []File) []Group {
	pairs := Pairs(files)
	byKind := map[string][][2]int{}
	for _, p := range pairs {
		byKind[p.Kind] = append(byKind[p.Kind], [2]int{p.A, p.B})
	}
	var out []Group
	for _, kind := range []string{KindSame, KindTrimmed, KindCut, KindPicture} {
		ps := byKind[kind]
		if len(ps) == 0 {
			continue
		}
		if kind == KindTrimmed {
			// A trimmed copy joins its same-video copies: one group to choose
			// from, called trimmed.
			ps = append(ps, byKind[KindSame]...)
		}
		parent := map[int]int{}
		var find func(int) int
		find = func(i int) int {
			if p, ok := parent[i]; ok && p != i {
				r := find(p)
				parent[i] = r
				return r
			}
			parent[i] = i
			return i
		}
		for _, p := range ps {
			parent[find(p[0])] = find(p[1])
		}
		sets := map[int][]int{}
		for i := range parent {
			r := find(i)
			sets[r] = append(sets[r], i)
		}
		for _, set := range sets {
			g := Group{Kind: kind}
			for _, i := range set {
				g.Versions = append(g.Versions, files[i].VersionID)
			}
			sort.Slice(g.Versions, func(i, j int) bool { return g.Versions[i] < g.Versions[j] })
			out = append(out, g)
		}
	}
	// A cut group lists every copy of each cut: the copies' groups join it.
	for i := range out {
		if out[i].Kind != KindCut {
			continue
		}
		in := map[int64]bool{}
		for _, v := range out[i].Versions {
			in[v] = true
		}
		for _, g := range out {
			if g.Kind == KindCut || g.Kind == KindPicture {
				continue
			}
			meets := false
			for _, v := range g.Versions {
				meets = meets || in[v]
			}
			if meets {
				for _, v := range g.Versions {
					if !in[v] {
						in[v] = true
						out[i].Versions = append(out[i].Versions, v)
					}
				}
			}
		}
		sort.Slice(out[i].Versions, func(x, y int) bool { return out[i].Versions[x] < out[i].Versions[y] })
	}
	// A same-video group wholly inside a trimmed group is that group.
	trimmed := map[int64]bool{}
	for _, g := range out {
		if g.Kind == KindTrimmed {
			for _, v := range g.Versions {
				trimmed[v] = true
			}
		}
	}
	kept := out[:0]
	for _, g := range out {
		if g.Kind == KindSame && trimmed[g.Versions[0]] {
			continue
		}
		kept = append(kept, g)
	}
	// Shared: the least of the group's pairs (for a cut, of its cut pairs).
	for i := range kept {
		in := map[int64]bool{}
		for _, v := range kept[i].Versions {
			in[v] = true
		}
		least := 0.0
		for _, p := range pairs {
			if (kept[i].Kind != KindCut || p.Kind == KindCut) && p.Shared > 0 && in[files[p.A].VersionID] && in[files[p.B].VersionID] && (least == 0 || p.Shared < least) {
				least = p.Shared
			}
		}
		kept[i].Shared = least
	}
	sort.Slice(kept, func(i, j int) bool {
		if kept[i].Kind != kept[j].Kind {
			return kindOrder(kept[i].Kind) < kindOrder(kept[j].Kind)
		}
		return kept[i].Versions[0] < kept[j].Versions[0]
	})
	return kept
}

func kindOrder(k string) int {
	switch k {
	case KindSame:
		return 0
	case KindTrimmed:
		return 1
	case KindCut:
		return 2
	}
	return 3
}

// Pair is two files (indexes into the list) found related.
type Pair struct {
	A, B   int
	Kind   string
	Shared float64
}

// Pairs compares the files that could be related: pictures by their one
// hash; videos of the same kind by their quick hashes when about the same
// length, and by their Deep scans when both have one and their frames
// meet somewhere.
func Pairs(files []File) []Pair {
	var out []Pair
	at := map[[2]int]int{}
	add := func(p Pair) {
		if p.A > p.B {
			p.A, p.B = p.B, p.A
		}
		k := [2]int{p.A, p.B}
		if i, ok := at[k]; ok {
			// The Deep scans' answer wins over the quick hashes'.
			if p.Shared > 0 && out[i].Shared == 0 {
				out[i] = p
			}
			return
		}
		at[k] = len(out)
		out = append(out, p)
	}

	// Pictures: one hash each, bucketed by 16-bit bands (two pictures
	// within PictureMatch bits share at least one of four bands exactly).
	var pics []int
	for i, f := range files {
		if f.Kind == "picture" && len(f.Quick) > 0 && f.Quick[0] != 0 {
			pics = append(pics, i)
		}
	}
	bands := map[uint32][]int{}
	for _, i := range pics {
		for b := 0; b < 4; b++ {
			k := uint32(b)<<16 | uint32(files[i].Quick[0]>>(16*b)&0xffff)
			bands[k] = append(bands[k], i)
		}
	}
	for _, list := range bands {
		if len(list) > 500 {
			continue // a flat colour everyone shares; not worth it
		}
		for x := 0; x < len(list); x++ {
			for y := x + 1; y < len(list); y++ {
				a, b := list[x], list[y]
				if Distance(files[a].Quick[0], files[b].Quick[0]) <= PictureMatch {
					add(Pair{A: a, B: b, Kind: KindPicture})
				}
			}
		}
	}

	// Videos by kind.
	byKind := map[string][]int{}
	for i, f := range files {
		if f.Kind != "picture" && f.Duration > 0 {
			byKind[f.Kind] = append(byKind[f.Kind], i)
		}
	}
	for _, list := range byKind {
		// Quick: files about the same length, in a window by length.
		sort.Slice(list, func(x, y int) bool { return files[list[x]].Duration < files[list[y]].Duration })
		for x := 0; x < len(list); x++ {
			a := files[list[x]]
			for y := x + 1; y < len(list); y++ {
				b := files[list[y]]
				if !sameLength(a.Duration, b.Duration) {
					break
				}
				if quickMatch(a.Quick, b.Quick) {
					add(Pair{A: list[x], B: list[y], Kind: KindSame})
				}
			}
		}
		// Deep: candidates whose frames meet, then lined up.
		for _, c := range deepCandidates(files, list) {
			if p, ok := compareDeep(files, c[0], c[1]); ok {
				add(p)
			}
		}
	}
	return out
}

// sameLength: within 2 seconds or 1%.
func sameLength(a, b float64) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d <= 2 || d <= 0.01*max(a, b)
}

// quickMatch: of the frames both could read (at least five), 80% match.
func quickMatch(a, b []uint64) bool {
	if len(a) != len(b) || len(a) == 0 {
		return false
	}
	both, same := 0, 0
	for i := range a {
		if a[i] == 0 || b[i] == 0 {
			continue
		}
		both++
		if Distance(a[i], b[i]) <= FrameMatch {
			same++
		}
	}
	return both >= 5 && same*5 >= both*4
}

// deepCandidates finds pairs of deep-scanned files whose frames meet:
// every few frames of each file are put in buckets by 16-bit bands, and
// files sharing a bucket in several places are compared in full.
func deepCandidates(files []File, list []int) [][2]int {
	const every = 5 // seconds between indexed frames (at a 1 s step)
	type hit struct{ file, frame int }
	buckets := map[uint64][]int32{}
	var deep []int
	for _, i := range list {
		if len(files[i].Deep) > 0 {
			deep = append(deep, i)
		}
	}
	if len(deep) < 2 {
		return nil
	}
	for _, i := range deep {
		last := map[uint64]bool{}
		for n := 0; n < len(files[i].Deep); n += every {
			h := files[i].Deep[n]
			if h == 0 {
				continue
			}
			for b := 0; b < 4; b++ {
				k := uint64(b)<<16 | (h >> (16 * b) & 0xffff)
				if last[k] {
					continue
				}
				last[k] = true
				buckets[k] = append(buckets[k], int32(i))
			}
		}
	}
	meets := map[[2]int]int{}
	for _, l := range buckets {
		if len(l) > 64 {
			continue // a picture every file has (black with a logo)
		}
		for x := 0; x < len(l); x++ {
			for y := x + 1; y < len(l); y++ {
				a, b := int(l[x]), int(l[y])
				if a == b {
					continue
				}
				if a > b {
					a, b = b, a
				}
				meets[[2]int{a, b}]++
			}
		}
	}
	var out [][2]int
	for k, n := range meets {
		if n >= 8 {
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i][0] != out[j][0] {
			return out[i][0] < out[j][0]
		}
		return out[i][1] < out[j][1]
	})
	return out
}

// Chunk is how many deep frames are lined up together.
const Chunk = 30

// compareDeep lines the shorter file's deep frames up with the longer's,
// a chunk at a time. At least half the chunks matching, all at one offset,
// is a copy (same length: the same video; shorter: trimmed); chunks
// matching at several offsets is a different cut.
func compareDeep(files []File, a, b int) (Pair, bool) {
	fa, fb := files[a], files[b]
	if len(fa.Deep) == 0 || len(fb.Deep) == 0 || fa.DeepStep <= 0 || fb.DeepStep <= 0 {
		return Pair{}, false
	}
	short, long := fa, fb
	if len(short.Deep) > len(long.Deep) {
		short, long = long, short
	}
	// Different steps (a very long file): compare at the coarser one.
	sd, ld := short.Deep, long.Deep
	if short.DeepStep != long.DeepStep {
		step := max(short.DeepStep, long.DeepStep)
		sd, ld = resample(sd, short.DeepStep, step), resample(ld, long.DeepStep, step)
	}
	idx := indexFrames(ld)
	var offsets []int
	chunks, matched := 0, 0
	for start := 0; start+Chunk/2 <= len(sd); start += Chunk {
		end := min(start+Chunk, len(sd))
		frames := sd[start:end]
		if seen(frames) < len(frames)/2 {
			continue // mostly blank: a fade, credits on black
		}
		chunks++
		off, ok := lineUp(frames, ld, idx)
		if !ok {
			continue
		}
		matched++
		offsets = append(offsets, off-start)
	}
	if chunks < 3 || matched == 0 {
		return Pair{}, false
	}
	shared := float64(matched) / float64(chunks)
	p := Pair{A: a, B: b, Shared: shared}
	// What decides is where the parts that match sit, not how many match:
	// a heavy re-encode of busy pictures loses some chunks, but every chunk
	// that matches still sits at the same offset. Scenes added or taken
	// out move the later chunks to another offset.
	switch {
	case matched >= 2 && shared >= 0.5 && oneOffset(offsets):
		if sameLength(fa.Duration, fb.Duration) {
			p.Kind = KindSame
		} else {
			p.Kind = KindTrimmed
		}
	case matched >= 2 && shared >= 0.4:
		p.Kind = KindCut
	default:
		return Pair{}, false
	}
	return p, true
}

func resample(h []uint64, from, to float64) []uint64 {
	if from >= to {
		ratio := to / from
		n := int(float64(len(h)) / ratio)
		out := make([]uint64, 0, n)
		for i := 0; i < n; i++ {
			j := int(float64(i) * ratio)
			if j < len(h) {
				out = append(out, h[j])
			}
		}
		return out
	}
	return h
}

func seen(h []uint64) int {
	n := 0
	for _, x := range h {
		if x != 0 {
			n++
		}
	}
	return n
}

// indexFrames buckets a file's frames by 16-bit bands, for lineUp.
func indexFrames(h []uint64) map[uint64][]int32 {
	idx := map[uint64][]int32{}
	for n, x := range h {
		if x == 0 {
			continue
		}
		for b := 0; b < 4; b++ {
			k := uint64(b)<<16 | (x >> (16 * b) & 0xffff)
			idx[k] = append(idx[k], int32(n))
		}
	}
	return idx
}

// lineUp finds where a chunk of frames sits in the longer file: offsets
// suggested by frames that nearly match, the best kept if 70% of the
// chunk's frames match there.
func lineUp(chunk, long []uint64, idx map[uint64][]int32) (int, bool) {
	votes := map[int]int{}
	for i, x := range chunk {
		if x == 0 {
			continue
		}
		tried := map[int32]bool{}
		for b := 0; b < 4; b++ {
			k := uint64(b)<<16 | (x >> (16 * b) & 0xffff)
			list := idx[k]
			if len(list) > 200 {
				continue
			}
			for _, n := range list {
				if tried[n] {
					continue
				}
				tried[n] = true
				if Distance(x, long[n]) <= AnchorMatch {
					votes[int(n)-i]++
				}
			}
		}
	}
	type cand struct{ off, votes int }
	var cs []cand
	for o, v := range votes {
		cs = append(cs, cand{o, v})
	}
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].votes != cs[j].votes {
			return cs[i].votes > cs[j].votes
		}
		return cs[i].off < cs[j].off
	})
	readable := seen(chunk)
	for _, c := range cs[:min(len(cs), 5)] {
		// A frame either side, for frames sampled a little apart.
		for _, o := range []int{c.off, c.off - 1, c.off + 1} {
			same := 0
			for i, x := range chunk {
				j := i + o
				if x == 0 || j < 0 || j >= len(long) {
					continue
				}
				if Distance(x, long[j]) <= FrameMatch {
					same++
				}
			}
			if readable > 0 && same*10 >= readable*7 {
				return o, true
			}
		}
	}
	return 0, false
}

// oneOffset: the chunks all sit within 3 frames of the middle offset.
func oneOffset(offs []int) bool {
	if len(offs) == 0 {
		return false
	}
	s := append([]int(nil), offs...)
	sort.Ints(s)
	mid := s[len(s)/2]
	for _, o := range s {
		if o-mid > 3 || mid-o > 3 {
			return false
		}
	}
	return true
}
