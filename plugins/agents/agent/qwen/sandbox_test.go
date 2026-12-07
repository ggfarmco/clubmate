package qwen

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

func TestSandboxKeepsAChildToItsBranch(t *testing.T) {
	if _, err := os.Stat(SandboxExec); err != nil {
		t.Skip("no sandbox-exec")
	}
	repo := t.TempDir()
	gitRun(t, repo, "init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a\n"), 0o644))
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-qm", "base")
	wt := filepath.Join(repo, ".worktrees", "x")
	gitRun(t, repo, "worktree", "add", "-q", wt, "-b", "feat/x")
	home := t.TempDir()
	box, err := sandboxFor(t.Context(), wt, home, DefaultURL, t.TempDir(), []string{"HOME=" + home, "TMPDIR=" + t.TempDir()})
	require.NoError(t, err)
	assert.Equal(t, "feat/x", box.Branch)
	assert.Equal(t, "localhost:8000", box.Model)
	profile, err := writeFile(t.TempDir(), profileFile, []byte(Profile))
	require.NoError(t, err)

	run := func(script string) error {
		argv := box.Wrap(profile, []string{"/bin/sh", "-c", script})
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Dir = wt
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		return cmd.Run()
	}

	require.NoError(t, run("echo b > b.txt && git add -A && git commit -qm child"))
	assert.Equal(t, "child", gitRun(t, repo, "log", "-1", "--format=%s", "feat/x"))
	assert.Error(t, run("git update-ref refs/heads/main HEAD"))
	assert.Equal(t, "base", gitRun(t, repo, "log", "-1", "--format=%s", "main"))
	assert.Error(t, run("echo x > "+filepath.Join(repo, ".git", "hooks", "pre-commit")))
	assert.Error(t, run("git config --local core.hooksPath /tmp"))
	assert.Error(t, run("mkdir -p .qwen && echo {} > .qwen/settings.json"))
	assert.Error(t, run("echo {} > "+filepath.Join(home, "settings.json")))
	assert.Error(t, run("echo x > "+filepath.Join(repo, "a.txt")))
	assert.Error(t, run("echo gitdir: /tmp/evil > .git"))
	assert.Error(t, run("echo /tmp/evil > "+filepath.Join(box.GitDir, "commondir")))
	assert.Error(t, run("mkdir -p sub/.git && echo x > sub/.git/config"))
	assert.Error(t, run("mkdir -p .claude && echo {} > .claude/settings.json"))
	assert.Error(t, run("echo x > .envrc"))
	assert.Error(t, run("mkdir -p .Claude && echo {} > .Claude/settings.json"))
	assert.Error(t, run("mkdir -p sub/.GIT && echo x > sub/.GIT/config"))
	assert.Error(t, run("echo gitdir: /tmp/evil > .GIT"))
	assert.Error(t, run("echo /tmp/evil > "+filepath.Join(box.GitDir, "COMMONDIR")))
	require.NoError(t, run("mkdir -p .github && echo x > .github/ci.yml && echo x > .gitignore"))
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".ssh"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(home, ".ssh", "id"), []byte("k"), 0o600))
	assert.Error(t, run("cat "+filepath.Join(home, ".ssh", "id")))
	assert.Error(t, run("/usr/bin/open -a Calculator"))
	assert.Error(t, run(`/usr/bin/osascript -e 'return 1'`))
	require.NoError(t, run("go version >/dev/null && git status --short >/dev/null"))
	assert.NoFileExists(t, filepath.Join(repo, ".git", "hooks", "pre-commit"))
}
