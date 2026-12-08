package main

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/plugins/agents/acp"
)

func replayApp(t *testing.T, rec record, run func(context.Context) error) (*app, *session, *atomic.Int32) {
	t.Helper()
	a := &app{registry: newRegistry(), ui: map[string]*workspaceUI{rec.Workspace: {restored: true, selected: rec.ID}}}
	a.screenRead = func(context.Context, string) (contract.UIScreen, error) {
		return contract.UIScreen{Workspace: rec.Workspace, OnScreen: []string{"session:" + rec.ID}, Keys: "session:" + rec.ID}, nil
	}
	var calls atomic.Int32
	a.docsRun = func(ctx context.Context, _, _ string, _ map[string]any) error {
		calls.Add(1)
		return run(ctx)
	}
	var s *session
	s = newSession(rec, newEventLog(filepath.Join(t.TempDir(), rec.ID+".jsonl")), true, func(kind string, _ bool) {
		if kind == changeStatus {
			a.settleGatedDocs(s)
		}
	})
	a.sessions[rec.ID] = s
	return a, s, &calls
}

func queuedDocs(s *session) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.rec.GatedDocs)
}

func replaying(s *session) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.replayingDocs
}

func rpcError(code int64, reason string) error {
	e := &jsonrpc2.Error{Code: code, Message: "x"}
	if reason != "" {
		e.SetError(contract.ErrorReason{Reason: reason})
	}
	return e
}

func TestReplayErrorKeepsTheDocOnlyWhenDocsMayBeBack(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		err  error
		mode string
		kept bool
	}{
		"timeout":            {context.DeadlineExceeded, docGateOpen, true},
		"timed-out present":  {context.DeadlineExceeded, docGatePresent, false},
		"outcome unknown":    {rpcError(contract.CodePluginUnavailable, contract.ReasonUnknown), docGateOpen, false},
		"workspace gone":     {rpcError(codeNotFound, contract.ReasonStale), docGateOpen, false},
		"command not loaded": {rpcError(codeNotFound, ""), docGateOpen, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rec := record{ID: "s1", Workspace: "ws", Status: statusDone, GatedDocs: []gatedDoc{{Workspace: "ws", For: "s1", Path: "/r/a.md", Mode: tc.mode}}}
			a, s, calls := replayApp(t, rec, func(context.Context) error { return tc.err })
			a.docRetry = time.Hour

			a.settleGatedDocs(s)

			want := 0
			if tc.kept {
				want = 1
			}
			testutil.Eventually(t, func() bool { return calls.Load() == 1 && !replaying(s) && queuedDocs(s) == want }, 10*time.Second)
		})
	}
}

func TestADocThatDidNotShowIsTriedAgain(t *testing.T) {
	t.Parallel()
	rec := record{ID: "s1", Workspace: "ws", Status: statusDone, GatedDocs: []gatedDoc{{Workspace: "ws", For: "s1", Path: "/r/a.md", Mode: docGateOpen}}}
	var tries atomic.Int32
	a, s, calls := replayApp(t, rec, func(context.Context) error {
		if tries.Add(1) == 1 {
			return context.DeadlineExceeded
		}
		return nil
	})
	a.docRetry = 10 * time.Millisecond

	a.settleGatedDocs(s)

	testutil.Eventually(t, func() bool { return calls.Load() == 2 && !replaying(s) && queuedDocs(s) == 0 }, 3*time.Second)
}

func TestAPlainNotFoundIsNotTriedOnATimer(t *testing.T) {
	t.Parallel()
	rec := record{ID: "s1", Workspace: "ws", Status: statusDone, GatedDocs: []gatedDoc{{Workspace: "ws", For: "s1", Path: "/r/a.md", Mode: docGateOpen}}}
	a, s, calls := replayApp(t, rec, func(context.Context) error { return rpcError(codeNotFound, "") })
	a.docRetry = 10 * time.Millisecond

	a.settleGatedDocs(s)

	testutil.Eventually(t, func() bool { return calls.Load() == 1 && !replaying(s) && queuedDocs(s) == 1 }, time.Second)
	testutil.Never(t, func() bool { return calls.Load() > 1 }, 300*time.Millisecond)
}

func TestDocQueuedAgainDuringItsReplayIsKept(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	rec := record{ID: "s1", Workspace: "ws", Status: statusRunning}
	a, s, calls := replayApp(t, rec, func(context.Context) error { <-release; return nil })
	doc := gatedDoc{Workspace: "ws", For: "s1", Path: "/r/a.md", Mode: docGateOpen}
	require.True(t, s.queueDoc(doc, false))
	s.mu.Lock()
	s.rec.Status = statusDone
	s.mu.Unlock()
	a.settleGatedDocs(s)
	testutil.Eventually(t, func() bool { return calls.Load() == 1 }, 10*time.Second)
	s.mu.Lock()
	s.rec.Status = statusRunning
	s.mu.Unlock()
	require.True(t, s.queueDoc(doc, false))

	close(release)

	testutil.Eventually(t, func() bool { return !replaying(s) && queuedDocs(s) == 1 }, 10*time.Second)
}

func TestLimitResumeThatCannotStartShowsQueuedDocs(t *testing.T) {
	t.Parallel()
	rec := record{ID: "s1", Workspace: "ws", Status: statusError, LimitWait: &limitWait{At: time.Now().Add(-time.Minute)}, GatedDocs: []gatedDoc{{Workspace: "ws", For: "s1", Path: "/r/a.md", Mode: docGateOpen}}}
	a, s, calls := replayApp(t, rec, func(context.Context) error { return nil })
	started := false
	inner := s.changed
	s.changed = func(kind string, save bool) {
		s.mu.Lock()
		if !started && s.rec.LimitWait != nil && s.rec.LimitWait.Fired {
			started, s.running = true, true
		}
		s.mu.Unlock()
		inner(kind, save)
	}

	assert.Zero(t, a.continueLimited("ws", time.Now()))

	testutil.Eventually(t, func() bool { return calls.Load() == 1 && queuedDocs(s) == 0 }, 10*time.Second)
}

