package main

import (
	"context"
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
)

var errUserOnly = errors.New("only the user can change this")

type host interface {
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageDelete(ctx context.Context, key string) error
	ListWorkspaces(ctx context.Context) ([]pluginsdk.Workspace, error)
	RunCommand(ctx context.Context, id, workspaceID string, args any, out any) error
	Call(ctx context.Context, method string, params, result any) error
	Invalidate(ctx context.Context, workspaceID, route string, params sdui.Params) error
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

	mu     sync.Mutex
	report *reportConfig
	share  sharing
	shown  dayPreview
}

func newApp(dir string, now func() time.Time) *app {
	return &app{dir: dir, now: now, stop: func() {}, client: relayaddr.NoRedirects(&http.Client{}), build: thisBuild(), machine: thisMachine()}
}

// startOwn starts the life of the plugin's own work. It ends with stop.
func (a *app) startOwn(own context.Context) {
	a.bg, a.stop = context.WithCancel(own)
}

func main() {
	dirs, err := paths.Resolve()
	if err != nil {
		fmt.Fprintln(os.Stderr, "metrics:", err)
		os.Exit(1)
	}
	a := newApp(dirs.SpeedDir(), time.Now)
	pluginsdk.Main(pluginsdk.Plugin{
		Init: func(ctx context.Context, h *pluginsdk.Host) error {
			a.startOwn(h.Own("measure and share the speed"))
			a.addRoutes(h)
			return a.init(ctx, h)
		},
		Command: func(ctx context.Context, _ *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
			return a.command(ctx, cmd)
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
	if !cmd.IsOwnerHere() {
		return nil, errUserOnly
	}
	switch cmd.ID {
	case "metrics.report.set":
		var args reportArgs
		if err := cmd.Decode(&args); err != nil {
			return nil, err
		}
		return a.setReport(ctx, args)
	case "metrics.report.off":
		return struct{}{}, a.endReport(ctx)
	case "metrics.consent":
		var args consentArgs
		if err := cmd.Decode(&args); err != nil {
			return nil, err
		}
		return struct{}{}, a.setConsent(ctx, args)
	case "metrics.preview":
		var args previewArgs
		if err := cmd.Decode(&args); err != nil {
			return nil, err
		}
		body, err := a.preview(args)
		return previewState{Document: body}, err
	}
	return nil, fmt.Errorf("unknown command %q", cmd.ID)
}

func logError(what string, err error) {
	pluginsdk.LogError("metrics", what, err)
}
