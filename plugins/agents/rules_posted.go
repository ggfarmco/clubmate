package main

import (
	"maps"
	"slices"
	"strings"

	"clubmate/plugins/internal/agentsapi"
)

type postedCard struct {
	Workspace string `json:"workspace"`
	Home      string `json:"home"`
	Request   string `json:"request,omitempty"`
}

// needKey names what waits for one person: the id of the entry, and with it the person when that is not the owner.
func needKey(id, to string) string {
	if to == "" {
		return id
	}
	return id + " " + to
}

func keyOfNeed(e needEntry) string { return needKey(e.ID, e.To) }

// cardList is what a home lists now. Its cards are keys of needKey.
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
		key := keyOfNeed(e)
		l.cards = append(l.cards, key)
		if slices.ContainsFunc(prev, func(p needEntry) bool { return keyOfNeed(p) == key && p.FactoryRequest != e.FactoryRequest }) {
			l.moved[key] = e.FactoryRequest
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

func cardResolved(workspace, key string) agentsapi.Changed {
	card, to, _ := strings.Cut(key, " ")
	return agentsapi.Changed{Workspace: workspace, To: to, Session: card, Kind: agentsapi.ChangeResolved, Request: cardRequest + card, RequestKind: agentsapi.RequestGate}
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
