package main

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"os"
	"slices"
	"strings"

	"clubmate/pkg/boardwire"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	textCannotShow = "This Clubmate cannot show this page of the board"
	textReading    = "Reading the board…"
	textReadOnly   = "Read only"
)

var (
	watchedKinds   = []string{kindBoard, kindCard, kindGate, kindTeam, kindHowto, kindJournal, kindTimeline, kindText, kindSteps, kindSpend}
	watchedActions = []string{actionOpen, actionBack, actionView, actionOpenCard, actionOpenDoc, actionEntry, actionJournalAgent, actionJournalCard, actionJournalKind, actionKey, actionMoreRows, actionShowThread, actionTimelineMoves}
	watchedMoves   = map[string][]string{
		kindBoard:   {"j", "k", "h", "l", keyReturn},
		kindCard:    cardRowKeys,
		kindGate:    {keyReturn},
		kindHowto:   {"j", "k", "down", "up", "tab", "shift+tab", "shift+z", keyReturn},
		kindJournal: {"j", "k", "down", "up", keyReturn, "h", "left", "right"},
	}
	watchedKeys = []string{"f", keyOpenDoc, "i", "esc", "cmd+[", "shift+b", "shift+t", "shift+w", "shift+j"}

	plainNodes  = []string{"text", "markdown", "badge", "divider", "spacer", "empty", "icon", "asideFold"}
	groupNodes  = []string{"stack", "scroll", "split", "card", "header", "keys"}
	pickedNodes = []string{"list", "tabs", "board", "route", "timebar", "cardpaths", "graph", "select", "button"}
)

func (a *app) root() *app {
	if a.guest != nil {
		return a.guest.main
	}
	return a
}

func (a *app) linkOf(ws, page string) *watched {
	if a.guest != nil || a.links == nil {
		return nil
	}
	kind, ref := pageOf(page)
	base, _ := pageQuery(ref)
	switch kind {
	case kindGate:
		base, _, _ = strings.Cut(base, ":")
	case kindBoard, kindTeam, kindHowto, kindJournal, kindSpend:
	case kindCard, kindTimeline, kindText, kindSteps:
		return a.linkOfCard(ws, base)
	default:
		return nil
	}
	if _, ok := a.store.board(ws, base); ok {
		return nil
	}
	if w := a.links.of(base); w != nil && w.status().Workspace == ws {
		return w
	}
	return nil
}

func (a *app) linkOfCard(ws, card string) *watched {
	w, _ := a.watchedCard(ws, card)
	return w
}

func (a *app) watchedCard(ws, card string) (*watched, *app) {
	if a.guest != nil || a.links == nil {
		return nil, nil
	}
	if _, ok := a.store.card(ws, card); ok {
		return nil, nil
	}
	for _, w := range a.links.in(ws) {
		if v := w.viewer(); v != nil {
			if _, ok := v.store.card(ws, card); ok {
				return w, v
			}
		}
	}
	return nil, nil
}

func (a *app) viewerOf(ws, page string) *app {
	if w := a.linkOf(ws, page); w != nil {
		return w.viewer()
	}
	return nil
}

func (a *app) watchedTree(ws, id string, w *watched, v *app, draw func() sdui.Node) (n sdui.Node) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "factory: draw %s of a shared board: %v\n", id, r)
			n = sdui.Empty(textCannotShow)
		}
	}()
	st := w.status()
	status, line := a.watcherStatus(st)
	if v == nil || status == statusRemoved {
		return a.linkedView(ws, id, st)
	}
	kind, _ := pageOf(id)
	if !slices.Contains(watchedKinds, kind) {
		return sdui.Empty(textGone)
	}
	tree, ok := prune(draw())
	if !ok {
		return sdui.Empty(textCannotShow)
	}
	if status == "" {
		return withStatus(tree, id, nil)
	}
	return withStatus(tree, id, &line)
}

func (a *app) watchedPeople(ws string, b Board) []sdui.Item {
	items := []sdui.Item{{ID: "people", Label: "People", Section: true, Cells: []sdui.ItemCell{{Text: "Access"}, {Text: "Current cards"}}, Grid: &sdui.ItemGrid{Label: "People"}}}
	add := func(p boardwire.Person, now ...sdui.GridNow) {
		name := a.guest.nameOf(p.ID)
		if p.ID == a.guest.me {
			name += " (you)"
		}
		item := personRow(rowPerson+p.ID, name, accessWord(p.Level), now...)
		item.Avatar = avatarOf(p.Name, p.Colour)
		items = append(items, item)
	}
	var waits []sdui.GridNow
	if n := a.boardNeeds(ws, a.store.cards(ws, b.ID), b.ID); n > 0 {
		waits = append(waits, sdui.GridNow{Text: countNoun(n, "card") + " to decide", Tone: "neutral"})
	}
	owner := a.guest.owner
	owner.Level = boardwire.LevelOwner
	add(owner, waits...)
	for _, p := range a.guest.people {
		if p.ID != owner.ID && !p.Removed {
			add(p)
		}
	}
	return items
}

func hostOf(server string) string {
	u, err := url.Parse(server)
	if err != nil || u.Host == "" {
		return server
	}
	return u.Host
}

func (a *app) watchedAct(ctx context.Context, ev pluginsdk.UIEvent, id string, mac bool) (any, error) {
	kind, _ := pageOf(id)
	switch {
	case ev.Action == sdui.OnSelect:
		return nil, nil
	case !slices.Contains(watchedActions, ev.Action):
		return nil, errWatchOnly
	case ev.Action == actionOpen && kind == kindHowto:
		return nil, nil
	case ev.Action == actionKey:
		combo, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if !watchedKey(kind, combo) {
			return nil, nil
		}
	}
	return a.act(ctx, ev, id, mac)
}

