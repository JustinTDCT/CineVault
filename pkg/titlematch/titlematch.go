// Package titlematch compares titles the same way in CineVault and the
// CineVault Cache (decision 0003): Normalize, Similarity and the close-match
// threshold, and Mentions for whether a page names a title.
package titlematch

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// CloseMatch is how similar (0–1) two titles must be for one to be offered
// for review when nothing matched outright.
const CloseMatch = 0.80

// Normalize makes titles comparable: lowercase, accents folded, "&" as
// "and", apostrophes dropped, other punctuation as spaces, and a leading
// "the" dropped. "Mission: Impossible - Fallout" and "Mission Impossible
// Fallout" normalize the same.
func Normalize(s string) string {
	return strings.TrimPrefix(words(s), "the ")
}

// words is Normalize without dropping a leading "the".
func words(s string) string { return wordsWith(s, false) }

// wordsWith is words, with apostrophes as spaces when split is true.
func wordsWith(s string, split bool) string {
	s = FoldAccents(strings.ReplaceAll(strings.ToLower(s), "&", " and "))
	var b strings.Builder
	space := true
	for _, r := range s {
		switch {
		case (r == '\'' || r == '’') && !split:
			continue
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			space = false
		default:
			if !space {
				b.WriteByte(' ')
				space = true
			}
		}
	}
	return strings.TrimSpace(b.String())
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

// YearPenalty lowers a score for a year that doesn't fit: a year apart is
// usual (release dates differ by country), more is doubtful.
func YearPenalty(want, got int) float64 {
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

// Text is text prepared once for Mentions, so a long page isn't normalized
// again for each name.
type Text struct {
	joined string // apostrophes dropped: "director’s cut" → "directors cut"
	split  string // apostrophes as spaces: "scott’s" → "scott s"
}

// Prepare normalizes text for Mentions.
func Prepare(text string) Text {
	return Text{joined: " " + words(text) + " ", split: " " + wordsWith(text, true) + " "}
}

// Mentions reports whether the text names title as whole words, ignoring
// case, accents and punctuation: "Alien" is in "Ridley Scott's Alien (1979)"
// but not in "Aliens".
func (t Text) Mentions(title string) bool {
	w := words(title)
	if w == "" {
		return false
	}
	names := []string{w}
	if n := strings.TrimPrefix(w, "the "); n != w {
		names = append(names, n) // "The Matrix" is named "Matrix" often enough
	}
	for _, n := range names {
		if strings.Contains(t.joined, " "+n+" ") || strings.Contains(t.split, " "+n+" ") {
			return true
		}
	}
	return false
}

// accents maps accented Latin letters to plain ones, so "Húrin" and "Hurin"
// or "Beyoncé" and "Beyonce" compare equal. Input is lowercase.
var accents = strings.NewReplacer(
	"à", "a", "á", "a", "â", "a", "ã", "a", "ä", "a", "å", "a", "ā", "a", "ă", "a", "ą", "a",
	"ç", "c", "ć", "c", "č", "c", "ď", "d", "đ", "d", "ð", "d",
	"è", "e", "é", "e", "ê", "e", "ë", "e", "ē", "e", "ė", "e", "ę", "e", "ě", "e",
	"ì", "i", "í", "i", "î", "i", "ï", "i", "ī", "i", "į", "i", "ı", "i",
	"ł", "l", "ľ", "l", "ñ", "n", "ń", "n", "ň", "n",
	"ò", "o", "ó", "o", "ô", "o", "õ", "o", "ö", "o", "ø", "o", "ō", "o", "ő", "o",
	"ř", "r", "ś", "s", "š", "s", "ş", "s", "ß", "ss", "ť", "t", "þ", "th",
	"ù", "u", "ú", "u", "û", "u", "ü", "u", "ū", "u", "ů", "u", "ű", "u",
	"ý", "y", "ÿ", "y", "ź", "z", "ż", "z", "ž", "z", "æ", "ae", "œ", "oe",
)

// FoldAccents maps accented Latin letters in lowercase text to plain ones.
func FoldAccents(s string) string { return accents.Replace(s) }
