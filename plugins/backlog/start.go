package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
)

const settleTimeout = 5 * time.Second

var errNoAgents = errors.New("the Agents plugin did not answer")

type startRun struct {
	args     commandArgs
	caller   string
	kind     string
	agent    string
	possible func(gone func(string) bool) func(*Task) error
	newArgs  func(t *Task, linked map[int]Task) map[string]any
}

func (b *backlog) startRun(ctx context.Context, ws string, r startRun) (startResult, error) {
	taskID, e := r.args.ID, r.args.edit(stateFields...)
	possible := r.possible(b.goneOwner(ctx, ws, taskID))
	t, release, err := b.store.hold(ctx, ws, taskID, e, func(*Task) error { return nil })
	if errors.Is(err, errRepeated) {
		return startResult{Session: t.worker()}, nil
	}
	if err != nil && t.starting != nil && t.starting.of(e.request) {
		return startResult{}, unsure("Clubmate still finds out what became of this start: press again, it will not start twice", err)
	}
	if err != nil {
		return startResult{}, err
	}
	defer release()
	mark, repeat := t.starting, t.starting != nil && t.starting.of(e.request)
	if repeat {
		err = possible(&t)
	}
	if mark != nil && (!repeat || err != nil) {
		step := startOutcome(true, b.settle(ctx, ws, taskID, mark, agentsapi.SettleClose))
		switch {
		case step == stepBusy:
			return startResult{}, errBusy(taskID)
		case step == stepFinish:
			_, _, ferr := b.finishStart(ctx, ws, taskID, mark)
			if repeat || ferr != nil {
				return startResult{Session: mark.Session}, ferr
			}
			mark = nil
		case repeat:
			_, merr := b.store.markStart(ctx, ws, taskID, e, mark, nil, nil)
			return startResult{}, errors.Join(err, merr)
		}
	}
	if !repeat {
		next := &startMark{Session: id.New(agentsapi.IDPrefix), Kind: r.kind, Request: e.request, Agent: r.agent, At: time.Now().UTC()}
		if t, err = b.store.markStart(ctx, ws, taskID, e, mark, next, possible); err != nil {
			return startResult{}, err
		}
		mark = next
	}
	return b.runStart(ctx, ws, r, t, mark, release)
}

func (b *backlog) runStart(ctx context.Context, ws string, r startRun, t Task, mark *startMark, release func()) (startResult, error) {
	linked, err := b.linked(ctx, ws, t)
	if err != nil {
		return startResult{}, err
	}
	args := r.newArgs(&t, linked)
	args["session"], args["task"] = mark.Session, t.ID
	b.store.free.Delete(mark.Session)
	if err := b.h.RunCommandFor(ctx, r.caller, cmdid.AgentsNew, ws, args, nil); err != nil {
		after := context.WithoutCancel(ctx)
		switch startOutcome(false, b.settle(after, ws, t.ID, mark, agentsapi.SettleFind)) {
		case stepFinish:
			ctx = after
		case stepFree:
			b.store.free.Store(mark.Session, struct{}{})
			return startResult{}, said(err)
		case stepDrop:
			_, merr := b.store.markStart(after, ws, t.ID, edit{}, mark, nil, nil)
			logError("clear the start of "+mark.Session, merr)
			return startResult{}, said(err)
		default:
			release()
			b.recoverStart(after, ws, t)
			return startResult{}, unsure("the agent may have started, but Clubmate does not know it yet: press again, it will not start twice", err)
		}
	}
	_, cursor, err := b.finishStart(ctx, ws, t.ID, mark)
	return startResult{Session: mark.Session, Cursor: cursor}, err
}

func unsure(text string, err error) error {
	return pluginsdk.WithReason(contract.ReasonUnknown, fmt.Errorf("%s (%w)", text, said(err)))
}

func said(err error) error {
	if refused, ok := pluginsdk.PluginErrorOf(err); ok {
		return errors.New(refused.Message)
	}
	if _, ok := errors.AsType[*jsonrpc2.Error](err); ok {
		return errNoAgents
	}
	return err
}

func (b *backlog) finishStart(ctx context.Context, ws string, taskID int, mark *startMark) (Task, string, error) {
	b.live.invalidate(ws)
	gone := b.goneOwner(ctx, ws, taskID)
	var late error
	t, cursor, err := b.store.mutate(ctx, ws, taskID, edit{request: mark.Request}, func(t *Task) error {
		if !sameStart(t.starting, mark) {
			return errUnchanged
		}
		t.starting = nil
		if mark.Kind == kindDiscuss {
			if late = discussable(ctx, t); late == nil {
				t.Discussion = &Discussion{Session: mark.Session, Agent: mark.Agent, At: time.Now().UTC()}
			}
			return nil
		}
		if late = startable(ctx, t, gone); late == nil {
			t.giveTo(OwnerMove{Owner: mark.Session, Title: t.Title, Why: whyStarted})
		}
		return nil
	})
	discuss := mark.Kind == kindDiscuss
	switch {
	case errors.Is(err, errUnchanged) || errors.Is(err, errRepeated):
		return t, cursor, nil
	case errors.Is(err, errTaskNotFound):
		late = err
	case err != nil:
		return Task{}, "", unsure("the agent started, but the task has no link to it yet: press again, it will not start twice", err)
	case late == nil && discuss:
		b.changed(ctx, ws, taskID, kindUpdated)
		b.followTask(ctx, ws, t)
		return t, cursor, nil
	case late == nil:
		b.changed(ctx, ws, taskID, kindClaimed)
		if b.live.stale(ctx, ws, mark.Session) {
			b.sessionStopped(ctx, ws, mark.Session)
		}
		return t, cursor, nil
	}
	if discuss {
		b.endTalk(ctx, ws, mark.Session)
		return t, cursor, fmt.Errorf("the discussion started, but the task moved on meanwhile, so it ended: %w", late)
	}
	return t, cursor, fmt.Errorf("the agent works in its own session, but the task moved on meanwhile and has no link to it: %w", late)
}

