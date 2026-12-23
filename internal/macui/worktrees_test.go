package macui_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func gitIn(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t"}, args...)...)
	cmd.Env = append(cleanEnv(), env...)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
	return strings.TrimSpace(string(out))
}

func (in *instance) worktree(repo, branch, date string) string {
	in.t.Helper()
	path := filepath.Join(filepath.Dir(in.repo), "wt", filepath.Base(repo)+"-"+branch)
	gitIn(in.t, repo, nil, "worktree", "add", "-q", "-b", branch, path)
	gitIn(in.t, path, []string{"GIT_AUTHOR_DATE=" + date, "GIT_COMMITTER_DATE=" + date}, "commit", "-q", "--allow-empty", "-m", branch)
	return path
}

func (in *instance) tryAs(caller string, args ...string) (string, error) {
	cmd := exec.Command(in.cli, args...)
	cmd.Env = append(cleanEnv(), "CLUBMATE_STATE_DIR="+in.dir+"/state", "CLUBMATE_RUNTIME_DIR="+in.dir+"/run", "CLUBMATE_WORKSPACE_ID="+in.workspace, "CLUBMATE_AGENT_SESSION="+caller)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (in *instance) runAs(caller string, args ...string) string {
	in.t.Helper()
	out, err := in.tryAs(caller, args...)
	require.NoError(in.t, err, "cm %s as %s: %s", strings.Join(args, " "), caller, out)
	return out
}

func (in *instance) idleSession(prompt string) string {
	in.t.Helper()
	var spawned struct {
		Session string `json:"session"`
	}
	in.json(&spawned, "agent", "spawn", prompt)
	in.eventually("the session's turn ends", func() bool {
		for _, s := range in.sessions() {
			if s.ID == spawned.Session {
				return s.Status != "running" && s.Status != "starting"
			}
		}
		return false
	})
	in.show(spawned.Session)
	return spawned.Session
}
