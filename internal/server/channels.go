package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/channels"
)

// Channels (Channels spec, phase 1): subscribers only. Anyone makes
// channels of their own and may share them (Everyone or Picked people;
// guests only when picked); admins make server-wide ones. A person sees a
// channel only if they may see every library it draws from and
// everything it plays (decision 4). A background loop keeps each live
// schedule 48 hours ahead.

// ChannelStore keeps channels; nil turns them off.
type ChannelStore interface {
	Channels(ctx context.Context) ([]catalog.Channel, error)
	Channel(ctx context.Context, id int64) (catalog.Channel, error)
	SaveChannel(ctx context.Context, c catalog.Channel) (int64, error)
	DeleteChannel(ctx context.Context, id int64) error
	SetChannelMember(ctx context.Context, id int64, state string) error
	PinChannel(ctx context.Context, id int64, pinned bool) error
	MarkChannelsStale(ctx context.Context) error
	ChannelPreview(ctx context.Context, rules channels.Rules, f catalog.ChannelItemFilter) (catalog.ChannelSummary, error)
	RebuildChannelItems(ctx context.Context, c catalog.Channel, f catalog.ChannelItemFilter) ([]channels.Item, error)
	ChannelItems(ctx context.Context, id int64) ([]channels.Item, error)
	ChannelVisible(ctx context.Context, ids []int64, f catalog.TitleFilter, explicitOK bool) (map[int64]bool, error)
	ScheduleEnd(ctx context.Context, id int64) (time.Time, error)
	ReplaceScheduleAfter(ctx context.Context, id int64, from time.Time) error
	AppendSchedule(ctx context.Context, id int64, entries []channels.Entry, cur channels.Cursor) error
	Schedule(ctx context.Context, ids []int64, from, to time.Time) ([]catalog.ChannelEntry, error)
	ChannelEntryFor(ctx context.Context, channelID, versionID int64) (catalog.ChannelEntry, error)
	OnDemand(ctx context.Context, channelID int64) (channels.Cursor, int64, float64, bool, error)
	SaveOnDemand(ctx context.Context, channelID int64, c channels.Cursor, versionID int64, pos float64) error
	RecordChannelPlay(ctx context.Context, titleID, versionID int64) error
	// People lists everyone a channel can be shared with.
	ChannelPeople(ctx context.Context) ([]catalog.ChannelPerson, error)
}

type channelLoop struct {
	once sync.Once
	wake chan struct{}
	mu   sync.Mutex // one build at a time
}

func (l *channelLoop) init() { l.once.Do(func() { l.wake = make(chan struct{}, 1) }) }

// ChannelsChanged asks the loop to make channels again (after a scan).
func (s *Server) ChannelsChanged() {
	if s.opt.Channels == nil {
		return
	}
	if err := s.opt.Channels.MarkChannelsStale(context.Background()); err != nil {
		s.opt.Log.Warn("channels: mark stale", "error", err)
	}
	s.wakeChannels()
}

func (s *Server) wakeChannels() {
	s.chans.init()
	select {
	case s.chans.wake <- struct{}{}:
	default:
	}
}

