package agerating

import "testing"

func show(a *int) int {
	if a == nil {
		return -1
	}
	return *a
}

func TestGoogleBooks(t *testing.T) {
	for _, c := range []struct {
		mature bool
		cats   []string
		want   int
	}{
		{true, []string{"Fiction / Horror"}, 18},
		{false, []string{"Juvenile Fiction / Animals / Dogs"}, 0},
		{false, []string{"Young Adult Fiction / Fantasy / General"}, 13},
		{false, []string{"Juvenile Fiction / General", "Young Adult Fiction / General"}, 13},
		{true, []string{"Juvenile Fiction"}, 18},
		{false, []string{"Fiction"}, -1},
	} {
		if got := show(GoogleBooks(c.mature, c.cats)); got != c.want {
			t.Errorf("%v %v: %d, want %d", c.mature, c.cats, got, c.want)
		}
	}
}

func TestOpenLibrary(t *testing.T) {
	for _, c := range []struct {
		subjects []string
		want     int
	}{
		{[]string{"Dogs", "Juvenile fiction", "Friendship"}, 0},
		{[]string{"Picture books", "Bedtime"}, 0},
		{[]string{"Young adult fiction", "Dystopias"}, 13},
		{[]string{"Juvenile fiction", "Young adult fiction"}, 13},
		{[]string{"Horror tales", "Maine"}, -1},
	} {
		if got := show(OpenLibrary(c.subjects)); got != c.want {
			t.Errorf("%v: %d, want %d", c.subjects, got, c.want)
		}
	}
}

func TestComicInfo(t *testing.T) {
	for r, want := range map[string]int{"Everyone": 0, "Teen": 13, "Mature 17+": 17, "Adults Only 18+": 18, "Everyone 10+": 10,
		"": -1, "Unknown": -1, "Rating Pending": -1, "Spicy": -1} {
		if got := show(ComicInfo(r)); got != want {
			t.Errorf("%q: %d, want %d", r, got, want)
		}
	}
}
