package scan

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/JustinTDCT/CineVault/internal/mediainfo"
	"github.com/JustinTDCT/CineVault/pkg/agerating"
)

// Explicit and clean marks on music and music videos (README: "Age ratings
// for every library").

var (
	explicitName = regexp.MustCompile(`(?i)[(\[{]\s*(explicit|dirty)(\s+(version|edit|lyrics))?\s*[)\]}]`)
	cleanName    = regexp.MustCompile(`(?i)[(\[{]\s*(clean|edited)(\s+(version|edit|lyrics))?\s*[)\]}]`)
)

// ExplicitMark reports whether a file says it's explicit (true) or clean
// (false), or nil when it says neither: its edition first ("explicit",
// "clean"), then its tags (iTunes advisory: "rating" in MP4 files,
// ITUNESADVISORY elsewhere; 1 or 4 explicit, 2 clean), then "(Explicit)"
// or "(Clean)" in its title tag or file name.
func ExplicitMark(editionTypeID string, info mediainfo.Info, path string) *bool {
	yes, no := true, false
	switch editionTypeID {
	case "explicit":
		return &yes
	case "clean":
		return &no
	}
	advisory := info.Tags["itunesadvisory"]
	if advisory == "" {
		switch strings.ToLower(info.Container) {
		case "mp4", "m4a", "m4v", "mov", "m4b":
			advisory = info.Tags["rating"]
		}
	}
	switch strings.TrimSpace(advisory) {
	case "1", "4":
		return &yes
	case "2":
		return &no
	}
	switch strings.ToLower(strings.TrimSpace(info.Tags["explicit"])) {
	case "1", "true", "yes", "explicit":
		return &yes
	case "0", "false", "no", "clean":
		return &no
	}
	for _, s := range []string{info.Tags["title"], strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))} {
		switch {
		case explicitName.MatchString(s):
			return &yes
		case cleanName.MatchString(s):
			return &no
		}
	}
	return nil
}

// ComicAge is the youngest age a ComicInfo.xml AgeRating is for
// (agerating.ComicInfo); nil when unknown.
func ComicAge(rating string) *int { return agerating.ComicInfo(rating) }
