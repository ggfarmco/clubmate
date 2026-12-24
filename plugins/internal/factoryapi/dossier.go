package factoryapi

import "path/filepath"

const dossierDir = "dossier"

func DossierFolder(factoryState, ws, card string) string {
	if factoryState == "" || !onePart(ws) || card != "" && !onePart(card) {
		return ""
	}
	return filepath.Join(factoryState, dossierDir, ws, card)
}

func onePart(name string) bool {
	return name != "." && filepath.IsLocal(name) && filepath.Base(name) == name
}
