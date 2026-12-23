package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/agents/internal/news"
	"clubmate/plugins/internal/agentsapi"
)

const (
	cronSection     = "cron"
	cronSidebarSlot = "cron.sidebar"
	corePlugin      = "core"
	stuckPage       = "needs"
	awayActMe       = "away"
)

var (
	errAwayGone  = errors.New("this row is no longer on the page")
	errAwayWaits = errors.New("nothing waits for you now")
)

type awayUI struct {
	pick  string
	folds map[string]bool
}

type awayEntry struct {
	Words  string `json:"words"`
	Broken bool   `json:"broken,omitempty"`
}

type phoneTarget struct {
	Session   string `json:"session,omitempty"`
	Run       string `json:"run,omitempty"`
	Section   string `json:"section,omitempty"`
	Page      string `json:"page,omitempty"`
	Inbox     bool   `json:"inbox,omitempty"`
	Workspace string `json:"workspace,omitempty"`
}

func phoneOpens(to phoneTarget) any {
	return map[string]any{"open": to}
}

func (p *workspaceUI) awayFor(phone bool) *awayUI {
	if phone {
		return &p.awayPhone
	}
	return &p.away
}

func (a *app) newsView(workspace string) *news.View {
	if a.news == nil {
		return &news.View{}
	}
	return a.news.Store.View(workspace)
}

func (a *app) awayPageOf(workspace string, phone bool, back string, infos []sessionInfo) awayPage {
	view := a.newsView(workspace)
	waits := waitingEntries(infos)
	page := awayPage{View: view, Phone: phone, Now: time.Now(), Waits: len(waits), Others: a.awayOthers(workspace), Back: back != "", Factory: slices.Contains(view.Homes, agentsapi.HomeFactory)}
	if len(waits) > 0 {
		page.First = waits[0].Label
	}
	p := a.workspaceState(workspace)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	st := p.awayFor(phone)
	page.Pick, page.Folds = st.pick, maps.Clone(st.folds)
	return page
}

func waitingEntries(infos []sessionInfo) []inboxEntry {
	var out []inboxEntry
	for _, info := range infos {
		if info.InboxKey == "" || info.inbox.Open {
			continue
		}
		entry := info.inbox
		entry.Label = cmp.Or(entry.Label, texts.FirstLine(info.Title), newSessionLabel)
		out = append(out, entry)
	}
	slices.SortFunc(out, func(x, y inboxEntry) int { return strings.Compare(x.Key, y.Key) })
	return out
}

func (a *app) awayOthers(workspace string) []awayOther {
	if a.news == nil {
		return nil
	}
	var out []awayOther
	names, _ := a.news.Spaces()
	for id, name := range names {
		if id == workspace || a.goneWorkspace(id) {
			continue
		}
		if words := a.news.Store.View(id).Own.Words(); words != "" {
			out = append(out, awayOther{Workspace: id, Name: name, Words: words})
		}
	}
	slices.SortFunc(out, func(x, y awayOther) int {
		return cmp.Or(strings.Compare(x.Name, y.Name), strings.Compare(x.Workspace, y.Workspace))
	})
	return out
}

func (a *app) awayEntry(workspace string) *awayEntry {
	part := a.newsView(workspace).Away
	if part.Empty() {
		return nil
	}
	return &awayEntry{Words: part.Words(), Broken: len(part.Broken) > 0}
}

func (a *app) phoneAwayEntries() map[string]*awayEntry {
	out := map[string]*awayEntry{}
	if a.news == nil {
		return out
	}
	names, home := a.news.Spaces()
	own := false
	for id := range names {
		if a.goneWorkspace(id) || a.news.Store.View(id).Own.Empty() {
			continue
		}
		own = true
		out[id] = a.awayEntry(id)
	}
	if entry := a.awayEntry(home); !own && home != "" && entry != nil {
		out[home] = entry
	}
	return out
}

func awayUser(ev pluginsdk.UIEvent) bool {
	return !ev.Agent && ev.Caller == "" && (ev.Via == "" || ev.Via == corePlugin || ev.Via == remotePlugin)
}

