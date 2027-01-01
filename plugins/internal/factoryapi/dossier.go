package factoryapi

import (
	"path/filepath"
	"strings"
	"time"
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

// KeptTime is the time that the name of a kept copy ends with, before the extension: "Plan Jan 2 15-04.md".
const KeptTime = "Jan 2 15-04"

// KeptName is the file name of a kept copy as a person reads it: without the time that keeps two copies apart.
func KeptName(path string) string {
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	name, stamp := strings.TrimSuffix(base, ext), len(strings.Fields(KeptTime))
	words := strings.Split(name, " ")
	if len(words) <= stamp {
		return base
	}
	at := len(words) - stamp
	if _, err := time.Parse(KeptTime, strings.Join(words[at:], " ")); err != nil {
		return base
	}
	return strings.Join(words[:at], " ") + ext
}
