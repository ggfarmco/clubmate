package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/tuihost"
)

var (
	errNoCurrentFile  = errors.New("no file in the current buffer")
	errUnknownCommand = errors.New("unknown command")
	errUserOnly       = errors.New("command is user-only")
)

type terminalArgs struct {
	Cwd   string `json:"cwd"`
	Quiet bool   `json:"quiet,omitempty"`
}

type terminalCall struct {
	workspace string
	root      string
	caller    string
	agent     bool
	quiet     bool
}

func (a *app) command(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	name := strings.TrimPrefix(cmd.ID, h.PluginID()+".")
	if a.host.IsDeleted(cmd.WorkspaceID) {
		return nil, nil
	}
	if res, ok, err := a.host.Command(ctx, h, name, cmd); ok {
		return res, err
	}
	switch name {
	case "import-config":
		return a.importConfig(ctx, h, cmd.WorkspaceID, cmd.IsOwner())
	}
	var args tuihost.RootArgs
	if err := cmd.DecodeNamed(&args); err != nil {
		return nil, err
	}
	switch name {
	case "reveal":
		return nil, a.reveal(ctx, h, cmd.WorkspaceID, args.Root)
	case "terminal":
		return a.terminal(ctx, h, terminalCall{workspace: cmd.WorkspaceID, root: args.Root, caller: cmd.Caller, agent: agentCall(cmd), quiet: cmd.Agent && cmd.Caller == ""})
	}
	return nil, fmt.Errorf("%w: %q", errUnknownCommand, cmd.ID)
}

func (a *app) reveal(ctx context.Context, h *pluginsdk.Host, workspaceID, root string) error {
	e, err := a.host.Given(ctx, h, workspaceID, root)
	if err != nil {
		return err
	}
	file := e.X.current().File
	if file == "" {
		return errNoCurrentFile
	}
	return exec.CommandContext(ctx, "open", "-R", file).Run()
}

func (a *app) terminal(ctx context.Context, h *pluginsdk.Host, c terminalCall) (any, error) {
	e, err := a.host.Given(ctx, h, c.workspace, c.root)
	if err != nil {
		return nil, err
	}
	args := terminalArgs{Cwd: e.Root, Quiet: c.quiet}
	if file := e.X.current().File; file != "" {
		args.Cwd = filepath.Dir(file)
	}
	if !c.agent {
		return nil, h.RunCommand(ctx, cmdid.TerminalsNew, e.ID, args, nil)
	}
	var res json.RawMessage
	err = h.RunCommandFor(ctx, c.caller, cmdid.TerminalsNew, e.ID, args, &res)
	return res, err
}
