package main

import (
	"context"
	"maps"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/turntimes"
)

// timesPress is a press on the page Time and tokens: the node without its page, and the row.
type timesPress struct {
	pluginsdk.UIEvent
	name string
	row  string
	sc   timesScreen
}

type timesPressFunc func(p agentPages, ctx context.Context, e timesPress) (sdui.Result, error)

var timesPresses = map[string]timesPressFunc{
	actTimesPick:    agentPages.timesPickFilter,
	actTimesAll:     agentPages.timesShowAll,
	actTimesStop:    agentPages.timesOpenStop,
	actTimesLongest: agentPages.timesOpenLongest,
}

func (p agentPages) timesPress(ctx context.Context, e pluginsdk.UIEvent) (sdui.Result, error) {
	if !e.IsPerson() {
		return sdui.Result{}, errUserAction
	}
	sc, err := p.report(ctx, e.WorkspaceID, e.Params)
	if err != nil {
		return sdui.Result{}, err
	}
	act := timesPresses[e.Action]
	if act == nil {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	_, name, _ := splitTimesNode(strings.TrimPrefix(e.NodeID, "touch/"))
	row, _ := itemID(e)
	return act(p, ctx, timesPress{e, name, row, sc})
}

func (p agentPages) timesPickFilter(_ context.Context, e timesPress) (sdui.Result, error) {
	if _, err := timesPick(e.sc.Page, e.name, e.row); err != nil {
		return sdui.Result{}, err
	}
	name := e.name
	if name == timesDaysNode {
		name = "day"
	}
	return e.filtered(func(params sdui.Params) { params[name] = e.row }), nil
}

func (p agentPages) timesShowAll(_ context.Context, e timesPress) (sdui.Result, error) {
	return e.filtered(func(params sdui.Params) {
		delete(params, "agent")
		delete(params, "model")
	}), nil
}

func (e timesPress) filtered(change func(sdui.Params)) sdui.Result {
	params := maps.Clone(e.Params)
	if params == nil {
		params = sdui.Params{}
	}
	change(params)
	return sdui.Result{Nav: &sdui.Nav{Replace: &sdui.NavTarget{Route: routeTimesPage, Params: params}}}
}

func (p agentPages) timesOpenStop(_ context.Context, e timesPress) (sdui.Result, error) {
	if e.sc.Report.Stops == nil {
		return sdui.Result{}, errStopGone
	}
	for _, stop := range e.sc.Report.Stops.List {
		for _, m := range stop.Members {
			switch {
			case stopRowID(stop)+"/"+m.ID != e.row:
			case m.Card != "":
				return pushPage(cmdid.FactoryCard, sdui.Params{"card": m.Card}), nil
			case e.sc.Linked(m.Session):
				return pushPage(routeSession, sdui.Params{"session": m.Session}), nil
			}
		}
	}
	return sdui.Result{}, errStopGone
}

func (p agentPages) timesOpenLongest(ctx context.Context, e timesPress) (sdui.Result, error) {
	session, call, ok := e.longest()
	if !ok {
		return sdui.Result{}, errCallGone
	}
	s, err := p.a.lookup(e.WorkspaceID, session)
	if err != nil {
		return sdui.Result{}, errCallGone
	}
	entry, err := s.shownCall(call)
	if err != nil {
		return sdui.Result{}, err
	}
	place := contract.Place{Workspace: e.WorkspaceID, Route: routeSession, Params: sdui.Params{paramSession: session}, Node: entryNodeID(session, entry)}
	opened, err := p.a.host.OpenPlace(ctx, contract.ClientOpenParams{Place: place})
	if err != nil {
		return sdui.Result{}, err
	}
	if !opened.Delivered && !opened.Offered {
		return sdui.Result{}, pluginsdk.ErrNoApp
	}
	return sdui.Result{}, nil
}

// longest names the longest call of the tool in the row, when its session still has a page.
func (e timesPress) longest() (session, call string, ok bool) {
	tools, key := e.sc.Report.Tools, strings.TrimPrefix(e.row, timesToolRow)
	if inner, cut := strings.CutPrefix(e.row, timesInnerRow); cut {
		tools, key = e.sc.Report.Inner, inner
	}
	return longestCall(tools, key, e.sc.Linked)
}

func longestCall(tools []turntimes.ToolStat, name string, linked func(session string) bool) (session, call string, ok bool) {
	for _, t := range tools {
		if t.Name == name && t.Longest != nil && linked(t.Longest.Session) {
			return t.Longest.Session, t.Longest.Call, true
		}
	}
	return "", "", false
}
