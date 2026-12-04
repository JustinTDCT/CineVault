package scan

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/mediainfo"
	"github.com/JustinTDCT/CineVault/internal/picture"
)

// PictureStore saves what a picture says about itself (picture_info) and
// names its title after the file; the database is one. Without it,
// pictures are scanned with their sizes only.
type PictureStore interface {
	SavePicture(ctx context.Context, path, name string, p picture.Info) error
}

// addPictureFile records a picture: one title per file, found by its path
// in the library (two IMG_0001.jpg in different folders stay apart) and
// named after the file, with what the file says about itself. Nothing is
// looked up online.
func (s Scanner) addPictureFile(ctx context.Context, lib catalog.Library, root string, _ []catalog.EditionType, defaultEdition, path string, size int64) error {
	info, err := picture.Read(path)
	if err != nil {
		return fmt.Errorf("read picture: %w", describeErr(err))
	}
	fp, err := Fingerprint(path)
	if err != nil {
		return fmt.Errorf("fingerprint: %w", describeErr(err))
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		rel = filepath.Base(path)
	}
	rel = filepath.ToSlash(strings.TrimSuffix(rel, filepath.Ext(rel)))
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	titleID, err := s.Store.FindOrCreateTitle(ctx, lib.ID, lib.MediaType, ParsedName{Title: rel, SortName: strings.ToLower(rel)})
	if err != nil {
		return fmt.Errorf("save picture: %w", err)
	}
	editionID, err := s.Store.FindOrCreateEdition(ctx, titleID, defaultEdition, 0)
	if err != nil {
		return fmt.Errorf("save edition: %w", err)
	}
	mi := mediainfo.Info{Container: strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), "."), Width: info.Width, Height: info.Height}
	if err := s.upsert(ctx, editionID, NewVersion{Path: path, SizeBytes: size, Fingerprint: fp, Info: mi}); err != nil {
		return fmt.Errorf("save file: %w", err)
	}
	if ps, ok := s.Store.(PictureStore); ok {
		if err := ps.SavePicture(ctx, path, name, info); err != nil {
			return fmt.Errorf("save picture details: %w", err)
		}
	}
	return nil
}
