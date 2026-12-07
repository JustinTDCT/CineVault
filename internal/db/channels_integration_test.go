package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/channels"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// Channels: items from rules across libraries, the rating, who may watch,
// the stored schedule and an On demand place.
func TestIntegrationChannels(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	films := t.TempDir()
	for _, n := range []string{"Alien (1979).mkv", "Heat (1995).mkv", "Big (1988).mkv"} {
		if err := os.WriteFile(filepath.Join(films, n), []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Movies", MediaType: "movie", Paths: []string{films}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (scan.Scanner{Store: d, Prober: stubProber{}}).Scan(ctx, lib); err != nil {
		t.Fatal(err)
	}
	// Ratings: Alien R, Big PG, Heat none.
	if _, err := d.Pool.Exec(ctx, `UPDATE titles SET content_ratings = CASE name
		WHEN 'Alien' THEN '[{"country": "US", "rating": "R"}]'::jsonb WHEN 'Big' THEN '[{"country": "US", "rating": "PG"}]'::jsonb END`); err != nil {
		t.Fatal(err)
	}
	owner, err := d.CreateUser(ctx, catalog.NewUser{Kind: catalog.UserOwner, Name: "Justin", Email: "j@example.com", PasswordHash: "pw", PINHash: "p"})
	if err != nil {
		t.Fatal(err)
	}
	me := catalog.WithPerson(ctx, owner.ID)
	rules := channels.Rules{Groups: []channels.Group{{Libraries: []int64{lib.ID}}}, Order: channels.OrderRelease}
	all := catalog.ChannelItemFilter{Region: "US"}

	sum, err := d.ChannelPreview(me, rules, all)
	if err != nil || sum.Items != 3 || sum.Rating != "R" || sum.Seconds < 21000 {
		t.Fatalf("preview %+v %v", sum, err)
	}
	// Rated up to PG (unrated left out unless allowed).
	pg := catalog.ChannelItemFilter{Region: "US", Rated: catalog.TitleFilter{Limited: true, Region: "US", Allowed: []string{"G", "PG"}}}
	if sum, _ := d.ChannelPreview(me, rules, pg); sum.Items != 1 || sum.Rating != "PG" {
		t.Errorf("rated up to PG: %+v", sum)
	}
	pg.Rated.AllowUnrated = true
	if sum, _ := d.ChannelPreview(me, rules, pg); sum.Items != 2 {
		t.Errorf("rated up to PG with unrated: %+v", sum)
	}

	id, err := d.SaveChannel(me, catalog.Channel{Name: "Films", Scope: catalog.ChannelPersonal, ShareWith: "everyone", Rules: rules, OwnerID: owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := d.SaveChannel(me, catalog.Channel{Name: "Everything", Scope: catalog.ChannelServer, ShareWith: "everyone", Rules: rules, OwnerID: owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	c, err := d.Channel(me, id)
	if err != nil || c.Number != 100 || !c.Stale || c.Cursor.Seed == 0 {
		t.Fatalf("channel %+v %v", c, err)
	}
	if s, _ := d.Channel(me, srv); s.Number != 1 {
		t.Errorf("server-wide number %d", s.Number)
	}
	if _, err := d.SaveChannel(me, catalog.Channel{ID: id, Number: 1, Name: "Films", Scope: catalog.ChannelPersonal, ShareWith: "everyone", Rules: rules}); err != catalog.ErrConflict {
		t.Errorf("taken number: %v", err)
	}
	items, err := d.RebuildChannelItems(me, c, all)
	if err != nil || len(items) != 3 {
		t.Fatalf("items %v %v", items, err)
	}
	if c, _ = d.Channel(me, id); c.Stale || c.ItemCount != 3 || c.Rating != "R" {
		t.Errorf("after rebuild %+v", c)
	}
	// Who may watch: an R channel isn't for a PG limit.
	vis, err := d.ChannelVisible(me, []int64{id}, catalog.TitleFilter{Limited: true, Region: "US", Allowed: []string{"G", "PG"}}, false)
	if err != nil || vis[id] {
		t.Errorf("visible to PG: %v %v", vis, err)
	}
	if vis, _ := d.ChannelVisible(me, []int64{id}, catalog.TitleFilter{Limited: true, Region: "US", Allowed: []string{"G", "PG", "PG-13", "R"}, AllowUnrated: true}, true); !vis[id] {
		t.Error("not visible to R")
	}

	// The schedule: stored, read back in order.
	start := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	cur := c.Cursor
	es := channels.Extend(items, rules.Order, &cur, start, start.Add(6*time.Hour))
	if err := d.AppendSchedule(me, id, es, cur); err != nil {
		t.Fatal(err)
	}
	end, _ := d.ScheduleEnd(me, id)
	if !end.Equal(es[len(es)-1].End()) {
		t.Errorf("end %v, want %v", end, es[len(es)-1].End())
	}
	got, err := d.Schedule(me, []int64{id}, time.Now(), time.Now().Add(time.Hour))
	if err != nil || len(got) == 0 || got[0].Title == "" || got[0].LibraryID != lib.ID {
		t.Fatalf("schedule %+v %v", got, err)
	}
	if err := d.ReplaceScheduleAfter(me, id, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Schedule(me, []int64{id}, time.Now(), time.Now().Add(6*time.Hour)); len(got) != 1 {
		t.Errorf("after replacing: %d entries, want the one playing", len(got))
	}

	// Membership, On demand, a play for History.
	if err := d.SetChannelMember(me, srv, "hidden"); err != nil {
		t.Fatal(err)
	}
	if s, _ := d.Channel(me, srv); s.Member != "hidden" {
		t.Errorf("member %q", s.Member)
	}
	if err := d.PinChannel(me, id, true); err != nil {
		t.Fatal(err)
	}
	if c, _ := d.Channel(me, id); !c.Pinned {
		t.Error("not pinned")
	}
	if c, _ := d.Channel(ctx, id); c.Pinned {
		t.Error("pinned for nobody in particular")
	}
	if err := d.PinChannel(me, id, false); err != nil {
		t.Fatal(err)
	}
	if c, _ := d.Channel(me, id); c.Pinned {
		t.Error("still pinned")
	}
	if _, _, _, ok, _ := d.OnDemand(me, id); ok {
		t.Error("an On demand place before any")
	}
	if err := d.SaveOnDemand(me, id, channels.Cursor{Seed: 5, Pos: 1}, items[0].VersionID, 42); err != nil {
		t.Fatal(err)
	}
	if cur, v, pos, ok, _ := d.OnDemand(me, id); !ok || cur.Seed != 5 || v != items[0].VersionID || pos != 42 {
		t.Errorf("on demand %+v %d %v", cur, v, pos)
	}
	if e, err := d.ChannelEntryFor(me, id, items[0].VersionID); err != nil || e.TitleID != items[0].TitleID {
		t.Errorf("entry %+v %v", e, err)
	}
	if err := d.RecordChannelPlay(me, items[0].TitleID, items[0].VersionID); err != nil {
		t.Fatal(err)
	}
	if ps, _ := d.Plays(me, catalog.PlayQuery{}, catalog.TitleFilter{}); len(ps) != 1 {
		t.Errorf("plays %+v", ps)
	}
	if people, _ := d.ChannelPeople(me); len(people) != 1 {
		t.Errorf("people %+v", people)
	}
	if err := d.MarkChannelsStale(me); err != nil {
		t.Fatal(err)
	}
	if err := d.DeleteChannel(me, id); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Channel(me, id); err != catalog.ErrNotFound {
		t.Errorf("deleted: %v", err)
	}
}
