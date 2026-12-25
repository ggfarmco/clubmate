package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	maxNumbered = 9
	previousKey = "previous/"
	askLeftKey  = "askleft/"

	actJump  = "jump"
	actLast  = "last"
	actNeeds = "needs"
)

var (
	errNoPrevious = errors.New("no previous session")
	errNoNeeds    = errors.New("nothing needs you")
)

type jumpArgs struct {
	N int `json:"n"`
}

func numberable(row sessionRow) bool {
	return row.Nest == nil && row.Rec.Run == nil && !row.Rec.isAside() && !row.Rec.restricted()
}

func numberedSet(roots []sessionRow) map[string]bool {
	set := map[string]bool{}
	for _, row := range roots {
		if numberable(row) {
			set[row.Rec.ID] = true
		}
	}
	return set
}

func numberRows(items []sdui.TreeItem, numbered map[string]bool) {
	n := 0
	runs := map[string]bool{}
	var walk func([]sdui.TreeItem)
	walk = func(items []sdui.TreeItem) {
		for i := range items {
			if n == maxNumbered {
				return
			}
			switch id := items[i].ID; {
			case strings.HasPrefix(id, groupPrefix):
				walk(items[i].Children)
			case strings.HasPrefix(id, runPrefix) && items[i].Open == openRun:
				if run := runOf(id); !runs[run] {
					runs[run] = true
					n++
					items[i].Number = n
				}
			case numbered[id]:
				n++
				items[i].Number = n
			}
		}
	}
	walk(items)
}

type listSent struct {
	tree       string
	items      []sdui.TreeItem
	selected   string
	selectedIn string
}

func (p *workspaceUI) sentSidebar() []byte {
	p.render.Lock()
	defer p.render.Unlock()
	return p.sent[sidebarSlot]
}

func sentTree(sidebar []byte) (listSent, bool) {
	var root sdui.Node
	if json.Unmarshal(sidebar, &root) != nil {
		return listSent{}, false
	}
	tree, ok := findTree(root)
	if !ok {
		return listSent{}, false
	}
	raw, err := json.Marshal(tree.Props["items"])
	if err != nil {
		return listSent{}, false
	}
	sent := listSent{tree: tree.ID}
	if json.Unmarshal(raw, &sent.items) != nil {
		return listSent{}, false
	}
	sent.selected, _ = tree.Props["selected"].(string)
	sent.selectedIn, _ = tree.Props["selectedIn"].(string)
	return sent, true
}

func numberedRow(items []sdui.TreeItem, n int) string {
	for _, item := range items {
		if item.Number == n {
			return item.ID
		}
		if strings.HasPrefix(item.ID, groupPrefix) {
			if id := numberedRow(item.Children, n); id != "" {
				return id
			}
		}
	}
	return ""
}

func needsOrder(infos []sessionInfo) []int {
	var order []int
	for i, info := range infos {
		if info.NeedsYou && !info.Hidden && (info.Kind == "" || info.Kind == kindRun || info.Kind == kindCard) && !info.underCard {
			order = append(order, i)
		}
	}
	since := func(i int) time.Time {
		if t := infos[i].NeedsYouSince; t != nil {
			return *t
		}
		return time.Time{}
	}
	slices.SortStableFunc(order, func(x, y int) int {
		return cmp.Or(compareSince(since(x), since(y)), cmp.Compare(infos[x].ID, infos[y].ID))
	})
	return order
}

func setNeedsRanks(infos []sessionInfo) {
	for rank, i := range needsOrder(infos) {
		infos[i].NeedsRank = rank + 1
	}
}

func needsIDs(infos []sessionInfo) []string {
	order := needsOrder(infos)
	ids := make([]string, 0, len(order))
	for _, i := range order {
		id := infos[i].ID
		if infos[i].Kind == kindRun {
			id = runPrefix + id
		}
		ids = append(ids, id)
	}
	return ids
}

func stepNeeds(ids []string, selected string, by int) string {
	if len(ids) == 0 || by == 0 {
		return ""
	}
	at := slices.Index(ids, selected)
	if at < 0 {
		if by > 0 {
			return ids[0]
		}
		return ids[len(ids)-1]
	}
	return ids[((at+by)%len(ids)+len(ids))%len(ids)]
}

