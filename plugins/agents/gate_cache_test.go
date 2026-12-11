package main

import (
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/graphs"
)

func scriptedHost(t *testing.T, handle func(method, key string) any) *pluginsdk.Host {
	t.Helper()
	coreSide, pluginSide := net.Pipe()
	core := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(coreSide), jsonrpc2.HandlerWithError(func(_ context.Context, _ *jsonrpc2.Conn, req *jsonrpc2.Request) (any, error) {
		var p struct{ Key string }
		if req.Params != nil {
			_ = json.Unmarshal(*req.Params, &p)
		}
		return handle(req.Method, p.Key), nil
	}))
	t.Cleanup(func() { core.Close() })
	ready := make(chan *pluginsdk.Host, 1)
	go func() {
		_ = pluginsdk.RunConn(t.Context(), pluginSide, pluginsdk.Plugin{
			Init: func(_ context.Context, h *pluginsdk.Host) error {
				ready <- h
				return nil
			},
		})
	}()
	require.NoError(t, core.Call(t.Context(), "plugin.initialize", map[string]any{"protocol": 1, "pluginId": "test"}, nil))
	return <-ready
}

func TestStaleGatesReadDoesNotReplaceTheSavedGates(t *testing.T) {
	t.Parallel()
	a := &app{stateDir: t.TempDir()}
	gen := a.gatesGen.Load()

	a.keepGates([]gateConfig{{ID: "gt_new"}})
	a.keepReadGates([]gateConfig{{ID: "gt_old"}}, gen)
	a.keepReadGates([]gateConfig{{ID: "gt_old"}}, a.gatesGen.Load())

	assert.Equal(t, []gateConfig{{ID: "gt_new"}}, *a.lastGatesRead())
	raw := (&app{stateDir: a.stateDir}).lastGatesRead()
	require.NotNil(t, raw)
	assert.Equal(t, []gateConfig{{ID: "gt_new"}}, *raw)
	assert.FileExists(t, filepath.Join(a.stateDir, lastGatesFile))
}

func TestTrustWithdrawalComesAfterThePostItRacesWith(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var calls []string
	posting := make(chan struct{})
	release := make(chan struct{})
	h := scriptedHost(t, func(method, _ string) any {
		switch method {
		case "notify.post":
			close(posting)
			<-release
		case "bus.publish":
		default:
			return nil
		}
		mu.Lock()
		calls = append(calls, method)
		mu.Unlock()
		return nil
	})
	s := newSession(record{ID: "agt_1", Workspace: "ws", Held: &heldTurn{Gate: "gt_1", Wait: graphs.ErrGateGraphChanged.Error()}}, nil, false, func(string, bool) {})
	a := &app{host: h, notes: newNotifier(h, ""), sessions: map[string]*session{"agt_1": s}}

	a.trustSynced("ws")
	<-posting
	s.mu.Lock()
	s.rec.Held = nil
	s.mu.Unlock()
	a.trustSynced("ws")
	close(release)

	testutil.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(calls) == 2
	}, 10*time.Second)
	assert.Equal(t, []string{"notify.post", "bus.publish"}, calls)
}
