package selfrepo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/plugins/agents/agent"
)

func TestPartsWaitForAnApply(t *testing.T) {
	x := New(t.TempDir())
	x.mu.Lock()
	done := make(chan agent.SelfParts)
	go func() { done <- x.Parts() }()
	select {
	case <-done:
		t.Fatal("read the self during an apply")
	case <-time.After(testutil.Timeout(50 * time.Millisecond)):
	}
	x.mu.Unlock()
	<-done
}

func TestEnsureClearsAnInterruptedPick(t *testing.T) {
	x := New(t.TempDir())
	require.NoError(t, x.Ensure(t.Context()))
	write(t, filepath.Join(x.dir, "prompt.md"), "<<<<<<< half")
	selfGit(t, x, "add", "prompt.md")

	require.NoError(t, x.Ensure(t.Context()))

	assert.Empty(t, x.Prompt())
}

func TestEnsureKeepsWhatIsThere(t *testing.T) {
	x := New(t.TempDir())
	require.NoError(t, x.Ensure(t.Context()))
	assert.Equal(t, "1", selfGit(t, x, "rev-list", "--count", "HEAD"))
	require.NoError(t, os.WriteFile(filepath.Join(x.dir, "prompt.md"), []byte("be brief"), 0o600))
	require.NoError(t, x.Ensure(t.Context()))
	assert.Equal(t, "be brief", x.Prompt())
	assert.Equal(t, "1", selfGit(t, x, "rev-list", "--count", "HEAD"))
	manifest, err := os.ReadFile(filepath.Join(x.dir, ".claude-plugin", "plugin.json"))
	require.NoError(t, err)
	assert.JSONEq(t, `{"name":"self"}`, string(manifest))
}

func TestEnsureFinishesAnInterruptedStart(t *testing.T) {
	x := New(t.TempDir())
	require.NoError(t, os.MkdirAll(x.dir, 0o700))
	require.NoError(t, exec.Command("git", "-C", x.dir, "init", "-q").Run())
	write(t, filepath.Join(x.dir, ".git", "index.lock"), "")
	require.NoError(t, x.Ensure(t.Context()))
	assert.Equal(t, "1", selfGit(t, x, "rev-list", "--count", "HEAD"))
}

func TestGlobalGitConfigDoesNotReachTheSelf(t *testing.T) {
	hooks := t.TempDir()
	marker := filepath.Join(hooks, "ran")
	require.NoError(t, os.WriteFile(filepath.Join(hooks, "post-commit"), []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0o700))
	global := filepath.Join(t.TempDir(), "gitconfig")
	write(t, global, "[maintenance]\n\tauto = false\n[core]\n\thooksPath = "+hooks+"\n\texcludesFile = "+filepath.Join(hooks, "ignore")+"\n")
	write(t, filepath.Join(hooks, "ignore"), "skills/\n")
	t.Setenv("GIT_CONFIG_GLOBAL", global)

	x := New(t.TempDir())
	require.NoError(t, x.Ensure(t.Context()))
	edit(t, x.dir, "skills/tidy/SKILL.md", "tidy")
	require.NoError(t, x.commit(t.Context(), "moved"))

	assert.NoFileExists(t, marker)
	assert.Empty(t, selfGit(t, x, "status", "--porcelain", "--ignored"))
}

func TestResetEmptiesPromptAndSkillsOnly(t *testing.T) {
	x := New(t.TempDir())
	require.NoError(t, x.Ensure(t.Context()))
	skill := filepath.Join(x.dir, "skills", "tidy")
	require.NoError(t, os.MkdirAll(skill, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("tidy"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(x.dir, "prompt.md"), []byte("be brief"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(x.dir, "lessons.md"), []byte("rejected"), 0o600))
	assert.Equal(t, []string{"tidy"}, x.Skills())

	require.NoError(t, x.Reset(t.Context()))

	assert.Empty(t, x.Prompt())
	assert.Empty(t, x.Skills())
	lessons, err := os.ReadFile(filepath.Join(x.dir, "lessons.md"))
	require.NoError(t, err)
	assert.Equal(t, "rejected", string(lessons))
	assert.Empty(t, selfGit(t, x, "status", "--porcelain"))
}

func selfGit(t *testing.T, x *Store, args ...string) string {
	t.Helper()
	out, err := testutil.Spawn("git", append([]string{"-C", x.dir}, args...)...)
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}
