package main

import (
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"sync"
	"sync/atomic"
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

func gatesHost(t *testing.T, reads *atomic.Int32, stored func() string, block func()) *app {
	t.Helper()
	h := scriptedHost(t, func(method, key string) any {
		if method != "storage.get" || key != gatesKey {
			return nil
		}
		reads.Add(1)
		id := stored()
		if block != nil {
			block()
		}
		return map[string]any{"found": true, "value": []map[string]any{{"id": id, "repo": "/r", "point": "land", "into": "any", "graph": "g"}}}
	})
	return &app{host: h, stateDir: t.TempDir(), registry: newRegistry()}
}

func TestGatesAreReadFromStorageOnceUntilTheyAreSaved(t *testing.T) {
	t.Parallel()
	var reads atomic.Int32
	var current atomic.Value
	current.Store("gt_1")
	a := gatesHost(t, &reads, func() string { return current.Load().(string) }, nil)

	for range 3 {
		gates, err := a.gates(t.Context())
		require.NoError(t, err)
		require.Len(t, gates, 1)
		assert.Equal(t, "gt_1", gates[0].ID)
	}
	assert.EqualValues(t, 1, reads.Load())

	current.Store("gt_2")
	require.NoError(t, a.saveGates(t.Context(), []gateConfig{{ID: "gt_2", Repo: "/r", Point: gatePointLand, Into: "any", Graph: "g"}}))
	gates, err := a.gates(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "gt_2", gates[0].ID)
	assert.EqualValues(t, 2, reads.Load())

	gates[0].ID = "mutated"
	again, err := a.gates(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "gt_2", again[0].ID)
	assert.EqualValues(t, 2, reads.Load())
}

func TestGatesReadThatRacesASaveIsNotCached(t *testing.T) {
	t.Parallel()
	var reads atomic.Int32
	inRead, release := make(chan struct{}), make(chan struct{})
	a := gatesHost(t, &reads, func() string { return "gt_old" }, func() {
		if reads.Load() == 1 {
			close(inRead)
			<-release
		}
	})
	done := make(chan []gateConfig)
	go func() {
		gates, _ := a.gates(t.Context())
		done <- gates
	}()
	<-inRead

	a.dropGatesCache()
	close(release)
	<-done
	_, err := a.gates(t.Context())

	require.NoError(t, err)
	assert.EqualValues(t, 2, reads.Load())
}
