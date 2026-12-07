package server

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/channels"
)

type fakeChannels struct {
	list   []catalog.Channel
	saved  []catalog.Channel
	member map[int64]string
	pins   []int64
}

func (f *fakeChannels) Channels(context.Context) ([]catalog.Channel, error) {
	out := append([]catalog.Channel(nil), f.list...)
	for i := range out {
		out[i].Member = f.member[out[i].ID]
	}
	return out, nil
}
func (f *fakeChannels) Channel(_ context.Context, id int64) (catalog.Channel, error) {
	for _, c := range f.list {
		if c.ID == id {
			return c, nil
		}
	}
	return catalog.Channel{}, catalog.ErrNotFound
}
func (f *fakeChannels) SaveChannel(_ context.Context, c catalog.Channel) (int64, error) {
	f.saved = append(f.saved, c)
	if c.ID == 0 {
		c.ID = int64(100 + len(f.list))
		c.Number = int(c.ID)
		f.list = append(f.list, c)
	}
	return c.ID, nil
}
func (f *fakeChannels) DeleteChannel(context.Context, int64) error { return nil }
func (f *fakeChannels) SetChannelMember(_ context.Context, id int64, st string) error {
	f.member[id] = st
	return nil
}
func (f *fakeChannels) MarkChannelsStale(context.Context) error { return nil }
func (f *fakeChannels) PinChannel(_ context.Context, id int64, on bool) error {
	f.pins = append(f.pins, id)
	return nil
}
func (f *fakeChannels) ChannelPreview(context.Context, channels.Rules, catalog.ChannelItemFilter) (catalog.ChannelSummary, error) {
	return catalog.ChannelSummary{Items: 3}, nil
}
func (f *fakeChannels) RebuildChannelItems(context.Context, catalog.Channel, catalog.ChannelItemFilter) ([]channels.Item, error) {
	return nil, nil
}
func (f *fakeChannels) ChannelItems(context.Context, int64) ([]channels.Item, error) { return nil, nil }
func (f *fakeChannels) ChannelVisible(_ context.Context, ids []int64, _ catalog.TitleFilter, _ bool) (map[int64]bool, error) {
	out := map[int64]bool{}
	for _, id := range ids {
		out[id] = id != 4 // channel 4 plays something over the limit
	}
	return out, nil
}
func (f *fakeChannels) ScheduleEnd(context.Context, int64) (time.Time, error) {
	return time.Time{}, nil
}
func (f *fakeChannels) ReplaceScheduleAfter(context.Context, int64, time.Time) error {
	return nil
}
func (f *fakeChannels) AppendSchedule(context.Context, int64, []channels.Entry, channels.Cursor) error {
	return nil
}
func (f *fakeChannels) Schedule(context.Context, []int64, time.Time, time.Time) ([]catalog.ChannelEntry, error) {
	return nil, nil
}
func (f *fakeChannels) ChannelEntryFor(context.Context, int64, int64) (catalog.ChannelEntry, error) {
	return catalog.ChannelEntry{}, catalog.ErrNotFound
}
func (f *fakeChannels) OnDemand(context.Context, int64) (channels.Cursor, int64, float64, bool, error) {
	return channels.Cursor{}, 0, 0, false, nil
}
func (f *fakeChannels) SaveOnDemand(context.Context, int64, channels.Cursor, int64, float64) error {
	return nil
}
func (f *fakeChannels) RecordChannelPlay(context.Context, int64, int64) error { return nil }
func (f *fakeChannels) ChannelPeople(context.Context) ([]catalog.ChannelPerson, error) {
	return nil, nil
}

func rulesOn(libs ...int64) channels.Rules {
	return channels.Rules{Groups: []channels.Group{{Libraries: libs}}, Order: channels.OrderShuffle}
}

