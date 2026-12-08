package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// CollectionStore is what collections need from the database.
type CollectionStore interface {
	Collections(ctx context.Context, id int64) ([]catalog.Collection, error)
	Collection(ctx context.Context, id int64) (catalog.Collection, error)
	CreateCollection(ctx context.Context, name, description string, titleIDs []int64) (int64, error)
	AddToCollection(ctx context.Context, collectionID int64, titleIDs []int64) error
	RemoveFromCollection(ctx context.Context, collectionID, entryID int64) error
	EditCollection(ctx context.Context, id int64, e catalog.CollectionEdit) error
	DeleteCollection(ctx context.Context, id int64) error
	SaveCollectionOrder(ctx context.Context, collectionID, orderID int64, name string, items []catalog.OrderItem) (int64, error)
	DeleteCollectionOrder(ctx context.Context, collectionID, orderID int64) error
	ChosenOrders(ctx context.Context) (map[int64]string, error)
	ChooseOrder(ctx context.Context, collectionID int64, order string) error
	// TitlesInOrder loads titles by ID, in that order.
	TitlesInOrder(ctx context.Context, ids []int64) ([]catalog.Title, error)
}

// CollectionSettings is the server's "Make collections from TMDb" switch.
type CollectionSettings struct {
	Auto    func(ctx context.Context) bool
	SetAuto func(ctx context.Context, on bool) error
	// Kick runs auto-creation soon.
	Kick func()
}

// CollectionCounts sums up a collection for the person asking.
type CollectionCounts struct {
	Movies  int `json:"movies"`
	Shows   int `json:"shows"`
	Owned   int `json:"owned"`
	Missing int `json:"missing"`
}

// CollectionCard is a collection in GET /api/collections.
type CollectionCard struct {
	ID               int64            `json:"id"`
	Name             string           `json:"name"`
	Description      string           `json:"description,omitempty"`
	TMDbCollectionID int              `json:"tmdb_collection_id,omitempty"`
	Display          string           `json:"display"`
	PosterURL        string           `json:"poster_url,omitempty"`
	Counts           CollectionCounts `json:"counts"`
}

// CollectionItem is an entry or a section heading in a collection's order.
// An entry has the title that owns it, or none: "Not in library".
type CollectionItem struct {
	Section string                   `json:"section,omitempty"`
	Entry   *catalog.CollectionEntry `json:"entry,omitempty"`
	Title   *catalog.Title           `json:"title,omitempty"`
}

// CollectionPage is GET /api/collections/{id}.
type CollectionPage struct {
	Collection catalog.Collection    `json:"collection"`
	Orders     []catalog.OrderChoice `json:"orders"`
	// Order is the one shown: the person's choice, else the default.
	Order   string           `json:"order"`
	Items   []CollectionItem `json:"items"`
	Counts  CollectionCounts `json:"counts"`
	CanEdit bool             `json:"can_edit"`
}

// shownCollection is a collection as the person asking sees it: its entries
// they may see, each with the title that owns it for them.
type shownCollection struct {
	c      catalog.Collection
	titles map[int64]catalog.Title // entry ID → owning title
	counts CollectionCounts
}

