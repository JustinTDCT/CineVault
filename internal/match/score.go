package match

import (
	"fmt"
	"strconv"
	"unicode/utf8"
)

// CloseMatch is how similar (0–1) a candidate's title must be to be offered
// for review when no candidate matches outright (decision 0003).
const CloseMatch = 0.80

// ReviewError means no candidate matched outright but one came close: the
// title is marked "review" and Fix Match shows the candidates.
type ReviewError struct {
	Candidate string // "Spider-Man: Homecoming (2017)"
	Score     float64
}

func (e *ReviewError) Error() string {
	return fmt.Sprintf("close match: %s (%d%% alike); check it with Fix Match", e.Candidate, int(e.Score*100+0.5))
}

// Similarity is how alike two titles are, 0 to 1, after Normalize: one
// minus the edit distance over the longer length.
func Similarity(a, b string) float64 {
	a, b = Normalize(a), Normalize(b)
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1
	}
	n := max(utf8.RuneCountInString(a), utf8.RuneCountInString(b))
	return 1 - float64(levenshtein([]rune(a), []rune(b)))/float64(n)
}

func levenshtein(a, b []rune) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// yearPenalty lowers a candidate's score for a year that doesn't fit: a
// year apart is usual (release dates differ by country), more is doubtful.
func yearPenalty(want, got int) float64 {
	if want == 0 || got == 0 {
		return 0
	}
	switch d := want - got; {
	case d == 0:
		return 0
	case d == 1 || d == -1:
		return 0.03
	default:
		return 0.15
	}
}

// closest finds the candidate nearest to a title among those ok allows,
// when nothing matched outright: a *ReviewError when it's close enough to
// offer, nil otherwise.
func closest[T any](cands []T, ok func(T) bool, score func(T) float64, label func(T) string) error {
	best, bestScore := -1, 0.0
	for i, c := range cands {
		if !ok(c) {
			continue
		}
		if s := score(c); s > bestScore {
			best, bestScore = i, s
		}
	}
	if best < 0 || bestScore < CloseMatch || bestScore >= 1 {
		return nil
	}
	return &ReviewError{Candidate: label(cands[best]), Score: bestScore}
}

// withYear labels a candidate "Title (1999)".
func withYear(title string, year int) string {
	if year > 0 {
		return title + " (" + strconv.Itoa(year) + ")"
	}
	return title
}
