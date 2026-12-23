package main

import (
	"maps"
	"slices"

	"clubmate/plugins/internal/agentsapi"
)

type postedCard struct {
	Workspace string `json:"workspace"`
	Home      string `json:"home"`
	Request   string `json:"request,omitempty"`
}

type cardList struct {
	workspace string
	home      string
	cards     []string
	moved     map[string]string
	listed    func(card string) bool
}

func listOfCards(workspace, home string, prev, next []needEntry) cardList {
	l := cardList{workspace: workspace, home: home, moved: map[string]string{}}
	for _, e := range next {
		l.cards = append(l.cards, e.ID)
		if slices.ContainsFunc(prev, func(p needEntry) bool { return p.ID == e.ID && p.FactoryRequest != e.FactoryRequest }) {
			l.moved[e.ID] = e.FactoryRequest
		}
	}
	return l
}

func (p postedCard) shownIn(shown map[string]postedCard, card string) bool {
	old, ok := shown[card]
	return ok && old.Workspace == p.Workspace && old.Home == p.Home && (old.Request == "" || p.Request == "" || old.Request == p.Request)
}

func (l cardList) gone(shown map[string]postedCard) []string {
	var out []string
	for _, id := range slices.Sorted(maps.Keys(shown)) {
		p := shown[id]
		if p.Workspace == l.workspace && (l.home == "" || p.Home == l.home) && !slices.Contains(l.cards, id) {
			out = append(out, id)
		}
	}
	return out
}

func cardResolved(workspace, card string) agentsapi.Changed {
	return agentsapi.Changed{Workspace: workspace, Session: card, Kind: agentsapi.ChangeResolved, Request: cardRequest + card, RequestKind: agentsapi.RequestGate}
}

func ownWake(entries []*entry, turn int, session string) bool {
	own := false
	for _, en := range slices.Backward(entries) {
		if en.Turn < turn {
			break
		}
		if en.Turn != turn || en.Kind != entryUser {
			continue
		}
		if en.From != session {
			return false
		}
		own = true
	}
	return own
}
