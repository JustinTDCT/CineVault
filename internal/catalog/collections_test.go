package catalog

import (
	"strings"
	"testing"
	"time"
)

func middleEarth() Collection {
	day := func(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }
	return Collection{
		ID: 1,
		Entries: []CollectionEntry{
			{ID: 10, Name: "The Fellowship of the Ring", ReleaseDate: "2001-12-19", AddedAt: day(3)},
			{ID: 11, Name: "The Two Towers", ReleaseDate: "2002-12-18", AddedAt: day(1)},
			{ID: 12, Name: "An Unexpected Journey", ReleaseDate: "2012-12-14", AddedAt: day(2)},
			{ID: 13, Name: "The Rings of Power", Kind: "tv", AddedAt: day(4)}, // no date known
		},
		Orders: []CollectionOrder{{ID: 7, Name: "Story order", Items: []OrderItem{
			{Section: "The Hobbit"}, {EntryID: 12},
			{Section: "The Lord of the Rings"}, {EntryID: 10}, {EntryID: 11},
		}}},
	}
}

func names(es []OrderEntry) string {
	var b []string
	for _, e := range es {
		if e.Entry == nil {
			b = append(b, "["+e.Section+"]")
		} else {
			b = append(b, e.Entry.Name)
		}
	}
	return strings.Join(b, ", ")
}

func TestArrange(t *testing.T) {
	c := middleEarth()
	date := func(e CollectionEntry) string { return e.ReleaseDate }
	name := func(e CollectionEntry) string { return strings.ToLower(e.Name) }
	for order, want := range map[string]string{
		OrderRelease: "The Fellowship of the Ring, The Two Towers, An Unexpected Journey, The Rings of Power",
		OrderName:    "An Unexpected Journey, The Fellowship of the Ring, The Rings of Power, The Two Towers",
		OrderAdded:   "The Two Towers, An Unexpected Journey, The Fellowship of the Ring, The Rings of Power",
		// Rings of Power isn't placed: it follows at the end.
		"custom:7":  "[The Hobbit], An Unexpected Journey, [The Lord of the Rings], The Fellowship of the Ring, The Two Towers, The Rings of Power",
		"custom:99": "The Fellowship of the Ring, The Two Towers, An Unexpected Journey, The Rings of Power",
	} {
		if got := names(c.Arrange(order, date, name)); got != want {
			t.Errorf("%s:\n got %s\nwant %s", order, got, want)
		}
	}
	if !c.HasOrder("custom:7") || c.HasOrder("custom:8") || !c.HasOrder(OrderAdded) || len(c.Choices()) != 4 {
		t.Errorf("choices %v", c.Choices())
	}
}

func TestCheckOrderItems(t *testing.T) {
	c := middleEarth()
	for msg, items := range map[string][]OrderItem{
		"":                      {{Section: "Prequels"}, {EntryID: 12}, {EntryID: 10}},
		"isn't in this":         {{EntryID: 99}},
		"placed twice":          {{EntryID: 10}, {EntryID: 10}},
		"needs a name":          {{Section: "  "}},
		"an entry or a section": {{EntryID: 10, Section: "x"}},
	} {
		got := c.CheckOrderItems(items)
		if (msg == "") != (got == "") || !strings.Contains(got, msg) {
			t.Errorf("%v: %q, want %q", items, got, msg)
		}
	}
}
