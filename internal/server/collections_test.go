package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/pkg/cacheapi"
)

// fakeCollections keeps collections in memory, with titles by ID.
type fakeCollections struct {
	cs     []catalog.Collection
	titles map[int64]catalog.Title
	chosen map[int64]string
	nextID int64
}

func (f *fakeCollections) Collections(_ context.Context, id int64) ([]catalog.Collection, error) {
	var out []catalog.Collection
	for _, c := range f.cs {
		if id == 0 || c.ID == id {
			out = append(out, c)
		}
	}
	return out, nil
}
func (f *fakeCollections) Collection(ctx context.Context, id int64) (catalog.Collection, error) {
	cs, _ := f.Collections(ctx, id)
	if len(cs) == 0 {
		return catalog.Collection{}, catalog.ErrNotFound
	}
	return cs[0], nil
}
func (f *fakeCollections) at(id int64) *catalog.Collection {
	for i := range f.cs {
		if f.cs[i].ID == id {
			return &f.cs[i]
		}
	}
	return nil
}
func (f *fakeCollections) CreateCollection(_ context.Context, name, desc string, ids []int64) (int64, error) {
	f.nextID++
	id := f.nextID
	f.cs = append(f.cs, catalog.Collection{ID: id, Name: name, Description: desc, Display: "both", DefaultOrder: "release"})
	return id, f.AddToCollection(context.Background(), id, ids)
}
func (f *fakeCollections) AddToCollection(_ context.Context, id int64, ids []int64) error {
	c := f.at(id)
	for _, tid := range ids {
		t := f.titles[tid]
		f.nextID++
		c.Entries = append(c.Entries, catalog.CollectionEntry{ID: f.nextID, Kind: t.MediaType, TMDbID: t.TMDbID, Name: t.Name, Titles: []int64{tid}})
	}
	return nil
}
func (f *fakeCollections) RemoveFromCollection(_ context.Context, id, entry int64) error {
	c := f.at(id)
	n := len(c.Entries)
	c.Entries = slices.DeleteFunc(c.Entries, func(e catalog.CollectionEntry) bool { return e.ID == entry })
	if len(c.Entries) == n {
		return catalog.ErrNotFound
	}
	return nil
}
func (f *fakeCollections) EditCollection(_ context.Context, id int64, e catalog.CollectionEdit) error {
	c := f.at(id)
	if e.Name != nil {
		c.Name = *e.Name
	}
	if e.Display != nil {
		c.Display = *e.Display
	}
	if e.DefaultOrder != nil {
		c.DefaultOrder = *e.DefaultOrder
	}
	return nil
}
func (f *fakeCollections) DeleteCollection(_ context.Context, id int64) error {
	f.cs = slices.DeleteFunc(f.cs, func(c catalog.Collection) bool { return c.ID == id })
	return nil
}
func (f *fakeCollections) SaveCollectionOrder(_ context.Context, id, order int64, name string, items []catalog.OrderItem) (int64, error) {
	c := f.at(id)
	if order == 0 {
		f.nextID++
		c.Orders = append(c.Orders, catalog.CollectionOrder{ID: f.nextID, Name: name, Items: items})
		return f.nextID, nil
	}
	for i := range c.Orders {
		if c.Orders[i].ID == order {
			c.Orders[i].Name, c.Orders[i].Items = name, items
		}
	}
	return order, nil
}
func (f *fakeCollections) DeleteCollectionOrder(_ context.Context, id, order int64) error {
	c := f.at(id)
	c.Orders = slices.DeleteFunc(c.Orders, func(o catalog.CollectionOrder) bool { return o.ID == order })
	return nil
}
func (f *fakeCollections) ChosenOrders(context.Context) (map[int64]string, error) {
	return f.chosen, nil
}
func (f *fakeCollections) ChooseOrder(_ context.Context, id int64, o string) error {
	f.chosen[id] = o
	return nil
}
func (f *fakeCollections) TitlesInOrder(_ context.Context, ids []int64) ([]catalog.Title, error) {
	var out []catalog.Title
	for _, id := range ids {
		if t, ok := f.titles[id]; ok {
			out = append(out, t)
		}
	}
	return out, nil
}