type navTarget struct {
	Session string `json:"session"`
	Page    string `json:"page,omitempty"`
	Card    string `json:"card,omitempty"`
	Board   string `json:"board,omitempty"`

	Settings string `json:"settings,omitempty"`
}

type settingsJump struct {
	from  string
	entry string
}

func targetOf(id string) navTarget {
	if pageID(id) {
		return navTarget{Page: id}
	}
	return navTarget{Session: id}
}

func (a *app) jumpCommand(ctx context.Context, cmd pluginsdk.CommandRun, args jumpArgs) (any, error) {
	if a.bySession(cmd) {
		return nil, errUserAction
	}
	return a.jump(cmd.WorkspaceID, args.N), nil
}

func (a *app) selectCommand(ctx context.Context, cmd pluginsdk.CommandRun, args sessionArgs) (any, error) {
	if a.bySession(cmd) {
		return nil, errUserAction
	}
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	if err := a.openSession(ctx, cmd.WorkspaceID, s.snapshot().ID); err != nil {
		return nil, err
	}
	return nil, a.render(ctx, cmd.WorkspaceID)
}

func (a *app) lastCommand(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if a.bySession(cmd) {
		return nil, errUserAction
	}
	return a.last(ctx, cmd.WorkspaceID)
}

func (a *app) needsCommand(ctx context.Context, cmd pluginsdk.CommandRun, args stepArgs) (any, error) {
	if a.bySession(cmd) {
		return nil, errUserAction
	}
	return a.nextNeeds(cmd.WorkspaceID, args.By)
}

func (a *app) jumpEvent(ctx context.Context, ev pluginsdk.UIEvent) (any, error) {
	var n float64
	if ev.Action != actLast && json.Unmarshal(ev.Value, &n) != nil {
		return nil, nil
	}
	switch ev.Action {
	case actJump:
		return a.jump(ev.WorkspaceID, int(n)), nil
	case actNeeds:
		return a.nextNeeds(ev.WorkspaceID, int(n))
	}
	return a.last(ctx, ev.WorkspaceID)
}

func (a *app) jump(workspaceID string, n int) navTarget {
	sent, ok := sentTree(a.workspaceState(workspaceID).sentSidebar())
	if !ok || n < 1 || n > maxNumbered {
		return navTarget{}
	}
	return targetOf(numberedRow(onScreen(sent.items), n))
}

func (a *app) nextNeeds(workspaceID string, by int) (navTarget, error) {
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	selected := p.selected
	a.uiMu.Unlock()
	infos := a.infos(workspaceID)
	from := cmp.Or(a.keysSession(workspaceID), a.keysRun(workspaceID), a.shownCardEntry(workspaceID, infos), selected)
	at := from
	if i := slices.IndexFunc(infos, func(info sessionInfo) bool { return from != "" && info.talkSession() == from }); i >= 0 {
		at = infos[i].ID
	}
	a.uiMu.Lock()
	if p.pageJump.entry != "" && p.pageJump.from == from {
		at = p.pageJump.entry
	}
	a.uiMu.Unlock()
	next := stepNeeds(needsIDs(infos), at, by)
	if next == "" {
		return navTarget{}, errNoNeeds
	}
	page := a.cardNeeds.settings(workspaceID, next)
	a.uiMu.Lock()
	p.pageJump = settingsJump{}
	if page != "" {
		p.pageJump = settingsJump{from: from, entry: next}
	}
	a.uiMu.Unlock()
	if page != "" {
		return navTarget{Settings: page}, nil
	}
	if i := slices.IndexFunc(infos, func(info sessionInfo) bool { return info.Kind == kindCard && info.ID == next }); i >= 0 {
		if talk := infos[i].talkSession(); talk != "" {
			return targetOf(talk), nil
		}
		return navTarget{Card: infos[i].Card.ID, Board: infos[i].Card.Board}, nil
	}
	return targetOf(next), nil
}

