// Package phash gathers perceptual hashes of videos' frames in the
// background (Settings → Analysis → Gather pHash): nine frames spread
// through each file (quick), and with Deep scan one frame a second through
// the whole file, so copies at another size, quality or format, and with
// Deep scan copies with the start or end cut off, can be found.
//
// The hash is the usual pHash: a frame shrunk to 32×32 greyscale, its 2-D
// DCT, and one bit per low-frequency coefficient (the top-left 8×8) above
// their median. It matches the ImageHash Python library's phash closely,
// though not bit for bit (the shrinking differs).
package phash

import (
	"math"
	"math/bits"
	"sort"
)

// Size is the side of the greyscale frame a hash is made from.
const Size = 32

// BlankStdDev is how flat a frame may be (black, white, a fade) before it's
// treated as blank: blank frames get hash 0, which matches nothing.
const BlankStdDev = 6.0

var cos [Size][Size]float64

func init() {
	for k := 0; k < Size; k++ {
		for n := 0; n < Size; n++ {
			cos[k][n] = math.Cos(math.Pi / Size * (float64(n) + 0.5) * float64(k))
		}
	}
}

// Hash is the pHash of a 32×32 greyscale frame (Size*Size bytes, row by
// row), or 0 when the frame is blank or the wrong size.
func Hash(gray []byte) uint64 {
	if len(gray) != Size*Size || blank(gray) {
		return 0
	}
	// DCT of the rows, then of the columns, keeping only the 8×8 corner.
	var rows [Size][8]float64
	for y := 0; y < Size; y++ {
		line := gray[y*Size : (y+1)*Size]
		for k := 0; k < 8; k++ {
			var s float64
			for n, v := range line {
				s += float64(v) * cos[k][n]
			}
			rows[y][k] = s
		}
	}
	var low [64]float64
	for kx := 0; kx < 8; kx++ {
		for ky := 0; ky < 8; ky++ {
			var s float64
			for y := 0; y < Size; y++ {
				s += rows[y][kx] * cos[ky][y]
			}
			low[ky*8+kx] = s
		}
	}
	sorted := low
	sort.Float64s(sorted[:])
	median := (sorted[31] + sorted[32]) / 2
	var h uint64
	for i, v := range low {
		if v > median {
			h |= 1 << (63 - i)
		}
	}
	if h == 0 {
		h = 1 // 0 means blank; a real frame never hashes to it
	}
	return h
}

func blank(gray []byte) bool {
	var sum, sq float64
	for _, v := range gray {
		f := float64(v)
		sum += f
		sq += f * f
	}
	n := float64(len(gray))
	mean := sum / n
	return math.Sqrt(math.Max(0, sq/n-mean*mean)) < BlankStdDev
}

// Distance is how many bits two hashes differ by; 64 when either is blank.
func Distance(a, b uint64) int {
	if a == 0 || b == 0 {
		return 64
	}
	return bits.OnesCount64(a ^ b)
}
