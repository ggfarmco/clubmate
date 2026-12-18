package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
)

func TestWorktreeCreatedEventAfterSetup(t *testing.T) {
	repo := hookRepo(t, map[string]string{"setup.sh": "touch setup-ran\n"})
	h, id := open(t, repo)
	newApprover(t, h).answer.Store(true)

	res := awaitOp(t, h, id, "git.worktree-new", map[string]any{"branch": "feat", "switch": false})
	require.Empty(t, res.Error)
	events := testutil.WaitEvents(t, h.Bus, "git.worktree.created", func(e []bus.Event) bool { return len(e) == 1 })
	var got map[string]string
	require.NoError(t, json.Unmarshal(events[0].Payload, &got))
	assert.Equal(t, map[string]string{"workspace": id, "repo": repo, "worktree": res.Path, "branch": "feat"}, got)
	info, err := os.Stat(filepath.Join(res.Path, "setup-ran"))
	require.NoError(t, err)
	assert.False(t, events[0].Time.Before(info.ModTime()))
}

func TestLandPublishesLanded(t *testing.T) {
	repo, feat := featWorktree(t)
	h, id := open(t, repo)

	var res landed
	require.NoError(t, runCommand(t, h, id, "git.land", map[string]string{"path": feat, "message": "feat: b"}, &res))
	events := testutil.WaitEvents(t, h.Bus, "git.landed", func(e []bus.Event) bool { return len(e) == 1 })
	var got map[string]string
	require.NoError(t, json.Unmarshal(events[0].Payload, &got))
	assert.Equal(t, map[string]string{"workspace": id, "repo": repo, "branch": "feat", "into": "main", "commit": res.Commit}, got)
	assert.Equal(t, "plugin:git", events[0].Source)
}