// RunChannels keeps every channel's schedule 48 hours ahead while the
// server is subscribed: every 10 minutes, and when woken.
func (s *Server) RunChannels(ctx context.Context) {
	if s.opt.Channels == nil {
		return
	}
	s.chans.init()
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		if s.subscribed() {
			if err := s.BuildChannels(ctx); err != nil && ctx.Err() == nil {
				s.opt.Log.Warn("channels: build", "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.chans.wake:
		}
	}
}

// itemFilter is what a channel's "Rated up to" rule lets through.
func (s *Server) itemFilter(ctx context.Context, rules channels.Rules) (catalog.ChannelItemFilter, error) {
	region := s.ratingRegion()
	f := catalog.ChannelItemFilter{Region: region, Subscribed: s.subscribed()}
	f.Rated.Subscribed = f.Subscribed
	if rules.RatedUpTo == "" {
		return f, nil
	}
	v := catalog.Viewer{AgeLimit: rules.RatedUpTo, Region: region, AllowUnrated: rules.IncludeUnrated}
	var inUse []string
	if s.opt.Accounts != nil {
		var err error
		if inUse, err = s.opt.Accounts.Store.RatingsInUse(ctx, region, f.Subscribed); err != nil {
			return f, err
		}
	} else {
		for _, r := range catalog.RatingScale(region) {
			inUse = append(inUse, r.Rating)
		}
	}
	f.Rated.Limited, f.Rated.Region, f.Rated.AllowUnrated = true, region, rules.IncludeUnrated
	f.Rated.Allowed = v.AllowedRatings(inUse)
	f.NoExplicit = !v.RatingAllowed(catalog.RatingExplicit)
	return f, nil
}

// BuildChannels makes stale channels' items again and extends every
// schedule to 48 hours ahead.
func (s *Server) BuildChannels(ctx context.Context) error {
	s.chans.mu.Lock()
	defer s.chans.mu.Unlock()
	cs, err := s.opt.Channels.Channels(ctx)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	for _, c := range cs {
		if err := s.buildChannel(ctx, c, now); err != nil {
			s.opt.Log.Warn("channels: build", "channel", c.Number, "error", err)
		}
	}
	return nil
}

func (s *Server) buildChannel(ctx context.Context, c catalog.Channel, now time.Time) error {
	st := s.opt.Channels
	var items []channels.Item
	var err error
	if c.Stale {
		f, ferr := s.itemFilter(ctx, c.Rules)
		if ferr != nil {
			return ferr
		}
		if items, err = st.RebuildChannelItems(ctx, c, f); err != nil {
			return err
		}
		// New rules take over from the next item: the one playing stays.
		if err := st.ReplaceScheduleAfter(ctx, c.ID, now); err != nil {
			return err
		}
		c.Cursor.Round++
		c.Cursor.Pos = 0
	} else if items, err = st.ChannelItems(ctx, c.ID); err != nil {
		return err
	}
	end, err := st.ScheduleEnd(ctx, c.ID)
	if err != nil {
		return err
	}
	if end.Before(now) {
		end = now // off for a while: the channel picks up from now
	}
	until := now.Add(channels.Ahead)
	if !end.Before(until) && !c.Stale {
		return nil
	}
	entries := channels.Extend(items, c.Rules.Order, &c.Cursor, end, until)
	return st.AppendSchedule(ctx, c.ID, entries, c.Cursor)
}

func (s *Server) channelRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/channels", s.listChannels)
	mux.HandleFunc("POST /api/channels", s.saveChannel)
	mux.HandleFunc("POST /api/channels/preview", s.previewChannel)
	mux.HandleFunc("GET /api/channels/guide", s.channelGuide)
	mux.HandleFunc("GET /api/channels/people", s.channelPeople)
	mux.HandleFunc("GET /api/channels/{id}", s.getChannel)
	mux.HandleFunc("PUT /api/channels/{id}", s.saveChannel)
	mux.HandleFunc("DELETE /api/channels/{id}", s.deleteChannel)
	mux.HandleFunc("POST /api/channels/{id}/copy", s.copyChannel)
	mux.HandleFunc("PUT /api/channels/{id}/member", s.channelMember)
	mux.HandleFunc("PUT /api/channels/{id}/pin", s.pinChannel)
	mux.HandleFunc("GET /api/channels/{id}/now", s.channelNow)
	mux.HandleFunc("GET /api/channels/{id}/ondemand", s.channelOnDemand)
	mux.HandleFunc("POST /api/channels/{id}/ondemand", s.channelOnDemand)
	mux.HandleFunc("POST /api/channels/{id}/played", s.channelPlayed)
}

// channelsOff answers when channels aren't available: 503 without a store,
// 402 without a subscription (channels are kept, not shown).
func (s *Server) channelsOff(w http.ResponseWriter) bool {
	if s.opt.Channels == nil {
		writeError(w, http.StatusServiceUnavailable, "Channels aren't available on this server.")
		return true
	}
	if !s.subscribed() {
		writeJSON(w, http.StatusPaymentRequired, map[string]string{"error": "Channels come with a CineVault Cache subscription.", "code": "not_subscribed"})
		return true
	}
	return false
}

