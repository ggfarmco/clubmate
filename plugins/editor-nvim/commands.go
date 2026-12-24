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
		return a.importConfig(ctx, h, cmd.WorkspaceID, cmd.ByUser(pluginsdk.ViaRemote))
	}
	e, err := a.host.Active(ctx, h, cmd.WorkspaceID)
	if e == nil || err != nil {
		return nil, err
	}
	switch name {
	case "reveal":
		file := e.X.current().File
		if file == "" {
			return nil, errNoCurrentFile
		}
		return nil, exec.CommandContext(ctx, "open", "-R", file).Run()
	case "terminal":
		return a.terminal(ctx, h, cmd, e)
	}
	return nil, fmt.Errorf("%w: %q", errUnknownCommand, cmd.ID)
}

func (a *app) terminal(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun, e *editor) (any, error) {
	cwd := e.Root
	if file := e.X.current().File; file != "" {
		cwd = filepath.Dir(file)
	}
	args := terminalArgs{Cwd: cwd, Quiet: cmd.Agent && cmd.Caller == ""}
	if !agentCall(cmd) {
		return nil, h.RunCommand(ctx, cmdid.TerminalsNew, e.ID, args, nil)
	}
	var res json.RawMessage
	err := h.RunCommandFor(ctx, cmd.Caller, cmdid.TerminalsNew, e.ID, args, &res)
	return res, err
}
