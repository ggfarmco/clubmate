package main_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

func TestNextWaitingOpensTheSessionOnThePhoneThatPressed(t *testing.T) {
	t.Parallel()
	p := startPeople(t, testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json"))
	first, second := p.newSession(t, p.ws), p.newSession(t, p.ws)
	p.waitStarted(t, p.ws, first)
	p.waitStarted(t, p.ws, second)
	doc := p.sendAskDoc(t, p.ws, first)
	p.sendAskDoc(t, p.ws, second)
	phone := p.guest(t, contract.PersonOwner)
	id := "ask:" + first + "/" + doc
	page, err := phone.Open(t.Context(), p.ws, "agents.askdoc", sdui.Params{"session": first, "doc": doc})
	require.NoError(t, err)
	for _, op := range []string{"skipRest", "send"} {
		got := act(t, page, id, "ask", map[string]string{"op": op})
		require.True(t, got.OK, "%s: %+v", op, got)
	}
	chat, err := phone.Open(t.Context(), p.ws, "agents.session", sdui.Params{"session": first})
	require.NoError(t, err)
	got := act(t, chat, id+"/op/next", "askOp", nil)
	require.True(t, got.OK, "%+v", got)
	require.Equal(t, &sdui.Nav{Push: &sdui.NavTarget{Route: "agents.session", Params: sdui.Params{"session": second}}}, got.Nav)
}
