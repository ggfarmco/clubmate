package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/starts"
	"clubmate/plugins/internal/agentsapi"
)

type startIdentity struct {
	Request string `json:"request,omitempty"`
	Seen    string `json:"seen,omitempty"`
	From    string `json:"from,omitempty"`
	Title   string `json:"title,omitempty"`
}

type clientStart struct {
	startIdentity
	lead        string
	attachments []attachment
}

func (r record) durableStart() bool {
	return r.BacklogTask != 0 || r.ClientStart != nil && r.ClientStart.Request != ""
}

type startForm struct {
	chatMessage
	Session string `json:"session"`
	Root    string `json:"root"`
	Agent   string `json:"agent"`
	Model   string `json:"model"`
	Mode    string `json:"mode"`
	Effort  string `json:"effort"`
	Branch  string `json:"branch"`
}

func reportOf(r record) (record, error) {
	if !r.closed() || r.aboutCard() != nil || r.Night != "" || r.GateFor != nil || r.isAside() || r.CronJob == "" && r.Trigger == "" && r.Run == nil {
		return record{}, errors.New("Only a closed run can be continued.")
	}
	return r, nil
}

func (c *clientStart) include(reply string, source record, args *newArgs) {
	c.Title = cmp.Or(source.Title, newSessionText)
	args.Agent = cmp.Or(args.Agent, source.Agent)
	args.Worktree = cmp.Or(args.Worktree, source.Worktree)
	if args.Agent == source.Agent {
		args.Model = cmp.Or(args.Model, source.ModelID, source.StartModel)
		args.FirstMode = cmp.Or(args.FirstMode, source.Mode, source.FirstMode)
	}
	c.lead = fmt.Sprintf("Report from %q (%s). Use this as background only. Do not repeat or resume the work in this report.\n<report>\n%.8000s\n</report>\n\n", c.Title, source.UpdatedAt, reply)
}

func startResult(r starts.Receipt) sdui.Result {
	return sdui.Result{Value: map[string]any{"session": r.Session, "existing": r.Existing}, Nav: &sdui.Nav{Replace: &sdui.NavTarget{Route: routeSession, Params: sdui.Params{paramSession: r.Session}}}}
}

func (a startRoutes) startScreenSession(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	var zero sdui.Result
	if !personDevice(ev.IsPerson(), ev.By.Person, ev.By.Device) {
		return zero, errUserAction
	}
	var v startForm
	if err := decode(ev.Value, &v); err != nil {
		return zero, err
	}
	return a.startOnce(ctx, ev, v)
}

type continueArgs struct {
	startForm
	From string `json:"from"`
}

// The command and the form use the same client session id and receipt.
func (a startRoutes) continueCommand(ctx context.Context, cmd pluginsdk.CommandRun, v continueArgs) (any, error) {
	if !personDevice(cmd.IsPerson(), cmd.By.Person, cmd.By.Device) {
		return nil, errUserAction
	}
	ev := pluginsdk.UIEvent{By: cmd.By, Through: cmd.Through, Via: cmd.Via, WorkspaceID: cmd.WorkspaceID, Params: sdui.Params{"from": v.From}, Action: "continue", RequestID: cmp.Or(cmd.RequestID, v.Session)}
	result, err := a.startOnce(ctx, ev, v.startForm)
	return result.Value, err
}

