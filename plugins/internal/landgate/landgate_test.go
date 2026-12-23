package landgate_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/landgate"
)

type gitEnv struct {
	t     *testing.T
	hooks string
	marks string
}

func newGitEnv(t *testing.T) gitEnv {
	root := t.TempDir()
	g := gitEnv{t: t, hooks: filepath.Join(root, "hooks"), marks: filepath.Join(root, "verdicts")}
	require.NoError(t, landgate.Install(g.hooks))
	return g
}

func baseEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") && !strings.HasPrefix(kv, "CLUBMATE_") {
			out = append(out, kv)
		}
	}
	return append(out, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
}

func (g gitEnv) agent(common string) []string {
	return g.agentGlob(common, nil)
}

func (g gitEnv) agentGlob(common string, glob []string) []string {
	return g.session(common, []string{"refs/heads/main"}, glob)
}

func (g gitEnv) session(common string, protect, glob []string) []string {
	env := baseEnv()
	for k, v := range landgate.SessionEnv(env, g.hooks, common, protect, glob, g.marks, landgate.QueueDir(g.hooks, common)) {
		env = append(env, k+"="+v)
	}
	return env
}

func (g gitEnv) repo() string {
	dir := gitrepo.Canonical(g.t.TempDir())
	g.run(dir, baseEnv(), "init", "-q", "-b", "main")
	g.run(dir, baseEnv(), "commit", "-q", "--allow-empty", "-m", "first")
	return dir
}

func (g gitEnv) git(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = dir, env
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (g gitEnv) run(dir string, env []string, args ...string) string {
	out, err := g.git(dir, env, args...)
	require.NoError(g.t, err, out)
	return out
}

func TestHookRefusesProtectedUpdateWithoutVerdict(t *testing.T) {
	g := newGitEnv(t)
	repo := g.repo()
	env := g.agent(filepath.Join(repo, ".git"))
	before := g.run(repo, env, "rev-parse", "main")

	out, err := g.git(repo, env, "commit", "--no-verify", "--allow-empty", "-m", "sneak")
	require.Error(t, err)
	assert.Contains(t, out, "git_land")
	assert.Equal(t, before, g.run(repo, env, "rev-parse", "main"))

	_, err = g.git(repo, env, "update-ref", "refs/heads/main", g.run(repo, env, "commit-tree", "-p", before, "-m", "x", before+"^{tree}"))
	require.Error(t, err)
	g.run(repo, env, "checkout", "-q", "-b", "feat")
	_, err = g.git(repo, env, "branch", "-D", "main")
	require.Error(t, err)
	g.run(repo, env, "checkout", "-q", "main")

	g.run(repo, env, "checkout", "-q", "feat")
	g.run(repo, env, "commit", "-q", "--allow-empty", "-m", "on a branch")

	tree := g.run(repo, env, "rev-parse", "main^{tree}")
	require.NoError(t, landgate.Write(g.marks, landgate.Verdict{Old: before, Tree: tree, Outcome: landgate.Approved, By: landgate.ByReviewer, At: time.Now()}))
	g.run(repo, env, "checkout", "-q", "main")
	g.run(repo, env, "commit", "-q", "--allow-empty", "-m", "reviewed")
}
