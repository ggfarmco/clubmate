package rpc_test

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

const (
	chatRoute = "live.talk"
	waitLive  = 10 * time.Second
)

func liveHarness(t *testing.T) (*testutil.PluginHarness, string) {
	t.Helper()
	h := testutil.NewPluginHarness(t, testutil.BuildPluginDir(t, "clubmate/internal/testutil/plugins/live", "internal/testutil/plugins/live/plugin.json"))
	// The core resets the screens that were opened while the plugin started.
	testutil.Eventually(t, func() bool { return h.Control.Running("live") }, waitLive)
	return h, h.CreateWorkspace(t, "one").ID
}

func holds(id, text string) func(*testutil.ScreenWindow) bool {
	return func(w *testutil.ScreenWindow) bool {
		n, ok := w.Node(id)
		return ok && n.Props["text"] == text
	}
}

func TestLiveScreen(t *testing.T) {
	h, ws := liveHarness(t)
	h.IsApp = func(int) bool { return true }
	a, b := h.ScreenClient(t), h.ScreenClient(t)
	one, err := a.Open(t.Context(), ws, chatRoute, nil)
	require.NoError(t, err)
	two, err := b.Open(t.Context(), ws, chatRoute, nil)
	require.NoError(t, err)
	_, shown := one.Window.Node("m99")
	require.True(t, shown)
	hid, _ := one.Window.Node("hidden")
	assert.Equal(t, "admin", hid.Right)

	require.NoError(t, one.Older(t.Context(), "chat"))
	require.Equal(t, "m30", one.Window.RowIDs("chat")[0])
	for _, id := range []string{"m99", "m40"} {
		done, err := two.Act(t.Context(), "bar", "add", "1")
		require.NoError(t, err)
		require.True(t, done.OK, done)
		done, err = one.Act(t.Context(), map[bool]string{true: id, false: "bar"}[id == "m99"], map[bool]string{true: "edit", false: "add"}[id == "m99"], id)
		require.NoError(t, err)
		require.True(t, done.OK, done)
	}
	two.Wait(t, holds("m99", "text of m99 and more"))
	one.Wait(t, holds("m99", "text of m99 and more"))
	one.Wait(t, func(w *testutil.ScreenWindow) bool { return slices.Contains(w.RowIDs("chat"), "m102") })
	two.SameAsNew(t)
	assert.Equal(t, 1, two.Resets)
	assert.Equal(t, 1, one.Resets)

	acted, err := two.Act(t.Context(), "bar", "drop", "m40")
	require.NoError(t, err)
	require.True(t, acted.OK)
	one.Wait(t, func(w *testutil.ScreenWindow) bool { return !slices.Contains(w.RowIDs("chat"), "m40") })
	row, err := one.Rows(t.Context(), contract.RowsParams{List: "chat", IDs: []string{"m39", "m40", "m99"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"m40"}, row.Gone)
	assert.Len(t, row.Rows, 2)

	gone, err := one.Act(t.Context(), "nothing", "edit", "m1")
	require.NoError(t, err)
	assert.Equal(t, contract.ReasonGone, gone.Code)
	gone, err = one.Act(t.Context(), "bar", "secret", "m1")
	require.NoError(t, err)
	assert.Equal(t, contract.ReasonGone, gone.Code, "a node runs only its own actions")

	require.NoError(t, a.Call(t.Context(), "ui.open", contract.ScreenOpen{Workspace: ws, Route: "live.page", Params: sdui.Params{"size": "1"}, Env: testutil.PhoneEnv}, nil))
	places := []contract.ClientScreen{}
	require.NoError(t, a.Call(t.Context(), contract.MethodWhere, contract.WhereParams{}, &places))
	require.Len(t, places, 2, "a screen that nobody looks at is not a place")
	for _, at := range places {
		assert.Equal(t, []string{ws, chatRoute}, []string{at.Workspace, at.Route})
	}
	_, err = one.Act(t.Context(), "bar", "break", "")
	require.NoError(t, err)
	testutil.Eventually(t, one.Stale, waitLive)
	require.Error(t, one.Reopen(t.Context()), "a screen with an unknown route is refused")
}

func TestLiveScreenAfterThePluginDied(t *testing.T) {
	h, ws := liveHarness(t)
	c := h.ScreenClient(t)
	s, err := c.Open(t.Context(), ws, chatRoute, nil)
	require.NoError(t, err)
	_, err = s.Act(t.Context(), "bar", "die", "")
	require.Error(t, err)
	_, held := s.Window.Node("m99")
	require.True(t, held)
	testutil.Eventually(t, s.Stale, waitLive)
	testutil.Eventually(t, func() bool { return s.Reopen(t.Context()) == nil }, waitLive)
	assert.Equal(t, 1, s.Resets, "the same content comes back without a whole screen")
	require.NoError(t, h.Control.SetEnabled(t.Context(), "live", false))
	_, err = c.Open(t.Context(), ws, chatRoute, nil)
	remote, ok := err.(*rpc.RemoteError)
	require.True(t, ok, err)
	assert.Contains(t, string(remote.Data), contract.ReasonStopped)
}

func TestARepeatedActionAfterALostReply(t *testing.T) {
	h, ws := liveHarness(t)
	c := h.ScreenClient(t)
	s, err := c.Open(t.Context(), ws, chatRoute, nil)
	require.NoError(t, err)
	finish := func() (got contract.ScreenActed) {
		require.NoError(t, c.Call(t.Context(), "ui.act", contract.ScreenAct{Workspace: ws, Route: chatRoute, Node: "m99", Action: "finish", Value: []byte(`"m99"`), RequestID: "rq_1"}, &got))
		return got
	}
	require.True(t, finish().OK, "the draw after it failed, the action did not")
	s.Wait(t, func(w *testutil.ScreenWindow) bool { return !slices.Contains(w.RowIDs("chat"), "m99") })
	_, err = h.KV.DB().Exec(`UPDATE requests SET done = 0, answer = ''`)
	require.NoError(t, err)
	assert.True(t, finish().OK, "its row is gone, but it ran")
}

func TestReadScreens(t *testing.T) {
	h, ws := liveHarness(t)
	c := h.ScreenClient(t)
	read := func(screens ...contract.ReadScreen) contract.ReadResult {
		var got contract.ReadResult
		require.NoError(t, c.Call(t.Context(), "ui.read", contract.ReadParams{Workspace: ws, Env: testutil.PhoneEnv, Screens: screens}, &got))
		return got
	}
	page := func(size string) contract.ReadScreen {
		return contract.ReadScreen{Route: "live.page", Params: sdui.Params{"size": size}}
	}
	got := read(page("307200"), page("10"), page("none"))
	require.Len(t, got.Screens, 3)
	assert.Equal(t, 3, got.Next)
	assert.True(t, got.Screens[0].Large)
	assert.Empty(t, got.Screens[0].Reset)
	assert.NotEmpty(t, got.Screens[1].Reset)
	assert.True(t, got.Screens[2].Gone)

	w, err := testutil.NewScreenWindow(got.Screens[1].Reset, got.Screens[1].Marks)
	require.NoError(t, err)
	again := page("10")
	again.Have = w.Have()
	assert.True(t, read(again).Screens[0].Same)
	assert.Equal(t, 2, read(page("200000"), page("20000"), page("100000")).Next)

	large, err := c.Open(t.Context(), ws, "live.page", sdui.Params{"size": "307200"})
	require.NoError(t, err)
	assert.Greater(t, len(large.Tree()), 300<<10)
}

func TestBlobs(t *testing.T) {
	h, ws := liveHarness(t)
	c := h.ScreenClient(t)
	s, err := c.Open(t.Context(), ws, chatRoute, nil)
	require.NoError(t, err)
	file, err := s.Blob(t.Context(), "blob:self")
	require.NoError(t, err)
	assert.Greater(t, len(file), 1<<20)
	_, err = s.Blob(t.Context(), "blob:other")
	require.Error(t, err)

	body := []byte(strings.Repeat("file ", 100_000))
	sum := sha256.Sum256(body)
	var put contract.BlobPutResult
	for put.Ref == "" {
		end := min(int64(len(body)), put.Next+(256<<10))
		require.NoError(t, c.Call(t.Context(), "ui.blob.put", contract.BlobPutParams{ID: hex.EncodeToString(sum[:]), Size: int64(len(body)), Offset: put.Next, Data: body[put.Next:end]}, &put))
	}
	back, err := s.Blob(t.Context(), put.Ref)
	require.NoError(t, err)
	assert.Equal(t, body, back)
}
