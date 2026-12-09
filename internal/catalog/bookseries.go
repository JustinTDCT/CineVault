package catalog

// Books and audiobooks (Book series spec): series and authors.

// BookSeries is one series in a library.
type BookSeries struct {
	Name   string `json:"name"`
	Author string `json:"author,omitempty"`
	Count  int    `json:"count"`
	// Highest is the highest number in it you have (0 when none has one).
	Highest float64 `json:"highest,omitempty"`
	// First is its first book, for the cover.
	First *Title `json:"first,omitempty"`
}

// SeriesPage is a series' books in order.
type SeriesPage struct {
	Name   string  `json:"name"`
	Author string  `json:"author,omitempty"`
	Books  []Title `json:"books"`
	// NextID is the book to continue with: the one partway through, else
	// the first not finished; 0 when every book is finished.
	NextID int64 `json:"next_id,omitempty"`
	// Missing are the whole numbers from 1 to the highest that aren't in
	// the library.
	Missing []int `json:"missing"`
}

// AuthorPage is an author's books: those in a series first, by series and
// number, then the rest, newest first.
type AuthorPage struct {
	Name  string  `json:"name"`
	Books []Title `json:"books"`
}

// SeriesNext is which book to continue a series with, given its books in
// order: the first one partway through, else the first not finished.
func SeriesNext(books []Title) int64 {
	for _, b := range books {
		if InProgress(b) {
			return b.ID
		}
	}
	for _, b := range books {
		if !b.Watched {
			return b.ID
		}
	}
	return 0
}

// SeriesMissing are the whole numbers from 1 to the highest number in books
// that none of them has (at most 50).
func SeriesMissing(books []Title) []int {
	have := map[int]bool{}
	highest := 0
	for _, b := range books {
		if b.SeriesIndex > 0 && b.SeriesIndex == float64(int(b.SeriesIndex)) {
			n := int(b.SeriesIndex)
			have[n] = true
			highest = max(highest, n)
		}
	}
	out := []int{}
	for n := 1; n < highest && len(out) < 50; n++ {
		if !have[n] {
			out = append(out, n)
		}
	}
	return out
}
