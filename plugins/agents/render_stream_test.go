package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/procgroups"
)

type renderLog struct {
	mu    sync.Mutex
	slots map[string][]string
}

func (l *renderLog) of(slot string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.slots[slot]...)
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

func TestStreamedTextRedrawsTheTranscriptAndTheListAtMostOnceASecond(t *testing.T) {
	t.Parallel()
	a, log, repo := renderApp(t)
	clock := &fakeClock{now: time.Unix(0, 0)}
	a.clock = clock
	now := time.Now().UTC()
	other := a.addSession(record{ID: "agt_other", Workspace: "w", Worktree: repo, Agent: agentClaude, Status: statusDone, Title: "other", CreatedAt: now, UpdatedAt: now}, true, nil)
	s := a.addSession(record{ID: "agt_live", Workspace: "w", Worktree: repo, Agent: agentClaude, Status: statusRunning, Title: "live", CreatedAt: now.Add(time.Second), UpdatedAt: now}, true, nil)
	s.running = true
	a.present["w"] = true
	p := a.workspaceState("w")
	p.restored, p.selected = true, "agt_live"
	require.NoError(t, a.render(t.Context(), "w"))
	lists, transcripts := len(log.of(sidebarSlot)), len(log.of(mainSlot))

	const frames = 25
	for i := range frames {
		other.mu.Lock()
		other.rec.Title = "renamed " + strconv.Itoa(i)
		other.mu.Unlock()
		s.update(json.RawMessage(`{"update":{"sessionUpdate":"agent_message_chunk","messageId":"m","content":{"type":"text","text":"word "}}}`))
		clock.advance(renderEvery)
	}

	assert.Equal(t, frames, len(log.of(mainSlot))-transcripts)
	assert.LessOrEqual(t, len(log.of(sidebarSlot))-lists, int(frames*renderEvery/time.Second)+1)

	clock.advance(time.Second)
	clock.advance(renderEvery)

	sidebars := log.of(sidebarSlot)
	assert.Contains(t, sidebars[len(sidebars)-1], "renamed "+strconv.Itoa(frames-1))
}

func TestStreamedTextOfASessionNotOnScreenRedrawsAtMostOnceASecond(t *testing.T) {
	t.Parallel()
	a, log, repo := renderApp(t)
	clock := &fakeClock{now: time.Unix(0, 0)}
	a.clock = clock
	now := time.Now().UTC()
	a.addSession(record{ID: "agt_shown", Workspace: "w", Worktree: repo, Agent: agentClaude, Status: statusDone, Title: "shown", CreatedAt: now, UpdatedAt: now}, true, nil)
	s := a.addSession(record{ID: "agt_live", Workspace: "w", Worktree: repo, Agent: agentClaude, Status: statusRunning, Title: "live", CreatedAt: now.Add(time.Second), UpdatedAt: now}, true, nil)
	s.running = true
	a.present["w"] = true
	p := a.workspaceState("w")
	p.restored, p.selected = true, "agt_shown"
	require.NoError(t, a.render(t.Context(), "w"))
	reads := len(log.of("workspace.get"))

	const frames = 30
	for range frames {
		s.update(json.RawMessage(`{"update":{"sessionUpdate":"agent_message_chunk","messageId":"m","content":{"type":"text","text":"word "}}}`))
		clock.advance(renderEvery)
	}

	assert.LessOrEqual(t, len(log.of("workspace.get"))-reads, reads*(int(frames*renderEvery/time.Second)+1))
}

func TestRenderThatTimedOutIsDrawnAgainAfterTheSettleWithoutAnotherEvent(t *testing.T) {
	t.Parallel()
	open := make(chan struct{})
	a, log, _ := renderAppWith(t, func(string) error {
		select {
		case <-open:
			return nil
		case <-t.Context().Done():
			return t.Context().Err()
		}
	})
	clock := &fakeClock{now: time.Unix(0, 0)}
	a.clock = clock
	a.renderFor = 20 * time.Millisecond
	a.present["w"] = true

	a.kick("w")
	clock.advance(renderEvery)
	assert.Empty(t, log.of(sidebarSlot))
	close(open)
	a.renderFor = 0

	clock.advance(listEvery)
	clock.advance(renderEvery)

	assert.NotEmpty(t, log.of(sidebarSlot))
}

func TestRefusedSlotDoesNotStopTheNextOnesAndIsNotRetried(t *testing.T) {
	t.Parallel()
	var refused atomic.Bool
	a, log, _ := renderAppWith(t, func(slot string) error {
		if slot == foldersSlot && refused.CompareAndSwap(false, true) {
			return errors.New("invalid sdui tree")
		}
		return nil
	})
	clock := &fakeClock{now: time.Unix(0, 0)}
	a.clock = clock
	a.present["w"] = true

	a.kick("w")
	clock.advance(renderEvery)
	sidebars, mains := len(log.of(sidebarSlot)), len(log.of(mainSlot))
	clock.advance(listEvery)
	clock.advance(renderEvery)

	assert.Equal(t, 1, sidebars)
	assert.Equal(t, 1, mains)
	assert.Len(t, log.of(sidebarSlot), sidebars)
}
