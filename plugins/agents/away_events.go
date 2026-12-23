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

func (a *app) awayPageOf(workspace string, phone bool, back string, infos []sessionInfo) awayPage {
	view := a.news.View(workspace)
	names, _ := a.news.Spaces()
	waits := waitingEntries(infos)
	page := awayPage{View: view, Phone: phone, Now: time.Now(), Waits: len(waits), Others: awayOthers(a.news, a.presentSpaces(names), workspace), Back: back != "", Factory: slices.Contains(view.Homes, agentsapi.HomeFactory)}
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
		if err := markAway(ctx, a.news, ws, ev.NodeID); err != nil {
			return nil, err
		}
		a.newsChanged(ctx, map[string]bool{ws: true, news.AppKey: true})
		return nil, nil
	case actAwayMe:
		on := ev.NodeID == awayLeaveNode
		return nil, a.host.RunCommand(ctx, cmdid.FactoryAwayAct, ws, agentsapi.AwayAct{Act: awayActMe, On: &on}, nil)
	case actAwayWaits:
		return a.openWaits(ctx, ws, phone)
	}
	move, err := awayMoveOf(ev, a.awayPageOf(ws, phone, "", nil))
	p := a.workspaceState(ws)
	a.uiMu.Lock()
	p.awayFor(phone).apply(move)
	a.uiMu.Unlock()
	if err != nil {
		return nil, err
	}
	return move.reply, a.awayGo(ctx, ws, move)
}

func awayMoveOf(ev pluginsdk.UIEvent, page awayPage) (awayMove, error) {
	items := page.items()
	switch ev.Action {
	case actAwayOpen:
		return page.goes(items, strings.TrimPrefix(ev.NodeID, awayOpenID))
	case actAwayAct:
		return page.acts(ev.NodeID)
	case actAwayKey:
		var combo string
		if err := json.Unmarshal(ev.Value, &combo); err != nil {
			return awayMove{}, fmt.Errorf("%s value: %w", ev.Action, err)
		}
		return page.presses(items, combo)
	case actSelect, actExpand, actCollapse:
		id, err := treeItemID(ev)
		if err != nil {
			return awayMove{}, err
		}
		if ev.Action == actSelect {
			return page.selects(items, id)
		}
		return awayMove{pick: id, fold: page.foldKey(id), open: ev.Action == actExpand}, nil
	}
	return awayMove{}, fmt.Errorf("%w: %s", errUnknownAction, ev.Action)
}

func (st *awayUI) apply(m awayMove) {
	if m.pick != "" {
		st.pick = m.pick
	}
	if m.fold == "" {
		return
	}
	if st.folds == nil {
		st.folds = map[string]bool{}
	}
	st.folds[m.fold] = m.open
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

func (a *app) awayGo(ctx context.Context, ws string, move awayMove) error {
	switch {
	case move.act != nil:
		return a.host.RunCommand(ctx, cmdid.FactoryAwayAct, ws, *move.act, nil)
	case move.stuck != "":
		return a.host.RunCommand(ctx, cmdid.FactoryReveal, ws, map[string]string{"page": move.stuck}, nil)
	case move.other != "":
		if err := a.host.OpenWorkspace(ctx, move.other); err != nil {
			return err
		}
		return a.open(ctx, move.other, awayPageID)
	case move.row == nil:
		return nil
	}
	it := *move.row
	switch it.Open.Kind {
	case news.OpenCard:
		return a.revealCard(ctx, ws, it.Open.Ref)
	case news.OpenRun:
		return a.showRun(ctx, ws, it.Open.Ref)
	case news.OpenCron:
		return a.host.FocusNode(ctx, ws, cronSection, cronSidebarSlot, it.Open.Ref)
	case news.OpenDiff:
		return a.host.RunCommand(ctx, cmdid.EditorNvimReview, ws, map[string]string{"cwd": it.Repo, "base": it.Commit + "^", "head": it.Commit}, nil)
	case news.OpenReport:
		if it.Open.Workspace != ws {
			if err := a.host.OpenWorkspace(ctx, it.Open.Workspace); err != nil {
				return err
			}
			ws = it.Open.Workspace
		}
	}
	if _, err := a.lookup(ws, it.Open.Ref); err != nil {
		return err
	}
	return a.reveal(ctx, ws, it.Open.Ref)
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
