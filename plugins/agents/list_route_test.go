package main_test

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

func TestNewScreenKeepsOneSession(t *testing.T) {
	f := start(t, map[string]any{"resume": true, "prompt": []map[string]any{{"echo": true}}})
	root := newRepo(t)
	ws := f.workspace(t, root)
	ctx := t.Context()
	client := f.h.ScreenClient(t)
	index, err := client.Open(ctx, ws, "agents.offline", nil)
	require.NoError(t, err)
	require.Contains(t, string(index.Tree()), "agents.new?root=")
	params := sdui.Params{"root": root}
	form, err := client.Open(ctx, ws, "agents.new", params)
	require.NoError(t, err)
	require.Contains(t, string(form.Tree()), "models")
	id := "agt_1234567890abcdef"
	value := map[string]any{"session": id, "text": "Only once", "root": root}
	for range 2 {
		got := act(t, form, "start", "start", value)
		require.Contains(t, got.Nav.Replace.Params, "session")
		require.Equal(t, id, got.Nav.Replace.Params["session"])
	}
	f.waitStarted(t, ws, id)
	f.waitStatus(t, ws, id, "done")
	f.waitSaved(t, ws)
	require.NoError(t, f.h.Sup.SetEnabled(ctx, "agents", false))
	require.NoError(t, f.h.Sup.SetEnabled(ctx, "agents", true))
	testutil.Eventually(t, func() bool { return f.run(t, ws, "agents.sessions", map[string]any{}, nil) == nil }, restartWait)
	again, err := client.Open(ctx, ws, "agents.new", params)
	require.NoError(t, err)
	act(t, again, "start", "start", value)
	var sessions []json.RawMessage
	require.NoError(t, f.run(t, ws, "agents.sessions", map[string]any{}, &sessions))
	require.Len(t, sessions, 1)
	require.Contains(t, string(sessions[0]), id)
	require.Len(t, f.calls(t, "session/prompt"), 1)
	value["text"] = "A different message"
	require.False(t, act(t, again, "start", "start", value).OK)
}

func TestListScreensAndInbox(t *testing.T) {
	f := start(t, map[string]any{})
	root := newRepo(t)
	ws := f.workspace(t, root)
	ctx := t.Context()
	a, b := f.h.ScreenClient(t), f.h.ScreenClient(t)
	one, err := a.Open(ctx, ws, "agents.list", nil)
	require.NoError(t, err)
	two, err := b.Open(ctx, ws, "agents.list", nil)
	require.NoError(t, err)
	got := act(t, one, "folders", "folder.newSession", "wt:"+root)
	require.True(t, got.OK, got.Message)
	require.Equal(t, root, got.Nav.Push.Params["root"])
	require.Equal(t, "agents.new", got.Nav.Push.Route)
	id := f.newSession(t, ws)
	one.Wait(t, shows(id))
	two.Wait(t, shows(id))
	for _, key := range []string{"needsYou", "mine", "runs", "closed", "scheduled", "cards", "otherRuns", "service", "older"} {
		require.Contains(t, string(one.Tree()), "\"key\":\""+key+"\"")
	}
	f.waitStarted(t, ws, id)
	require.True(t, act(t, one, "sessions", "close", id).OK)
	active := f.newSession(t, ws)
	for _, list := range []*testutil.OpenScreen{one, two} {
		list.Wait(t, shows("wt:mac:closed"))
		list.Wait(t, shows(active))
	}
	closed, err := b.Open(ctx, ws, "agents.list", sdui.Params{"part": "list:closed"})
	require.NoError(t, err)
	// The base and the open group stay right for each viewer, also after the second change.
	left, right := map[string]bool{"wt:mac:mine": true}, map[string]bool{"wt:mac:closed": true}
	check := func() {
		require.Equal(t, []string{active}, visibleRoots(t, one, left))
		require.Equal(t, []string{id}, visibleRoots(t, closed, right))
	}
	check()
	extra := f.newSession(t, ws)
	for _, list := range []*testutil.OpenScreen{one, two} {
		list.Wait(t, shows(extra))
	}
	require.ElementsMatch(t, []string{active, extra}, visibleRoots(t, one, left))
	require.Equal(t, []string{id}, visibleRoots(t, closed, right))
	inbox, err := a.Open(ctx, "", "agents.inbox", nil)
	require.NoError(t, err)
	raw, _ := json.Marshal(map[string]string{"id": "ntf_001", "kind": "done", "title": "Done", "workspace": ws, "message": "Ready"})
	_, err = f.h.Bus.Publish(ctx, "notify.posted", "agents", raw)
	require.NoError(t, err)
	inbox.Wait(t, shows("ntf_001"))
	act(t, inbox, "notices", "opened", map[string]string{"id": "ntf_001"})
	second, err := b.Open(ctx, "", "agents.inbox", nil)
	require.NoError(t, err)
	second.Wait(t, shows(`"read":true`))
}