func (a startRoutes) startOnce(ctx context.Context, ev pluginsdk.UIEvent, v startForm) (sdui.Result, error) {
	var zero sdui.Result
	if !agentsapi.FullID(v.Session) || ev.RequestID == "" {
		return zero, errSessionID
	}
	from, ws := ev.Params["from"], ev.WorkspaceID
	if (from != "") != (ev.Action == "continue") {
		return zero, errors.New("The session action does not match the report.")
	}
	if strings.TrimSpace(v.Text) == "" && len(v.Attachments) == 0 {
		return zero, errors.New("Enter a message or attach a file.")
	}
	v.Root = cmp.Or(v.Root, ev.Params["root"])
	seen, err := pluginsdk.Seen(ws, from, v)
	if err != nil {
		return zero, err
	}
	release, err := a.starts.Reserve(ctx, v.Session, from)
	if err != nil {
		return zero, err
	}
	defer release()
	prior, ok, err := starts.Find(ctx, a.host, v.Session)
	if err != nil {
		return zero, err
	}
	if ok {
		if prior.Workspace != ws || prior.Seen != seen {
			return zero, errSessionID
		}
		return startResult(prior), nil
	}
	saved := func(id string, existing bool) (sdui.Result, error) {
		r := starts.Receipt{Workspace: ws, Seen: seen, Session: id, Existing: existing}
		if err := starts.Remember(ctx, a.host, v.Session, r); err != nil {
			return zero, err
		}
		if from != "" {
			a.chatRoutes.changed(ctx, ws, from)
		}
		return startResult(r), nil
	}
	if s := a.session(v.Session); s != nil {
		r := s.snapshot()
		if r.Workspace != ws || r.ClientStart == nil || r.ClientStart.Seen != seen {
			return zero, errSessionID
		}
		if r.unsaved {
			if _, err := a.saveStart(ctx, s); err != nil {
				return zero, err
			}
		}
		return saved(v.Session, false)
	}
	start := &clientStart{startIdentity: startIdentity{From: from, Request: ev.RequestID, Seen: seen}}
	args := newArgs{Session: v.Session, Agent: v.Agent, FirstMode: v.Mode, Model: v.Model, Effort: v.Effort, Branch: v.Branch, Worktree: v.Root, Prompt: v.Text, byUser: true, clientStart: start}
	if from != "" {
		source, err := a.lookup(ws, from)
		if err != nil {
			return zero, pluginsdk.ErrGone
		}
		rec, err := reportOf(source.snapshot())
		if err != nil {
			return zero, err
		}
		if r := continuationOf(a.refs(ws), from); r != nil {
			if r.unsaved {
				pending, err := a.lookup(ws, r.ID)
				if err != nil {
					return zero, pluginsdk.ErrGone
				}
				if _, err := a.saveStart(ctx, pending); err != nil {
					return zero, err
				}
			}
			return saved(r.ID, true)
		}
		start.include(source.lastReply(), rec, &args)
	}
	for _, file := range v.Attachments {
		att, err := a.chatRoutes.attached(ctx, ev, file)
		if err != nil {
			return zero, err
		}
		start.attachments = append(start.attachments, att)
	}
	res, err := a.newSession(ctx, a.host, ws, "", args)
	if err != nil {
		return zero, err
	}
	return saved(res.Session, false)
}

func continuationOf(all []*record, from string) *record {
	for _, r := range all {
		if r.ClientStart != nil && r.ClientStart.From == from && !r.closed() {
			return r
		}
	}
	return nil
}

func (c *chatRoutes) reportLink(ws string, rec record) *sdui.Node {
	label, icon := "New Session", "plus"
	action := sdui.Action{Do: sdui.DoPresent, Route: routeNew, Params: map[string]any{"from": rec.ID}}
	if start := rec.ClientStart; start != nil && start.From != "" {
		label, icon = "Report · "+cmp.Or(start.Title, start.From), "doc.text"
		action = sdui.Action{Do: sdui.DoPush, Route: routeSession, Params: map[string]any{paramSession: start.From}}
	} else if _, err := reportOf(rec); err != nil {
		return nil
	} else if next := continuationOf(c.core.refs(ws), rec.ID); next != nil {
		label, icon = "Open new session", "arrow.right"
		action = sdui.Action{Do: sdui.DoPush, Route: routeSession, Params: map[string]any{paramSession: next.ID}}
	}
	n := onTap(sdui.Button(rec.ID+"/reportLink", label, icon), action)
	n.When = &sdui.When{Input: "touch"}
	if action.Do == sdui.DoPresent {
		n.Right = contract.RightAgentPrompt
	}
	return &n
}
