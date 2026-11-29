package audible

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProduct(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/1.0/catalog/products/B08G9PRS1K":
			if !strings.Contains(r.URL.RawQuery, "series") {
				t.Errorf("query %s", r.URL.RawQuery)
			}
			w.Write([]byte(`{"product":{"asin":"B08G9PRS1K","title":"Blood and Banjos","authors":[{"name":"Franklin Horton"}],
				"narrators":[{"name":"Kevin Pierce"}],"publisher_name":"Podium","release_date":"2020-09-01","runtime_length_min":512,
				"publisher_summary":"<p>Jim is back.</p><p>Things &amp; more.</p>","product_images":{"500":"https://m.media-amazon.com/a.jpg"},
				"series":[{"title":"The Borrowed World","sequence":"8"}],
				"category_ladders":[{"root":"Genres","ladder":[{"name":"Science Fiction & Fantasy"},{"name":"Post-Apocalyptic"}]},
				{"root":"Genres","ladder":[{"name":"Science Fiction & Fantasy"},{"name":"Post-Apocalyptic"}]},{"root":"EditorsPicks","ladder":[{"name":"x"}]}]}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Every: 1}
	p, ok, err := c.Product(context.Background(), "b08g9prs1k")
	if err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	if p.Year() != 2020 || p.Narrators[0] != "Kevin Pierce" || p.Series[0].Sequence != "8" || p.Summary != "Jim is back.\n\nThings & more." ||
		len(p.Genres) != 1 || p.Genres[0] != "Post-Apocalyptic" || p.CoverURL == "" || p.RuntimeMin != 512 {
		t.Errorf("product = %+v", p)
	}
	if _, ok, err := c.Product(context.Background(), "B000000000"); ok || err != nil {
		t.Errorf("missing: %v %v", ok, err)
	}
	if _, ok, err := c.Product(context.Background(), "not an asin"); ok || err != nil {
		t.Errorf("bad asin: %v %v", ok, err)
	}
}
