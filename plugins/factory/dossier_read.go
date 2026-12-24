package main

import (
	"time"

	"clubmate/plugins/factory/internal/dossier"
)

type cardDossier struct {
	Documents []cardDocument     `json:"documents,omitempty"`
	Decisions []dossier.Decision `json:"decisions,omitempty"`
}

type cardDocument struct {
	ID       string        `json:"id"`
	Kind     string        `json:"kind"`
	Name     string        `json:"name"`
	Versions []cardVersion `json:"versions"`
}

type cardVersion struct {
	ID     string    `json:"id"`
	Title  string    `json:"title,omitempty"`
	Step   string    `json:"step,omitempty"`
	By     string    `json:"by,omitempty"`
	At     time.Time `json:"at"`
	Named  bool      `json:"named,omitempty"`
	Path   string    `json:"path,omitempty"`
	NoCopy string    `json:"noCopy,omitempty"`
	Fate   *cardFate `json:"fate,omitempty"`
}

type cardFate struct {
	Kind string    `json:"kind"`
	By   Address   `json:"by,omitempty"`
	At   time.Time `json:"at,omitzero"`
}

func (a *app) dossierOf(ws, card string) dossier.Dossier {
	if a.guest != nil {
		return a.guest.dossiers[card]
	}
	return a.dossiers.Of(ws, card)
}

func (a *app) versionPath(ws, card string, v dossier.Version) string {
	if a.guest != nil {
		return v.Tree
	}
	return a.dossiers.Path(ws, card, v)
}

func (a *app) dossierReply(ws string, c Card) cardDossier {
	d := a.dossierOf(ws, c.ID)
	b, _ := a.store.board(ws, c.Board)
	fates := a.decidedFacts(ws, b, c).fates()
	out := cardDossier{Decisions: d.Decisions}
	for _, doc := range d.Documents {
		row := cardDocument{ID: doc.ID, Kind: doc.Kind, Name: doc.Name}
		for _, v := range doc.Versions {
			var came *cardFate
			if f, ok := fates[v.ID]; ok {
				came = &cardFate{Kind: f.Kind, By: f.By, At: f.At}
			}
			row.Versions = append(row.Versions, cardVersion{
				ID: v.ID, Title: v.Title, Step: v.Step, By: v.By, At: v.At, Named: v.Named, Path: a.dossiers.Path(ws, c.ID, v), NoCopy: v.NoCopy, Fate: came,
			})
		}
		out.Documents = append(out.Documents, row)
	}
	return out
}
