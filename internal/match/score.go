package match

import (
	"fmt"
	"github.com/JustinTDCT/CineVault/pkg/titlematch"
	"strconv"
)

// CloseMatch is how similar (0–1) a candidate's title must be to be offered
// for review when no candidate matches outright (decision 0003).
const CloseMatch = titlematch.CloseMatch

// ReviewError means no candidate matched outright but one came close: the
// title is marked "review" and Fix Match shows the candidates.
type ReviewError struct {
	Candidate string // "Spider-Man: Homecoming (2017)"
	Score     float64
}

func (e *ReviewError) Error() string {
	return fmt.Sprintf("close match: %s (%d%% alike); check it with Fix Match", e.Candidate, int(e.Score*100+0.5))
}

// Similarity is how alike two titles are, 0 to 1 (titlematch.Similarity).
func Similarity(a, b string) float64 { return titlematch.Similarity(a, b) }

func yearPenalty(want, got int) float64 { return titlematch.YearPenalty(want, got) }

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
