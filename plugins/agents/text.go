package main

import (
	"context"
	"errors"
	"os"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/agent/codex"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/roles"
	"clubmate/plugins/agents/internal/runtime"
)

var errNoTextRole = errors.New("invalid_params: this role writes no short texts")

// textArgs asks for one short text. Neither System nor Input goes to a log.
type textArgs struct {
	Role       roles.Role `json:"role"`
	System     string     `json:"system"`
	Input      string     `json:"input"`
	DeadlineMs int        `json:"deadlineMs"`
}

type textReply struct {
	Text string `json:"text"`
	// Agent and Model did the work.
	Agent string `json:"agent"`
	Model string `json:"model"`
}

func (r roleDesk) warmCommand(ctx context.Context, _ pluginsdk.CommandRun, args textArgs) (any, error) {
	runner, by, err := r.writer(args.Role)
	if err != nil {
		return nil, err
	}
	return nil, runner.Warm(ctx, textInput(by, args.System, ""))
}

func (r roleDesk) textCommand(ctx context.Context, _ pluginsdk.CommandRun, args textArgs) (any, error) {
	runner, by, err := r.writer(args.Role)
	if err != nil {
		return nil, err
	}
	if args.DeadlineMs > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(args.DeadlineMs)*time.Millisecond)
		defer cancel()
	}
	text, err := runner.Text(ctx, textInput(by, args.System, args.Input))
	if err != nil {
		return nil, err
	}
	return textReply{Text: text, Agent: by.Agent, Model: by.Model}, nil
}

// text writes one text with the agent that a role gave. An error stays an error: no other agent gets the input.
func (r roleDesk) text(ctx context.Context, role roles.Role, by roles.Choice, system, input string) (string, error) {
	runner, err := r.runner(role, by)
	if err != nil {
		return "", err
	}
	return runner.Text(ctx, textInput(by, system, input))
}

// summarize takes the agent of the session that the input comes from. A command has none.
func (r roleDesk) summarize(ctx context.Context, sessionAgent, system, input string) (string, error) {
	by := r.now(roles.Summary)
	if sessionAgent != "" {
		by = r.nowFor(roles.Summary, sessionAgent)
	}
	return r.text(ctx, roles.Summary, by, system, input)
}

// summarizes says if the agent that would summarize a session can write now. One that can't tell is asked.
func (r roleDesk) summarizes(sessionAgent string) bool {
	t, ok := agentByID(r.nowFor(roles.Summary, sessionAgent).Agent).(agent.TextReady)
	return !ok || t.TextsReady(r.parts)
}

func textInput(by roles.Choice, system, input string) harness.TextInput {
	return harness.TextInput{Model: by.Model, Effort: by.Effort, System: system, Input: input}
}

func (r roleDesk) writer(role roles.Role) (harness.TextRunner, roles.Choice, error) {
	by := r.now(role)
	runner, err := r.runner(role, by)
	return runner, by, err
}

func (r roleDesk) runner(role roles.Role, by roles.Choice) (harness.TextRunner, error) {
	if !role.Short() {
		return nil, errNoTextRole
	}
	ag := agentByID(by.Agent)
	maker, ok := ag.(agent.TextMaker)
	if !ok {
		return nil, errors.New(refusalOf(role, ag))
	}
	return r.book.Runner(by.Agent, func() harness.TextRunner { return maker.Texts(r.parts) }), nil
}

// serveCodex lends the App Server of the work with no session. A short text never installs Codex.
func serveCodex(ctx context.Context, stateDir string, service *runtime.Service, do func(ctx context.Context, c harness.Conn) error) error {
	if os.Getenv(agent.CommandEnv(codex.ID)) == "" && !(codex.Direct{}).Installed(stateDir) {
		return harness.ErrAbsent
	}
	return service.Use(ctx, do)
}