// me is the request's person: their ID (0 with accounts off), whether
// they're an admin (everyone, with accounts off) and a guest.
func me(r *http.Request) (id int64, admin, guest bool) {
	wh := requestWho(r)
	if wh == nil || wh.profile == nil {
		return 0, true, false
	}
	p := wh.profile
	return p.ID, p.IsAdmin || p.Kind == catalog.UserOwner, p.Kind == catalog.UserGuest
}

// ChannelsPage is GET /api/channels: the person's channels (theirs, added
// and server-wide), those offered to them, and server-wide ones hidden.
type ChannelsPage struct {
	Subscribed bool              `json:"subscribed"`
	Channels   []catalog.Channel `json:"channels"`
	Offered    []catalog.Channel `json:"offered"`
	Hidden     []catalog.Channel `json:"hidden"`
	// Scale is the server's region's ratings, mildest first, for "Rated up
	// to".
	Scale []catalog.RatingAge `json:"scale"`
}

// channelsFor sorts every channel for the person.
func (s *Server) channelsFor(r *http.Request) (ChannelsPage, error) {
	page := ChannelsPage{Subscribed: true, Channels: []catalog.Channel{}, Offered: []catalog.Channel{}, Hidden: []catalog.Channel{},
		Scale: catalog.RatingScale(s.ratingRegion())}
	all, err := s.opt.Channels.Channels(r.Context())
	if err != nil {
		return page, err
	}
	id, admin, guest := me(r)
	var mine, offered, hidden []catalog.Channel
	for _, c := range all {
		c.Mine = id == 0 || c.OwnerID == id
		c.Editable = c.Mine || (c.Scope == catalog.ChannelServer && admin)
		switch {
		case c.Scope == catalog.ChannelServer:
			if c.Member == "hidden" {
				c.Hidden = true
				hidden = append(hidden, c)
			} else {
				mine = append(mine, c)
			}
		case c.Mine:
			mine = append(mine, c)
		case c.Scope == catalog.ChannelShared && (slices.Contains(c.Picks, id) || (c.ShareWith == "everyone" && !guest)):
			if c.Member == "added" {
				c.Added = true
				mine = append(mine, c)
			} else {
				offered = append(offered, c)
			}
		}
	}
	keep, err := s.visibleChannels(r, append(append(append([]catalog.Channel{}, mine...), offered...), hidden...))
	if err != nil {
		return page, err
	}
	for _, c := range mine {
		if keep[c.ID] {
			page.Channels = append(page.Channels, c)
		}
	}
	for _, c := range offered {
		if keep[c.ID] {
			page.Offered = append(page.Offered, c)
		}
	}
	for _, c := range hidden {
		if keep[c.ID] {
			page.Hidden = append(page.Hidden, c)
		}
	}
	return page, nil
}

// visibleChannels: the channels the person may watch (decision 4): every
// library in its rules visible, and everything it plays within their age
// limit.
func (s *Server) visibleChannels(r *http.Request, cs []catalog.Channel) (map[int64]bool, error) {
	v := requestViewer(r)
	out := map[int64]bool{}
	var check []int64
	for _, c := range cs {
		ok := true
		for _, g := range c.Rules.Groups {
			for _, lib := range g.Libraries {
				if v.Level(lib) == catalog.AccessNone {
					ok = false
				}
			}
		}
		if ok {
			if v.All || !v.Limited() {
				out[c.ID] = true
			} else {
				check = append(check, c.ID)
			}
		}
	}
	if len(check) == 0 {
		return out, nil
	}
	f, err := s.titleFilter(r.Context(), r)
	if err != nil {
		return nil, err
	}
	vis, err := s.opt.Channels.ChannelVisible(r.Context(), check, f, v.RatingAllowed(catalog.RatingExplicit))
	for id, ok := range vis {
		if ok {
			out[id] = true
		}
	}
	return out, err
}