func (a *app) awayEvent(ctx context.Context, ev pluginsdk.UIEvent, phone bool) (any, error) {
	if !awayUser(ev) {
		return nil, errUserAction
	}
	ws := ev.WorkspaceID
	defer a.kick(ws)
	switch ev.Action {
	case actAwayMark:
		return nil, a.markAway(ctx, ws, ev.NodeID)
	case actAwayMe:
		on := ev.NodeID == awayLeaveNode
		return nil, a.host.RunCommand(ctx, cmdid.FactoryAwayAct, ws, agentsapi.AwayAct{Act: awayActMe, On: &on}, nil)
	case actAwayWaits:
		return a.openWaits(ctx, ws, phone)
	}
	page := a.awayPageOf(ws, phone, "", nil)
	items := page.items()
	switch ev.Action {
	case actAwayOpen:
		return a.awayGo(ctx, ws, page, items, strings.TrimPrefix(ev.NodeID, awayOpenID))
	case actAwayAct:
		return nil, a.awayAct(ctx, ws, page.View, ev.NodeID)
	case actAwayKey:
		var combo string
		if err := json.Unmarshal(ev.Value, &combo); err != nil {
			return nil, fmt.Errorf("%s value: %w", ev.Action, err)
		}
		return a.awayPress(ctx, ws, page, items, combo)
	case actSelect, actExpand, actCollapse:
		id, err := treeItemID(ev)
		if err != nil {
			return nil, err
		}
		if ev.Action == actSelect {
			return a.awaySelect(ctx, ws, page, items, id)
		}
		a.pickAway(ws, phone, id)
		a.foldAway(ws, phone, page.foldKey(id), ev.Action == actExpand)
		return nil, nil
	}
	return nil, fmt.Errorf("%w: %s", errUnknownAction, ev.Action)
}

func (p awayPage) foldKey(id string) string {
	if slices.ContainsFunc(p.View.Items(), func(it news.Item) bool { return it.ID == id }) {
		return foldRow + id
	}
	return id
}

func (a *app) pickAway(workspace string, phone bool, id string) {
	p := a.workspaceState(workspace)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	p.awayFor(phone).pick = id
}

func (a *app) foldAway(workspace string, phone bool, key string, open bool) {
	p := a.workspaceState(workspace)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	st := p.awayFor(phone)
	if st.folds == nil {
		st.folds = map[string]bool{}
	}
	st.folds[key] = open
}

func (a *app) awaySelect(ctx context.Context, ws string, page awayPage, items []sdui.TreeItem, id string) (any, error) {
	if id == awayQuietID {
		return nil, nil
	}
	if strings.HasPrefix(id, awayActID) {
		return nil, a.awayAct(ctx, ws, page.View, id)
	}
	if row, ok := strings.CutPrefix(id, awayOpenID); ok {
		return a.awayOpenRow(ctx, ws, page, row)
	}
	item, ok := awayItem(items, id)
	if !ok {
		return nil, errAwayGone
	}
	if !page.hasBar() || item.HasChildren || page.picked(items) == id {
		return a.awayGo(ctx, ws, page, items, id)
	}
	a.pickAway(ws, page.Phone, id)
	return nil, nil
}

func (a *app) awayGo(ctx context.Context, ws string, page awayPage, items []sdui.TreeItem, id string) (any, error) {
	item, ok := awayItem(items, id)
	if !ok {
		return nil, errAwayGone
	}
	a.pickAway(ws, page.Phone, id)
	if item.HasChildren {
		a.foldAway(ws, page.Phone, page.foldKey(id), !item.Expanded)
		return nil, nil
	}
	if other, ok := strings.CutPrefix(id, awayOtherID); ok {
		return a.awayElsewhere(ctx, other, page.Phone)
	}
	if id == awayStuckID {
		to := cmp.Or(page.View.StuckPage, stuckPage)
		if page.Phone {
			return phoneOpens(phoneTarget{Section: factorySection, Page: to}), nil
		}
		return nil, a.host.RunCommand(ctx, cmdid.FactoryReveal, ws, map[string]string{"page": to}, nil)
	}
	return a.awayOpenRow(ctx, ws, page, id)
}

func (a *app) awayPress(ctx context.Context, ws string, page awayPage, items []sdui.TreeItem, combo string) (any, error) {
	stops := awayStops(items)
	if len(stops) == 0 {
		return nil, nil
	}
	pick := page.picked(items)
	at := slices.Index(stops, pick)
	switch combo {
	case "up", "k":
		a.pickAway(ws, false, stops[max(at-1, 0)])
	case "down", "j":
		a.pickAway(ws, false, stops[min(at+1, len(stops)-1)])
	case "return":
		if at >= 0 {
			return a.awayGo(ctx, ws, page, items, pick)
		}
	case "right", "left":
		item, ok := awayItem(items, pick)
		if !ok {
			return nil, nil
		}
		if open := combo == "right"; item.HasChildren && item.Expanded != open {
			a.foldAway(ws, false, page.foldKey(pick), open)
			return nil, nil
		}
		if up := awayParent(items, pick); combo == "left" && slices.Contains(stops, up) {
			a.pickAway(ws, false, up)
		}
	}
	return nil, nil
}