func visibleRoots(t *testing.T, screen *testutil.OpenScreen, open map[string]bool) []string {
	t.Helper()
	var tree sdui.Node
	require.NoError(t, json.Unmarshal(screen.Tree(), &tree))
	lists := cardsOf(tree, "tree")
	var itemsProp any
	for _, list := range lists {
		if list.ID == "sessions" {
			itemsProp = list.Props["items"]
		}
	}
	require.NotNil(t, itemsProp)
	data, err := json.Marshal(itemsProp)
	require.NoError(t, err)
	var items []sdui.TreeItem
	require.NoError(t, json.Unmarshal(data, &items))
	var result []string
	for _, g := range items {
		if open[g.ID] {
			for _, child := range g.Children {
				result = append(result, child.ID)
			}
		}
	}
	return result
}

func TestContinueOneReportFromTwoClients(t *testing.T) {
	f := start(t, map[string]any{"resume": true, "prompt": []map[string]any{{"echo": true}}})
	ctx := t.Context()
	root := newRepo(t)
	ws := f.workspace(t, root)
	id := f.newSession(t, ws)
	f.waitStarted(t, ws, id)
	require.NoError(t, f.run(t, ws, "agents.close", map[string]string{"session": id}, nil))
	f.waitSaved(t, ws)
	require.NoError(t, f.h.Sup.SetEnabled(ctx, "agents", false))
	key := "session/" + ws + "/" + id
	raw, ok, err := f.h.KV.Get(ctx, "agents", key)
	require.NoError(t, err)
	require.True(t, ok)
	var rec map[string]any
	require.NoError(t, json.Unmarshal(raw, &rec))
	rec["cronJob"] = "job_001"
	raw, err = json.Marshal(rec)
	require.NoError(t, err)
	require.NoError(t, f.h.KV.Set(ctx, "agents", key, raw))
	require.NoError(t, f.h.Sup.SetEnabled(ctx, "agents", true))
	testutil.Eventually(t, func() bool { return f.run(t, ws, "agents.sessions", map[string]any{}, nil) == nil }, restartWait)
	phone := f.h.ScreenClient(t)
	base, err := phone.Open(ctx, ws, "agents.list", nil)
	require.NoError(t, err)
	require.NotContains(t, string(base.Tree()), id)
	group, err := phone.Open(ctx, ws, "agents.list", sdui.Params{"part": "phone:scheduled"})
	require.NoError(t, err)
	require.Contains(t, string(group.Tree()), "phone:src:cron:job_001")
	runs, err := phone.Open(ctx, ws, "agents.list", sdui.Params{"part": "phone:src:cron:job_001"})
	require.NoError(t, err)
	require.Contains(t, string(runs.Tree()), id)
	_, err = phone.Open(ctx, ws, "agents.list", sdui.Params{"part": "at:agt_0000000000000000"})
	require.Error(t, err)
	report, err := phone.Open(ctx, ws, "agents.session", sdui.Params{"session": id})
	require.NoError(t, err)
	report.Wait(t, shows("New Session"))
	first := "agt_bbbb123456789abc"
	for i, next := range []string{first, "agt_cdef123456789abc"} {
		form, err := f.h.ScreenClient(t).Open(ctx, ws, "agents.new", sdui.Params{"from": id})
		require.NoError(t, err)
		require.Contains(t, string(form.Tree()), `"offline":"queue"`)
		value := map[string]string{"session": next, "text": "First message", "root": root}
		require.False(t, act(t, form, "start", "start", value).OK)
		got := act(t, form, "start", "continue", value)
		require.True(t, got.OK, got.Message)
		var result struct {
			Session  string
			Existing bool
		}
		require.NoError(t, json.Unmarshal(got.Current, &result))
		require.Equal(t, first, result.Session)
		require.Equal(t, i == 1, result.Existing)
	}
	var repeated struct {
		Session  string
		Existing bool
	}
	args := map[string]string{"session": first, "text": "First message", "root": root, "from": id}
	require.NoError(t, f.run(t, ws, "agents.continue", args, &repeated))
	require.False(t, repeated.Existing)
	require.Equal(t, first, repeated.Session)
	require.Error(t, f.runAs(t, ws, first, "agents.continue", args, nil))
	f.waitStatus(t, ws, first, "done")
	report.Wait(t, shows("Open new session"))
	require.Contains(t, string(report.Tree()), first)
	personal, err := phone.Open(ctx, ws, "agents.session", sdui.Params{"session": first})
	require.NoError(t, err)
	require.Contains(t, string(personal.Tree()), "Report ·")
	require.Contains(t, string(personal.Tree()), id)
	calls := f.calls(t, "session/prompt")
	require.Len(t, calls, 1)
	require.Contains(t, string(calls[0].Params), "Report from")
}