func (s *Server) listChannels(w http.ResponseWriter, r *http.Request) {
	if s.opt.Channels == nil {
		writeError(w, http.StatusServiceUnavailable, "Channels aren't available on this server.")
		return
	}
	if !s.subscribed() {
		writeJSON(w, http.StatusOK, ChannelsPage{Channels: []catalog.Channel{}, Offered: []catalog.Channel{}, Hidden: []catalog.Channel{}})
		return
	}
	page, err := s.channelsFor(r)
	if err != nil {
		s.internalError(w, "list channels", err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// watchable finds a channel the person has or is offered (and may watch).
func (s *Server) watchable(w http.ResponseWriter, r *http.Request) (catalog.Channel, bool) {
	if s.channelsOff(w) {
		return catalog.Channel{}, false
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return catalog.Channel{}, false
	}
	page, err := s.channelsFor(r)
	if err != nil {
		s.internalError(w, "read channels", err)
		return catalog.Channel{}, false
	}
	for _, list := range [][]catalog.Channel{page.Channels, page.Offered, page.Hidden} {
		for _, c := range list {
			if c.ID == id {
				return c, true
			}
		}
	}
	writeError(w, http.StatusNotFound, "No such channel")
	return catalog.Channel{}, false
}

func (s *Server) getChannel(w http.ResponseWriter, r *http.Request) {
	if c, ok := s.watchable(w, r); ok {
		writeJSON(w, http.StatusOK, c)
	}
}

// channelBody is what POST /api/channels and PUT /api/channels/{id} take.
type channelBody struct {
	Name          string         `json:"name"`
	Number        int            `json:"number"`
	Scope         string         `json:"scope"`
	ShareWith     string         `json:"share_with"`
	Picks         []int64        `json:"picks"`
	Rules         channels.Rules `json:"rules"`
	RecordHistory bool           `json:"record_history"`
}

// checkRules: the rules make sense and use only libraries the person may
// see, of kinds a channel plays.
func (s *Server) checkRules(r *http.Request, rules *channels.Rules) error {
	if err := rules.Check(); err != nil {
		return err
	}
	libs, err := s.opt.Libraries.Libraries(r.Context())
	if err != nil {
		return err
	}
	v := requestViewer(r)
	known := map[int64]catalog.Library{}
	for _, l := range libs {
		known[l.ID] = l
	}
	for _, g := range rules.Groups {
		for _, id := range g.Libraries {
			l, ok := known[id]
			if !ok || v.Level(id) == catalog.AccessNone {
				return errors.New("One of the libraries chosen isn't there.")
			}
			if !channelKind(l.MediaType) {
				return errors.New(l.Name + " can't be on a channel: only films, TV, music videos and music can.")
			}
		}
	}
	if rules.RatedUpTo != "" {
		if _, ok := catalog.RatingAgeFor(s.ratingRegion(), rules.RatedUpTo); !ok {
			return errors.New("That age rating isn't one of this server's region.")
		}
	}
	return nil
}

func channelKind(mediaType string) bool {
	return mediaType == "movie" || mediaType == "tv" || mediaType == "musicvideo" || mediaType == "music"
}

func (s *Server) saveChannel(w http.ResponseWriter, r *http.Request) {
	if s.channelsOff(w) {
		return
	}
	var body channelBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "Send the channel as JSON: name, scope, rules…")
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" || len(body.Name) > 80 {
		writeError(w, http.StatusBadRequest, "Give the channel a name (up to 80 characters).")
		return
	}
	who, admin, _ := me(r)
	c := catalog.Channel{Name: body.Name, Number: body.Number, Scope: body.Scope, ShareWith: body.ShareWith,
		Picks: body.Picks, Rules: body.Rules, RecordHistory: body.RecordHistory, OwnerID: who}
	switch c.Scope {
	case "", catalog.ChannelPersonal:
		c.Scope = catalog.ChannelPersonal
	case catalog.ChannelShared:
	case catalog.ChannelServer:
		if !admin {
			writeError(w, http.StatusForbidden, "Only an admin can make a channel for everyone on this server.")
			return
		}
	default:
		writeError(w, http.StatusBadRequest, "scope is personal, shared or server.")
		return
	}
	if c.ShareWith != "picked" {
		c.ShareWith = "everyone"
	}
	if c.Number < 0 || c.Number > 9999 {
		writeError(w, http.StatusBadRequest, "Channel numbers go from 1 to 9999.")
		return
	}
	if c.Number != 0 && !admin {
		c.Number = 0 // numbers are the admin's to choose
	}
	if r.PathValue("id") != "" {
		old, ok := s.watchable(w, r)
		if !ok {
			return
		}
		if !old.Editable {
			writeError(w, http.StatusForbidden, "Only the person who made this channel can change it. Make a copy to change your own.")
			return
		}
		// A number of 0 keeps the channel's own.
		c.ID, c.OwnerID = old.ID, old.OwnerID
		if old.Scope == catalog.ChannelServer && c.Scope != catalog.ChannelServer && !admin {
			c.Scope = catalog.ChannelServer
		}
	}
	if err := s.checkRules(r, &c.Rules); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	id, err := s.opt.Channels.SaveChannel(r.Context(), c)
	switch {
	case errors.Is(err, catalog.ErrConflict):
		writeError(w, http.StatusConflict, "Another channel has that number.")
		return
	case errors.Is(err, catalog.ErrNotFound):
		writeError(w, http.StatusNotFound, "No such channel")
		return
	case err != nil:
		s.internalError(w, "save the channel", err)
		return
	}
	s.channelSaved(w, r, id)
}

// channelSaved builds the channel at once (so it can be watched straight
// away) and answers it.
func (s *Server) channelSaved(w http.ResponseWriter, r *http.Request, id int64) {
	c, err := s.opt.Channels.Channel(r.Context(), id)
	if err == nil {
		s.chans.mu.Lock()
		err = s.buildChannel(r.Context(), c, time.Now().UTC())
		s.chans.mu.Unlock()
	}
	if err != nil {
		s.opt.Log.Warn("channels: build after saving", "channel", id, "error", err)
	}
	r.SetPathValue("id", strconv.FormatInt(id, 10))
	if c, ok := s.watchable(w, r); ok {
		writeJSON(w, http.StatusOK, c)
	}
}

func (s *Server) deleteChannel(w http.ResponseWriter, r *http.Request) {
	c, ok := s.watchable(w, r)
	if !ok {
		return
	}
	if !c.Editable {
		writeError(w, http.StatusForbidden, "Only the person who made this channel can delete it.")
		return
	}
	if err := s.opt.Channels.DeleteChannel(r.Context(), c.ID); err != nil {
		s.internalError(w, "delete the channel", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// copyChannel is Make a copy: a channel of the person's own with the same
// rules.
func (s *Server) copyChannel(w http.ResponseWriter, r *http.Request) {
	c, ok := s.watchable(w, r)
	if !ok {
		return
	}
	who, _, _ := me(r)
	cp := catalog.Channel{Name: c.Name + " (copy)", Scope: catalog.ChannelPersonal, ShareWith: "everyone",
		Rules: c.Rules, RecordHistory: c.RecordHistory, OwnerID: who}
	if len(cp.Name) > 80 {
		cp.Name = cp.Name[:80]
	}
	id, err := s.opt.Channels.SaveChannel(r.Context(), cp)
	if err != nil {
		s.internalError(w, "copy the channel", err)
		return
	}
	s.channelSaved(w, r, id)
}

// channelMember is PUT /api/channels/{id}/member {"state": "added",
// "hidden" or ""}: Add a shared channel, Hide or Show a server-wide one,
// or Remove an added one.
func (s *Server) channelMember(w http.ResponseWriter, r *http.Request) {
	c, ok := s.watchable(w, r)
	if !ok {
		return
	}
	var body struct {
		State string `json:"state"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil ||
		(body.State != "" && body.State != "added" && body.State != "hidden") {
		writeError(w, http.StatusBadRequest, `Send {"state": "added", "hidden" or ""}.`)
		return
	}
	if c.Mine {
		writeError(w, http.StatusBadRequest, "That's your own channel.")
		return
	}
	if err := s.opt.Channels.SetChannelMember(r.Context(), c.ID, body.State); err != nil {
		s.internalError(w, "change your channels", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// pinChannel is PUT /api/channels/{id}/pin {"pinned": true}: the person's
// side menu.
func (s *Server) pinChannel(w http.ResponseWriter, r *http.Request) {
	c, ok := s.watchable(w, r)
	if !ok {
		return
	}
	var body struct {
		Pinned bool `json:"pinned"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, `Send {"pinned": true or false}.`)
		return
	}
	if err := s.opt.Channels.PinChannel(r.Context(), c.ID, body.Pinned); err != nil {
		s.internalError(w, "pin the channel", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"pinned": body.Pinned})
}

func (s *Server) previewChannel(w http.ResponseWriter, r *http.Request) {
	if s.channelsOff(w) {
		return
	}
	var body struct {
		Rules channels.Rules `json:"rules"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, `Send {"rules": {...}}.`)
		return
	}
	if err := s.checkRules(r, &body.Rules); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	f, err := s.itemFilter(r.Context(), body.Rules)
	if err != nil {
		s.internalError(w, "read ratings", err)
		return
	}
	sum, err := s.opt.Channels.ChannelPreview(r.Context(), body.Rules, f)
	if err != nil {
		s.internalError(w, "preview the channel", err)
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

func (s *Server) channelPeople(w http.ResponseWriter, r *http.Request) {
	if s.channelsOff(w) {
		return
	}
	people, err := s.opt.Channels.ChannelPeople(r.Context())
	if err != nil {
		s.internalError(w, "list people", err)
		return
	}
	id, _, _ := me(r)
	out := people[:0]
	for _, p := range people {
		if p.ID != id {
			out = append(out, p)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// NowPlaying is GET /api/channels/{id}/now: what's on and how far in,
// and what's next.
type NowPlaying struct {
	Channel catalog.Channel        `json:"channel"`
	Now     *catalog.ChannelEntry  `json:"now,omitempty"`
	Offset  float64                `json:"offset_seconds"`
	Next    []catalog.ChannelEntry `json:"next"`
	Empty   string                 `json:"empty,omitempty"`
}

func (s *Server) channelNow(w http.ResponseWriter, r *http.Request) {
	c, ok := s.watchable(w, r)
	if !ok {
		return
	}
	now := time.Now().UTC()
	es, err := s.opt.Channels.Schedule(r.Context(), []int64{c.ID}, now, now.Add(3*time.Hour))
	if err != nil {
		s.internalError(w, "read the schedule", err)
		return
	}
	if len(es) == 0 && c.ItemCount > 0 {
		// Not built yet (just subscribed again, or the loop is behind).
		s.chans.mu.Lock()
		err = s.buildChannel(r.Context(), c, now)
		s.chans.mu.Unlock()
		if err == nil {
			es, err = s.opt.Channels.Schedule(r.Context(), []int64{c.ID}, now, now.Add(3*time.Hour))
		}
		if err != nil {
			s.internalError(w, "build the schedule", err)
			return
		}
	}
	out := NowPlaying{Channel: c, Next: []catalog.ChannelEntry{}}
	for i := range es {
		e := es[i]
		if out.Now == nil && !e.Start.After(now) {
			out.Now = &e
			out.Offset = now.Sub(e.Start).Seconds()
		} else if len(out.Next) < 5 {
			out.Next = append(out.Next, e)
		}
	}
	if out.Now == nil && len(out.Next) == 0 {
		out.Empty = "Nothing to play: no titles match this channel's rules."
	}
	writeJSON(w, http.StatusOK, out)
}

// GuideRow is one channel's entries in the Guide.
type GuideRow struct {
	Channel catalog.Channel        `json:"channel"`
	Entries []catalog.ChannelEntry `json:"entries"`
}

// channelGuide is GET /api/channels/guide?hours=6: every channel the
// person has, from now (or ?from=) for that many hours (up to 48).
func (s *Server) channelGuide(w http.ResponseWriter, r *http.Request) {
	if s.channelsOff(w) {
		return
	}
	page, err := s.channelsFor(r)
	if err != nil {
		s.internalError(w, "read channels", err)
		return
	}
	hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	if hours <= 0 || hours > 48 {
		hours = 6
	}
	from := time.Now().UTC().Truncate(30 * time.Minute)
	if f, err := time.Parse(time.RFC3339, r.URL.Query().Get("from")); err == nil {
		from = f
	}
	ids := make([]int64, len(page.Channels))
	for i, c := range page.Channels {
		ids[i] = c.ID
	}
	es, err := s.opt.Channels.Schedule(r.Context(), ids, from, from.Add(time.Duration(hours)*time.Hour))
	if err != nil {
		s.internalError(w, "read the schedule", err)
		return
	}
	rows := make([]GuideRow, len(page.Channels))
	at := map[int64]int{}
	for i, c := range page.Channels {
		rows[i] = GuideRow{Channel: c, Entries: []catalog.ChannelEntry{}}
		at[c.ID] = i
	}
	for _, e := range es {
		rows[at[e.ChannelID]].Entries = append(rows[at[e.ChannelID]].Entries, e)
	}
	writeJSON(w, http.StatusOK, map[string]any{"from": from, "hours": hours, "rows": rows})
}

// OnDemandPlace is the person's On demand place: the item and where in it.
type OnDemandPlace struct {
	Entry    catalog.ChannelEntry `json:"entry"`
	Position float64              `json:"position_seconds"`
}

// channelOnDemand: GET the person's place (starting one at a fresh shuffle
// if they have none); POST {"action": "next" | "fresh" | "save",
// "position_seconds"} moves on, starts a new shuffle, or keeps the place.
func (s *Server) channelOnDemand(w http.ResponseWriter, r *http.Request) {
	c, ok := s.watchable(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	st := s.opt.Channels
	cur, version, pos, have, err := st.OnDemand(ctx, c.ID)
	if err != nil {
		s.internalError(w, "read your place", err)
		return
	}
	var body struct {
		Action   string  `json:"action"`
		Position float64 `json:"position_seconds"`
	}
	if r.Method == http.MethodPost {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, `Send {"action": "next", "fresh" or "save"}.`)
			return
		}
	}
	items, err := st.ChannelItems(ctx, c.ID)
	if err != nil {
		s.internalError(w, "read the channel", err)
		return
	}
	playable := items[:0:0]
	for _, it := range items {
		if it.Seconds >= channels.MinSeconds {
			playable = append(playable, it)
		}
	}
	advance := func() bool {
		it, ok := channels.Next(playable, c.Rules.Order, &cur)
		version, pos = it.VersionID, 0
		return ok
	}
	switch {
	case body.Action == "fresh" || !have:
		cur = channels.Cursor{Seed: uint64(time.Now().UnixNano())}
		if !advance() {
			writeError(w, http.StatusNotFound, "Nothing to play: no titles match this channel's rules.")
			return
		}
	case body.Action == "next":
		if !advance() {
			writeError(w, http.StatusNotFound, "Nothing to play: no titles match this channel's rules.")
			return
		}
	case body.Action == "save":
		pos = max(0, body.Position)
	}
	e, err := st.ChannelEntryFor(ctx, c.ID, version)
	if errors.Is(err, catalog.ErrNotFound) {
		// The item left the channel: on to the next.
		if !advance() {
			writeError(w, http.StatusNotFound, "Nothing to play: no titles match this channel's rules.")
			return
		}
		e, err = st.ChannelEntryFor(ctx, c.ID, version)
	}
	if err != nil {
		s.internalError(w, "read the item", err)
		return
	}
	if err := st.SaveOnDemand(ctx, c.ID, cur, version, pos); err != nil {
		s.internalError(w, "keep your place", err)
		return
	}
	writeJSON(w, http.StatusOK, OnDemandPlace{Entry: e, Position: pos})
}

// channelPlayed is POST /api/channels/{id}/played {"version_id"}: a play for History, for a channel that keeps them
// (decision 6); otherwise nothing.
func (s *Server) channelPlayed(w http.ResponseWriter, r *http.Request) {
	c, ok := s.watchable(w, r)
	if !ok {
		return
	}
	var body struct {
		VersionID int64 `json:"version_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, `Send {"version_id"}.`)
		return
	}
	if c.RecordHistory {
		// Only what the channel plays, under its own title.
		if e, err := s.opt.Channels.ChannelEntryFor(r.Context(), c.ID, body.VersionID); err == nil {
			if err := s.opt.Channels.RecordChannelPlay(r.Context(), e.TitleID, e.VersionID); err != nil {
				s.internalError(w, "record the play", err)
				return
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"recorded": c.RecordHistory})
}
