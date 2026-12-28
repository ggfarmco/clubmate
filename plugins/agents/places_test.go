package main_test

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPhoneWordIsHome(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	parent, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	repo := repoIn(t, parent, "shop")
	feat := addWorktree(t, repo, "feat")
	git(t, repo, "branch", "old")
	workspace := f.workspace(t, repo)

	var out json.RawMessage
	require.NoError(t, f.run(t, workspace, "agents.places", map[string]any{}, &out))

	require.Contains(t, string(out), feat)
}
