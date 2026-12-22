package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	"clubmate/internal/paths"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/relayaddr"
)

const (
	checkEvery  = 10 * time.Minute
	callTimeout = 20 * time.Second
	viaCore     = "core"
)

var errUserOnly = errors.New("only the user can change this")

type host interface {
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageDelete(ctx context.Context, key string) error
	ListWorkspaces(ctx context.Context) ([]pluginsdk.Workspace, error)
	RunCommand(ctx context.Context, id, workspaceID string, args any, out any) error
	Call(ctx context.Context, method string, params, result any) error
	Render(ctx context.Context, workspaceID, slot string, n sdui.Node) (int64, error)
}

type app struct {
	h       host
	dir     string
	now     func() time.Time
	bg      context.Context
	stop    context.CancelFunc
	client  *http.Client
	build   build
	machine machine

	runMu sync.Mutex
	retry time.Time

	sendMu    sync.Mutex
	consentMu sync.Mutex

	renderMu sync.Mutex

	mu     sync.Mutex
	report *reportConfig
	share  sharing
	shown  dayPreview
}

func newApp(dir string, now func() time.Time) *app {
	bg, stop := context.WithCancel(context.Background())
	return &app{dir: dir, now: now, bg: bg, stop: stop, client: relayaddr.NoRedirects(&http.Client{}), build: thisBuild(), machine: thisMachine()}
}

func main() {
	dirs, err := paths.Resolve()
	if err != nil {
		fmt.Fprintln(os.Stderr, "metrics:", err)
		os.Exit(1)
	}
	a := newApp(dirs.SpeedDir(), time.Now)
	pluginsdk.Main(pluginsdk.Plugin{
		Init: func(ctx context.Context, h *pluginsdk.Host) error { return a.init(ctx, h) },
		Command: func(ctx context.Context, _ *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
			return a.command(ctx, cmd)
		},
		UIEvent: func(ctx context.Context, _ *pluginsdk.Host, ev pluginsdk.UIEvent) (any, error) {
			return a.uiEvent(ctx, ev)
		},
		Shutdown: func(context.Context, *pluginsdk.Host) { a.stop() },
	})
}

func (a *app) init(ctx context.Context, h host) error {
	if err := a.load(ctx, h); err != nil {
		return err
	}
	if err := a.loadSharing(ctx); err != nil {
		return err
	}
	go a.loop(a.bg, "write the speed report", a.runReport)
	go a.loop(a.bg, "share speed data", a.runSharing)
	return nil
}

func (a *app) loop(ctx context.Context, what string, run func(context.Context) error) {
	t := time.NewTicker(checkEvery)
	defer t.Stop()
	for {
		logError(what, run(ctx))
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (a *app) command(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if !byUser(cmd.Agent, cmd.Caller, cmd.Via) {
		return nil, errUserOnly
	}
	switch cmd.ID {
	case "metrics.report.set":
		var args reportArgs
		if err := decode(cmd.Args, &args); err != nil {
			return nil, err
		}
		return a.setReport(ctx, args)
	case "metrics.report.off":
		return struct{}{}, a.endReport(ctx)
	case "metrics.consent":
		var args consentArgs
		if err := decode(cmd.Args, &args); err != nil {
			return nil, err
		}
		return struct{}{}, a.setConsent(ctx, args)
	case "metrics.preview":
		var args previewArgs
		if err := decode(cmd.Args, &args); err != nil {
			return nil, err
		}
		body, err := a.preview(args)
		return previewState{Document: body}, err
	}
	return nil, fmt.Errorf("unknown command %q", cmd.ID)
}

func byUser(agent bool, caller, via string) bool {
	return !agent && caller == "" && (via == "" || via == viaCore)
}

func decode(raw json.RawMessage, out any) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("invalid args: %w", err)
	}
	return nil
}

func logError(what string, err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "metrics: %s: %v\n", what, err)
	}
}