// showCollections works out what the person sees of each collection. A
// collection none of whose titles they may see is left out (admins see
// every one). Placeholders are left out for anyone with an age limit, since
// their ratings aren't known.
func (s *Server) showCollections(r *http.Request, cs []catalog.Collection) ([]shownCollection, error) {
	v := requestViewer(r)
	var ids []int64
	for _, c := range cs {
		for _, e := range c.Entries {
			ids = append(ids, e.Titles...)
		}
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	ts, err := s.opt.Collections.TitlesInOrder(r.Context(), ids)
	if err != nil {
		return nil, err
	}
	s.listTitles(r, ts)
	visible := map[int64]catalog.Title{}
	for _, t := range visibleTitles(v, ts) {
		visible[t.ID] = t
	}
	placeholders := v.All || v.AgeLimit == ""
	out := make([]shownCollection, 0, len(cs))
	for _, c := range cs {
		sc := shownCollection{c: c, titles: map[int64]catalog.Title{}}
		kept := c.Entries[:0:0]
		for _, e := range c.Entries {
			owner, owned := catalog.Title{}, false
			for _, id := range e.Titles {
				if t, ok := visible[id]; ok {
					owner, owned = t, true
					break
				}
			}
			switch {
			case owned:
				sc.titles[e.ID] = owner
				sc.counts.Owned++
			case len(e.Titles) > 0 && !v.All:
				continue // a copy exists that they may not see: not "missing" either
			case !placeholders:
				continue
			default:
				sc.counts.Missing++
			}
			if e.Kind == "tv" {
				sc.counts.Shows++
			} else {
				sc.counts.Movies++
			}
			if e.PosterURL != "" {
				e.PosterURL = s.img(e.PosterURL)
			}
			kept = append(kept, e)
		}
		sc.c.Entries = kept
		if !v.All && sc.counts.Owned == 0 {
			continue
		}
		out = append(out, sc)
	}
	return out, nil
}

// entryDate and entryName are an entry's release date and sort name: its
// title's, else its own.
func (sc shownCollection) entryDate(e catalog.CollectionEntry) string {
	if t, ok := sc.titles[e.ID]; ok && t.ReleaseDate != "" {
		return t.ReleaseDate
	}
	if e.ReleaseDate != "" {
		return e.ReleaseDate
	}
	if e.Year > 0 {
		return strconv.Itoa(e.Year)
	}
	return ""
}

func (sc shownCollection) entryName(e catalog.CollectionEntry) string {
	if t, ok := sc.titles[e.ID]; ok {
		return strings.ToLower(cmpOr(t.SortName, t.Name))
	}
	return strings.ToLower(e.Name)
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (s *Server) listCollections(w http.ResponseWriter, r *http.Request) {
	if s.opt.Collections == nil {
		writeJSON(w, http.StatusOK, []CollectionCard{})
		return
	}
	cs, err := s.opt.Collections.Collections(r.Context(), 0)
	if err != nil {
		s.internalError(w, "list collections", err)
		return
	}
	shown, err := s.showCollections(r, cs)
	if err != nil {
		s.internalError(w, "list collections", err)
		return
	}
	// ?library=ID: only collections with something from that library (its
	// Collections tab).
	lib, _ := strconv.ParseInt(r.URL.Query().Get("library"), 10, 64)
	out := make([]CollectionCard, 0, len(shown))
	for _, sc := range shown {
		if lib > 0 {
			has := false
			for _, t := range sc.titles {
				if t.LibraryID == lib {
					has = true
					break
				}
			}
			if !has {
				continue
			}
		}
		card := CollectionCard{ID: sc.c.ID, Name: sc.c.Name, Description: sc.c.Description, TMDbCollectionID: sc.c.TMDbCollectionID,
			Display: sc.c.Display, PosterURL: s.img(sc.c.PosterURL), Counts: sc.counts}
		if card.PosterURL == "" {
			// The first owned title's poster, in release order.
			for _, it := range sc.c.Arrange(catalog.OrderRelease, sc.entryDate, sc.entryName) {
				if t, ok := sc.titles[it.Entry.ID]; ok && t.PosterURL != "" {
					card.PosterURL = t.PosterURL
					break
				}
			}
		}
		out = append(out, card)
	}
	writeJSON(w, http.StatusOK, out)
}

// collection loads {id} as the person asking sees it, answering 404 when
// it's missing or they may see none of it.
func (s *Server) collection(w http.ResponseWriter, r *http.Request) (shownCollection, bool) {
	if s.opt.Collections == nil {
		writeError(w, http.StatusNotFound, "Collection not found")
		return shownCollection{}, false
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	c, err := s.opt.Collections.Collection(r.Context(), id)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Collection not found")
		return shownCollection{}, false
	}
	if err != nil {
		s.internalError(w, "load collection", err)
		return shownCollection{}, false
	}
	shown, err := s.showCollections(r, []catalog.Collection{c})
	if err != nil {
		s.internalError(w, "load collection", err)
		return shownCollection{}, false
	}
	if len(shown) == 0 {
		writeError(w, http.StatusNotFound, "Collection not found")
		return shownCollection{}, false
	}
	return shown[0], true
}

func (s *Server) getCollection(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.collection(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.collectionPage(r, sc))
}

func (s *Server) collectionPage(r *http.Request, sc shownCollection) CollectionPage {
	order := r.URL.Query().Get("order")
	if !sc.c.HasOrder(order) {
		order = ""
		if chosen, err := s.opt.Collections.ChosenOrders(r.Context()); err == nil && sc.c.HasOrder(chosen[sc.c.ID]) {
			order = chosen[sc.c.ID]
		}
	}
	if order == "" {
		order = sc.c.DefaultOrder
		if !sc.c.HasOrder(order) {
			order = catalog.OrderRelease
		}
	}
	page := CollectionPage{Collection: sc.c, Orders: sc.c.Choices(), Order: order, Counts: sc.counts,
		CanEdit: requestViewer(r).All, Items: []CollectionItem{}}
	page.Collection.PosterURL = s.img(page.Collection.PosterURL)
	page.Collection.BackdropURL = s.img(page.Collection.BackdropURL)
	for _, it := range sc.c.Arrange(order, sc.entryDate, sc.entryName) {
		if it.Entry == nil {
			// A heading with nothing under it (all hidden) is dropped below.
			page.Items = append(page.Items, CollectionItem{Section: it.Section})
			continue
		}
		item := CollectionItem{Entry: it.Entry}
		if t, ok := sc.titles[it.Entry.ID]; ok {
			item.Title = &t
		}
		page.Items = append(page.Items, item)
	}
	// Drop sections with no entries after them.
	kept := page.Items[:0]
	for i, it := range page.Items {
		if it.Section != "" && (i+1 == len(page.Items) || page.Items[i+1].Section != "") {
			continue
		}
		kept = append(kept, it)
	}
	page.Items = kept
	return page
}

// createCollection is POST /api/collections {"name", "description",
// "title_ids"} (admins).
func (s *Server) createCollection(w http.ResponseWriter, r *http.Request) {
	if s.opt.Collections == nil {
		writeError(w, http.StatusServiceUnavailable, "Collections aren't available")
		return
	}
	var body struct {
		Name        string  `json:"name"`
		Description string  `json:"description"`
		TitleIDs    []int64 `json:"title_ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, `Send {"name": "…", "title_ids": [...]}`)
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || len(name) > 200 {
		writeError(w, http.StatusBadRequest, "A collection needs a name (up to 200 characters)")
		return
	}
	id, err := s.opt.Collections.CreateCollection(r.Context(), name, strings.TrimSpace(body.Description), body.TitleIDs)
	if err != nil {
		s.internalError(w, "make collection", err)
		return
	}
	r.SetPathValue("id", strconv.FormatInt(id, 10))
	sc, ok := s.collection(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusCreated, s.collectionPage(r, sc))
}

// editCollection is PATCH /api/collections/{id} {"name", "description",
// "display", "default_order"} (admins; each optional).
func (s *Server) editCollection(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.collection(w, r)
	if !ok {
		return
	}
	var e catalog.CollectionEdit
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&e); err != nil {
		writeError(w, http.StatusBadRequest, `Send {"name", "description", "display", "default_order"}`)
		return
	}
	if e.Name != nil {
		n := strings.TrimSpace(*e.Name)
		if n == "" || len(n) > 200 {
			writeError(w, http.StatusBadRequest, "A collection needs a name (up to 200 characters)")
			return
		}
		e.Name = &n
	}
	if e.Display != nil && !slices.Contains([]string{catalog.DisplayBoth, catalog.DisplayCard, catalog.DisplayMembers}, *e.Display) {
		writeError(w, http.StatusBadRequest, "display is both, card or members")
		return
	}
	if e.DefaultOrder != nil && !sc.c.HasOrder(*e.DefaultOrder) {
		writeError(w, http.StatusBadRequest, "default_order must be one of the collection's orders")
		return
	}
	if err := s.opt.Collections.EditCollection(r.Context(), sc.c.ID, e); err != nil {
		s.internalError(w, "save collection", err)
		return
	}
	s.getCollection(w, r)
}

func (s *Server) deleteCollection(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.collection(w, r)
	if !ok {
		return
	}
	if err := s.opt.Collections.DeleteCollection(r.Context(), sc.c.ID); err != nil {
		s.internalError(w, "delete collection", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// addToCollection is POST /api/collections/{id}/entries {"title_ids"}.
func (s *Server) addToCollection(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.collection(w, r)
	if !ok {
		return
	}
	var body struct {
		TitleIDs []int64 `json:"title_ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil || len(body.TitleIDs) == 0 {
		writeError(w, http.StatusBadRequest, `Send {"title_ids": [...]}`)
		return
	}
	if err := s.opt.Collections.AddToCollection(r.Context(), sc.c.ID, body.TitleIDs); err != nil {
		s.internalError(w, "add to collection", err)
		return
	}
	s.getCollection(w, r)
}

func (s *Server) removeFromCollection(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.collection(w, r)
	if !ok {
		return
	}
	entry, _ := strconv.ParseInt(r.PathValue("entry"), 10, 64)
	err := s.opt.Collections.RemoveFromCollection(r.Context(), sc.c.ID, entry)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "That entry isn't in this collection")
		return
	}
	if err != nil {
		s.internalError(w, "remove from collection", err)
		return
	}
	s.getCollection(w, r)
}

