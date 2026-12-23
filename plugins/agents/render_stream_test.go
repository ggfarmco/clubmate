package main

import (
	"context"
	"encoding/json"
	"net"
	"sync"
	"testing"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/procgroups"
)

type renderLog struct {
	mu    sync.Mutex
	slots map[string][]string
}

func renderApp(t testing.TB) (*app, *renderLog, string) {
	t.Helper()
	return renderAppWith(t, nil)
}

func renderAppWith(t testing.TB, hook func(slot string) error) (*app, *renderLog, string) {
	t.Helper()
	repo, log := t.TempDir(), &renderLog{slots: map[string][]string{}}
	coreSide, pluginSide := net.Pipe()
	handler := jsonrpc2.Handler(jsonrpc2.HandlerWithError(func(_ context.Context, _ *jsonrpc2.Conn, req *jsonrpc2.Request) (any, error) {
		switch req.Method {
		case "workspace.get":
			log.mu.Lock()
			log.slots[req.Method] = append(log.slots[req.Method], "")
			log.mu.Unlock()
			return map[string]any{"id": "w", "name": "w", "folders": []map[string]any{{"path": repo}}}, nil
		case "ui.render":
			var p struct{ Slot string }
			if err := json.Unmarshal(*req.Params, &p); err != nil {
				return nil, err
			}
			if hook != nil {
				if err := hook(p.Slot); err != nil {
					return nil, err
				}
			}
			log.mu.Lock()
			defer log.mu.Unlock()
			log.slots[p.Slot] = append(log.slots[p.Slot], string(*req.Params))
		}
		return nil, nil
	}))
	if hook != nil {
		handler = jsonrpc2.AsyncHandler(handler)
	}
	core := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(coreSide), handler)
	t.Cleanup(func() { _ = core.Close() })
	ready := make(chan *pluginsdk.Host, 1)
	ctx := t.Context()
	go func() {
		_ = pluginsdk.RunConn(ctx, pluginSide, pluginsdk.Plugin{Init: func(_ context.Context, h *pluginsdk.Host) error {
			ready <- h
			return nil
		}})
	}()
	require.NoError(t, core.Call(ctx, "plugin.initialize", map[string]any{"protocol": 1, "pluginId": "agents"}, nil))
	h := <-ready
	a := &app{host: h, stateDir: t.TempDir(), registry: newRegistry(), uiState: newUIState(), reviews: newReviewBoard(), watchdog: newWatchdog(), olderAfter: olderAfter}
	a.graphs = a.newGraphs(h)
	a.groups = procgroups.New(a.stateDir, termGrace)
	a.notes = newNotifier(h, a.stateDir)
	a.wire()
	return a, log, repo
}
