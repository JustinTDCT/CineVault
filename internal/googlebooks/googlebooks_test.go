package googlebooks

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchAndVolume(t *testing.T) {
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Path+"?"+r.URL.RawQuery)
		switch {
		case r.URL.Path == "/volumes/abc":
			w.Write([]byte(`{"id":"abc","volumeInfo":{"title":"Willie","authors":["Franklin Horton"]}}`))
		case r.URL.Path == "/volumes/none":
			w.WriteHeader(404)
		default:
			w.Write([]byte(`{"items":[{"id":"abc","volumeInfo":{"title":"Willie","subtitle":"Defeated Creek Series, Book One",
				"authors":["Franklin Horton"],"publisher":"Mad Mick Press","publishedDate":"2021-03-02","description":"A story.",
				"categories":["Fiction / Thrillers / Suspense","Fiction / General"],
				"imageLinks":{"thumbnail":"http://books.google.com/books/content?id=abc&printsec=frontcover&img=1&zoom=1&edge=curl&source=gbs_api"},
				"industryIdentifiers":[{"type":"ISBN_13","identifier":"9781234567897"},{"type":"OTHER","identifier":"x"}]}},
				{"id":"","volumeInfo":{"title":"no id"}}]}`))
		}
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Key: "k", Every: 1}
	vols, err := c.Search(context.Background(), "Willie", "Franklin Horton")
	if err != nil || len(vols) != 1 {
		t.Fatalf("%v %v", vols, err)
	}
	v := vols[0]
	if v.Year() != 2021 || v.Publisher != "Mad Mick Press" || len(v.ISBNs) != 1 || !strings.HasPrefix(v.CoverURL, "https://books.google.com/") ||
		strings.Contains(v.CoverURL, "edge") || !strings.Contains(v.CoverURL, "fife=w800") {
		t.Errorf("volume = %+v", v)
	}
	if !strings.Contains(queries[0], "intitle%3AWillie+inauthor%3A%22Franklin+Horton%22") || !strings.Contains(queries[0], "key=k") {
		t.Errorf("query %s", queries[0])
	}
	if g := Genres(v.Categories, 4); len(g) != 2 || g[0] != "Suspense" || g[1] != "Fiction" {
		t.Errorf("genres %v", g)
	}
	if _, ok, err := c.Volume(context.Background(), "abc"); !ok || err != nil {
		t.Errorf("volume: %v %v", ok, err)
	}
	if _, ok, err := c.Volume(context.Background(), "none"); ok || err != nil {
		t.Errorf("missing volume: %v %v", ok, err)
	}
}

func TestMinAge(t *testing.T) {
	age := func(v Volume) string {
		if a := v.MinAge(); a != nil {
			return fmt.Sprint(*a)
		}
		return "none"
	}
	for _, c := range []struct {
		v    Volume
		want string
	}{
		{Volume{Mature: true, Categories: []string{"Fiction / Horror"}}, "18"},
		{Volume{Categories: []string{"Juvenile Fiction / Animals / Dogs"}}, "0"},
		{Volume{Categories: []string{"Young Adult Fiction / Fantasy / General"}}, "13"},
		{Volume{Categories: []string{"Juvenile Fiction / General", "Young Adult Fiction / General"}}, "13"},
		{Volume{Mature: true, Categories: []string{"Juvenile Fiction"}}, "18"},
		{Volume{Categories: []string{"Fiction"}}, "none"},
	} {
		if got := age(c.v); got != c.want {
			t.Errorf("%+v: %s, want %s", c.v, got, c.want)
		}
	}
}
