package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"

	"github.com/stretchr/testify/require"
)

func TestRemoteBaseChanges(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	// Before the card: the background pass reads it for a card at a gate.
	e.a.reviewTree = func(string) (string, bool) { return dir, true }
	c, r := e.a.waitAtGate(t, b)
	one := writeFile(t, filepath.Join(dir, "one.md"), "one")
	two := writeFile(t, filepath.Join(dir, "two.md"), "two")
	set := func(a, b string) {
		_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error { c.Attachments = []Attachment{{Path: a}, {Path: b}}; return nil })
		require.NoError(t, err)
	}
	set(one, two)
	params := sdui.Params{paramCard: c.ID, "request": r.ID}
	owner := contract.Subject{Person: contract.PersonOwner, Kind: contract.KindApp, Rights: []string{contract.RightBoardWatch}}
	screen := func(route string) sdui.Screen {
		req := pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: route, Params: params}
		draw := e.a.cardScreen
		if route == screenChanges {
			draw = e.a.changesScreen
		}
		got, err := draw(t.Context(), req)
		require.NoError(t, err)
		_, err = internalsdui.CompileScreen(got, nil, nil)
		require.NoError(t, err)
		return got
	}
	fixture := map[string]any{}
	fixture["pending"] = screen(screenChanges)
	e.fx.Diffs[c.ID] = DiffStat{ResolvedBase: "aaa", Tip: "bbb", Files: 2, Patch: "diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1 @@\n-old\n+new\ndiff --git a/b b/b\nBinary files a/b and b/b differ\n"}
	fixture["changes"] = screen(screenChanges)
	for _, route := range []string{screenCard, screenGate} {
		draw := screen(route)
		fixture[route] = draw
		for _, input := range draw.Tree.Children {
			nodes := findNodes(input, func(n sdui.Node) bool { return n.Props["action"] == actionChanges })
			require.NotEmpty(t, nodes, route)
			ev := pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: testWS, Route: route, Params: params, NodeID: nodes[0].ID, Action: actionChanges}
			_, err := e.a.changesPress(t.Context(), ev)
			require.Error(t, err)
			ev.By = owner
			got, err := e.a.changesPress(t.Context(), ev)
			require.NoError(t, err)
			require.Equal(t, screenChanges, got.Nav.Push.Route)
			fixture[route+"-"+input.When.Input] = got
		}
	}
	gate := screen(screenGate)
	events := []pluginsdk.UIEvent{}
	for _, node := range findNodes(gate.Tree, func(n sdui.Node) bool {
		return n.Props["action"] == actionStepDoc || n.Props["action"] == actionKey && strings.HasSuffix(n.ID, "/first")
	}) {
		action := node.Props["action"].(string)
		ev := pluginsdk.UIEvent{WorkspaceID: testWS, Route: screenGate, Params: params, NodeID: node.ID, Action: action, By: owner}
		want := two
		if action == actionKey {
			want = one
			ev.Value = []byte(`"v"`)
		} else if node.Type == "list" {
			ev.Value = []byte(`"1"`)
		} else if !strings.HasSuffix(node.ID, "/1") {
			continue
		}
		got, err := e.a.cardPress(t.Context(), ev)
		require.NoError(t, err, node.ID)
		require.Nil(t, got.Value)
		require.Equal(t, navTo(place{"docs.doc", sdui.Params{"path": want}}), got.Nav)
		events = append(events, ev)
		fixture[node.Type+"-doc"] = got
		denied := ev
		denied.By = contract.Subject{}
		blocked, err := e.a.cardPress(t.Context(), denied)
		require.Error(t, err)
		require.Nil(t, blocked.Nav)
	}
	require.GreaterOrEqual(t, len(events), 3)
	set(two, one)
	for _, ev := range events {
		got, err := e.a.cardPress(t.Context(), ev)
		require.Error(t, err)
		require.Nil(t, got.Nav)
	}
	set(writeFile(t, filepath.Join(t.TempDir(), "outside.md"), "out"), two)
	now, _ := e.a.store.card(testWS, c.ID)
	require.Len(t, e.a.stepDocs(t.Context(), testWS, now, c.Step), 1)
	e.followWithFinalGate(b)
	_, err = gateAnswerCommand(e.a, t.Context(), userCmd(gateAnswerArgs{Card: c.ID, Verdict: verdictApprove}), gateAnswerArgs{Card: c.ID, Verdict: verdictApprove})
	require.NoError(t, err)
	now, _ = e.a.store.card(testWS, c.ID)
	final, ok := e.a.openGateOf(testWS, now)
	require.True(t, ok)
	require.Equal(t, "merge", final.Step)
	params = sdui.Params{paramCard: c.ID, "request": final.ID}
	finalTree := screen(screenGate)
	fixture["finalGate"] = finalTree
	for _, input := range finalTree.Tree.Children {
		nodes := findNodes(input, func(n sdui.Node) bool { return n.Props["action"] == actionChanges })
		require.NotEmpty(t, nodes)
		got, err := e.a.changesPress(t.Context(), pluginsdk.UIEvent{WorkspaceID: testWS, Route: screenGate, Params: params, NodeID: nodes[0].ID, Action: actionChanges, By: owner})
		require.NoError(t, err)
		require.Equal(t, screenChanges, got.Nav.Push.Route)
		fixture["finalGate-"+input.When.Input] = got
	}
	still, ok := e.a.openGateOf(testWS, now)
	require.True(t, ok)
	require.Equal(t, final.ID, still.ID)
	if path := os.Getenv("FACTORY_SCREEN_EXPORT"); path != "" {
		data, err := json.MarshalIndent(fixture, "", "  ")
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(path, data, 0600))
	}
}

