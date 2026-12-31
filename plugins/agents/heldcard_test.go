package main_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

func TestHeldPresentationPostsOnlyACard(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, nil)
	require.Equal(t, "queued: shown when this turn is reviewed", g.agentDoc(t, "docs.present"))
	testutil.Eventually(t, func() bool { return g.queued(t) }, wait)
	require.False(t, g.shown(t, "docs.presented"))
	g.restartPlugin(t, g.ws)
	testutil.Eventually(t, func() bool { return g.shown(t, "docs.presented") }, wait)
	testutil.Eventually(t, func() bool { return !g.queued(t) }, wait)
	require.False(t, g.kept(t, "unreadDocs"))
	g.openChat(t, g.ws, g.sid).Wait(t, shows(`"docCards"`))
}

func TestDocQueuedWhileClubmateIsClosedOpensOnlyOnPress(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, nil)
	require.Equal(t, queuedNote, g.agentDoc(t, "docs.open"))
	testutil.Eventually(t, func() bool { return g.queued(t) }, wait)

	g.restartPlugin(t, g.ws)

	testutil.Eventually(t, func() bool { return g.kept(t, "unreadDocs") && !g.queued(t) }, wait)
	assert.False(t, g.shown(t, "docs.opened"))
	g.openChat(t, g.ws, g.sid).Wait(t, shows(`"docCards"`))

	app, err := rpc.Dial(t.Context(), g.h.Dirs.CoreSocket())
	require.NoError(t, err)
	defer app.Close()
	require.NoError(t, app.Call(t.Context(), contract.MethodSignIn, contract.SignInParams{App: contract.ClientApp{Build: "test", Protocol: contract.ClientProtocol, Caps: []string{contract.CapNav}}}, nil))
	require.NoError(t, g.run(t, g.ws, "agents.select", map[string]any{"session": g.sid}, nil))

	p := sdui.Params{"session": g.sid}
	first, err := g.h.ScreenClient(t).Open(t.Context(), g.ws, "agents.materials", p)
	require.NoError(t, err)
	other, err := g.h.ScreenClient(t).Open(t.Context(), g.ws, "agents.materials", p)
	require.NoError(t, err)
	var items struct{ Items []struct{ ID, Path string } }
	require.NoError(t, g.run(t, g.ws, "agents.materials", p, &items))
	require.Len(t, items.Items, 1)
	id := items.Items[0].ID
	require.Contains(t, string(first.Tree()), id)
	require.Contains(t, string(other.Tree()), id)
	got := act(t, first, "materials", "material", id)
	require.True(t, got.OK, "%+v", got)
	require.Equal(t, &sdui.Nav{Push: &sdui.NavTarget{Route: "docs.doc", Params: sdui.Params{"path": g.spec}}}, got.Nav)
	// An unrelated signed-in app must receive no unsolicited navigation.
	timer := time.NewTimer(200 * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case n, ok := <-app.Notifications():
			require.True(t, ok)
			require.NotEqual(t, contract.NotifyNav, n.Method)
		case <-timer.C:
			return
		}
	}
}
