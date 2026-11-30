package catalog

import (
	"strconv"
	"strings"
	"unicode"
)

// Age ratings as ages, so a limit ("PG-13") can be compared with a title's
// rating ("TV-14", "R") in the same country (accounts-and-sharing spec §4,
// decision 8). Each country's list is its ratings mildest first, with the
// youngest age each is meant for; the account settings offer these as
// limits. Countries not listed use the number in the rating ("12", "FSK
// 16", "MA15+"), and "U", "G", "AL", "TP", "L", "0" and "A" mean all ages.

// RatingAge is one rating and the age it's for.
type RatingAge struct {
	Rating string `json:"rating"`
	Age    int    `json:"age"`
}

var ratingScales = map[string][]RatingAge{
	"US": {{"G", 0}, {"TV-Y", 0}, {"TV-G", 0}, {"TV-Y7", 7}, {"PG", 10}, {"TV-PG", 10}, {"PG-13", 13}, {"TV-14", 14},
		{"R", 17}, {"TV-MA", 17}, {"NC-17", 18}},
	"CA": {{"G", 0}, {"PG", 8}, {"14A", 14}, {"18A", 18}, {"R", 18}},
	"GB": {{"U", 0}, {"PG", 8}, {"12", 12}, {"12A", 12}, {"15", 15}, {"18", 18}, {"R18", 18}},
	"IE": {{"G", 0}, {"PG", 8}, {"12A", 12}, {"15A", 15}, {"16", 16}, {"18", 18}},
	"AU": {{"G", 0}, {"PG", 8}, {"M", 15}, {"MA15+", 15}, {"R18+", 18}, {"X18+", 18}},
	"NZ": {{"G", 0}, {"PG", 8}, {"M", 16}, {"R13", 13}, {"R15", 15}, {"R16", 16}, {"R18", 18}},
	"DE": {{"0", 0}, {"6", 6}, {"12", 12}, {"16", 16}, {"18", 18}},
	"FR": {{"U", 0}, {"10", 10}, {"12", 12}, {"16", 16}, {"18", 18}},
	"NL": {{"AL", 0}, {"6", 6}, {"9", 9}, {"12", 12}, {"14", 14}, {"16", 16}, {"18", 18}},
	"ES": {{"A", 0}, {"7", 7}, {"12", 12}, {"16", 16}, {"18", 18}},
	"BR": {{"L", 0}, {"10", 10}, {"12", 12}, {"14", 14}, {"16", 16}, {"18", 18}},
	"JP": {{"G", 0}, {"PG12", 12}, {"R15+", 15}, {"R18+", 18}},
	"KR": {{"All", 0}, {"12", 12}, {"15", 15}, {"18", 18}},
}

// allAges are ratings meaning "suitable for everyone" anywhere.
var allAges = map[string]bool{"U": true, "G": true, "AL": true, "TP": true, "L": true, "0": true, "A": true, "ALL": true}

// RatingScale returns a country's ratings mildest first, for choosing a
// limit; countries without a list get the usual ages.
func RatingScale(region string) []RatingAge {
	if s, ok := ratingScales[strings.ToUpper(region)]; ok {
		return s
	}
	return []RatingAge{{"0", 0}, {"6", 6}, {"12", 12}, {"16", 16}, {"18", 18}}
}

// RatingAgeFor returns the youngest age a rating in a country is for, and
// whether it's known. "NR", "Unrated" and ratings with no age are unknown,
// which counts as unrated.
func RatingAgeFor(region, rating string) (int, bool) {
	r := strings.TrimSpace(rating)
	if r == "" {
		return 0, false
	}
	for _, x := range ratingScales[strings.ToUpper(region)] {
		if strings.EqualFold(x.Rating, r) {
			return x.Age, true
		}
	}
	if allAges[strings.ToUpper(r)] {
		return 0, true
	}
	// The first number in it: "FSK 16", "MA15+", "R-18", "12A".
	start := strings.IndexFunc(r, unicode.IsDigit)
	if start < 0 {
		return 0, false
	}
	end := start
	for end < len(r) && r[end] >= '0' && r[end] <= '9' {
		end++
	}
	n, err := strconv.Atoi(r[start:end])
	if err != nil || n > 21 {
		return 0, false
	}
	return n, true
}

// Viewer is who's asking, for what they may see (accounts-and-sharing
// spec §4): the libraries they can open, and their age limit.
type Viewer struct {
	// All sees every library (the owner, admins, or accounts off).
	All bool
	// Levels by library for everyone else: "none", "view" or "edit"; a
	// library not listed is "view".
	Levels map[int64]string
	// AgeLimit is the highest rating allowed, in Region; "" is no limit.
	AgeLimit     string
	Region       string
	AllowUnrated bool
}

// Library access levels.
const (
	AccessNone = "none"
	AccessView = "view"
	AccessEdit = "edit"
)

// Level returns the viewer's access to a library.
func (v Viewer) Level(libraryID int64) string {
	if v.All {
		return AccessEdit
	}
	if l, ok := v.Levels[libraryID]; ok {
		return l
	}
	return AccessView
}

// Hidden lists the libraries the viewer can't see, for filtering queries.
func (v Viewer) Hidden() []int64 {
	out := []int64{}
	if v.All {
		return out
	}
	for id, l := range v.Levels {
		if l == AccessNone {
			out = append(out, id)
		}
	}
	return out
}

// Limited reports whether the viewer has an age limit.
func (v Viewer) Limited() bool { return v.AgeLimit != "" }

// RatingAllowed reports whether a title rated rating (in the viewer's
// region; "" when it has none there) passes the viewer's age limit.
func (v Viewer) RatingAllowed(rating string) bool {
	if !v.Limited() {
		return true
	}
	limit, ok := RatingAgeFor(v.Region, v.AgeLimit)
	if !ok {
		return false // a limit we can't read lets nothing rated through
	}
	age, ok := RatingAgeFor(v.Region, rating)
	if !ok {
		return v.AllowUnrated
	}
	return age <= limit
}

// AllowedRatings returns which of the ratings in use pass the limit, for a
// query's filter.
func (v Viewer) AllowedRatings(inUse []string) []string {
	out := []string{}
	for _, r := range inUse {
		if v.RatingAllowed(r) {
			out = append(out, r)
		}
	}
	return out
}

// TitleFilter is a query's share of a Viewer: libraries to leave out, and
// with an age limit, the ratings in Region that pass it.
type TitleFilter struct {
	Hidden       []int64
	Limited      bool
	Region       string
	Allowed      []string
	AllowUnrated bool
	Subscribed   bool
}

// UserAccess is what an account may see, as Settings → Users sets it.
type UserAccess struct {
	// Levels by library; a library not listed is "view".
	Levels map[int64]string `json:"libraries"`
	// AgeLimit is a rating in Region ("" no limit); Region "" is the
	// server's rating region.
	AgeLimit     string `json:"age_limit"`
	Region       string `json:"rating_region"`
	AllowUnrated bool   `json:"allow_unrated"`
}