func (u *uiState) shownCardEntry(workspaceID string, infos []sessionInfo) string {
	card, _ := cardOnScreen(u.shownScreen(workspaceID))
	if card == "" {
		return ""
	}
	i := slices.IndexFunc(infos, func(info sessionInfo) bool { return info.Kind == kindCard && info.Card != nil && info.Card.ID == card })
	if i < 0 {
		return ""
	}
	return infos[i].ID
}

func (a *app) last(ctx context.Context, workspaceID string) (navTarget, error) {
	prev, err := a.previous(ctx, workspaceID)
	if err != nil {
		return navTarget{}, err
	}
	if !a.reachable(ctx, workspaceID, prev) {
		return navTarget{}, errNoPrevious
	}
	return targetOf(prev), nil
}

func (a *app) reachable(ctx context.Context, workspaceID, id string) bool {
	if id == "" {
		return false
	}
	if pageID(id) {
		return !a.deadPage(ctx, workspaceID, id)
	}
	s := a.session(id)
	if s == nil {
		return false
	}
	rec := s.snapshot()
	return rec.Workspace == workspaceID && !rec.closed()
}

func (a *app) previous(ctx context.Context, workspaceID string) (string, error) {
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	loaded, prev := p.prevSet, p.previous
	a.uiMu.Unlock()
	if loaded {
		return prev, nil
	}
	if _, err := a.saved().Get(ctx, previousKey+workspaceID, &prev); err != nil {
		return "", err
	}
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	if !p.prevSet {
		p.previous, p.prevSet = prev, true
	}
	return p.previous, nil
}

func (a *app) remember(ctx context.Context, workspaceID, sid string) error {
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	restored, old := p.restored, p.selected
	a.uiMu.Unlock()
	if !restored {
		if _, err := a.saved().Get(ctx, selectedKey+workspaceID, &old); err != nil {
			return err
		}
	}
	if old == "" || old == sid {
		return nil
	}
	a.uiMu.Lock()
	p.previous, p.prevSet = old, true
	a.uiMu.Unlock()
	return a.saved().Set(previousKey+workspaceID, old)
}

func listShows(sidebar []byte, id string) bool {
	sent, ok := sentTree(sidebar)
	return ok && sent.tree == sessionsTree && showsRow(onScreen(sent.items), id)
}

func (a *app) openSession(ctx context.Context, workspaceID, id string) error {
	if err := a.selectSession(ctx, workspaceID, id); err != nil {
		return err
	}
	return a.unfoldOver(ctx, workspaceID, id)
}

func (a *app) unfoldOver(ctx context.Context, workspaceID, id string) error {
	p := a.workspaceState(workspaceID)
	if listShows(p.sentSidebar(), askOwner(id)) {
		return nil
	}
	if err := a.restoreCollapsed(ctx, workspaceID); err != nil {
		return err
	}
	runs := a.graphs.Runs(workspaceID)
	recs := a.refs(workspaceID)
	index := a.closedIndex(workspaceID, recs, runs)
	l := a.infosOf(workspaceID, recs, index.skipQuiet())
	facts := foldFactsOf(l, runRows(runs, stepInfos(runs, l)), macIndexOf(recs, index, runs))
	a.uiMu.Lock()
	open := unfolds(facts.over(askOwner(id)), p.collapsed)
	a.uiMu.Unlock()
	return a.setCollapsed(ctx, workspaceID, open)
}

func (a *app) showNew(ctx context.Context, workspaceID, id string) error {
	if err := a.selectSession(ctx, workspaceID, id); err != nil {
		return err
	}
	if err := a.restoreCollapsed(ctx, workspaceID); err != nil {
		return err
	}
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	lists := closedLists(p.collapsed, "")
	a.uiMu.Unlock()
	return a.setCollapsed(ctx, workspaceID, lists)
}

func (a *app) open(ctx context.Context, workspaceID, id string) error {
	if !pageID(id) {
		return a.reveal(ctx, workspaceID, id, a.openSession)
	}
	if pluginsdk.ViewerFrom(ctx) != "" {
		return nil
	}
	a.setSection(workspaceID, sectionID)
	if err := a.selectPage(ctx, workspaceID, id); err != nil {
		return err
	}
	a.kick(workspaceID)
	return a.host.Focus(ctx, workspaceID, sectionID, pageViewSlot(id))
}
