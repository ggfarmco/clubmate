package main_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
)

func TestDocQueuedWhileClubmateIsClosedShowsLater(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, nil)
	require.Equal(t, queuedNote, g.agentDoc(t, "docs.open"))
	testutil.Eventually(t, func() bool { return g.queued(t) }, wait)

	g.restartPlugin(t, g.ws)

	testutil.Eventually(t, func() bool { return g.kept(t, "openOnSelect") && !g.queued(t) }, wait)
	assert.False(t, g.shown(t, "docs.opened"))

	app, err := rpc.Dial(t.Context(), g.h.Dirs.CoreSocket())
	require.NoError(t, err)
	defer app.Close()
	require.NoError(t, app.Call(t.Context(), contract.MethodSignIn, contract.SignInParams{App: contract.ClientApp{Build: "test", Protocol: contract.ClientProtocol, Caps: []string{contract.CapNav}}}, nil))
	require.NoError(t, g.run(t, g.ws, "agents.select", map[string]any{"session": g.sid}, nil))

	for n := range app.Notifications() {
		if n.Method != contract.NotifyNav {
			continue
		}
		var at contract.Place
		require.NoError(t, json.Unmarshal(n.Params, &at))
		assert.Equal(t, []string{"docs.doc", g.spec}, []string{at.Route, at.Params["path"]})
		break
	}
	testutil.Eventually(t, func() bool { return !g.kept(t, "openOnSelect") }, wait)
}