// watchedPress says whether a reader of a shared board may do this on a live page.
func watchedPress(kind string, ev pluginsdk.UIEvent) bool {
	if ev.Action != actionKey {
		return slices.Contains(watchedActions, ev.Action)
	}
	combo, _ := stringValue(ev.Value)
	return watchedKey(kind, combo)
}

// watchedOn keeps the actions that only move the client, and the events that a reader may send.
func watchedOn(on map[string]sdui.Action) map[string]sdui.Action {
	moves := []string{sdui.DoPush, sdui.DoReplace, sdui.DoPresent, sdui.DoPop, sdui.DoSet, sdui.DoToggle, sdui.DoCopy}
	kept := maps.Clone(on)
	maps.DeleteFunc(kept, func(_ string, act sdui.Action) bool {
		return !slices.Contains(moves, act.Do) && !(act.Do == sdui.DoEvent && slices.Contains(watchedActions, act.Action))
	})
	return kept
}

func watchedKey(kind, combo string) bool {
	return slices.Contains(watchedKeys, combo) || slices.Contains(watchedMoves[kind], combo)
}

func watchedEntries(kind string, entries []sdui.KeyEntry) ([]sdui.KeyEntry, string) {
	kept := make([]pageAction, 0, len(entries))
	for _, e := range entries {
		if combos := slices.DeleteFunc(slices.Clone(e.Keys), func(k string) bool { return !watchedKey(kind, k) }); len(combos) > 0 {
			kept = append(kept, press(e.Label, combos...))
		}
	}
	return keyEntries(kept), actionHints(kept)
}

func prune(n sdui.Node) (sdui.Node, bool) {
	n.On = watchedOn(n.On)
	action, _ := n.Props["action"].(string)
	allowed := action == "" || slices.Contains(watchedActions, action)
	props := make(map[string]any, len(n.Props))
	for k, v := range n.Props {
		props[k] = v
	}
	n.Props = props
	if n.Fallback != nil {
		if fb, ok := prune(*n.Fallback); ok {
			n.Fallback = &fb
		} else {
			n.Fallback = nil
		}
	}
	switch {
	case slices.Contains(plainNodes, n.Type):
		return n, true
	case slices.Contains(pickedNodes, n.Type):
		return prunePicked(n, action, allowed)
	case !slices.Contains(groupNodes, n.Type):
		return n, false
	}
	return pruneGroup(n, allowed)
}

func prunePicked(n sdui.Node, action string, allowed bool) (sdui.Node, bool) {
	switch n.Type {
	case "list":
		items, _ := n.Props["items"].([]sdui.Item)
		still := !allowed || action == "" && len(n.On) == 0
		kept := make([]sdui.Item, 0, len(items))
		for _, it := range items {
			it.Menu, it.Shortcut = nil, ""
			switch {
			case !still || it.Section:
			case it.Grid == nil:
				it.Disabled, it.Strong = true, it.Strong || !it.Disabled
			case it.Grid.Column == 2:
				continue
			case !it.Grid.Still:
				grid := *it.Grid
				grid.Plain = true
				if grid.Change != "" {
					grid.Change = textReadOnly
				}
				it.Grid = &grid
			}
			kept = append(kept, it)
		}
		n.Props["items"] = kept
		if still {
			delete(n.Props, "action")
		}
		return n, len(kept) > 0
	case "button":
		return n, allowed && (action != "" || len(n.On) > 0 || len(n.Children) > 0)
	case "graph":
		return readOnlyRoute(n), true
	case "tabs", "select":
		return n, allowed && action != ""
	}
	if !allowed {
		delete(n.Props, "action")
	}
	return n, true
}

func readOnlyRoute(n sdui.Node) sdui.Node {
	n.Props["static"] = true
	nodes, _ := n.Props["nodes"].([]sdui.GraphNode)
	kept := slices.Clone(nodes)
	for i, step := range kept {
		if step.Pick != nil {
			pick := *step.Pick
			pick.Open = ""
			kept[i].Pick = &pick
		}
	}
	n.Props["nodes"] = kept
	children := make([]sdui.Node, 0, len(n.Children))
	for _, c := range n.Children {
		if child, ok := prune(c); ok {
			children = append(children, child)
		}
	}
	n.Children = children
	return n
}

func pruneGroup(n sdui.Node, allowed bool) (sdui.Node, bool) {
	children := make([]sdui.Node, 0, len(n.Children))
	full := false
	for _, c := range n.Children {
		if kept, ok := prune(c); ok {
			children = append(children, kept)
			full = full || c.Type != "divider" && c.Type != "spacer"
		}
	}
	n.Children = children
	switch n.Type {
	case "header":
		if pick, ok := n.Props["pick"].(sdui.HeaderPick); ok {
			looks := slices.DeleteFunc(slices.Clone(pick.Entries), func(e sdui.KeyEntry) bool { return slices.Contains(e.Keys, keyReturn) })
			pick.Entries, pick.Hints = watchedEntries(kindHowto, looks)
			n.Props["pick"] = pick
		}
		return n, true
	case "keys":
		keys, _ := n.Props["keys"].([]string)
		kind, _ := pageOf(n.ID)
		n.Props["keys"] = slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return !watchedKey(kind, k) })
		entries, _ := n.Props["entries"].([]sdui.KeyEntry)
		n.Props["entries"], n.Props["hints"] = watchedEntries(kind, entries)
		return n, allowed && full
	case "split":
		if len(children) == 1 {
			return children[0], true
		}
	}
	if !allowed {
		delete(n.Props, "action")
	}
	return n, full
}
