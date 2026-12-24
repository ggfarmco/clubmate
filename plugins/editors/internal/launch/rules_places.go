package launch

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"clubmate/plugins/internal/editorapi"
)

const (
	placesMax   = 10000
	placesText  = 512
	placesFiles = 1000
	placesPath  = 4096
	placesBytes = 2 << 20
)

var (
	errPlacesCount = fmt.Errorf("items must hold 1 to %d entries", placesMax)
	errPlacesTitle = fmt.Errorf("title must be at most %d chars without line breaks or NUL", placesText)
	errPlacesPath  = fmt.Errorf("path must be absolute, at most %d bytes, without line breaks or NUL", placesPath)
	errPlacesLine  = fmt.Errorf("line must be 1 to %d", math.MaxInt32)
	errPlacesCol   = fmt.Errorf("col must be 0 (none) or 1 to %d", math.MaxInt32)
	errPlacesText  = fmt.Errorf("text must be at most %d chars without NUL", placesText)
	errPlacesSize  = fmt.Errorf("items hold more than %d MiB of paths and text; send fewer", placesBytes>>20)
)

func validPlaces(title string, items []editorapi.Place) error {
	if len(items) == 0 || len(items) > placesMax {
		return errPlacesCount
	}
	if utf8.RuneCountInString(title) > placesText || strings.ContainsAny(title, "\n\r\x00") {
		return errPlacesTitle
	}
	size := 0
	for i, it := range items {
		size += len(it.Path) + len(it.Text)
		if size > placesBytes {
			return errPlacesSize
		}
		if err := validPlace(it); err != nil {
			return fmt.Errorf("%w: items[%d]", err, i)
		}
	}
	return nil
}

func validPlace(it editorapi.Place) error {
	switch {
	case !filepath.IsAbs(it.Path) || len(it.Path) > placesPath || strings.ContainsAny(it.Path, "\n\r\x00"):
		return errPlacesPath
	case it.Line < 1 || it.Line > math.MaxInt32:
		return errPlacesLine
	case it.Col < 0 || it.Col > math.MaxInt32:
		return errPlacesCol
	case utf8.RuneCountInString(it.Text) > placesText || strings.ContainsRune(it.Text, 0):
		return errPlacesText
	}
	return nil
}

func capFiles(title string, items []editorapi.Place) (string, []editorapi.Place) {
	files := map[string]bool{}
	kept := make([]editorapi.Place, 0, len(items))
	for _, it := range items {
		if !files[it.Path] {
			if len(files) == placesFiles {
				continue
			}
			files[it.Path] = true
		}
		kept = append(kept, it)
	}
	if len(kept) < len(items) {
		return fmt.Sprintf("%s (first %d files)", title, placesFiles), kept
	}
	return title, kept
}
