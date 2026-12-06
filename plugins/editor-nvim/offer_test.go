package main_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/pkg/contract"
)

func agentRun(t *testing.T, e *editor, c *rpc.Client, id string, args map[string]any) {
	t.Helper()
	var res struct {
		Offered bool `json:"offered"`
	}
	require.NoError(t, c.Call(t.Context(), "command.run", map[string]any{"id": id, "workspaceId": e.workspaceID, "agent": true, "caller": "agt_1", "args": args}, &res))
	assert.True(t, res.Offered, id)
}

func notMoved(t *testing.T, c *rpc.Client) {
	t.Helper()
	_, moved := nextFocus(c, time.Second)
	assert.False(t, moved, "the Mac was moved")
}

func offers(t *testing.T, e *editor, n int) []contract.OfferRequest {
	t.Helper()
	return echoCalls[contract.OfferRequest](t, e, contract.CommandAgentsOffer, n)
}

func TestEditorOpenAndQuickfixFromAgentOffer(t *testing.T) {
	e := startEditorIn(t, setup{plugins: []string{fakeAgentsWith(t, "")}})
	waitAgents(t, e)
	a := e.file(t, "a.go")
	v := dial(t, e.sock)
	c := e.h.Client(t)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.workspaceID}, nil))
	drain(c)

	agentRun(t, e, c, "editor-nvim.open", map[string]any{"path": a, "line": 3})
	agentRun(t, e, c, "editor-nvim.quickfix", map[string]any{"title": "Search", "items": []map[string]any{{"path": a, "line": 2}}})

	got := offers(t, e, 2)
	assert.Equal(t, contract.OfferRequest{Session: "agt_1", Tool: contract.OfferOpen, Label: "Open a.go:3", Detail: filepath.Base(e.repo) + " · in its nvim", Args: contract.OfferArgs{Root: e.repo, Path: a, Line: 3, Exists: true}}, got[0])
	assert.Equal(t, "Show 1 place in the quickfix list", got[1].Label)
	assert.JSONEq(t, `[{"path":"`+a+`","line":2,"col":0,"text":""}]`, string(got[1].Args.Items))
	assert.Empty(t, eval[string](t, v, "bufname()"))
	assert.Zero(t, eval[int](t, v, "getqflist({'size': 1}).size"))
	notMoved(t, c)
}
