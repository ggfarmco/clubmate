package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/backlogapi"
	"clubmate/plugins/internal/coalesce"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/wikiapi"
)

const (
	placeWiki = factoryapi.PlaceWiki
	placeTask = factoryapi.PlaceTask
	placeCard = factoryapi.PlaceCard

	topicWikiReady = "wiki.ready"
	kindTaskCards  = "cards"

	namesTimeout = 2 * time.Second

	taskActivity = "backlog:task/"
	wikiActivity = "wiki:page/"
)

var (
	nameCommands = map[string]string{placeWiki: cmdid.WikiNames, placeTask: cmdid.BacklogNames}
	placeTopics  = map[string]string{backlogapi.TopicChanged: placeTask, wikiapi.TopicChanged: placeWiki, topicWikiReady: placeWiki}
)

type placeNames struct {
	mu      sync.Mutex
	lists   map[nameKey]*nameList
	changes int
	reads   coalesce.Keyed
}

type nameKey struct {
	ws, kind string
}

type nameList struct {
	items []contract.Name
	byRef map[string]contract.Name
	stale bool
}

func newPlaceNames() *placeNames {
	return &placeNames{lists: map[nameKey]*nameList{}}
}

func placeRef(kind string, n contract.Name) string {
	if kind == placeTask {
		return strings.TrimPrefix(n.Activity, taskActivity)
	}
	return strings.TrimPrefix(n.Activity, wikiActivity)
}

func (l *nameList) find(ref string) (contract.Name, bool) {
	if l == nil {
		return contract.Name{}, false
	}
	n, ok := l.byRef[ref]
	return n, ok
}

func (p *placeNames) kept(k nameKey) *nameList {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lists[k]
}

func (p *placeNames) changed() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.changes
}

func (p *placeNames) old(ws, kind string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.changes++
	for k, l := range p.lists {
		if k.kind == kind && (ws == "" || k.ws == ws) {
			p.lists[k] = &nameList{items: l.items, byRef: l.byRef, stale: true}
		}
	}
}

func (a *app) placeList(ws, kind string, again func()) *nameList {
	if a.watches() || a.names == nil || a.host == nil {
		return nil
	}
	l := a.names.kept(nameKey{ws, kind})
	if l == nil || l.stale {
		go func() {
			fresh, err := a.readNames(context.Background(), ws, kind)
			if err != nil {
				fmt.Fprintf(os.Stderr, "factory: %v\n", err)
			} else if l == nil || !reflect.DeepEqual(l.byRef, fresh.byRef) {
				again()
			}
		}()
	}
	return l
}

func (a *app) readNames(ctx context.Context, ws, kind string) (*nameList, error) {
	k := nameKey{ws, kind}
	var failed error
	done := a.names.reads.Go(ws+"/"+kind, func() { failed = a.loadNames(k) })
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-done:
	}
	if failed != nil {
		return nil, failed
	}
	if l := a.names.kept(k); l != nil {
		return l, nil
	}
	return nil, fmt.Errorf("read the names of %s: no answer", kind)
}

func (a *app) loadNames(k nameKey) error {
	ctx, cancel := context.WithTimeout(context.Background(), namesTimeout)
	defer cancel()
	before := a.names.changed()
	var out contract.Names
	if err := a.host.RunCommand(ctx, nameCommands[k.kind], k.ws, struct{}{}, &out); err != nil {
		return fmt.Errorf("read the names of %s: %w", k.kind, err)
	}
	l := &nameList{items: out.Items, byRef: make(map[string]contract.Name, len(out.Items))}
	for _, n := range out.Items {
		l.byRef[placeRef(k.kind, n)] = n
	}
	a.names.mu.Lock()
	defer a.names.mu.Unlock()
	l.stale = a.names.changes != before
	a.names.lists[k] = l
	return nil
}

func (a *app) taskTitle(ws, card string) func(id int) (string, bool) {
	var list *nameList
	read := false
	return func(id int) (string, bool) {
		if !read {
			list, read = a.placeList(ws, placeTask, func() { a.touch(ws, card, "") }), true
		}
		n, ok := list.find(strconv.Itoa(id))
		return n.Title, ok
	}
}

func (a *app) placeEvent(payload json.RawMessage, kind string) {
	var p struct {
		Workspace string `json:"workspace"`
		Kind      string `json:"kind"`
	}
	_ = json.Unmarshal(payload, &p)
	if p.Kind == kindTaskCards {
		return
	}
	if kind == placeWiki {
		p.Workspace = ""
	}
	a.names.old(p.Workspace, kind)
	a.touchPlaces(p.Workspace, kind)
}