// Who sees which channel: their own, server-wide ones (unless hidden),
// shared ones offered to Everyone (not guests) or to them by name, and
// only what they may watch.
func TestChannelsForPeople(t *testing.T) {
	store := &fakeChannels{member: map[int64]string{}, list: []catalog.Channel{
		{ID: 1, Number: 1, Name: "Server MTV", Scope: catalog.ChannelServer, OwnerID: 1, Rules: rulesOn(1)},
		{ID: 2, Number: 100, Name: "Bob's 80s", Scope: catalog.ChannelShared, ShareWith: "everyone", OwnerID: 2, Rules: rulesOn(1)},
		{ID: 3, Number: 101, Name: "Bob's for Mia", Scope: catalog.ChannelShared, ShareWith: "picked", Picks: []int64{4}, OwnerID: 2, Rules: rulesOn(1)},
		{ID: 4, Number: 102, Name: "Bob's horror", Scope: catalog.ChannelShared, ShareWith: "everyone", OwnerID: 2, Rules: rulesOn(1)},
		{ID: 5, Number: 103, Name: "Bob's private", Scope: catalog.ChannelPersonal, OwnerID: 2, Rules: rulesOn(1)},
		{ID: 6, Number: 104, Name: "Bob's adult", Scope: catalog.ChannelShared, ShareWith: "everyone", OwnerID: 2, Rules: rulesOn(9)},
	}}
	s := New(Options{Channels: store, Cache: &fakeCacheService{token: "t"}})
	as := func(u catalog.User, v catalog.Viewer) ChannelsPage {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/channels", nil)
		r = r.WithContext(context.WithValue(r.Context(), whoKey{}, &who{profile: &u, viewer: &v}))
		p, err := s.channelsFor(r)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	names := func(cs []catalog.Channel) string {
		var out []string
		for _, c := range cs {
			out = append(out, c.Name)
		}
		return strings.Join(out, ", ")
	}
	limited := catalog.Viewer{Levels: map[int64]string{9: catalog.AccessNone}, AgeLimit: "PG", Region: "US"}

	bob := as(catalog.User{ID: 2, Kind: catalog.UserMember}, catalog.Viewer{All: true})
	if got := names(bob.Channels); got != "Server MTV, Bob's 80s, Bob's for Mia, Bob's horror, Bob's private, Bob's adult" {
		t.Errorf("Bob has %s", got)
	}
	if !bob.Channels[1].Editable || bob.Channels[0].Editable {
		t.Error("Bob edits his own, not the server's")
	}

	joe := as(catalog.User{ID: 3, Kind: catalog.UserMember}, limited)
	if got := names(joe.Channels); got != "Server MTV" {
		t.Errorf("Joe has %s", got)
	}
	// Offered: Everyone's, not one picked for someone else, not one over
	// his limit, not one from a library he can't see.
	if got := names(joe.Offered); got != "Bob's 80s" {
		t.Errorf("Joe is offered %s", got)
	}
	mia := as(catalog.User{ID: 4, Kind: catalog.UserGuest}, catalog.Viewer{All: true})
	if got := names(mia.Offered); got != "Bob's for Mia" {
		t.Errorf("guest Mia is offered %s (guests only by name)", got)
	}

	// Joe adds Bob's 80s and hides the server's channel.
	store.member[2], store.member[1] = "added", "hidden"
	joe = as(catalog.User{ID: 3, Kind: catalog.UserMember}, limited)
	if names(joe.Channels) != "Bob's 80s" || !joe.Channels[0].Added || names(joe.Hidden) != "Server MTV" {
		t.Errorf("after adding and hiding: %s / hidden %s", names(joe.Channels), names(joe.Hidden))
	}
}

func TestChannelsNeedASubscription(t *testing.T) {
	cache := &fakeCacheService{}
	store := &fakeChannels{member: map[int64]string{}, list: []catalog.Channel{{ID: 1, Number: 1, Name: "MTV", Scope: catalog.ChannelServer, Rules: rulesOn(1)}}}
	libs := &fakeLibraries{libs: []catalog.Library{{ID: 1, Name: "Music videos", MediaType: "musicvideo"}, {ID: 2, Name: "Books", MediaType: "book"}}}
	h := New(Options{Channels: store, Cache: cache, Libraries: libs}).Handler()
	do := func(method, path, body string) (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	// Not subscribed: nothing shown (but nothing deleted), changes refused.
	if code, body := do("GET", "/api/channels", ""); code != 200 || !strings.Contains(body, `"subscribed": false`) || strings.Contains(body, "MTV") {
		t.Errorf("unsubscribed list: %d %s", code, body)
	}
	if code, _ := do("POST", "/api/channels", `{"name": "x"}`); code != 402 {
		t.Errorf("unsubscribed save: %d", code)
	}
	cache.token = "t"
	if code, body := do("GET", "/api/channels", ""); code != 200 || !strings.Contains(body, "MTV") {
		t.Errorf("subscribed list: %d %s", code, body)
	}
	// Rules are checked: a book library can't be on a channel.
	if code, body := do("POST", "/api/channels", `{"name": "Reading", "rules": {"groups": [{"libraries": [2]}]}}`); code != 400 || !strings.Contains(body, "can't be on a channel") {
		t.Errorf("book channel: %d %s", code, body)
	}
	if code, _ := do("POST", "/api/channels", `{"name": "", "rules": {"groups": [{"libraries": [1]}]}}`); code != 400 {
		t.Errorf("no name: %d", code)
	}
	if code, body := do("POST", "/api/channels", `{"name": "80s", "scope": "shared", "rules": {"groups": [{"libraries": [1], "year_from": 1980, "year_to": 1989}]}}`); code != 200 || !strings.Contains(body, `"name": "80s"`) {
		t.Errorf("save: %d %s", code, body)
	}
	if code, _ := do("PUT", "/api/channels/1/pin", `{"pinned": true}`); code != 200 || len(store.pins) != 1 {
		t.Errorf("pin: %d", code)
	}
	if code, body := do("POST", "/api/channels/preview", `{"rules": {"groups": [{"libraries": [1]}]}}`); code != 200 || !strings.Contains(body, `"items": 3`) {
		t.Errorf("preview: %d %s", code, body)
	}
}
