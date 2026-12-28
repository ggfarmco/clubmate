package dossier

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"

	"clubmate/pkg/docext"
	"clubmate/pkg/files"
)

const textFolder = "text"

// PageText keeps the text of an HTML page in a file beside the copies of the
// card and returns its path, so an agent reads the page with no program.
func (m *Module) PageText(ws, card, page string) (string, error) {
	folder := m.Folder(ws, card)
	if folder == "" || card == "" {
		return "", errNoPlace
	}
	src, err := files.ReadAtMost(page, docext.MaxBytes)
	if err != nil {
		return "", err
	}
	if len(src) > docext.MaxBytes {
		return "", fmt.Errorf("%s is larger than %d MB", page, docext.MaxBytes>>20)
	}
	text := []byte(pageText(src))
	sum := sha256.Sum256(text)
	path := filepath.Join(folder, textFolder, hex.EncodeToString(sum[:])[:hashLen]+".txt")
	if files.IsFile(path) {
		return path, nil
	}
	return path, write(path, text)
}