// place is a page as a client opens it: a route with its params.
type place struct {
	Route  string
	Params sdui.Params
}

func (p place) trim() place {
	maps.DeleteFunc(p.Params, func(_, value string) bool { return value == "" })
	return p
}

func (p place) act(do string) sdui.Action {
	params := make(map[string]any, len(p.Params))
	for key, value := range p.Params {
		params[key] = value
	}
	return sdui.Action{Do: do, Route: p.Route, Params: params}
}

// routeOf gives the place of an old address of a page, as links in old messages, pushes and the slots that stay have it.
func (a *app) routeOf(ws, page string) (place, bool) {
	kind, ref := pageOf(page)
	base, q := pageQuery(ref)
	form := q.Get(queryForm)
	var at place
	switch kind {
	case pageNeeds:
		at = place{Route: screenNeeds}
		if page == pageStuck {
			at.Params = sdui.Params{atParam: columnBlocked}
		}
	case pageIdea:
		at = place{Route: screenIdea}
	case pageLink:
		at = place{Route: screenLink}
	case kindBoard:
		at = place{screenBoard, sdui.Params{paramBoard: base, atParam: q.Get(atParam)}}
	case kindJournal:
		at = journalFilterOf(q.Get).place(base)
	case kindSpend:
		at = journalFilter{Card: q.Get(paramCard), View: viewSpend}.place(base)
	case kindTeam:
		at = place{screenTeam, sdui.Params{paramBoard: base, paramForm: form, "role": q.Get(queryRole), "step": q.Get(queryStep)}}
		if person := peopleFormOf(q); person.Kind != "" {
			at = place{screenPeople, sdui.Params{paramBoard: base, paramForm: person.Kind, "subject": person.About}}
		} else if isCouncilForm(form) {
			at.Route = screenCouncil
		}
		if at.Params[paramForm] == "" && q.Get(queryRole) != "" {
			at.Params[paramForm] = formRole
		}
		if form == formAgent {
			at.Params[paramForm] = formNewAgent
		}
	case kindHowto:
		at = place{screenWorkflow, sdui.Params{paramBoard: base, paramForm: form, "step": q.Get(queryStep)}}
		if base == boardNew {
			at = place{Route: screenHowTo}
		}
	case kindMove, kindServer:
		if base == boardNew {
			base = ""
		}
		at = place{screenServer, sdui.Params{paramBoard: base, paramView: kind}}
	case kindAgent:
		at = place{screenAgent, sdui.Params{paramBoard: q.Get(paramBoard), paramAgent: base, paramForm: q.Get(queryPart)}}
	case kindDay, kindDayTalk, kindDayTidy:
		at = place{screenDay, sdui.Params{"day": base, "role": q.Get(roleParam), "problem": q.Get(problemParam), paramAgent: q.Get(agentParam)}}
		if kind != kindDay {
			at.Params[paramView] = kind
		}
	case kindCard, kindTimeline, kindText, kindSteps:
		_, session := factoryapi.CardOf(page)
		at = place{screenCard, sdui.Params{paramCard: base, "session": session}}
		if kind != kindCard {
			at.Params[paramView] = kind
		}
		q.Del("session")
		if len(q) > 0 {
			at.Params["query"] = q.Encode()
		}
	case kindDoc:
		card, run, request, _ := agentsapi.CutAskDocPage(page)
		at = place{screenDoc, sdui.Params{paramCard: card, "doc": run + ":" + request}}
	case kindGate:
		at = a.gatePlace(ws, base, q.Get(paramCard))
	default:
		return place{}, false
	}
	return at.trim(), true
}

// gatePlace names the request that waits at a gate. With no card in the address it is the first card there.
func (a *app) gatePlace(ws, gate, card string) place {
	board, step, _ := strings.Cut(gate, ":")
	if card == "" {
		b, _ := a.store.board(ws, board)
		if cards := a.gateCards(ws, b, step); len(cards) > 0 {
			card = cards[0].ID
		}
	}
	c, ok := a.store.card(ws, card)
	switch {
	case card == "":
		return place{screenBoard, sdui.Params{paramBoard: board}}
	case !ok:
		return place{screenCard, sdui.Params{paramCard: card}}
	}
	for _, find := range []func(string, Card) (Request, bool){a.waitingGate, a.givenBackGate} {
		if r, ok := find(ws, c); ok && r.Step == step {
			b, _ := a.store.board(ws, c.Board)
			return place{screenGate, sdui.Params{paramCard: card, "request": r.ID, "first": endsOf(b, c)}}
		}
	}
	return place{screenCard, sdui.Params{paramCard: card}}
}