// saveCollectionOrder is POST /api/collections/{id}/orders (a new custom
// order) or PUT /api/collections/{id}/orders/{order}: {"name", "items":
// [{"entry_id"} | {"section"}]}. A new order without items starts as a copy
// of the order named by "from" (default release order).
func (s *Server) saveCollectionOrder(w http.ResponseWriter, r *http.Request) {
	full, err := s.opt.Collections.Collection(r.Context(), mustID(r.PathValue("id")))
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Collection not found")
		return
	}
	if err != nil {
		s.internalError(w, "load collection", err)
		return
	}
	var body struct {
		Name  string              `json:"name"`
		Items []catalog.OrderItem `json:"items"`
		From  string              `json:"from"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, `Send {"name": "…", "items": [{"entry_id": 1} | {"section": "…"}]}`)
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || len(name) > 100 {
		writeError(w, http.StatusBadRequest, "An order needs a name (up to 100 characters)")
		return
	}
	orderID := int64(0)
	if p := r.PathValue("order"); p != "" {
		orderID = mustID(p)
		if !full.HasOrder(catalog.CustomOrder(orderID)) {
			writeError(w, http.StatusNotFound, "That order isn't this collection's")
			return
		}
	} else if body.Items == nil {
		// Start from another order, with every entry (an admin sees all).
		sc := shownCollection{c: full, titles: map[int64]catalog.Title{}}
		from := body.From
		if !full.HasOrder(from) {
			from = catalog.OrderRelease
		}
		body.Items = []catalog.OrderItem{}
		for _, it := range full.Arrange(from, sc.entryDate, sc.entryName) {
			if it.Entry != nil {
				body.Items = append(body.Items, catalog.OrderItem{EntryID: it.Entry.ID})
			} else {
				body.Items = append(body.Items, catalog.OrderItem{Section: it.Section})
			}
		}
	}
	if msg := full.CheckOrderItems(body.Items); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	id, err := s.opt.Collections.SaveCollectionOrder(r.Context(), full.ID, orderID, name, body.Items)
	if err != nil {
		s.internalError(w, "save order", err)
		return
	}
	_ = s.opt.Collections.ChooseOrder(r.Context(), full.ID, catalog.CustomOrder(id))
	q := r.URL.Query()
	q.Set("order", catalog.CustomOrder(id))
	r.URL.RawQuery = q.Encode()
	s.getCollection(w, r)
}

func (s *Server) deleteCollectionOrder(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.collection(w, r)
	if !ok {
		return
	}
	err := s.opt.Collections.DeleteCollectionOrder(r.Context(), sc.c.ID, mustID(r.PathValue("order")))
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "That order isn't this collection's")
		return
	}
	if err != nil {
		s.internalError(w, "delete order", err)
		return
	}
	s.getCollection(w, r)
}

// chooseCollectionOrder is PUT /api/collections/{id}/choice {"order"}: the
// order this person sees the collection in (anyone who can see it).
func (s *Server) chooseCollectionOrder(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.collection(w, r)
	if !ok {
		return
	}
	var body struct {
		Order string `json:"order"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil || !sc.c.HasOrder(body.Order) {
		writeError(w, http.StatusBadRequest, "order must be one of the collection's orders")
		return
	}
	if err := s.opt.Collections.ChooseOrder(r.Context(), sc.c.ID, body.Order); err != nil {
		s.internalError(w, "choose order", err)
		return
	}
	writeJSON(w, http.StatusOK, s.collectionPage(r, sc))
}

// getCollectionSettings and putCollectionSettings are
// /api/settings/collections {"auto": bool}: make collections from TMDb's.
func (s *Server) getCollectionSettings(w http.ResponseWriter, r *http.Request) {
	on := s.opt.CollectionSettings != nil && s.opt.CollectionSettings.Auto(r.Context())
	writeJSON(w, http.StatusOK, map[string]bool{"auto": on})
}

func (s *Server) putCollectionSettings(w http.ResponseWriter, r *http.Request) {
	if s.opt.CollectionSettings == nil {
		writeError(w, http.StatusServiceUnavailable, "Collection settings can't be saved")
		return
	}
	var body struct {
		Auto *bool `json:"auto"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil || body.Auto == nil {
		writeError(w, http.StatusBadRequest, `Send {"auto": true|false}`)
		return
	}
	if err := s.opt.CollectionSettings.SetAuto(r.Context(), *body.Auto); err != nil {
		s.internalError(w, "save collection settings", err)
		return
	}
	if *body.Auto && s.opt.CollectionSettings.Kick != nil {
		s.opt.CollectionSettings.Kick()
	}
	s.getCollectionSettings(w, r)
}

func mustID(s string) int64 {
	id, _ := strconv.ParseInt(s, 10, 64)
	return id
}
