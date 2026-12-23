package main

import (
	"cmp"
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
)

func (a *app) news(workspace string) []agentsapi.NewsEntry {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []agentsapi.NewsEntry{}
	for _, j := range a.jobs {
		if j.Workspace != workspace {
			continue
		}
		last := lastFire(j.History)
		if last.Status != automation.StatusError {
			continue
		}
		out = append(out, agentsapi.NewsEntry{ID: j.ID, Rev: last.At.UTC().Format(time.RFC3339Nano), Group: agentsapi.NewsBroken, Title: cmp.Or(j.Name, j.Command), Text: "could not run: " + cmp.Or(last.Reason, "no reason given"), At: last.At})
	}
	slices.SortFunc(out, func(x, y agentsapi.NewsEntry) int { return cmp.Compare(x.ID, y.ID) })
	return out
}

func lastFire(history []Run) Run {
	for _, r := range slices.Backward(history) {
		if r.Status != automation.StatusSkipped {
			return r
		}
	}
	return Run{}
}

func (a *app) feedNews(ctx context.Context, workspace string) {
	list := a.news(workspace)
	a.mu.Lock()
	prev, sent := a.sentNews[workspace]
	a.mu.Unlock()
	if sent && reflect.DeepEqual(prev, list) {
		return
	}
	args, err := json.Marshal(agentsapi.NewsSet{Workspace: workspace, Home: agentsapi.HomeCron, Entries: list})
	if err == nil {
		_, err = a.runCommand(ctx, automation.CommandRequest{ID: cmdid.AgentsNewsSet, WorkspaceID: workspace, Args: args})
	}
	if err != nil {
		logError(err)
		return
	}
	a.mu.Lock()
	a.sentNews[workspace] = list
	a.mu.Unlock()
}