func TestCollections(t *testing.T) {
	store := &fakeCollections{chosen: map[int64]string{}, nextID: 100, titles: map[int64]catalog.Title{
		1: {ID: 1, LibraryID: 1, MediaType: "movie", Name: "Alien", TMDbID: 348, ReleaseDate: "1979-05-25", ContentRatings: []cacheapi.Rating{{Country: "US", Rating: "R"}}},
		2: {ID: 2, LibraryID: 2, MediaType: "movie", Name: "Aliens", TMDbID: 679, ReleaseDate: "1986-07-18", ContentRatings: []cacheapi.Rating{{Country: "US", Rating: "R"}}},
		3: {ID: 3, LibraryID: 1, MediaType: "movie", Name: "Up", TMDbID: 14160, ReleaseDate: "2009-05-29", ContentRatings: []cacheapi.Rating{{Country: "US", Rating: "PG"}}},
	}}
	store.cs = []catalog.Collection{{ID: 1, Name: "Alien Collection", TMDbCollectionID: 8091, Display: "both", DefaultOrder: "release",
		Entries: []catalog.CollectionEntry{
			{ID: 11, Kind: "movie", TMDbID: 679, Name: "Aliens", Titles: []int64{2}},
			{ID: 10, Kind: "movie", TMDbID: 348, Name: "Alien", Titles: []int64{1}},
			{ID: 12, Kind: "movie", TMDbID: 8077, Name: "Alien³", ReleaseDate: "1992-05-22", PosterURL: "https://image.tmdb.org/t/p/w500/a3.jpg"},
		}}}
	s := New(Options{Libraries: &fakeLibraries{}, Collections: store, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), IsDir: func(string) bool { return true }})

	h := s.Handler() // accounts off: no guard, so the test sets who's asking
	as := func(v *catalog.Viewer, method, path, body string) (int, string) {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if v != nil {
			r = r.WithContext(context.WithValue(r.Context(), whoKey{}, &who{viewer: v}))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Code, rec.Body.String()
	}
	page := func(body string) CollectionPage {
		t.Helper()
		var p CollectionPage
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			t.Fatalf("%v: %s", err, body)
		}
		return p
	}
	names := func(p CollectionPage) string {
		var b []string
		for _, it := range p.Items {
			switch {
			case it.Section != "":
				b = append(b, "["+it.Section+"]")
			case it.Title == nil:
				b = append(b, it.Entry.Name+" (missing)")
			default:
				b = append(b, it.Title.Name)
			}
		}
		return strings.Join(b, ", ")
	}

	// An admin sees it all, in release order, the placeholder included.
	code, body := as(nil, "GET", "/api/collections/1", "")
	p := page(body)
	if code != 200 || names(p) != "Alien, Aliens, Alien³ (missing)" || p.Counts.Owned != 2 || p.Counts.Missing != 1 || !p.CanEdit {
		t.Fatalf("admin: %d %s %+v", code, names(p), p.Counts)
	}
	if !strings.Contains(body, `"poster_url": "/api/images/`) && !strings.Contains(body, "image.tmdb.org") {
		t.Errorf("placeholder poster: %s", body)
	}

	// Someone who can't see library 2 doesn't see Aliens at all; with an
	// age limit, no placeholders either.
	member := &catalog.Viewer{Levels: map[int64]string{2: catalog.AccessNone}}
	if _, body := as(member, "GET", "/api/collections/1", ""); names(page(body)) != "Alien, Alien³ (missing)" || page(body).CanEdit {
		t.Errorf("member: %s", names(page(body)))
	}
	kid := &catalog.Viewer{AgeLimit: "PG", Region: "US"}
	if code, _ := as(kid, "GET", "/api/collections/1", ""); code != 404 {
		t.Errorf("nothing in it a child may see: %d", code)
	}
	if _, body := as(kid, "GET", "/api/collections", ""); body != "[]\n" {
		t.Errorf("child's list: %s", body)
	}

	// A custom order from release order, with a section added; chosen for the person.
	code, body = as(nil, "POST", "/api/collections/1/orders", `{"name": "Story order"}`)
	p = page(body)
	if code != 200 || p.Order != "custom:101" || len(p.Collection.Orders) != 1 {
		t.Fatalf("new order: %d %s", code, body)
	}
	code, body = as(nil, "PUT", "/api/collections/1/orders/101",
		`{"name": "Story order", "items": [{"section": "Ripley"}, {"entry_id": 12}, {"entry_id": 10}]}`)
	if p = page(body); code != 200 || names(p) != "[Ripley], Alien³ (missing), Alien, Aliens" {
		t.Fatalf("saved order: %d %s", code, names(p))
	}
	// The section goes when nothing a person may see is under it.
	if _, body := as(kid, "GET", "/api/collections/1?order=custom:101", ""); !strings.Contains(body, "not found") {
		t.Errorf("child: %s", body)
	}
	if code, body := as(nil, "PUT", "/api/collections/1/orders/101", `{"name": "x", "items": [{"entry_id": 10}, {"entry_id": 10}]}`); code != 400 || !strings.Contains(body, "twice") {
		t.Errorf("twice: %d %s", code, body)
	}
	if code, _ := as(nil, "PUT", "/api/collections/1/choice", `{"order": "name"}`); code != 200 || store.chosen[1] != "name" {
		t.Errorf("choice: %d %v", code, store.chosen)
	}
	if _, body := as(nil, "GET", "/api/collections/1", ""); page(body).Order != "name" {
		t.Errorf("the choice is remembered: %s", page(body).Order)
	}

	// Edits are checked.
	for req, want := range map[string]int{
		`{"display": "card"}`:             200,
		`{"display": "grid"}`:             400,
		`{"default_order": "custom:101"}`: 200,
		`{"default_order": "custom:999"}`: 400,
		`{"name": "  "}`:                  400,
	} {
		if code, body := as(nil, "PATCH", "/api/collections/1", req); code != want {
			t.Errorf("%s: %d %s", req, code, body)
		}
	}

	// Made by hand, then listed.
	if code, body := as(nil, "POST", "/api/collections", `{"name": "Pixar", "title_ids": [3]}`); code != http.StatusCreated || page(body).Counts.Owned != 1 {
		t.Fatalf("by hand: %d %s", code, body)
	}
	var cards []CollectionCard
	_, body = as(kid, "GET", "/api/collections", "")
	if err := json.Unmarshal([]byte(body), &cards); err != nil || len(cards) != 1 || cards[0].Name != "Pixar" {
		t.Errorf("child sees Pixar only: %s", body)
	}
	if code, _ := as(nil, "DELETE", "/api/collections/1/entries/10", ""); code != 200 {
		t.Errorf("remove: %d", code)
	}
	if code, _ := as(nil, "DELETE", "/api/collections/1", ""); code != http.StatusNoContent || len(store.cs) != 1 {
		t.Errorf("delete: %d", code)
	}
}
