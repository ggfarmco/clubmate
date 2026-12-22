package main_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
)

func TestWorktreeSwitchFromAgentOffers(t *testing.T) {
	t.Parallel()
	repo := committedRepo(t)
	h, id := open(t, repo, testutil.OfferAgentsDir(t))
	agentRun := func(command string, args, out any) {
		require.NoError(t, h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": command, "workspaceId": id, "agent": true, "caller": "agt_0123456789abcdef", "args": args}, out))
	}
	var created struct {
		ID      string `json:"id"`
		Offered bool   `json:"offered"`
	}
	agentRun("git.worktree-new", map[string]any{"branch": "fix"}, &created)
	assert.True(t, created.Offered)
	res := waitOp(t, h, id, created.ID)
	fix := filepath.Join(repo, ".worktrees", "fix")
	assert.Equal(t, opResult{Done: true, Path: fix}, res)
	first := testutil.Offers(t, h, 1)[0]
	assert.Equal(t, contract.OfferRequest{Session: "agt_0123456789abcdef", Tool: contract.OfferWorktreeNew, Label: "Open the scratch screen of fix", Detail: "a new worktree · starts its nvim", Args: contract.OfferArgs{Root: fix}}, first)

	var switched struct {
		Offered bool `json:"offered"`
	}
	agentRun("git.worktree-switch", map[string]any{"path": fix}, &switched)
	assert.True(t, switched.Offered)
	assert.Equal(t, contract.OfferWorktreeSwitch, testutil.Offers(t, h, 2)[1].Tool)
	assert.Equal(t, repo, firstRoot(t, h, id))
}
