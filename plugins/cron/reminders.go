package main

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
)

const remindersCommand = cmdid.AgentsReminders

type reminder struct {
	Session string    `json:"session"`
	At      time.Time `json:"at"`
}

type remindersArgs struct {
	Reminders []reminder `json:"reminders"`
	Repeats   []string   `json:"repeats"`
}

func (r remindersArgs) empty() bool {
	return len(r.Reminders)+len(r.Repeats) == 0
}

func (r remindersArgs) equal(o remindersArgs) bool {
	return slices.Equal(r.Reminders, o.Reminders) && slices.Equal(r.Repeats, o.Repeats)
}

func (a *app) reminders(workspace string) remindersArgs {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := remindersArgs{Reminders: []reminder{}, Repeats: []string{}}
	for _, j := range a.jobs {
		if j.Workspace != workspace || !j.Enabled || j.Owner == "" || promptTarget(j) != j.Owner {
			continue
		}
		if j.Schedule.OneShot() {
			out.Reminders = append(out.Reminders, reminder{Session: j.Owner, At: j.Schedule.At})
		} else {
			out.Repeats = append(out.Repeats, j.Owner)
		}
	}
	slices.Sort(out.Repeats)
	slices.SortFunc(out.Reminders, func(x, y reminder) int { return cmp.Or(x.At.Compare(y.At), cmp.Compare(x.Session, y.Session)) })
	return out
}

func (a *app) feedReminders(ctx context.Context, workspace string) {
	list := a.reminders(workspace)
	a.mu.Lock()
	prev, sent := a.sentReminders[workspace]
	a.mu.Unlock()
	if sent && prev.equal(list) || !sent && list.empty() {
		return
	}
	args, err := json.Marshal(list)
	if err == nil {
		_, err = a.runCommand(ctx, automation.CommandRequest{ID: remindersCommand, WorkspaceID: workspace, Args: args})
	}
	if err != nil {
		logError(err)
		return
	}
	a.mu.Lock()
	a.sentReminders[workspace] = list
	a.mu.Unlock()
}

func (a *app) forgetSent() {
	a.mu.Lock()
	a.sentReminders = map[string]remindersArgs{}
	a.sentNews = map[string][]agentsapi.NewsEntry{}
	a.mu.Unlock()
}
