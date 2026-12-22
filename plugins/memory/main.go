package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
)

var errNotReady = errors.New("memory plugin not ready, try again")

type host interface {
	RunCommand(ctx context.Context, id, workspaceID string, args any, out any) error
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	Subscribe(ctx context.Context, pattern string, after int64) (string, error)
	Publish(ctx context.Context, topic string, payload any) (pluginsdk.Event, error)
	ListWorkspaces(ctx context.Context) ([]pluginsdk.Workspace, error)
	Call(ctx context.Context, method string, params, result any) error
}

type handler func(ctx context.Context, cmd pluginsdk.CommandRun) (any, error)

type app struct {
	h      host
	store  *Store
	now    func() time.Time
	repoOf func(ctx context.Context, worktree string) (string, error)
	ready  chan struct{}

	claudeDir string
	bg        context.Context
	stop      context.CancelFunc

	mu        sync.Mutex
	worktrees map[sessionIn]string

	engineMu sync.Mutex
	eng      map[string]engineState
	legacy   *engineState
	wake     chan struct{}

	secretValues atomic.Int64

	switchMu   sync.Mutex
	importMu   sync.Mutex
	baselineMu sync.Mutex
}

func newApp() *app {
	bg, stop := context.WithCancel(context.Background())
	home, _ := os.UserHomeDir()
	a := &app{now: time.Now, repoOf: primaryRepo, ready: make(chan struct{}), worktrees: map[sessionIn]string{}, wake: make(chan struct{}, 1), claudeDir: filepath.Join(home, ".claude"), bg: bg, stop: stop}
	a.secretValues.Store(valuesUnknown)
	return a
}

func main() {
	a := newApp()
	pluginsdk.Main(pluginsdk.Plugin{Init: a.init, Command: a.command, BusEvent: a.busEvent, Shutdown: a.shutdown})
}

func (a *app) init(ctx context.Context, h *pluginsdk.Host) error {
	dir := pluginsdk.StateDir()
	if dir == "" {
		return errors.New("no plugin state dir")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	st, err := OpenStore(ctx, filepath.Join(dir, "memory.db"))
	if err != nil {
		return err
	}
	if err := a.start(ctx, h, st); err != nil {
		return err
	}
	go a.dailyLoop(a.bg)
	return nil
}

func (a *app) start(ctx context.Context, h host, st *Store) error {
	a.h, a.store = h, st
	st.now = a.now
	if err := a.loadEngine(ctx); err != nil {
		return err
	}
	close(a.ready)
	ready, err := h.Publish(ctx, "memory.ready", nil)
	if err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, secretsapi.TopicChanged, ready.Seq); err != nil {
		return err
	}
	go a.countSecrets(a.bg)
	logError("convert the memory engine", a.migrateEngine(ctx))
	a.wakePublisher()
	go a.publishLoop(a.bg)
	return nil
}

func (a *app) shutdown(context.Context, *pluginsdk.Host) {
	a.stop()
	if a.store != nil {
		logError("close store", a.store.Close())
	}
}

var agentTools = map[string]bool{
	cmdid.MemorySearch:         true,
	cmdid.MemoryGet:            true,
	cmdid.MemoryWrite:          true,
	cmdid.MemoryForget:         true,
	cmdid.MemoryExport:         true,
	cmdid.MemoryTidyCandidates: true,
}

func (a *app) handlers() map[string]handler {
	return map[string]handler{
		cmdid.MemorySearch:         a.searchCmd,
		cmdid.MemoryGet:            a.getCmd,
		cmdid.MemoryWrite:          a.writeCmd,
		cmdid.MemoryForget:         a.forgetCmd,
		cmdid.MemoryExport:         a.exportCmd,
		cmdid.MemoryImport:         a.importCmd,
		cmdid.MemoryEngine:         a.engineCmd,
		cmdid.MemoryBlock:          a.blockCmd,
		cmdid.MemoryPaths:          a.pathsCmd,
		cmdid.MemoryTidyCandidates: a.tidyCandidatesCmd,
		cmdid.MemoryNotes:          a.notesCmd,
		cmdid.MemoryApply:          a.applyCmd,
		cmdid.MemoryReport:         a.reportCmd,
	}
}

func (a *app) command(ctx context.Context, _ *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	select {
	case <-a.ready:
	case <-ctx.Done():
		return nil, errNotReady
	}
	fn, ok := a.handlers()[cmd.ID]
	if !ok {
		return nil, fmt.Errorf("unknown command %q", cmd.ID)
	}
	if agentTools[cmd.ID] && (cmd.Agent || cmd.Caller != "") && !a.on(cmd.WorkspaceID) {
		return nil, errEngineFiles
	}
	return fn(ctx, cmd)
}

func decode(raw json.RawMessage, v any) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return json.Unmarshal(raw, v)
}

func logError(what string, err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "memory: %s: %v\n", what, err)
	}
}
