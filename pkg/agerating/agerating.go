// Package agerating reads the age a book, comic or song suits from what
// its sources and files say, the same way on a CineVault server and the
// CineVault Cache: Google Books' maturity and categories, Open Library's
// subjects, a comic's ComicInfo.xml AgeRating. Ages are the youngest age
// a title suits: 0 all ages, 13 for 13 and up (cacheapi.Details.MinAge).
package agerating

import "strings"

// GoogleBooks is a volume's age: 18 when Google Books marks it mature, 13
// for Young Adult categories, 0 for Juvenile ones (a book in both counts
// as the older); nil when nothing says.
func GoogleBooks(mature bool, categories []string) *int {
	age := -1
	if mature {
		age = 18
	}
	for _, c := range categories {
		head := strings.ToLower(strings.TrimSpace(strings.Split(c, "/")[0]))
		switch {
		case strings.HasPrefix(head, "young adult"):
			age = max(age, 13)
		case strings.HasPrefix(head, "juvenile"):
			age = max(age, 0)
		}
	}
	return known(age)
}

// OpenLibrary is a work's age from its subjects: 13 for young adult
// fiction, 0 for children's and juvenile books (both: the older); nil when
// they don't say.
func OpenLibrary(subjects []string) *int {
	age := -1
	for _, s := range subjects {
		s = strings.ToLower(s)
		switch {
		case strings.Contains(s, "young adult"):
			age = max(age, 13)
		case strings.Contains(s, "juvenile fiction"), strings.Contains(s, "juvenile literature"),
			strings.Contains(s, "children's fiction"), strings.Contains(s, "children's stories"),
			strings.Contains(s, "children's literature"), strings.Contains(s, "picture books"),
			strings.Contains(s, "board books"):
			age = max(age, 0)
		}
	}
	return known(age)
}

// ComicInfo is the age of a ComicInfo.xml AgeRating; nil for "Unknown",
// "Rating Pending" or anything else it doesn't know.
func ComicInfo(rating string) *int {
	if n, ok := comicAges[strings.ToLower(strings.TrimSpace(rating))]; ok {
		return &n
	}
	return nil
}

var comicAges = map[string]int{
	"everyone": 0, "g": 0, "early childhood": 3, "kids to adults": 6, "pg": 8, "everyone 10+": 10,
	"teen": 13, "ma15+": 15, "m": 17, "mature 17+": 17, "r18+": 18, "adults only 18+": 18, "x18+": 18, "a18+": 18,
}

func known(age int) *int {
	if age < 0 {
		return nil
	}
	return &age
}
