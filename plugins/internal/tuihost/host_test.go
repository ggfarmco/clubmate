package tuihost_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/session"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const mainSlot = "tuidemo.main"

type demo struct {
	h    *testutil.PluginHarness
	ws   string
	repo string
}

func startDemo(t *testing.T) *demo {
	t.Helper()
	t.Setenv("SHELL", "/bin/sh")
	h := testutil.NewHarness(t)
	h.Start(t, testutil.BuildPluginDir(t, "clubmate/plugins/internal/tuihost/testdata/tuidemo", "plugins/internal/tuihost/testdata/tuidemo/plugin.json"))
	repo, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{repo})
	require.NoError(t, err)
	d := &demo{h: h, ws: p.ID, repo: repo}
	t.Cleanup(func() {
		for _, id := range d.running(t) {
			assert.NoError(t, h.Svc.KillSession(context.Background(), id))
		}
	})
	require.NoError(t, h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": p.ID}, nil))
	return d
}

func (d *demo) surface(t *testing.T, not string) string {
	t.Helper()
	n := d.h.WaitSlot(t, d.ws, mainSlot, func(n sdui.Node) bool { return n.Type == "surface" && n.Props["sessionId"] != not })
	return n.Props["sessionId"].(string)
}

func (d *demo) stopped(t *testing.T, id string) {
	t.Helper()
	testutil.Eventually(t, func() bool { return d.h.GetSession(t, id).State != session.StateRunning }, 5*time.Second)
	require.NoError(t, d.h.Svc.CheckTransitions(t.Context()))
}

func (d *demo) exit(t *testing.T, id string) {
	t.Helper()
	require.NoError(t, d.h.Svc.CheckTransitions(t.Context()))
	_, _ = d.h.Svc.SendSession(t.Context(), id, "\x04", false)
	d.stopped(t, id)
}

func (d *demo) running(t *testing.T) []string {
	t.Helper()
	sessions, err := d.h.Svc.ListSessions(t.Context(), session.ListFilter{Owner: "tuidemo"})
	require.NoError(t, err)
	var ids []string
	for _, s := range sessions {
		if s.State == session.StateRunning {
			ids = append(ids, s.ID)
		}
	}
	return ids
}

func (d *demo) run(t *testing.T, id string, args any) error {
	t.Helper()
	return d.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": id, "workspaceId": d.ws, "args": args}, nil)
}

func TestStartsOneSessionPerWorktreeAndAdoptsItAfterRestart(t *testing.T) {
	d := startDemo(t)
	id := d.surface(t, "")
	s := d.h.GetSession(t, id)
	assert.Equal(t, "demo", s.Title)
	assert.Equal(t, d.repo, s.Cwd)

	require.NoError(t, d.h.Sup.Restart("tuidemo"))
	testutil.WaitEvents(t, d.h.Bus, "tuidemo.ready", func(ev []bus.Event) bool { return len(ev) == 2 })
	require.NoError(t, d.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": d.ws}, nil))
	d.h.WaitSlot(t, d.ws, mainSlot, func(n sdui.Node) bool { return n.Type == "surface" && n.Props["sessionId"] == id })
	assert.Equal(t, []string{id}, d.running(t))
}

func TestExitRestartsAtOnceAndQuickSecondExitShowsRestart(t *testing.T) {
	d := startDemo(t)
	id := d.surface(t, "")
	d.exit(t, id)
	again := d.surface(t, id)
	assert.Equal(t, []string{again}, d.running(t))

	d.exit(t, again)
	d.h.WaitSlot(t, d.ws, mainSlot, func(n sdui.Node) bool { return hasText(n, "Demo exited") })
	testutil.Never(t, func() bool { return len(d.running(t)) > 0 }, time.Second)

	d.h.Event(t, d.ws, mainSlot, "restart", "restart", nil)

	next := d.surface(t, again)
	assert.Equal(t, []string{next}, d.running(t))
}

func TestStopRootRefusesUnsavedThenStopsAndReleaseStartsAgain(t *testing.T) {
	d := startDemo(t)
	id := d.surface(t, "")
	require.NoError(t, os.WriteFile(filepath.Join(d.repo, ".unsaved"), []byte("a.go"), 0o600))

	require.ErrorContains(t, d.run(t, "tuidemo.stop-root", map[string]any{"root": d.repo}), "unsaved buffers: a.go")
	require.NoError(t, d.run(t, "tuidemo.stop-root", map[string]any{"root": d.repo, "force": true}))
	d.stopped(t, id)
	require.NoError(t, d.run(t, "tuidemo.release-root", map[string]any{"root": d.repo}))

	next := d.surface(t, id)
	assert.Equal(t, []string{next}, d.running(t))
}

func hasText(n sdui.Node, text string) bool {
	if s, _ := n.Props["text"].(string); (n.Type == "text" || n.Type == "empty") && s == text {
		return true
	}
	return slices.ContainsFunc(n.Children, func(c sdui.Node) bool { return hasText(c, text) })
}
