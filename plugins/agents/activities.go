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
)

const (
	openPage      = "open"
	openPageTitle = "Open items"
	openPageGlyph = "tray"
	wordSession   = "session"
	wordPage      = "page"
	sessionLocal  = "session/"
	pageLocal     = "page/"
)

var agentModels = map[string]string{"claude": "claude", "codex": "openai", "gemini": "gemini", "qwen": "qwen"}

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
	recs := slices.DeleteFunc(a.list(workspaceID), func(rec record) bool { return rec.closed() && !a.handingOff(rec.ID) || rec.isAside() })
	slices.SortStableFunc(recs, func(x, y record) int { return y.UpdatedAt.Compare(x.UpdatedAt) })
	out := make([]contract.Activity, 0, len(recs)+1)
	for _, rec := range recs {
		state := sessionState(rec)
		out = append(out, contract.Activity{
			ID: sessionActivityID(rec.ID), Kind: contract.ActivitySession, Title: cmp.Or(firstLine(rec.Title), newSessionLabel),
			Model: agentModels[rec.Agent], Root: rec.Worktree, State: state, Word: wordSession, Ask: state == contract.StateNeedsYou && a.asksOnPage(rec.ID),
		})
	}
	return out
}

func (a *app) asksOnPage(sid string) bool {
	s := a.session(sid)
	return s != nil && len(s.askWaiting()) > 0
}

func (a *app) suggestCommand(_ context.Context, cmd pluginsdk.CommandRun, args pluginsdk.SuggestArgs) (any, error) {
	return pluginsdk.Suggest(a.sessionActivities(cmd.WorkspaceID), args, func(act contract.Activity) (string, int, bool) {
		switch {
		case args.Root != "" && act.Root == args.Root:
			return pluginsdk.ReasonSameWorktree, 0, true
		case act.State == contract.StateNeedsYou:
			return pluginsdk.ReasonNeedsYou, 1, true
		case act.State == contract.StateRunning:
			return pluginsdk.ReasonRunning, 2, true
		}
		return "", 0, false
	}), nil
}

func (a *app) activitiesOf(ctx context.Context, workspaceID string) []contract.Activity {
	out := a.sessionActivities(workspaceID)
	page := func(id, title, glyph, state string) {
		out = append(out, contract.Activity{ID: pageActivityID(id), Kind: contract.ActivityPage, Title: title, Glyph: glyph, State: state, Word: wordPage})
	}
	page(openPage, openPageTitle, openPageGlyph, contract.StateRunning)
	for _, r := range a.graphs.Runs(workspaceID) {
		state := contract.StateDone
		if r.Status == graphRunning {
			state = contract.StateRunning
		}
		page(runPrefix+r.ID, cmp.Or(r.Title, r.Graph+" #"+strconv.Itoa(r.Number)), graphsIcon, state)
	}
	for _, d := range a.graphs.Pages(ctx, workspaceID) {
		page(graphPrefix+d.Name, cmp.Or(d.Title, d.Name), graphsIcon, contract.StateRunning)
	}
	gates, _ := a.knownGates(ctx)
	for _, g := range gates {
		page(gatePrefix+g.ID, cmp.Or(g.Point, g.ID), gatesIcon, contract.StateRunning)
	}
	return out
}

func (a *app) publishActivities(workspaceID string) {
	if a.goneWorkspace(workspaceID) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), renderTimeout)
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
	case strings.HasPrefix(id, runPrefix), strings.HasPrefix(id, graphPrefix), strings.HasPrefix(id, gatePrefix):
		return pageActivityID(id)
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
