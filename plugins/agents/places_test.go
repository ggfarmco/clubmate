package main_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil/storecontract"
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
	_, err = f.h.Svc.SetWorktree(t.Context(), workspace, repo, feat)
	require.NoError(t, err)

	var out json.RawMessage
	require.NoError(t, f.run(t, workspace, "agents.places", map[string]any{}, &out))

	got := normalize(t, strings.NewReplacer(parent, filepath.Dir(fixtureWorktree)), out)
	storecontract.Check(t, "./plugins/agents -run PhoneWordIsHome", "agents-places.json", got)
}