func TestDiffSourceAndCatalog(t *testing.T) {
	for _, n := range []int{2000, 2001} {
		e := newLocalExecutor(nil, time.Now)
		e.git = func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if args[1] == "--numstat" {
				return []byte("1\t2\ta\n-\t-\tb\n"), nil
			}
			return []byte(strings.Repeat("+x\n", n)), nil
		}
		d := DiffStat{ResolvedBase: "a", Tip: "b"}
		require.NoError(t, e.fillDiff(t.Context(), "", &d))
		require.Equal(t, n > 2000, d.Truncated)
		require.Equal(t, 2000, strings.Count(d.Patch, "\n"))
		require.Equal(t, 2, d.Files)
		require.NoError(t, internalsdui.Validate(changesTree(d, nil)))
		e.close()
	}
	for _, err := range []error{nil, ErrNotReady, errors.New("failed")} {
		require.NoError(t, internalsdui.Validate(changesTree(DiffStat{ResolvedBase: "a", Tip: "b"}, err)))
	}
}

func TestChangesDiscardMovedRefs(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) { gitIn(t, dir, args...) }
	git("init", "-b", "main")
	git("config", "user.name", "Test")
	git("config", "user.email", "test@example.invalid")
	git("config", "commit.gpgsign", "false")
	commit := func(name, content string) {
		writeFile(t, filepath.Join(dir, name), content)
		git("add", name)
		git("commit", "-m", name)
	}
	commit("a", "old\n")
	git("checkout", "-b", "card")
	commit("a", "new\n")
	commit("b", "two\n")
	e := newLocalExecutor(nil, time.Now)
	defer e.close()
	original := e.git
	var move atomic.Bool
	e.git = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		raw, err := original(ctx, dir, args...)
		if args[0] == "diff" && args[1] == "--no-ext-diff" && move.Swap(false) {
			if err := os.WriteFile(filepath.Join(dir, "b"), []byte("four\n"), 0600); err != nil {
				return nil, err
			}
			_, err = runGit(ctx, dir, "commit", "-am", "move")
		}
		return raw, err
	}
	e.cards["card"] = cardRecord{Worktree: dir, Base: "main"}
	first, err := e.ReadDiff(t.Context(), "card", "main")
	require.NoError(t, err)
	require.Equal(t, 2, first.Files)
	require.Contains(t, first.Patch, "-old")
	require.Contains(t, first.Patch, "+two")
	git("branch", "-f", "main", "HEAD~1")
	current, err := e.Diff(t.Context(), "card", "main")
	require.ErrorIs(t, err, ErrNotReady)
	require.Empty(t, current.Patch)
	// Wait for the refresh requested by Diff before moving the tip.
	select {
	case <-e.Events():
	case <-time.After(testutil.Timeout(time.Second)):
		t.Fatal("missing initial diff")
	}
	select {
	case <-e.Events():
	case <-time.After(testutil.Timeout(time.Second)):
		t.Fatal("missing base refresh")
	}
	next, err := e.ReadDiff(t.Context(), "card", "main")
	require.NoError(t, err)
	require.NotEqual(t, first.ResolvedBase, next.ResolvedBase)
	require.Equal(t, first.Tip, next.Tip)
	require.Equal(t, 1, next.Files)
	commit("b", "three\n")
	move.Store(true)
	stale, err := e.ReadDiff(t.Context(), "card", "main")
	require.ErrorIs(t, err, ErrNotReady)
	require.Empty(t, stale.Patch)
	fresh, err := e.ReadDiff(t.Context(), "card", "main")
	require.NoError(t, err)
	require.Contains(t, fresh.Patch, "+four")
	require.NotContains(t, fresh.Patch, "+three")
}

type changesUI struct {
	*fakeUI
	refreshes int
}

func (u *changesUI) Invalidate(_ context.Context, ws, route string, _ sdui.Params) error {
	if ws == testWS && route == screenChanges {
		u.refreshes++
	}
	return nil
}

func TestChangesRefresh(t *testing.T) {
	e := newScreenEnv(t)
	c, _ := e.a.waitAtGate(t, e.board())
	e.a.stopWork() // Deliver and flush each event synchronously.
	e.a.reviewTree = func(id string) (string, bool) { return t.TempDir(), id == c.ID }
	ui := &changesUI{fakeUI: e.ui}
	e.a.uiHost = ui
	req := pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: screenChanges, Params: sdui.Params{paramCard: c.ID}}
	draw := func() string {
		s, err := e.a.changesScreen(t.Context(), req)
		require.NoError(t, err)
		raw, err := json.Marshal(s.Tree)
		require.NoError(t, err)
		return string(raw)
	}
	require.Contains(t, draw(), readsDiff)
	e.a.flush(t.Context(), testWS)
	previous := readsDiff
	for _, tip := range []string{"abc", "def"} {
		before := ui.refreshes
		patch := "diff --git a/a b/a\n@@ -1 +1 @@\n-a\n+patch-" + tip + "\n"
		e.fx.Diffs[c.ID] = DiffStat{ResolvedBase: "aaa", Tip: tip, Files: 1, Patch: patch}
		e.a.applyEvent(t.Context(), ExecEvent{Kind: execDiff, Workspace: testWS, Card: c.ID})
		e.a.flush(t.Context(), testWS)
		require.Greater(t, ui.refreshes, before)
		got := draw()
		require.NotContains(t, got, previous)
		previous = "patch-" + tip
		require.Contains(t, got, previous)
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}
