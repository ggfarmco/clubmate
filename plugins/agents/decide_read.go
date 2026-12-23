package main

import (
	"context"
	"slices"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/internal/agentsapi"
)

const flowReadFailed = "Couldn't read the card."

func (a *app) readFlow(key asking.ReadKey, load asking.Load) (any, error) {
	return a.flows.Read(key, load, func() { a.workspaceState(key.Workspace).kick() })
}

func (a *app) staleRead(key asking.ReadKey) {
	if a.flows.StaleRead(key) {
		a.workspaceState(key.Workspace).kick()
	}
}

func (a *app) readDecision(workspace string, st flowStep) (agentsapi.Decision, bool, error) {
	card, request := st.Entry.ID, st.Request
	value, err := a.readFlow(asking.ReadKey{Workspace: workspace, Step: st.Key}, func(ctx context.Context) (any, bool, error) {
		d, err := a.decision(ctx, workspace, card, request)
		if err == nil && d.Decided {
			a.cardNeedAnswered(ctx, workspace, st.Home, cardKey{Card: card, Request: request})
		}
		return d, d.DiffPending || d.End != nil && d.End.Reading, err
	})
	d, ok := value.(agentsapi.Decision)
	return d, ok, err
}

func (a *app) decision(ctx context.Context, workspace, card, request string) (agentsapi.Decision, error) {
	var d agentsapi.Decision
	err := a.host.RunCommand(ctx, cmdid.FactoryDecision, workspace, map[string]string{"card": card, "request": request}, &d)
	return d, err
}

func (a *app) readLand(workspace string, st flowStep) (landCommitsResult, bool, error) {
	value, err := a.readFlow(asking.ReadKey{Workspace: workspace, Step: st.Key}, func(ctx context.Context) (any, bool, error) {
		out, err := a.landCommits(ctx, workspace, st.Request)
		return out, false, err
	})
	out, ok := value.(landCommitsResult)
	return out, ok, err
}

type otherSpace struct {
	Workspace string
	Name      string
	Waits     int
}

func (a *app) flowOthers(workspace string) []otherSpace {
	var out []otherSpace
	var ids []string
	for id, act := range a.workspaceActivities() {
		if id != workspace && act.NeedsYou > 0 {
			out = append(out, otherSpace{Workspace: id, Waits: act.NeedsYou})
			ids = append(ids, id)
		}
	}
	if len(out) == 0 {
		return nil
	}
	slices.Sort(ids)
	value, _ := a.readFlow(asking.ReadKey{Workspace: workspace, Part: strings.Join(ids, "/")}, func(ctx context.Context) (any, bool, error) {
		all, err := a.host.ListWorkspaces(ctx)
		names := map[string]string{}
		for _, ws := range all {
			names[ws.ID] = ws.Name
		}
		return names, false, err
	})
	names, _ := value.(map[string]string)
	for i := range out {
		out[i].Name = names[out[i].Workspace]
	}
	out = slices.DeleteFunc(out, func(o otherSpace) bool { return o.Name == "" })
	slices.SortFunc(out, func(x, y otherSpace) int {
		if x.Waits != y.Waits {
			return y.Waits - x.Waits
		}
		return strings.Compare(x.Name, y.Name)
	})
	return out
}
