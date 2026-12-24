package main

import (
	"context"
	"fmt"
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

	watchedTeamLine = "⇧W workflow · ⇧J journal · Esc board"
)

var (
	watchedKinds   = []string{kindBoard, kindCard, kindGate, kindTeam, kindHowto, kindJournal}
	watchedActions = []string{actionOpen, actionBack, actionView, actionOpenCard, actionOpenDoc, actionEntry, actionJournalAgent, actionJournalCard, actionJournalKind, actionKey, actionDecided, actionMoreRows, actionShowThread}
	watchedKeys    = []string{"f", keyOpenDoc, "i", "esc", "cmd+[", "shift+b", "shift+t", "shift+w", "shift+j"}
	watchedHints   = []string{
		"j k h l move", "↩ open", "I needs you", "j/k card", "h/l column", "I Needs you", "⇧W workflow", "⇧T team", "⇧J journal",
		"F moves only", "Esc back", "V open document", "V open the first document", "F show posts", "F hide posts", "H history",
		"↩ open the card", "Esc board", stepKeys, "⇧Z full screen", "↩ open a card of the queue", "J K row", "↩ open the row", "j k row", "↩ open it",
	}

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
	case kindBoard, kindTeam, kindHowto, kindJournal:
	case kindCard:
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

func (a *app) watchedTree(ctx context.Context, ws, id string, w *watched, mac bool) (n sdui.Node) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "factory: draw %s of a shared board: %v\n", id, r)
			n = sdui.Empty(textCannotShow)
		}
	}()
	st, v := w.status(), w.viewer()
	status, line := a.watcherStatus(st)
	if v == nil || status == statusRemoved {
		return a.linkedView(ws, id, st)
	}
	kind, _ := pageOf(id)
	if !slices.Contains(watchedKinds, kind) {
		return sdui.Empty(textGone)
	}
	tree, ok := prune(v.pageTreeFor(ctx, ws, id, mac))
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

func watchedKey(kind, combo string) bool {
	return slices.Contains(watchedKeys, combo) || kind == kindCard && slices.Contains(cardRowKeys, combo)
}

func watchedLine(line string) string {
	parts := slices.DeleteFunc(strings.Split(line, keySeparator), func(p string) bool { return !slices.Contains(watchedHints, p) })
	return strings.Join(parts, keySeparator)
}

func prune(n sdui.Node) (sdui.Node, bool) {
	n.On, n.Bind = nil, nil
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
		still := !allowed || action == ""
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
		return n, allowed && action != ""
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
			n.Props["pick"] = pickLine(strings.TrimSuffix(pick.Node, routeSuffix), false)
		}
		return n, true
	case "keys":
		keys, _ := n.Props["keys"].([]string)
		kind, _ := pageOf(n.ID)
		n.Props["keys"] = slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return !watchedKey(kind, k) })
		hints, _ := n.Props["hints"].(string)
		n.Props["hints"] = watchedLine(hints)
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
