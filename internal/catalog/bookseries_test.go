package catalog

import "testing"

func TestSeriesNextAndMissing(t *testing.T) {
	books := []Title{{ID: 1, SeriesIndex: 1, Watched: true}, {ID: 2, SeriesIndex: 2}, {ID: 4, SeriesIndex: 4}, {ID: 6, SeriesIndex: 6.5}}
	if n := SeriesNext(books); n != 2 {
		t.Errorf("next %d", n)
	}
	books[2].MediaType = "audiobook"
	books[2].Progress = &TitleProgress{Progress: Progress{PositionSeconds: 1800}, DurationSeconds: 3600}
	if n := SeriesNext(books); n != 4 {
		t.Errorf("partway first: %d", n)
	}
	if m := SeriesMissing(books); len(m) != 1 || m[0] != 3 {
		t.Errorf("missing %v", m)
	}
	all := []Title{{ID: 1, Watched: true}}
	if SeriesNext(all) != 0 || len(SeriesMissing(all)) != 0 {
		t.Error("finished series")
	}
}
