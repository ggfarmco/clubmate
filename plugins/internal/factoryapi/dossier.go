package factoryapi

import (
	"path/filepath"
	"strings"
)

const dossierDir = "dossier"

func DossierFolder(factoryState, ws, card string) string {
	if factoryState == "" || !onePart(ws) || card != "" && !onePart(card) {
		return ""
	}
	return filepath.Join(factoryState, dossierDir, ws, card)
}

// DossierCard gives the card whose folder in DossierFolder holds the path. Both paths have their links resolved.
func DossierCard(kept, path string) (string, bool) {
	rel, err := filepath.Rel(kept, path)
	if kept == "" || err != nil || !filepath.IsLocal(rel) {
		return "", false
	}
	card, file, _ := strings.Cut(rel, string(filepath.Separator))
	return card, file != "" && onePart(card)
}

func onePart(name string) bool {
	return name != "." && filepath.IsLocal(name) && filepath.Base(name) == name
}
