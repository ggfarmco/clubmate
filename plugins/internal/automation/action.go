package automation

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentsapi"
)

const (
	PromptCommand       = cmdid.AgentsPrompt
	OriginCronJob       = "cronJob"
	OriginTrigger       = "trigger"
	JobByField          = "jobBy"
	JobNameField        = "jobName"
	OwnerNone           = "none"
	PluginCreatorPrefix = "plugin:"
	UnknownAgent        = "unknown"
	nobody              = "nobody — failures go to the inbox"
)

const (
	sessionRunning = "running"
	sessionWaiting = "waiting"
	noApprover     = "no app to approve"
)

type Action struct {
	ID        string
	Name      string
	Workspace string
	Command   string
	Args      json.RawMessage
	Owner     string
	CreatedBy string
	By        string
}

type Entry[P any] interface {
	comparable
	Keyed
	Action() Action
	Ledger() *[]pluginsdk.Applied
	Author() *string
	Work() Work
	Clone() P
}

type CommandRequest struct {
	ID          string          `json:"id"`
	WorkspaceID string          `json:"workspaceId"`
	Args        json.RawMessage `json:"args,omitempty"`
	Agent       bool            `json:"agent"`
	Caller      string          `json:"caller,omitempty"`

	By  *pluginsdk.Subject `json:"by,omitempty"`
	Own string             `json:"own,omitempty"`
}

type IDArgs struct {
	ID string `json:"id"`
}

type Executor struct {
	Origin     string
	Sessions   func(ctx context.Context, workspace string) ([]agentsapi.Session, error)
	RunCommand func(ctx context.Context, req CommandRequest) (json.RawMessage, error)
	Log        func(error)
}

type promptTarget struct {
	Session string `json:"session"`
}

func (x Executor) Fire(ctx context.Context, act Action, r Run) Run {
	sessions, reason := x.Guard(ctx, act)
	if reason == "" {
		if _, busy := BusyTarget(sessions, act); busy {
			reason = ReasonBusy
		}
	}
	if reason != "" {
		r.Status, r.Reason = StatusSkipped, reason
		return r
	}
	return x.Execute(ctx, act, r)
}

func (x Executor) Guard(ctx context.Context, act Action) ([]agentsapi.Session, string) {
	if act.Owner == "" && act.Command != PromptCommand {
		return nil, ""
	}
	sessions, err := x.Sessions(ctx, act.Workspace)
	if err != nil {
		x.Log(err)
		if act.Owner != "" {
			return nil, ReasonUnknown
		}
	}
	if s, ok := agentcall.Find(sessions, act.Owner); act.Owner != "" && (!ok || s.Closed()) {
		return sessions, ReasonGone
	}
	return sessions, ""
}

func (x Executor) Execute(ctx context.Context, act Action, r Run) Run {
	args, err := x.withOrigin(act)
	if err != nil {
		r.Status, r.Reason = StatusError, err.Error()
		return r
	}
	if act.Command == PromptCommand {
		var target promptTarget
		_ = json.Unmarshal(act.Args, &target)
		r.Target = target.Session
	}
	author := pluginsdk.Subject{Person: cmp.Or(act.By, contract.PersonOwner), Kind: contract.KindPlugin}
	raw, err := x.RunCommand(pluginsdk.WithSubject(ctx, author), CommandRequest{ID: act.Command, WorkspaceID: act.Workspace, Args: args, Agent: true, Caller: act.Owner})
	switch {
	case err == nil:
		r.Status, r.Result = StatusOK, Truncate(string(raw), MaxResult)
	case strings.Contains(err.Error(), noApprover):
		r.Status, r.Reason = StatusSkipped, ReasonNoApp
	default:
		r.Status, r.Reason = StatusError, err.Error()
	}
	return r
}

func (x Executor) withOrigin(act Action) (json.RawMessage, error) {
	fromCron := x.Origin == OriginCronJob && (act.Command == agentEmit || act.Command == graphRun)
	if x.Origin == "" || act.Command != agentNew && !fromCron {
		return act.Args, nil
	}
	fields := map[string]json.RawMessage{}
	if len(act.Args) > 0 {
		if err := json.Unmarshal(act.Args, &fields); err != nil {
			return nil, fmt.Errorf("%s args: %w", act.Command, err)
		}
	}
	fields[x.Origin], _ = json.Marshal(act.ID)
	if act.Command == agentNew {
		fields[JobByField], _ = json.Marshal(act.CreatedBy)
		fields[JobNameField], _ = json.Marshal(act.Name)
	}
	return json.Marshal(fields)
}

func BusyTarget(sessions []agentsapi.Session, act Action) (string, bool) {
	if act.Command != PromptCommand {
		return "", false
	}
	var target promptTarget
	if json.Unmarshal(act.Args, &target) != nil {
		return "", false
	}
	return target.Session, SessionBusy(sessions, target.Session)
}

func SessionBusy(sessions []agentsapi.Session, id string) bool {
	s, ok := agentcall.Find(sessions, id)
	return ok && !s.Reminding && (s.Status == sessionRunning || s.Status == sessionWaiting)
}

func Allowed(cmd pluginsdk.CommandRun, act Action, parents map[string]string) bool {
	if !cmd.Agent {
		return true
	}
	if cmd.Caller == "" {
		return false
	}
	if strings.HasPrefix(act.CreatedBy, PluginCreatorPrefix) {
		return true
	}
	return agentcall.Descends(act.Owner, cmd.Caller, parents) || agentcall.Descends(act.CreatedBy, cmd.Caller, parents)
}

func CallerOf(cmd pluginsdk.CommandRun) string {
	switch {
	case cmd.Agent && cmd.Caller == "" && cmd.Via == "":
		return UnknownAgent
	case cmd.Agent:
		return cmd.Caller
	case cmd.Via != "":
		return PluginCreatorPrefix + cmd.Via
	}
	return ""
}

func Sort[P Entry[P]](items []P) {
	slices.SortFunc(items, func(x, y P) int {
		a, b := x.Action(), y.Action()
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
}

func OwnerLabel(owner string, titles map[string]string) string {
	if owner == "" {
		return nobody
	}
	return Names(owner, titles)
}

func CallCommand(ctx context.Context, h *pluginsdk.Host, req CommandRequest) (json.RawMessage, error) {
	if by, asked := pluginsdk.SubjectFrom(ctx); asked {
		req.By = &by
	} else {
		req.Own, _ = pluginsdk.OwnReason(ctx)
	}
	var raw json.RawMessage
	if err := h.Call(ctx, "command.run", req, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}
