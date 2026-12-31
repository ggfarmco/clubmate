package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/hooks/claudehooks"
	"clubmate/plugins/internal/editorcall"
)

const (
	gitPlugin     = "git"
	storageWait   = 10 * time.Second
	callWait      = 8 * time.Second
	localTimeout  = 8 * time.Minute
	cmdList       = "hooks.list"
	cmdSave       = "hooks.save"
	cmdDelete     = "hooks.delete"
	cmdToggle     = "hooks.toggle"
	cmdAllow      = "hooks.allow"
	cmdRunLocal   = cmdid.HooksRunLocal
	cmdRunSecret  = cmdid.HooksRunSecret
	cmdBuiltin    = cmdid.AgentsBuiltinHooks
	cmdHooksState = cmdid.GitHooksState
	cmdHooksAllow = cmdid.GitHooksAllow
)

var (
	errUnknownCommand = errors.New("unknown command")
	errUserOnly       = errors.New("only the user may change hooks: an agent session cannot call this command")
	errGitOnly        = errors.New("hooks.run-local is only for the git plugin")
)

type host interface {
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageDelete(ctx context.Context, key string) error
	StorageList(ctx context.Context, prefix string) ([]string, error)
	RunCommand(ctx context.Context, id, workspaceID string, args any, out any) error
	RunCommandFor(ctx context.Context, caller, id, workspaceID string, args any, out any) error
	GetWorkspace(ctx context.Context, id string) (pluginsdk.Workspace, error)
	Approve(ctx context.Context, workspaceID, title, command string, args map[string]string, body string) error
	Call(ctx context.Context, method string, params, result any) error
	Invalidate(ctx context.Context, workspaceID, route string, params sdui.Params) error
	ShowPlace(ctx context.Context, workspace, route string, params sdui.Params) error
	ClientScreens(ctx context.Context, device string) ([]contract.ClientScreen, error)
}

type app struct {
	h        host
	stateDir string
	managed  string
	mu       sync.Mutex
	running  map[string]bool
	runMu    sync.Mutex
	saveMu   sync.Mutex
	lists    listCache
	editors  *editorcall.Watcher
}

func main() {
	a := &app{managed: claudehooks.ManagedPath}
	pluginsdk.Main(pluginsdk.Plugin{Init: a.init, Command: a.command, BusEvent: a.busEvent})
}

func (a *app) init(ctx context.Context, h *pluginsdk.Host) error {
	a.h = h
	a.stateDir = pluginsdk.StateDir()
	if a.stateDir == "" {
		return errors.New("hooks: the plugin has no state folder")
	}
	if err := os.MkdirAll(filepath.Join(a.stateDir, localFolder), 0o700); err != nil {
		return err
	}
	a.addRoutes(h)
	since, err := subscribeWorkspaces(ctx, h)
	if err != nil {
		return err
	}
	a.editors = editorcall.New(h, func() { a.redrawAll(context.WithoutCancel(ctx)) })
	return a.editors.Start(ctx, h, since)
}

func (a *app) command(ctx context.Context, _ *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	switch cmd.ID {
	case cmdList:
		return a.list(ctx, cmd)
	case cmdSave:
		return a.refresh(ctx, cmd)(a.save(ctx, cmd))
	case cmdDelete:
		return a.refresh(ctx, cmd)(a.remove(ctx, cmd))
	case cmdToggle:
		return a.refresh(ctx, cmd)(a.toggle(ctx, cmd))
	case cmdAllow:
		return a.refresh(ctx, cmd)(a.allow(ctx, cmd))
	case cmdNew:
		return a.newHook(ctx, cmd)
	case cmdRunLocal:
		return a.runLocal(ctx, cmd)
	case cmdRunSecret:
		return a.runSecret(ctx, cmd)
	}
	return nil, fmt.Errorf("%w: %q", errUnknownCommand, cmd.ID)
}

func (a *app) refresh(ctx context.Context, cmd pluginsdk.CommandRun) func(any, error) (any, error) {
	return func(out any, err error) (any, error) {
		if err == nil && cmd.WorkspaceID != "" {
			a.changed(ctx, cmd.WorkspaceID)
		}
		return out, err
	}
}

func userOnly(cmd pluginsdk.CommandRun) error {
	if cmd.Agent || cmd.Caller != "" {
		return fmt.Errorf("%s: %w", cmd.ID, errUserOnly)
	}
	return nil
}

func (a *app) claim(key string) bool {
	a.runMu.Lock()
	defer a.runMu.Unlock()
	if a.running[key] {
		return false
	}
	if a.running == nil {
		a.running = map[string]bool{}
	}
	a.running[key] = true
	return true
}

func (a *app) release(key string) {
	a.runMu.Lock()
	defer a.runMu.Unlock()
	delete(a.running, key)
}

func within(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, d)
}

func detached(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), storageWait)
}
