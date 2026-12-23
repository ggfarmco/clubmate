package gitrepo_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/gitrepo"
)

func TestCarriedCommitLeavesOutTheBaseBranchAndKeepsTheConflictResolution(t *testing.T) {
	repo := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir, cmd.Env = repo, append(os.Environ(), gitrepo.Identity...)
		out, err := cmd.Output()
		if args[0] != "merge" {
			require.NoError(t, err, args)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(files map[string]string) string {
		t.Helper()
		for name, text := range files {
			require.NoError(t, os.WriteFile(filepath.Join(repo, name), []byte(text), 0o600))
		}
		git("add", "-A")
		git("commit", "-qm", "change")
		return git("rev-parse", "HEAD")
	}
	git("init", "-qb", "main")
	commit(map[string]string{"limits.go": "limit 1\n", "part.go": "old\n"})
	git("checkout", "-qb", "card")
	last := commit(map[string]string{"limits.go": "limit 2\n", "part.go": "new\n"})
	git("checkout", "-q", "main")
	upstream := commit(map[string]string{"limits.go": "limit 3\n", "foreign.go": "foreign\n"})
	git("checkout", "-q", "card")
	git("merge", "main")
	commit(map[string]string{"limits.go": "limit 2\n"})

	carried, err := gitrepo.CarriedCommit(t.Context(), repo, last, upstream)
	require.NoError(t, err)
	assert.Equal(t, "limits.go", git("diff", "--name-only", carried))
	assert.Contains(t, git("diff", carried), "-limit 3")
}
