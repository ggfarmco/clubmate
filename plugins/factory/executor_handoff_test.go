package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/plugins/internal/agentsapi"
)

const oldSession, nextSession = "agt_a", "agt_x"

type handoffHost struct {
	*memKV
	*fakeHost
}

func (h handoffHost) shows(rows ...agentsapi.Session) {
	h.fakeHost.mu.Lock()
	defer h.fakeHost.mu.Unlock()
	h.replies, h.fails = map[string]any{cmdid.AgentsSessions: rows}, nil
}

func (h handoffHost) closed() []string {
	h.fakeHost.mu.Lock()
	defer h.fakeHost.mu.Unlock()
	var out []string
	for _, c := range h.sent {
		if c.ID == cmdid.AgentsClose {
			out = append(out, c.Args.(map[string]string)["session"])
		}
	}
	return out
}

func (h handoffHost) RunCommandFor(ctx context.Context, _, id, ws string, args any, out any) error {
	return h.RunCommand(ctx, id, ws, args, out)
}

func handedOff(t *testing.T, card string) (handoffHost, *localExecutor, string) {
	t.Helper()
	h := handoffHost{memKV: newMemKV(), fakeHost: &fakeHost{}}
	run := "fs_1"
	require.NoError(t, h.StorageSet(t.Context(), execRunKey("w", run), runRecord{Session: oldSession, Card: card, Started: true}))
	e := newLocalExecutor(h, time.Now)
	e.rowRetry = 20 * time.Millisecond
	t.Cleanup(e.close)
	require.NoError(t, e.load(t.Context()))
	return h, e, run
}

func waitExec(t *testing.T, e *localExecutor, kind string) ExecEvent {
	t.Helper()
	for {
		select {
		case ev := <-e.Events():
			require.NotEqual(t, execEnded, ev.Kind)
			if ev.Kind == kind {
				return ev
			}
		case <-time.After(testutil.Timeout(waitFor)):
			require.FailNow(t, "no event "+kind)
		}
	}
}

func bus(topic string, payload any) contract.Event {
	raw, _ := json.Marshal(payload)
	return contract.Event{Topic: topic, Source: pluginSource + "agents", Payload: raw}
}

func TestARunGoesOnInTheSessionThatItsSessionHandedItsWorkTo(t *testing.T) {
	gone := agentsapi.Session{ID: oldSession, Status: agentsapi.StatusClosed, Turns: 40, Handing: nextSession}
	linked := gone
	linked.HandoffTo = nextSession
	next := agentsapi.Session{ID: nextSession, Status: statusRunning, Turns: 1, HandoffFrom: oldSession}
	successor := bus(agentsapi.TopicSuccessor, agentsapi.Successor{Workspace: "w", Old: oldSession, New: nextSession})

	t.Run("a question of the old session is answered", func(t *testing.T) {
		h, e, run := handedOff(t, "fc_1")
		h.shows(agentsapi.Session{ID: oldSession, Status: statusDone, Turns: 40, Asks: true, Question: "Which one?"})
		e.refresh(t.Context(), oldSession)
		waitExec(t, e, execAsks)
		h.shows(gone)
		e.refresh(t.Context(), oldSession)
		h.shows(linked, next)
		e.busEvent(t.Context(), successor)
		assert.Equal(t, run, waitExec(t, e, execAnswered).Run)
		assert.Equal(t, 1, e.Turn(run))
		assert.True(t, e.Works(nextSession, "fc_1"))
		assert.False(t, e.Works(oldSession, "fc_1"))
		linked.Status = statusIdle
		defer func() { linked.Status = agentsapi.StatusClosed }()
		h.shows(linked, next)
		_, works, err := e.RunFor(t.Context(), "w", oldSession)
		require.NoError(t, err)
		assert.False(t, works)

		again := newLocalExecutor(h, time.Now)
		defer again.close()
		require.NoError(t, again.load(t.Context()))
		assert.True(t, again.Works(nextSession, "fc_1"))
	})
	t.Run("the event is lost", func(t *testing.T) {
		h, e, run := handedOff(t, "")
		h.shows(gone)
		e.refresh(t.Context(), oldSession)
		h.shows(linked, next)
		testutil.Eventually(t, func() bool { return e.Works(nextSession, "") }, waitFor)
		adopted, err := e.Adopt(t.Context(), "w", nextSession, "")
		require.NoError(t, err)
		assert.Equal(t, run, adopted)
	})
	t.Run("the next session calls first", func(t *testing.T) {
		h, e, run := handedOff(t, "fc_1")
		h.shows(gone, next)
		_, _, err := e.RunFor(t.Context(), "w", nextSession)
		require.ErrorIs(t, err, errHandingOff)
		h.shows(linked, next)
		got, ok, err := e.RunFor(t.Context(), "w", nextSession)
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, run, got)
	})
	t.Run("the next session fails", func(t *testing.T) {
		h, e, run := handedOff(t, "fc_1")
		broken := next
		broken.Status, broken.Failure = statusError, &agentsapi.Failure{Line: "no agent"}
		h.shows(linked, broken)
		turn := agentsapi.Turn{Workspace: "w", Session: nextSession, HandoffFrom: oldSession, Turn: 1, Status: statusError, Continues: true}
		e.busEvent(t.Context(), bus(agentsapi.TopicTurn, turn))
		assert.False(t, e.Works(nextSession, "fc_1"))
		turn.Continues = false
		e.busEvent(t.Context(), bus(agentsapi.TopicTurn, turn))
		failed := waitExec(t, e, execFailed)
		assert.Equal(t, run, failed.Run)
		assert.Equal(t, "no agent", failed.Text)
	})
	t.Run("a stop in the middle", func(t *testing.T) {
		h, e, run := handedOff(t, "fc_1")
		h.shows(gone)
		require.ErrorIs(t, e.Stop(t.Context(), run), errHandingOff)
		h.fakeHost.mu.Lock()
		h.fails = map[string]error{cmdid.AgentsSessions: errors.New("no answer")}
		h.fakeHost.mu.Unlock()
		require.Error(t, e.Stop(context.WithoutCancel(t.Context()), run))
		h.shows(linked, next)
		require.NoError(t, e.Stop(t.Context(), run))
		assert.Contains(t, h.closed(), nextSession)
	})
	t.Run("no next session", func(t *testing.T) {
		h, e, run := handedOff(t, "fc_1")
		h.shows(agentsapi.Session{ID: oldSession, Status: agentsapi.StatusClosed})
		e.refresh(t.Context(), oldSession)
		testutil.Eventually(t, func() bool {
			rec, _ := e.recordOf(run)
			return rec.Ended
		}, waitFor)
	})
}