func TestImpactScreensRecheckWhatTheUserSaw(t *testing.T) {
	f := startQuietGit(t)
	l := f.landing(t, "merge", "pause", 1)
	l.settle(t)
	c := f.h.ScreenClient(t)
	for _, page := range []struct{ route, key, ref string }{
		{"agents.cleanup", "root", l.repos[0]}, {"agents.repos", "request", l.repos[0]}, {"agents.folders", "root", l.repos[0]}, {"agents.archive", "session", l.owner},
	} {
		t.Run(page.route, func(t *testing.T) {
			sheet, err := c.Open(t.Context(), l.workspace, page.route, sdui.Params{page.key: page.ref})
			require.NoError(t, err)
			var tree sdui.Node
			require.NoError(t, json.Unmarshal(sheet.Tree(), &tree))
			require.NotEmpty(t, tree.Children)
			plan := tree.Children[0]
			require.NotEmpty(t, plan.Props["seen"])
			require.NotEmpty(t, plan.Props["plan"])
			if page.route == "agents.archive" {
				path := l.kids[0].Worktree
				write(t, filepath.Join(path, "scratch.go"), "important\n")
				got := act(t, sheet, "archiveSheet/archive", "submit", map[string]any{"paths": []string{path}, "seen": plan.Props["seen"]})
				require.False(t, got.OK)
				require.Equal(t, "stale", got.Code)
				require.FileExists(t, filepath.Join(path, "scratch.go"))
				var current string
				require.NoError(t, json.Unmarshal(got.Current, &current))
				sheet.Wait(t, shows(current))
				// A second edit leaves both the tip and the dirty count unchanged.
				write(t, filepath.Join(path, "scratch.go"), "more work\n")
				got = act(t, sheet, "archiveSheet/archive", "submit", map[string]any{"paths": []string{path}, "seen": current})
				require.Equal(t, "stale", got.Code)
				require.FileExists(t, filepath.Join(path, "scratch.go"))
				require.NoError(t, json.Unmarshal(got.Current, &current))
				sheet.Wait(t, shows(current))
				// Even if a device retains old ticks, Close only never removes a tree.
				fresh, err := f.h.ScreenClient(t).Open(t.Context(), l.workspace, page.route, sdui.Params{page.key: page.ref})
				require.NoError(t, err)
				var updated sdui.Node
				require.NoError(t, json.Unmarshal(fresh.Tree(), &updated))
				got = act(t, fresh, "archiveSheet/closeOnly", "submit", map[string]any{"paths": []string{path}, "seen": updated.Children[0].Props["seen"]})
				require.True(t, got.OK, got.Message)
				require.FileExists(t, filepath.Join(path, "scratch.go"))
			}
		})
	}
}

func TestInboxFollowsPermissionOnOneLine(t *testing.T) {
	repo := newRepo(t)
	f := start(t, companionScript(repo))
	ws := f.workspace(t, repo)
	phone := f.h.ScreenClient(t)
	inbox, err := phone.Open(t.Context(), "", "agents.inbox", nil)
	require.NoError(t, err)
	id := f.newSession(t, ws)
	f.prompt(t, ws, id, refactorPrompt)
	req := f.waitStatus(t, ws, id, "waiting").Pending[0]
	pending := shows(`"needsKey":"` + id + "/" + req + `"`)
	inbox.Wait(t, pending)
	launch, err := f.h.ScreenClient(t).Open(t.Context(), "", "agents.inbox", nil)
	require.NoError(t, err)
	launch.Wait(t, pending)
	f.answerPermission(t, ws, id, req)
	for _, page := range []*testutil.OpenScreen{inbox, launch} {
		page.Wait(t, func(w *testutil.ScreenWindow) bool { return !pending(w) })
	}
}
