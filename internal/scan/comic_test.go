package scan

import (
	"testing"

	"github.com/JustinTDCT/CineVault/internal/comic"
)

func TestParseComic(t *testing.T) {
	root := "/home/jdube/comicbooks"
	cases := []struct {
		path   string
		info   *comic.Info
		series string
		year   int
		number float64
		issue  string
	}{
		{root + "/Aliens - Book One/Aliens - Book One - 2.cbr", nil, "Aliens - Book One", 0, 2, "Issue 2"},
		{root + "/Aliens - Book One/Aliens - Book One - 6.cbr", nil, "Aliens - Book One", 0, 6, "Issue 6"},
		{root + "/Saga (2012)/Saga #054 (2018) (Digital) (Zone-Empire).cbz", nil, "Saga", 2012, 54, "Issue 54"},
		{root + "/Saga (2012)/Saga 001.cbz", &comic.Info{Series: "Saga", Number: "1", Title: "Chapter One", Summary: "Two soldiers."}, "Saga", 2012, 1, "Chapter One"},
		{root + "/Watchmen 005 (1987).cbz", nil, "Watchmen", 1987, 5, "Issue 5"},
		{root + "/loose.cbz", &comic.Info{Series: "Batman: Year One", Number: "2.5"}, "Batman: Year One", 0, 2.5, "Issue 2.5"},
		{root + "/Maus/Maus.cbz", nil, "Maus", 0, 0, "Maus"},
	}
	for _, c := range cases {
		p := ParseComic(root, c.path, c.info)
		if p.Series.Title != c.series || p.Series.Year != c.year || p.Number != c.number || p.Issue != c.issue {
			t.Errorf("%s:\n got %q %d #%g %q\nwant %q %d #%g %q", c.path, p.Series.Title, p.Series.Year, p.Number, p.Issue, c.series, c.year, c.number, c.issue)
		}
	}
	if issueTrack(2.5) != 250 || issueTrack(2) != 200 {
		t.Error("issueTrack")
	}
}

func TestIssueDate(t *testing.T) {
	for _, c := range []struct {
		y, m, d   int
		want, pre string
	}{
		{1988, 3, 12, "1988-03-12", "day"}, {1988, 3, 0, "1988-03-01", "month"}, {1988, 2, 31, "1988-02-01", "month"},
		{1988, 0, 0, "1988-01-01", "year"}, {0, 3, 1, "", ""},
	} {
		got, p := IssueDate(c.y, c.m, c.d)
		s := ""
		if !got.IsZero() {
			s = got.Format("2006-01-02")
		}
		if s != c.want || p != c.pre {
			t.Errorf("%d-%d-%d: %s %s", c.y, c.m, c.d, s, p)
		}
	}
	pc := ParseComic("/c", "/c/Saga/Saga - 3.cbz", &comic.Info{Year: 2012, Month: 5, Day: 16})
	if pc.Released.Format("2006-01-02") != "2012-05-16" || pc.ReleasedPrecision != "day" {
		t.Errorf("from ComicInfo %+v", pc)
	}
}