func TestPlainNotFoundDropsTheDocAfterFiveTries(t *testing.T) {
	t.Parallel()
	rec := record{ID: "s1", Workspace: "ws", Status: statusDone, GatedDocs: []gatedDoc{{Workspace: "ws", For: "s1", Path: "/r/a.md", Mode: docGateOpen}}}
	a, s, calls := replayApp(t, rec, func(context.Context) error { return rpcError(codeNotFound, "") })
	a.docRetry = time.Hour

	for i := int32(1); i <= maxDocMisses; i++ {
		a.settleGatedDocs(s)
		want := 1
		if i == maxDocMisses {
			want = 0
		}
		testutil.Eventually(t, func() bool { return calls.Load() == i && !replaying(s) && queuedDocs(s) == want }, 10*time.Second)
	}
}

func TestOnlyAQuestionToTheUserShowsQueuedDocs(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		held   bool
		parent bool
		shows  bool
	}{
		"to the user":                   {shows: true},
		"of a held session":             {held: true},
		"of a child its parent answers": {parent: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rec := record{ID: "s1", Workspace: "ws", Status: statusWaiting, GatedDocs: []gatedDoc{{Workspace: "ws", For: "s1", Path: "/r/a.md", Mode: docGateOpen}}}
			if tc.held {
				rec.Held = &heldTurn{Round: 1}
			}
			if tc.parent {
				rec.ParentSession = "p1"
			}
			a, s, calls := replayApp(t, rec, func(context.Context) error { return nil })
			a.sessions["p1"] = &session{rec: record{ID: "p1", Workspace: "ws", Status: statusRunning}}
			s.mu.Lock()
			s.perms["elicitation-1"] = &pendingPermission{elicit: make(chan acp.ElicitationResponse, 1)}
			s.upsert(entryElicitation, "elicitation-1", 1).Elicitation = &elicitation{Mode: acp.ElicitationForm, Message: "Which one?"}
			s.mu.Unlock()

			a.settleGatedDocs(s)

			if tc.shows {
				testutil.Eventually(t, func() bool { return calls.Load() == 1 && queuedDocs(s) == 0 }, 10*time.Second)
				return
			}
			testutil.Never(t, func() bool { return calls.Load() > 0 }, time.Second)
		})
	}
}

func TestReplayTurnIsDroppedWhenItsDocShowsElsewhere(t *testing.T) {
	t.Parallel()
	a, s, _ := replayApp(t, record{ID: "s1", Workspace: "ws", Status: statusDone}, func(context.Context) error { return nil })
	s.expectReplay(gatedDoc{Mode: docGateOpen, Path: "/r/a.md", Turn: 1})

	a.docPresented(docGateOpen, docsPresented{Workspace: "other", Session: "s1", Path: "/r/a.md"})

	s.mu.Lock()
	defer s.mu.Unlock()
	assert.Empty(t, s.replayTurns)
}

func TestDocKeptWhileKeptDocsOpenOpensTooAndLeadsTheChip(t *testing.T) {
	t.Parallel()
	first := gatedDoc{Workspace: "ws", For: "s1", Path: "/r/a.md", Mode: docGateOpen}
	older := gatedDoc{Workspace: "ws", For: "s1", Path: "/r/c.md", Mode: docGateOpen}
	rec := record{ID: "s1", Workspace: "ws", Status: statusDone, OpenOnSelect: []gatedDoc{first, older}}
	release := make(chan struct{})
	a, s, calls := replayApp(t, rec, func(context.Context) error { <-release; return nil })
	a.openOnSelect(s)
	testutil.Eventually(t, func() bool { return calls.Load() == 1 }, 10*time.Second)

	s.keepUnseen([]gatedDoc{{Workspace: "ws", For: "s1", Path: "/r/b.md", Mode: docGateOpen}})
	a.openOnSelect(s)
	close(release)

	testutil.Eventually(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return calls.Load() == 2 && !s.openingDocs && len(s.rec.OpenOnSelect) == 0 &&
			s.rec.DocsLater != nil && s.rec.DocsLater.Lead == "b.md" && len(s.rec.DocsLater.Docs) == 1 && s.rec.DocsLater.Docs[0].Path == "/r/c.md"
	}, 10*time.Second)
}

func TestLaterDocStaysInTheChipWhenItsReplayFails(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		err    error
		missed int
	}{
		"docs plugin down":   {rpcError(contract.CodePluginUnavailable, ""), 0},
		"command not loaded": {rpcError(codeNotFound, ""), 1},
		"the call was slow":  {context.DeadlineExceeded, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc := gatedDoc{Workspace: "ws", For: "s1", Path: "/r/b.md", Mode: docGateOpen}
			other := gatedDoc{Workspace: "ws", For: "s2", Path: "/r/b.md", Mode: docGateOpen}
			rec := record{ID: "s1", Workspace: "ws", Status: statusDone, DocsLater: &docsLater{Lead: "a.md", Docs: []gatedDoc{other, doc}}}
			a, s, calls := replayApp(t, rec, func(context.Context) error { return tc.err })

			err := a.openLaterDoc(s, laterDocValue(doc))

			require.ErrorIs(t, err, errLaterDocDown)
			assert.Equal(t, int32(1), calls.Load())
			want := doc
			want.Missed = tc.missed
			assert.Equal(t, &docsLater{Lead: "a.md", Docs: []gatedDoc{other, want}}, s.snapshot().DocsLater)
		})
	}
}
