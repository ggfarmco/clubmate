package rpc_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

// A right that is taken stops at once: on an open screen, for an action that runs and for one that waits on the device.
// A removal from one workspace leaves the other, and the last one takes the devices.
func TestATakenRightStopsAtOnce(t *testing.T) {
	const vasya = "prs_v"
	h := testutil.NewHarness(t)
	var child atomic.Bool
	h.Child = func(int) bool { return child.Load() }
	person, err := json.Marshal(contract.Person{ID: vasya, Name: "Vasya", Handle: "vasya", State: contract.PersonActive})
	require.NoError(t, err)
	require.NoError(t, h.KV.Set(t.Context(), "@people", "person."+vasya, person))
	b := startBoard(t, h)
	shop, err := h.Svc.CreateWorkspace(t.Context(), "shop", []string{t.TempDir()})
	require.NoError(t, err)
	docs, err := h.Svc.CreateWorkspace(t.Context(), "docs", []string{t.TempDir()})
	require.NoError(t, err)
	h.Client(t)
	child.Store(true)
	host := testutil.AdmitHost(t, h)

	ops := 0
	act := func() contract.PeopleAct {
		ops++
		return contract.PeopleAct{By: &contract.Subject{Person: contract.PersonOwner, Kind: contract.KindApp, Local: true}, Operation: "op" + strings.Repeat("a", ops)}
	}
	var rev int64
	give := func(ws string, rev int64, rights ...string) int64 {
		var out contract.Grant
		require.NoError(t, host.Pipe.Call(t.Context(), contract.MethodPeopleGrant, contract.GrantSet{PeopleAct: act(), Grant: contract.Grant{Person: vasya, Workspace: ws, Rev: rev, Boards: contract.Boards{All: rights}}}, &out))
		return out.Rev
	}
	take := func(ws string) contract.AccessTaken {
		var out contract.AccessTaken
		require.NoError(t, host.Pipe.Call(t.Context(), contract.MethodPeopleRemove, contract.PersonRemove{PeopleAct: act(), Person: vasya, Workspace: ws}, &out))
		return out
	}
	rev = give(shop.ID, 0, contract.RightBoardWatch, contract.RightBoardAct)
	give(docs.ID, 0, contract.RightBoardWatch, contract.RightBoardAct)

	pairing := host.Bind(t, "macbook", nil)
	raw, _, err := h.KV.Get(t.Context(), "@people", "device.macbook")
	require.NoError(t, err)
	require.NoError(t, h.KV.Set(t.Context(), "@people", "device.macbook", json.RawMessage(strings.Replace(string(raw), `"`+contract.PersonOwner+`"`, `"`+vasya+`"`, 1))))
	ticket := func() (string, error) {
		var out contract.GrantResult
		err := host.Pipe.Call(t.Context(), contract.MethodGrant, testutil.Grant(contract.GrantParams{Device: "macbook", Admission: pairing}), &out)
		return out.Ticket, err
	}
	signIn := func(ticket string) (*testutil.ScreenClient, error) {
		conn, err := rpc.Dial(t.Context(), h.Dirs.CoreSocket())
		require.NoError(t, err)
		t.Cleanup(func() { conn.Close() })
		return testutil.NewScreenClient(conn), conn.Call(t.Context(), contract.MethodSignIn, contract.SignInParams{App: contract.ClientApp{Protocol: contract.ClientProtocol}, Ticket: ticket}, nil)
	}
	line := func() *testutil.ScreenClient {
		one, err := ticket()
		require.NoError(t, err)
		c, err := signIn(one)
		require.NoError(t, err)
		return c
	}
	post := func(c *testutil.ScreenClient, ws string) string {
		return outcome(c.Call(t.Context(), "command.run", map[string]any{"id": "factory.act", "workspaceId": ws, "args": map[string]any{"card": "c1"}, "requestId": "rq_waits"}, nil))
	}
	closed := func(c *testutil.ScreenClient) {
		t.Helper()
		select {
		case <-c.Done():
		case <-time.After(5 * time.Second):
			t.Fatal("the line is still open")
		}
	}

	c := line()
	shown, err := c.Open(t.Context(), shop.ID, "factory.card", sdui.Params{"card": "c1"})
	require.NoError(t, err)
	_, acts := shown.Window.Node("act")
	require.True(t, acts)

	// The press runs in the plugin while the right goes.
	began, taken, effect := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	b.slow = func(ctx context.Context, e pluginsdk.UIEvent) error {
		close(began)
		<-taken
		err := b.host.RunCommand(ctx, "factory.act", e.WorkspaceID, map[string]string{"card": "c1"}, nil)
		effect <- err
		return err
	}
	go func() { _, _ = shown.Act(t.Context(), "act", "press", nil) }()
	<-began
	unused, err := ticket()
	require.NoError(t, err)
	give(shop.ID, rev, contract.RightBoardWatch)
	close(taken)
	assert.Error(t, <-effect, "the press has no effect any more")
	b.slow = nil
	closed(c)
	testutil.Eventually(t, shown.Stale, waitLive)
	_, err = signIn(unused)
	assert.Error(t, err, "a ticket from before the change")

	c = line()
	assert.Equal(t, "no", post(c, shop.ID), "the action that waited on the device")
	shown, err = c.Open(t.Context(), shop.ID, "factory.card", sdui.Params{"card": "c1"})
	require.NoError(t, err)
	_, acts = shown.Window.Node("act")
	assert.False(t, acts)

	assert.Equal(t, contract.AccessTaken{Workspaces: []string{shop.ID}}, take(shop.ID))
	closed(c)
	c = line()
	_, err = c.Open(t.Context(), shop.ID, "factory.card", sdui.Params{"card": "c1"})
	assert.Equal(t, "no", outcome(err))
	assert.Equal(t, "no", post(c, shop.ID))
	assert.Equal(t, "yes", post(c, docs.ID))

	assert.Equal(t, contract.AccessTaken{Workspaces: []string{docs.ID}, Removed: true, Devices: []string{"macbook"}}, take(docs.ID))
	closed(c)
	_, err = ticket()
	assert.Error(t, err)
}
