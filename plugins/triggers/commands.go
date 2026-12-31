package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
)

const (
	cronPlugin         = "cron"
	showSessionsWithin = 5 * time.Second
	errNotReporter     = "invalid_params: emit %s: only the session of agent node %q of graph run %q reports its outcome"
)

var (
	errNoName   = errors.New("name is required")
	errLimit    = errors.New("limit: 1–60 runs a minute")
	errCronOnly = errors.New("invalid_params: only the cron plugin may set cronJob")
)

type triggerArgs struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	On       string  `json:"on"`
	Match    *string `json:"match"`
	Command  string  `json:"command"`
	Args     string  `json:"args"`
	Owner    string  `json:"owner"`
	Run      string  `json:"run"`
	RunTitle string  `json:"runTitle"`
	Limit    *int    `json:"limit"`
	Parallel *bool   `json:"parallel"`
}

func (args triggerArgs) apply(t *Trigger) error {
	if args.Limit != nil {
		if *args.Limit < 0 || *args.Limit > maxLimit {
			return errLimit
		}
		t.Limit = *args.Limit
	}
	if args.Parallel != nil {
		t.Parallel = *args.Parallel
	}
	return nil
}

type emitArgs struct {
	Name    string `json:"name"`
	Payload string `json:"payload"`
	CronJob string `json:"cronJob"`
}

type emitResult struct {
	Topic string `json:"topic"`
	Seq   int64  `json:"seq"`
}

type listResult struct {
	Triggers []*Trigger `json:"triggers"`
}

func (a *app) command(ctx context.Context, _ *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	if err := automation.WaitReady(ctx, a.ready); err != nil {
		return nil, err
	}
	switch cmd.ID {
	case "triggers.list":
		return a.list(cmd), nil
	case "triggers.show":
		t, err := a.registry.Show(cmd)
		if err != nil {
			return nil, err
		}
		sessions := sync.OnceValues(func() ([]agentsapi.Session, error) {
			ctx, cancel := context.WithTimeout(ctx, showSessionsWithin)
			defer cancel()
			list, err := a.sessions(ctx, t.Workspace)
			logError(err)
			return list, err
		})
		place, session := placeOf(t, func(id string) bool {
			list, err := sessions()
			_, listed := agentcall.Find(list, id)
			return listed || err != nil
		})
		return placedTrigger{Trigger: t, Place: place, Session: session}, nil
	case "triggers.emit":
		return a.emit(ctx, cmd)
	case "triggers.new":
		return nil, a.askAgent(ctx, cmd.WorkspaceID, "", pluginsdk.IsPerson(ctx))
	}
	defer a.registry.Flush(ctx)
	switch cmd.ID {
	case "triggers.add":
		return a.add(ctx, cmd)
	case "triggers.update":
		return a.update(ctx, cmd)
	case "triggers.pause":
		return a.pause(ctx, cmd)
	case "triggers.resume":
		return a.resume(ctx, cmd)
	case "triggers.delete":
		return nil, a.remove(ctx, cmd)
	}
	return nil, fmt.Errorf("%w: %q", agentcall.ErrUnknownCommand, cmd.ID)
}

func (a *app) add(ctx context.Context, cmd pluginsdk.CommandRun) (*Trigger, error) {
	var args triggerArgs
	if err := cmd.DecodeNamed(&args); err != nil {
		return nil, err
	}
	if args.Name == "" {
		return nil, errNoName
	}
	if err := checkPattern(args.On); err != nil {
		return nil, err
	}
	var matchText string
	if args.Match != nil {
		matchText = *args.Match
	}
	match, err := parseMatch(matchText)
	if err != nil {
		return nil, err
	}
	caller := automation.CallerOf(cmd)
	switch {
	case cmd.Via != graphsPlugin:
		args.Run, args.RunTitle = "", ""
	case !cmd.Agent:
		caller = ""
	}
	var owner string
	if cmd.Agent && args.Owner != automation.OwnerNone {
		owner = cmd.Caller
	}
	command, targetArgs, err := a.validateTarget(ctx, &Trigger{Item: automation.Item{Workspace: cmd.WorkspaceID, Owner: owner}, Run: args.Run}, args.Command, cmp.Or(args.Args, "{}"))
	if err != nil {
		return nil, err
	}
	t := &Trigger{
		Item: automation.Item{
			Name:      args.Name,
			Workspace: cmd.WorkspaceID,
			Command:   command,
			Args:      targetArgs,
			Enabled:   true,
			CreatedBy: caller,
			Owner:     owner,
		},
		On:       args.On,
		Match:    match,
		Run:      args.Run,
		RunTitle: args.RunTitle,
	}
	if err := args.apply(t); err != nil {
		return nil, err
	}
	if err := a.registry.Sign(cmd, automation.Work{}, t); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	t.ID = automation.NewID(idPrefix, cmd)
	if made, name, ok, err := a.registry.Made(ctx, a.store, cmd, t.ID); err != nil {
		return nil, err
	} else if ok {
		return cmp.Or(made, &Trigger{Item: automation.Item{ID: t.ID, Name: name, Workspace: t.Workspace}}), nil
	}
	if err := a.put(ctx, t); err != nil {
		delete(a.triggers, t.ID)
		return nil, err
	}
	return t.Clone(), nil
}

func (a *app) list(cmd pluginsdk.CommandRun) listResult {
	a.mu.Lock()
	defer a.mu.Unlock()
	triggers := make([]*Trigger, 0, len(a.triggers))
	for _, t := range a.triggers {
		if t.Workspace == cmd.WorkspaceID {
			c := automation.Reply(t)
			c.History = nil
			triggers = append(triggers, c)
		}
	}
	automation.Sort(triggers)
	return listResult{Triggers: triggers}
}

