package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/agents/agent"
)

const (
	openPage      = "open"
	openPageTitle = "Open items"
	openPageGlyph = "tray"
	wordSession   = "session"
	wordPage      = "page"
	sessionLocal  = "session/"
	pageLocal     = "page/"
	nothingLocal  = "main"
)

func sessionActivityID(sid string) string {
	return contract.ActivityID(sectionID, sessionLocal+sid)
}

func pageActivityID(page string) string {
	return contract.ActivityID(sectionID, pageLocal+page)
}

func sessionState(rec record) string {
	switch {
	case rec.closed():
		return contract.StateDone
	case needsYou(rec):
		return contract.StateNeedsYou
	case busy(rec.Status):
		return contract.StateRunning
	default:
		return contract.StateDone
	}
}

func (a *app) sessionActivities(workspaceID string) []contract.Activity {
	recs := slices.DeleteFunc(a.list(workspaceID), func(rec record) bool { return rec.closed() && !rec.handingOff() || rec.isAside() })
	slices.SortStableFunc(recs, func(x, y record) int { return y.UpdatedAt.Compare(x.UpdatedAt) })
	out := make([]contract.Activity, 0, len(recs)+1)
	for _, rec := range recs {
		state := sessionState(rec)
		out = append(out, contract.Activity{
			ID: sessionActivityID(rec.ID), Kind: contract.ActivitySession, Title: cmp.Or(texts.FirstLine(rec.Title), newSessionLabel),
			Model: brandOf(rec), Root: rec.Worktree, State: state, Word: wordSession, Ask: state == contract.StateNeedsYou && a.asksOnPage(rec.ID),
		})
	}
	return out
}

func brandOf(rec record) string {
	if b, ok := agentOf(rec).(agent.Branded); ok {
		return b.Brand()
	}
	return ""
}

func (a *app) asksOnPage(sid string) bool {
	s := a.session(sid)
	return s != nil && len(s.askWaiting()) > 0
}

func (a *app) activitiesOf(ctx context.Context, workspaceID string) []contract.Activity {
	out := a.sessionActivities(workspaceID)
	page := func(id, title, glyph, state string) {
		out = append(out, contract.Activity{ID: pageActivityID(id), Kind: contract.ActivityPage, Title: title, Glyph: glyph, State: state, Word: wordPage})
	}
	page(openPage, openPageTitle, openPageGlyph, contract.StateRunning)
	page(awayPageID, awayTitle, awayIcon, contract.StateRunning)
	out[len(out)-1].Word = ""
	if entry := awayEntryOf(a.news.View(workspaceID)); entry != nil {
		out[len(out)-1].Word = entry.Words
	}
	page(timesPageID, timesTitle, timesIcon, contract.StateRunning)
	for _, r := range a.graphs.Runs(workspaceID) {
		state := contract.StateDone
		if r.Status == graphRunning {
			state = contract.StateRunning
		}
		page(runPrefix+r.ID, cmp.Or(r.Title, r.Graph+" #"+strconv.Itoa(r.Number)), graphsIcon, state)
	}
	for _, d := range a.graphs.Pages(ctx, workspaceID) {
		page(graphPrefix+d.Name, cmp.Or(d.Title, d.Name), graphsIcon, contract.StateDone)
	}
	gates, _ := a.knownGates(ctx)
	for _, g := range gates {
		page(gatePrefix+g.ID, cmp.Or(g.Point, g.ID), gatesIcon, a.gateActivityState(workspaceID, g.ID))
	}
	return out
}

func (a *app) gateActivityState(workspaceID, gate string) string {
	landings := a.gateLandings(workspaceID, gate)
	switch {
	case a.trustNeeds.waiting(workspaceID, gate), slices.ContainsFunc(landings, func(l gateLanding) bool { return l.State == gateStateNeedsMe }):
		return contract.StateNeedsYou
	case len(landings) > 0:
		return contract.StateRunning
	}
	return contract.StateDone
}

func (a *app) publishActivities(workspaceID string) {
	if a.goneWorkspace(workspaceID) {
		return
	}
	ctx, cancel := context.WithTimeout(a.host.Own("show the activities"), renderTimeout)
	defer cancel()
	if err := pluginsdk.PublishActivities(ctx, a.host, workspaceID, sectionID, a.activitiesOf(ctx, workspaceID)); err != nil {
		fmt.Fprintln(os.Stderr, "agents: publish activities:", err)
	}
}

func (a *app) publishAllActivities(ctx context.Context) {
	workspaces, err := a.host.ListWorkspaces(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: list workspaces:", err)
		return
	}
	for _, w := range workspaces {
		a.workspaceState(w.ID).activities.kick()
	}
}

func itemActivity(item sdui.TreeItem, sessions map[string]bool) string {
	id := cmp.Or(item.MirrorOf, item.ID)
	switch {
	case sessions[id]:
		return sessionActivityID(id)
	case strings.HasPrefix(id, runPrefix), strings.HasPrefix(id, graphPrefix), strings.HasPrefix(id, gatePrefix), id == awayPageID:
		return pageActivityID(id)
	case id == groupPrefix+inboxNeedsKey:
		return pageActivityID(decidePage)
	}
	return ""
}

func markActivities(items []sdui.TreeItem, sessions map[string]bool) []sdui.TreeItem {
	for i := range items {
		items[i].Activity = itemActivity(items[i], sessions)
		items[i].Children = markActivities(items[i].Children, sessions)
	}
	return items
}
