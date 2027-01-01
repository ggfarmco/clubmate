package main

import (
	"cmp"
	"context"

	"errors"
	"fmt"

	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/news"
	"clubmate/plugins/internal/automation"
	"clubmate/plugins/internal/editorcall"
)

const (
	cronSection = "cron"
	corePlugin  = "core"
	stuckPage   = "needs"
)

var (
	errAwayGone = errors.New("this row is no longer on the page")
)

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

func markAway(ctx context.Context, wire *newsWire, ws, node string) error {
	seq, homes, app, ok := parseAwayMark(node)
	if !ok || wire == nil {
		return fmt.Errorf("%w: %s", errUnknownAction, node)
	}
	if err := wire.Store.Read(ctx, ws, seq, homes); err != nil {
		return err
	}
	if err := wire.Store.Read(ctx, news.AppKey, app, []string{news.HomeOwn}); err != nil {
		return err
	}
	wire.Untold(ws)
	return nil
}

func (a *app) awayOpenCommand(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if cmd.Agent || cmd.Caller != "" || cmd.Via != "" && cmd.Via != corePlugin {
		return nil, errUserAction
	}
	return nil, a.host.ShowPlace(ctx, cmd.WorkspaceID, routeAwayPage, nil)
}

func (p agentPages) awayData(workspace string, phone bool, back string, infos []sessionInfo) awayPage {
	a := p.a
	view := a.news.View(workspace)
	names, _ := a.news.Spaces()
	waits := waitingEntries(infos)
	page := awayPage{View: view, Phone: phone, Now: time.Now(), Waits: len(waits), Others: awayOthers(a.news, a.presentSpaces(names), workspace), Back: back != "", Editors: a.editors.State()}
	if len(waits) > 0 {
		page.First = waits[0].Label
	}
	return page
}

func (p agentPages) registerReports(h *pluginsdk.Host) {
	h.Route(routeAwayPage, p.away)
	h.Route(routeTimesPage, p.times)
	h.Route(routeSettings, p.settings)
	for _, name := range []string{actAwayMark, actAwayOpen, actAwayAct, actAwayWaits, actAwayKey, actSelect} {
		h.On(routeAwayPage, name, p.awayPress)
	}
	for _, name := range []string{actTimesPick, actTimesAll, actTimesLongest, actTimesStop} {
		h.On(routeTimesPage, name, p.timesPress)
	}
	for _, name := range []string{agentPickID, agentFixID, actSetupFix, finishID, closeAfterID, handoffLimitID, selfEnabledID, plainID, aheadID, selfResetID, actSlotsOn, actSlotsWait, actSlotSave, actSlotRemove, actSlotRelease} {
		h.On(routeSettings, name, p.settingsPress)
	}
}

func (p agentPages) away(_ context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	ws := r.WorkspaceID
	page := p.awayData(ws, true, "", p.a.infos(ws, false))
	phone := page.phoneView()
	phone.When = &sdui.When{Input: "touch"}
	prefixTouchIDs(&phone)
	page.Phone = false
	page.Pick = r.Params["report"]
	mac := page.macView()
	mac.When = &sdui.When{Input: "pointer"}
	tree := sdui.VStack(mac, phone)
	pageNodes(&tree, func(n *sdui.Node, name string) {
		switch {
		case n.Type == "tree":
			n.On = map[string]sdui.Action{sdui.OnSelect: pageEventAction(actSelect, nil)}
		case name == actAwayMark:
			a := pageEventAction(name, nil)
			a.Offline = sdui.OfflineRead
			n.On = map[string]sdui.Action{sdui.OnTap: a}
		case name == actAwayWaits:
			delete(n.Props, "action")
			event := sdui.OnSelect
			if n.Type == "button" {
				event = sdui.OnTap
			}
			n.On = map[string]sdui.Action{event: sdui.Push(routeInbox, nil, nil)}
		}
	})
	return sdui.Screen{Tree: tree}, nil
}

