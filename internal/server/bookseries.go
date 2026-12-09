package server

import (
	"context"
	"net/http"
	"strings"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// Books and audiobooks (Book series spec): series and author pages.

// BookStore is internal/db's.
type BookStore interface {
	BookSeriesList(ctx context.Context, libraryID int64, f catalog.TitleFilter) ([]catalog.BookSeries, error)
	SeriesBooks(ctx context.Context, libraryID int64, name string, f catalog.TitleFilter) ([]catalog.Title, error)
	AuthorBooks(ctx context.Context, libraryID int64, name string, f catalog.TitleFilter) ([]catalog.Title, error)
	RecAuthorBooks(ctx context.Context, libraryID int64, limit int, f catalog.TitleFilter) ([]catalog.Title, error)
}

func (s *Server) routeBooks(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/libraries/{id}/series", s.listBookSeries)
	mux.HandleFunc("GET /api/libraries/{id}/series/books", s.seriesBooks)
	mux.HandleFunc("GET /api/libraries/{id}/authors/books", s.authorBooks)
}

func bookLibrary(lib catalog.Library) bool {
	return lib.MediaType == "book" || lib.MediaType == "audiobook"
}

// booksRequest is the book or audiobook library of a request the person
// may see, and the person's title filter.
func (s *Server) booksRequest(w http.ResponseWriter, r *http.Request) (catalog.Library, catalog.TitleFilter, bool) {
	var f catalog.TitleFilter
	if s.opt.Books == nil {
		writeError(w, http.StatusNotFound, "Series and authors aren't available on this server")
		return catalog.Library{}, f, false
	}
	lib, ok := s.library(w, r)
	if !ok {
		return lib, f, false
	}
	if requestViewer(r).Level(lib.ID) == catalog.AccessNone {
		writeError(w, http.StatusNotFound, "library not found")
		return lib, f, false
	}
	if !bookLibrary(lib) {
		writeError(w, http.StatusNotFound, "Series and authors are for book and audiobook libraries.")
		return lib, f, false
	}
	f, err := s.titleFilter(r.Context(), r)
	if err != nil {
		s.internalError(w, "check access", err)
		return lib, f, false
	}
	return lib, f, true
}

// listBookSeries is GET /api/libraries/{id}/series.
func (s *Server) listBookSeries(w http.ResponseWriter, r *http.Request) {
	lib, f, ok := s.booksRequest(w, r)
	if !ok {
		return
	}
	if !lib.BookSeries {
		writeError(w, http.StatusNotFound, "This library doesn't show a Series tab.")
		return
	}
	list, err := s.opt.Books.BookSeriesList(r.Context(), lib.ID, f)
	if err != nil {
		s.internalError(w, "list series", err)
		return
	}
	if list == nil {
		list = []catalog.BookSeries{}
	}
	for i := range list {
		if list[i].First != nil {
			one := []catalog.Title{*list[i].First}
			s.listTitles(r, one)
			list[i].First = &one[0]
		}
	}
	writeJSON(w, http.StatusOK, list)
}

// seriesBooks is GET /api/libraries/{id}/series/books?name=.
func (s *Server) seriesBooks(w http.ResponseWriter, r *http.Request) {
	lib, f, ok := s.booksRequest(w, r)
	if !ok {
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		writeError(w, http.StatusBadRequest, "Say which series: ?name=…")
		return
	}
	books, err := s.opt.Books.SeriesBooks(r.Context(), lib.ID, name, f)
	if err != nil {
		s.internalError(w, "list the series", err)
		return
	}
	if len(books) == 0 {
		writeError(w, http.StatusNotFound, "No books in that series here.")
		return
	}
	s.listTitles(r, books)
	page := catalog.SeriesPage{Name: books[0].Series, Books: books, NextID: catalog.SeriesNext(books), Missing: catalog.SeriesMissing(books)}
	authors := map[string]int{}
	for _, b := range books {
		if b.Artist != "" {
			authors[b.Artist]++
			if authors[b.Artist] > authors[page.Author] {
				page.Author = b.Artist
			}
		}
	}
	writeJSON(w, http.StatusOK, page)
}

// authorBooks is GET /api/libraries/{id}/authors/books?name=.
func (s *Server) authorBooks(w http.ResponseWriter, r *http.Request) {
	lib, f, ok := s.booksRequest(w, r)
	if !ok {
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		writeError(w, http.StatusBadRequest, "Say which author: ?name=…")
		return
	}
	books, err := s.opt.Books.AuthorBooks(r.Context(), lib.ID, name, f)
	if err != nil {
		s.internalError(w, "list the author's books", err)
		return
	}
	if len(books) == 0 {
		writeError(w, http.StatusNotFound, "No books by that author here.")
		return
	}
	s.listTitles(r, books)
	writeJSON(w, http.StatusOK, catalog.AuthorPage{Name: books[0].Artist, Books: books})
}

// recBookRow fills "More by authors you read"; handled says it was that row.
func (s *Server) recBookRow(r *http.Request, lib catalog.Library, row, label string, f catalog.TitleFilter, add func(RecRowView)) (bool, error) {
	if row != catalog.RecAuthors || s.opt.Books == nil || !bookLibrary(lib) {
		return false, nil
	}
	ts, err := s.opt.Books.RecAuthorBooks(r.Context(), lib.ID, recLimit, f)
	if err == nil {
		add(RecRowView{ID: row, Label: label, Kind: "titles", Titles: ts})
	}
	return true, err
}
