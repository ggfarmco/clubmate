package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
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