func (p agentPages) awayPress(ctx context.Context, e pluginsdk.UIEvent) (sdui.Result, error) {
	var res sdui.Result
	if !e.IsPerson() {
		return res, errUserAction
	}
	ws := e.WorkspaceID
	phone := strings.HasPrefix(e.NodeID, "touch/")
	e.NodeID = strings.TrimPrefix(e.NodeID, "touch/")
	page := p.awayData(ws, phone, "", nil)
	page.Pick = e.Params["report"]
	if e.Action == actAwayMark {
		if err := markAway(ctx, p.a.news, ws, e.NodeID); err != nil {
			return res, err
		}
		p.a.newsChanged(ctx, map[string]bool{ws: true, news.AppKey: true})
		return res, nil
	}
	if e.Action == actAwayWaits {
		return pushPage(routeInbox, nil), nil
	}
	id := e.NodeID
	selectRow := func(row string) (sdui.Result, error) {
		res.Nav = &sdui.Nav{Replace: &sdui.NavTarget{Route: routeAwayPage, Params: sdui.Params{"report": row}}}
		return res, nil
	}
	if e.Action == actAwayKey {
		key, err := itemID(e)
		if err != nil {
			return res, err
		}
		items := page.items()
		if key == "return" {
			id = page.picked(items)
		} else {
			move, err := page.presses(items, key)
			if err != nil || move.pick == "" {
				return res, err
			}
			return selectRow(move.pick)
		}
	}
	if e.Action == actSelect {
		var err error
		id, err = itemID(e)
		if err != nil {
			return res, err
		}
	}
	if !phone && e.Action == actSelect && page.hasBar() && page.picked(page.items()) != id {
		if _, ok := page.item(id); ok {
			return selectRow(id)
		}
	}
	if awayQuiet(id) {
		return res, nil
	}
	id = strings.TrimPrefix(id, awayOpenID)
	if strings.HasPrefix(id, awayActID) {
		move, err := page.acts(id)
		if err != nil {
			return res, err
		}
		return res, p.a.host.RunCommand(ctx, cmdid.FactoryAwayAct, ws, *move.act, nil)
	}
	if id == awayStuckID {
		return pushPage("factory.needs", nil), nil
	}
	if other, ok := strings.CutPrefix(id, awayOtherID); ok {
		if other == "" || !slices.ContainsFunc(page.Others, func(row awayOther) bool { return row.Workspace == other }) {
			return res, pluginsdk.ErrGone
		}
		return res, p.a.host.ShowPlace(ctx, other, routeAwayPage, nil)
	}
	it, ok := page.item(strings.TrimPrefix(id, awayOpenID))
	if !ok {
		return res, pluginsdk.ErrGone
	}
	return p.openNews(ctx, e, it)
}

func (p agentPages) openNews(ctx context.Context, e pluginsdk.UIEvent, it news.Item) (sdui.Result, error) {
	var res sdui.Result
	ws := e.WorkspaceID
	switch it.Open.Kind {
	case news.OpenCard:
		return pushPage(cmdid.FactoryCard, sdui.Params{"card": it.Open.Ref}), nil
	case news.OpenRun:
		return pushPage(routeGraphsPage, sdui.Params{"run": it.Open.Ref}), nil
	case news.OpenCron:
		return res, automation.OpenPage(ctx, p.a.host, ws, automation.RouteJob, it.Open.Ref)
	case news.OpenDiff:
		if !e.IsOwnerHere() {
			return res, errUserAction
		}
		if awayOpens(it, p.a.editors.State()) == "" {
			return res, pluginsdk.ErrGone
		}
		return res, editorcall.Plain(p.a.host.RunCommand(ctx, cmdid.EditorsReview, ws, map[string]string{"cwd": it.Repo, "base": it.Commit + "^", "head": it.Commit, "from": editorcall.From(e)}, nil))
	}
	target := cmp.Or(it.Open.Workspace, ws)
	if _, err := p.a.lookup(target, it.Open.Ref); err != nil {
		return res, pluginsdk.ErrGone
	}
	params := sdui.Params{"session": it.Open.Ref}
	if target != ws {
		return res, p.a.host.ShowPlace(ctx, target, routeSession, params)
	}
	return pushPage(routeSession, params), nil
}

func pushPage(route string, params sdui.Params) sdui.Result {
	return sdui.Result{Nav: &sdui.Nav{Push: &sdui.NavTarget{Route: route, Params: params}}}
}