func (a *app) awayAct(ctx context.Context, ws string, view *news.View, node string) error {
	act, rev, row, ok := parseAwayAct(node)
	if !ok {
		return fmt.Errorf("%w: %s", errUnknownAction, node)
	}
	i := slices.IndexFunc(view.Items(), func(it news.Item) bool { return it.ID == row })
	if i < 0 {
		return errAwayGone
	}
	return a.host.RunCommand(ctx, cmdid.FactoryAwayAct, ws, agentsapi.AwayAct{Card: view.Items()[i].Open.Ref, Act: act, Rev: rev}, nil)
}

func (a *app) markAway(ctx context.Context, ws, node string) error {
	seq, homes, app, ok := parseAwayMark(node)
	if !ok || a.news == nil {
		return fmt.Errorf("%w: %s", errUnknownAction, node)
	}
	if err := a.news.Store.Read(ctx, ws, seq, homes); err != nil {
		return err
	}
	if err := a.news.Store.Read(ctx, news.AppKey, app, []string{news.HomeOwn}); err != nil {
		return err
	}
	a.news.Untold(ws)
	a.newsChanged(ctx, map[string]bool{ws: true, news.AppKey: true})
	return nil
}

func (a *app) awayOpenRow(ctx context.Context, ws string, page awayPage, id string) (any, error) {
	all := page.View.Items()
	i := slices.IndexFunc(all, func(it news.Item) bool { return it.ID == id })
	if i < 0 {
		return nil, errAwayGone
	}
	it := all[i]
	if page.Phone {
		return phoneRow(it), nil
	}
	switch it.Open.Kind {
	case news.OpenCard:
		return nil, a.revealCard(ctx, ws, it.Open.Ref)
	case news.OpenRun:
		return nil, a.showRun(ctx, ws, it.Open.Ref)
	case news.OpenCron:
		return nil, a.host.FocusNode(ctx, ws, cronSection, cronSidebarSlot, it.Open.Ref)
	case news.OpenDiff:
		return nil, a.host.RunCommand(ctx, cmdid.EditorNvimReview, ws, map[string]string{"cwd": it.Repo, "base": it.Commit + "^", "head": it.Commit}, nil)
	case news.OpenReport:
		if it.Open.Workspace != ws {
			if err := a.host.OpenWorkspace(ctx, it.Open.Workspace); err != nil {
				return nil, err
			}
		}
		return nil, a.revealAway(ctx, it.Open.Workspace, it.Open.Ref)
	}
	return nil, a.revealAway(ctx, ws, it.Open.Ref)
}

func (a *app) revealAway(ctx context.Context, ws, sid string) error {
	if _, err := a.lookup(ws, sid); err != nil {
		return err
	}
	return a.reveal(ctx, ws, sid)
}

func phoneRow(it news.Item) any {
	switch it.Open.Kind {
	case news.OpenCard:
		return phoneOpens(phoneTarget{Section: factorySection, Page: "card:" + it.Open.Ref})
	case news.OpenRun:
		return phoneOpens(phoneTarget{Run: it.Open.Ref})
	case news.OpenCron:
		return phoneOpens(phoneTarget{Section: cronSection, Page: it.Open.Ref})
	}
	if it.Open.Ref == "" {
		return nil
	}
	return phoneOpens(phoneTarget{Session: it.Open.Ref, Workspace: it.Open.Workspace})
}

func (a *app) awayElsewhere(ctx context.Context, workspace string, phone bool) (any, error) {
	if phone {
		return phoneOpens(phoneTarget{Section: awaySection, Workspace: workspace}), nil
	}
	if err := a.host.OpenWorkspace(ctx, workspace); err != nil {
		return nil, err
	}
	return nil, a.open(ctx, workspace, awayPageID)
}

func (a *app) openWaits(ctx context.Context, ws string, phone bool) (any, error) {
	if phone {
		return phoneOpens(phoneTarget{Inbox: true}), nil
	}
	waits := waitingEntries(a.infos(ws))
	if len(waits) == 0 {
		return nil, errAwayWaits
	}
	first := waits[0]
	switch {
	case first.Card:
		if page := a.cardNeeds.settings(ws, first.ID); page != "" {
			return map[string]any{"open": map[string]string{"settings": page}}, nil
		}
		return nil, a.revealCard(ctx, ws, first.ID)
	case first.Gate:
		return nil, a.open(ctx, ws, gatePrefix+first.ID)
	case first.Run:
		return nil, a.showRun(ctx, ws, first.ID)
	}
	return nil, a.reveal(ctx, ws, cmp.Or(first.Target, first.ID))
}

func (a *app) awayOpenCommand(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if cmd.Agent || cmd.Caller != "" || cmd.Via != "" && cmd.Via != corePlugin && cmd.Via != factoryPlugin {
		return nil, errUserAction
	}
	return nil, a.open(ctx, cmd.WorkspaceID, awayPageID)
}