func (b *backlog) settle(ctx context.Context, ws string, taskID int, mark *startMark, how string) string {
	ctx, cancel := context.WithTimeout(ctx, settleTimeout)
	defer cancel()
	var found struct {
		State string `json:"state"`
	}
	err := b.h.RunCommand(ctx, cmdid.AgentsNew, ws, map[string]any{"session": mark.Session, "task": taskID, "settle": how}, &found)
	logError("ask for the start of "+mark.Session, err)
	return found.State
}

func (b *backlog) recoverStarts(ctx context.Context, ws, session string) {
	tasks, err := b.store.snapshot(ctx, ws)
	if err != nil {
		logError("recover starts", err)
		return
	}
	for _, t := range tasks {
		if t.starting != nil && (session == "" || t.starting.Session == session) {
			b.recoverStart(ctx, ws, t)
		}
	}
}

func (b *backlog) recoverStart(ctx context.Context, ws string, t Task) {
	mark := t.starting
	_, release, err := b.store.hold(ctx, ws, t.ID, edit{}, func(t *Task) error {
		if !sameStart(t.starting, mark) {
			return errUnchanged
		}
		return nil
	})
	if err != nil {
		return
	}
	defer release()
	switch startOutcome(false, b.settle(ctx, ws, t.ID, mark, agentsapi.SettleFind)) {
	case stepFinish:
		_, _, err = b.finishStart(ctx, ws, t.ID, mark)
	case stepFree:
		b.store.free.Store(mark.Session, struct{}{})
		b.redraw(ctx, ws)
	case stepDrop:
		_, err = b.store.markStart(ctx, ws, t.ID, edit{}, mark, nil, nil)
		b.redraw(ctx, ws)
	}
	logError("recover the start of "+mark.Session, err)
}

func (t *Task) worker() string {
	switch {
	case t.Discussion != nil:
		return t.Discussion.Session
	case strings.HasPrefix(t.ClaimedBy, sessionPfx):
		return t.ClaimedBy
	}
	return ""
}

func (t *Task) giveTo(mv OwnerMove) {
	if t.Status != statusInProgress {
		t.ClaimedFrom = t.Status
	} else {
		t.LastClaimedBy = t.ClaimedBy
	}
	t.Status, t.Discussion = statusInProgress, nil
	t.ClaimedBy, t.ClaimedAt = mv.Owner, time.Now().UTC()
	t.move(mv)
}

func (b *backlog) startAgent(ctx context.Context, workspaceID, caller string, args commandArgs) (startResult, error) {
	opts := args.startOptions
	if caller == "" {
		opts = b.withAgent(ctx, workspaceID, opts)
	}
	if err := cmp.Or(opts.check(), b.checkMode(ctx, workspaceID, opts)); err != nil {
		return startResult{}, err
	}
	return b.startRun(ctx, workspaceID, startRun{args: args, caller: caller, kind: kindStart,
		possible: func(gone func(string) bool) func(*Task) error {
			return func(t *Task) error { return startable(ctx, t, gone) }
		},
		newArgs: func(t *Task, linked map[int]Task) map[string]any {
			run := opts.agentsNewArgs(t)
			run["prompt"] = cmp.Or(strings.TrimSpace(opts.Prompt), startBody(*t, linked)) + "\n\n" + ownsLine(t.ID)
			if opts.phone {
				run["background"] = true
			}
			return run
		},
	})
}

func (b *backlog) discuss(ctx context.Context, ws, caller string, args commandArgs) (startResult, error) {
	opts := args.startOptions
	if caller == "" {
		if named := b.withAgent(ctx, ws, opts); agentpick.Talks(named.Agent) {
			opts = named
		}
	}
	return b.startRun(ctx, ws, startRun{args: args, caller: caller, kind: kindDiscuss,
		agent: b.catalog(ctx, ws).Agent(cmp.Or(opts.Agent, agentClaude)).Label,
		possible: func(func(string) bool) func(*Task) error {
			return func(t *Task) error { return discussable(ctx, t) }
		},
		newArgs: func(t *Task, linked map[int]Task) map[string]any {
			run := opts.agentsNewArgs(t)
			run["prompt"] = discussPrompt(*t, linked, opts.Prompt)
			run["discuss"] = map[string]any{"task": t.ID, "title": t.Title}
			if opts.phone {
				run["background"] = true
			}
			return run
		},
	})
}
