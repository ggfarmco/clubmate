package main_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

// An answer that counts from now on and the permission mode change what every later session may do.
func TestAGuestAnswersOnceAndChangesNoRuleAndNoMode(t *testing.T) {
	t.Parallel()
	p := startPeople(t)
	session := p.asks(t, p.ws, "run lasting", "waiting")
	request := p.session(t, p.ws, session).Pending[0]
	open := func(c *testutil.ScreenClient, route string) *testutil.OpenScreen {
		s, err := c.Open(t.Context(), p.ws, route, sdui.Params{"session": session})
		require.NoError(t, err)
		s.Wait(t, shows("Allow once"))
		return s
	}
	mine := string(open(p.h.ScreenClient(t), "agents.session").Tree())
	for _, words := range []string{"Always allow", "Always reject", "Bypass"} {
		require.Contains(t, mine, words)
	}
	guest := p.guest(t, "prs_v")
	page := open(guest, "agents.session")
	for _, tree := range []string{string(page.Tree()), string(open(guest, "agents.decide").Tree())} {
		require.NotContains(t, tree, "Always")
		require.NotContains(t, tree, "Bypass")
	}

	card := session + "/permission/" + request
	for _, option := range []string{"always", "never"} {
		got := act(t, page, card, "permission", map[string]string{"request": request, "option": option})
		require.False(t, got.OK)
		require.Contains(t, got.Message, "needs the right admin")
	}
	_, err := page.Act(t.Context(), session+"/composer", "mode", map[string]string{"mode": "bypassPermissions"})
	require.ErrorContains(t, err, "needs the right admin")
	require.Empty(t, p.calls(t, "permission_response"), "the agent has no answer yet, so it wrote no rule")
	require.Equal(t, []string{request}, p.session(t, p.ws, session).Pending)

	got := act(t, page, card, "permission", map[string]string{"request": request, "option": "allow"})
	require.True(t, got.OK, got.Message)
	p.waitStatus(t, p.ws, session, "done")
	require.Contains(t, string(p.calls(t, "permission_response")[0].Params), `"allow"`)
	require.Equal(t, "default", p.session(t, p.ws, session).Mode)
	require.Equal(t, "default", p.session(t, p.ws, p.doneSession(t, p.ws)).Mode)
}