func (a *app) update(ctx context.Context, cmd pluginsdk.CommandRun) (*Trigger, error) {
	var args triggerArgs
	if err := cmd.DecodeNamed(&args); err != nil {
		return nil, err
	}
	return a.registry.Mutate(ctx, cmd, args.ID, automation.Guard[*Trigger]{}, func(t *Trigger) error { return a.apply(ctx, t, args) })
}

func (a *app) apply(ctx context.Context, t *Trigger, args triggerArgs) error {
	if args.Name != "" {
		t.Name = args.Name
	}
	if args.On != "" {
		if err := checkPattern(args.On); err != nil {
			return err
		}
		t.On = args.On
	}
	if args.Match != nil {
		match, err := parseMatch(*args.Match)
		if err != nil {
			return err
		}
		t.Match = match
	}
	if args.Command != "" || args.Args != "" {
		command, raw, err := a.validateTarget(ctx, t, cmp.Or(args.Command, t.Command), cmp.Or(args.Args, string(t.Args), "{}"))
		if err != nil {
			return err
		}
		t.Command, t.Args = command, raw
	}
	return args.apply(t)
}

func (a *app) pause(ctx context.Context, cmd pluginsdk.CommandRun) (*Trigger, error) {
	var args automation.IDArgs
	if err := cmd.DecodeNamed(&args); err != nil {
		return nil, err
	}
	return a.registry.Mutate(ctx, cmd, args.ID, automation.Guard[*Trigger]{}, func(t *Trigger) error {
		if t.Enabled {
			t.Paused = automation.Pause(t.Paused, a.now(), "")
		}
		t.Enabled = false
		return nil
	})
}

func (a *app) resume(ctx context.Context, cmd pluginsdk.CommandRun) (*Trigger, error) {
	var args automation.IDArgs
	if err := cmd.DecodeNamed(&args); err != nil {
		return nil, err
	}
	return a.registry.Mutate(ctx, cmd, args.ID, automation.Guard[*Trigger]{}, func(t *Trigger) error {
		t.Enabled = true
		t.Failures = 0
		t.LastError = ""
		t.Paused = automation.Resume(t.Paused, a.now())
		return nil
	})
}

func (a *app) remove(ctx context.Context, cmd pluginsdk.CommandRun) error {
	var args automation.IDArgs
	if err := cmd.DecodeNamed(&args); err != nil {
		return err
	}
	if _, err := a.registry.Authorized(ctx, cmd, args.ID); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	t, err := a.registry.Lookup(cmd.WorkspaceID, args.ID)
	if err != nil {
		return err
	}
	return a.drop(ctx, t)
}

func (a *app) emit(ctx context.Context, cmd pluginsdk.CommandRun) (emitResult, error) {
	var args emitArgs
	if err := cmd.DecodeNamed(&args); err != nil {
		return emitResult{}, err
	}
	if args.Name == "" {
		return emitResult{}, errNoName
	}
	if args.CronJob != "" && cmd.Via != cronPlugin {
		return emitResult{}, errCronOnly
	}
	if err := a.checkGraphReport(ctx, cmd, args.Name); err != nil {
		return emitResult{}, err
	}
	payload := map[string]any{}
	if strings.TrimSpace(args.Payload) != "" {
		if err := json.Unmarshal([]byte(args.Payload), &payload); err != nil {
			return emitResult{}, fmt.Errorf("payload: invalid JSON object: %w", err)
		}
		if payload == nil {
			payload = map[string]any{}
		}
	}
	payload["workspace"] = cmd.WorkspaceID
	delete(payload, byField)
	delete(payload, cronField)
	if cmd.Agent {
		payload[byField] = cmp.Or(cmd.Caller, byAgent)
	}
	if args.CronJob != "" {
		payload[cronField] = args.CronJob
	}
	topic := emitPrefix + args.Name
	ev, err := a.host.Publish(ctx, topic, payload)
	if err != nil {
		return emitResult{}, fmt.Errorf("emit %s: %w", topic, err)
	}
	return emitResult{Topic: ev.Topic, Seq: ev.Seq}, nil
}

func (a *app) checkGraphReport(ctx context.Context, cmd pluginsdk.CommandRun, name string) error {
	rest, ok := strings.CutPrefix(name, graphName)
	if !ok || !cmd.Agent && cmd.Caller == "" {
		return nil
	}
	run, node, _ := strings.Cut(rest, ".")
	if cmd.Caller != "" && run != "" && node != "" && !strings.Contains(node, ".") {
		req := automation.CommandRequest{ID: graphsShow, WorkspaceID: cmd.WorkspaceID}
		req.Args, _ = json.Marshal(automation.IDArgs{ID: run})
		raw, err := a.runCommand(ctx, req)
		var s graphShape
		if err == nil && json.Unmarshal(raw, &s) == nil && s.reporter(node) == cmd.Caller {
			return nil
		}
	}
	return fmt.Errorf(errNotReporter, name, node, run)
}

func (a *app) validateTarget(ctx context.Context, t *Trigger, command, args string) (string, json.RawMessage, error) {
	if strings.HasPrefix(command, "triggers.") || strings.HasPrefix(command, "cron.") {
		return "", nil, fmt.Errorf("command %q cannot be run by a trigger", command)
	}
	command, raw, err := agentcall.ValidateTarget(ctx, a.host, command, args)
	if err != nil || t.Run != "" {
		return command, raw, err
	}
	raw, err = agentpick.NewRecord(command, t.Owner, raw, func() (agentpick.Catalog, error) { return a.loadCatalog(ctx, t.Workspace, t.Owner) })
	return command, raw, err
}
