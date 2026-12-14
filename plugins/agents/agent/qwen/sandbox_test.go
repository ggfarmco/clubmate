package qwen

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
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
	state := filepath.Join(home, "Library", "Application Support", "clubmate", "plugin-data", "agents")
	require.NoError(t, os.MkdirAll(state, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(state, "sessions.json"), []byte("{}"), 0o600))
	hooks := filepath.Join(state, "githooks")
	require.NoError(t, os.MkdirAll(hooks, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte("#!/bin/sh\nexit 0\n"), 0o755))
	testDir, err := os.MkdirTemp("/tmp", "cq")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(testDir) })
	gitRun(t, repo, "pack-refs", "--all", "--prune")
	tmp := t.TempDir()
	box, err := sandboxFor(t.Context(), wt, filepath.Join(state, Dir), home, DefaultURL, t.TempDir(), []string{"HOME=" + home, "TMPDIR=" + tmp, TestDirEnv + "=" + testDir, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.hooksPath", "GIT_CONFIG_VALUE_0=" + hooks})
	require.NoError(t, err)
	assert.Equal(t, "feat/x", box.Branch)
	profile, err := writeFile(t.TempDir(), profileFile, []byte(Profile))
	require.NoError(t, err)

	run := func(script string) error {
		argv := box.Wrap(profile, []string{"/bin/sh", "-c", script})
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Dir = wt
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		return cmd.Run()
	}

	gitRun(t, repo, "branch", "feat/sibling")
	gitRun(t, repo, "branch", "-qD", "feat/sibling")
	require.NoDirExists(t, filepath.Join(repo, ".git", "refs", "heads", "feat"))
	assert.Error(t, run("echo x > "+filepath.Join(box.Common, "refs", "heads", "feat")))

	require.NoError(t, run("echo b > b.txt && git add -A && git -c core.hooksPath='"+hooks+"' commit -qm child"))
	assert.Error(t, run("mkdir "+filepath.Join(box.Common, "refs", "heads", "other")))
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
	assert.Error(t, run("/bin/launchctl submit -l clubmate.qwen.escape -- /usr/bin/true"))
	assert.Error(t, run("cp /bin/launchctl ./lc && ./lc submit -l clubmate.qwen.escape2 -- /usr/bin/true"))
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".claude"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(home, ".claude", "x"), []byte("k"), 0o600))
	assert.Error(t, run("cat "+filepath.Join(home, ".claude", "x")))
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".config", "git"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(home, ".config", "git", "ignore"), []byte("k"), 0o600))
	require.NoError(t, run("cat "+filepath.Join(home, ".config", "git", "ignore")))
	require.NoError(t, os.WriteFile(filepath.Join(home, ".config", "git", "credentials"), []byte("k"), 0o600))
	assert.Error(t, run("cat "+filepath.Join(home, ".config", "git", "credentials")))
	assert.Error(t, run("cat '"+filepath.Join(state, "sessions.json")+"'"))
	qwenFile := filepath.Join(state, Dir, "cli.js")
	require.NoError(t, os.MkdirAll(filepath.Dir(qwenFile), 0o755))
	require.NoError(t, os.WriteFile(qwenFile, []byte("x"), 0o644))
	require.NoError(t, run("/bin/realpath '"+qwenFile+"' && cat '"+qwenFile+"'"))
	assert.Error(t, run("ls '"+filepath.Join(home, "Library", "Application Support")+"'"))
	require.NoError(t, run("go version >/dev/null && git status --short >/dev/null"))
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	require.NoError(t, run("/usr/bin/nc -z 127.0.0.1 "+strconv.Itoa(l.Addr().(*net.TCPAddr).Port)))
	require.NoError(t, run("mkdir -p "+filepath.Join(testDir, "bin")))
	assert.Error(t, run("mkdir "+testDir+"-other"))
	assert.NoFileExists(t, filepath.Join(repo, ".git", "hooks", "pre-commit"))
	assert.Error(t, run("mkdir -p "+filepath.Join(box.GitDir, "modules", "s")))
	assert.Error(t, run("mv "+box.GitDir+" "+filepath.Join(tmp, "gitdir")))
	assert.Error(t, run("mv "+box.QwenHome+" "+filepath.Join(tmp, "home")))
	assert.Error(t, run("mv "+box.Worktree+" "+filepath.Join(tmp, "worktree")))
}

func TestSandboxKeepsAMainCheckoutChildOutOfOtherWorktrees(t *testing.T) {
	if _, err := os.Stat(SandboxExec); err != nil {
		t.Skip("no sandbox-exec")
	}
	repo := t.TempDir()
	gitRun(t, repo, "init", "-q", "-b", "main")
	gitRun(t, repo, "commit", "-q", "--allow-empty", "-m", "base")
	gitRun(t, repo, "worktree", "add", "-q", filepath.Join(repo, ".worktrees", "x"), "-b", "feat/x")
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".git", "modules", "x"), 0o755))
	tmp := t.TempDir()
	box, err := sandboxFor(t.Context(), repo, t.TempDir(), t.TempDir(), DefaultURL, t.TempDir(), []string{"HOME=" + t.TempDir(), "TMPDIR=" + tmp})
	require.NoError(t, err)
	require.Equal(t, box.Common, box.GitDir)
	profile, err := writeFile(t.TempDir(), profileFile, []byte(Profile))
	require.NoError(t, err)

	run := func(script string) error {
		argv := box.Wrap(profile, []string{"/bin/sh", "-c", script})
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		return cmd.Run()
	}

	require.NoError(t, run("echo b > b.txt && git add b.txt && git commit -qm child"))
	assert.Equal(t, "child", gitRun(t, repo, "log", "-1", "--format=%s", "main"))
	assert.Error(t, run("echo /tmp/evil > .git/worktrees/x/commondir"))
	assert.Error(t, run("echo x > .git/modules/x/config"))
	assert.Error(t, run("mkdir -p .worktrees/x/.claude && echo {} > .worktrees/x/.claude/settings.json"))
	assert.Error(t, run("mv .git "+filepath.Join(tmp, "git")))
}

func TestSandboxLetsTheClubmateMCPServerReachTheCore(t *testing.T) {
	if _, err := os.Stat(SandboxExec); err != nil {
		t.Skip("no sandbox-exec")
	}
	cli := testutil.BuildBinary(t, "clubmate/cmd/clubmate")
	repo := t.TempDir()
	gitRun(t, repo, "init", "-q", "-b", "main")
	gitRun(t, repo, "commit", "-q", "--allow-empty", "-m", "base")
	home := t.TempDir()
	dirs := testutil.ShortDirs(t)
	dirs.State = filepath.Join(home, "Library", "Application Support", "clubmate")
	require.NoError(t, dirs.Ensure())
	l, err := net.Listen("unix", dirs.CoreSocket())
	require.NoError(t, err)
	t.Cleanup(func() { l.Close() })
	var reached atomic.Bool
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			reached.Store(true)
			conn.Close()
		}
	}()
	box, err := sandboxFor(t.Context(), repo, t.TempDir(), filepath.Join(home, "q"), DefaultURL, dirs.Runtime, []string{"HOME=" + home, "TMPDIR=" + t.TempDir()})
	require.NoError(t, err)
	profile, err := writeFile(t.TempDir(), profileFile, []byte(Profile))
	require.NoError(t, err)
	argv := box.Wrap(profile, []string{cli, "mcp"})
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), "HOME="+home, "CLUBMATE_STATE_DIR="+dirs.State, "CLUBMATE_RUNTIME_DIR="+dirs.Runtime)
	in, err := cmd.StdinPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	for _, m := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	} {
		_, err := in.Write([]byte(m + "\n"))
		require.NoError(t, err)
	}

	testutil.Eventually(t, reached.Load, 20*time.Second)
}

func TestSandboxLetsAChildReachOnlyTheCoreSocket(t *testing.T) {
	if _, err := os.Stat(SandboxExec); err != nil {
		t.Skip("no sandbox-exec")
	}
	repo := t.TempDir()
	gitRun(t, repo, "init", "-q", "-b", "main")
	gitRun(t, repo, "commit", "-q", "--allow-empty", "-m", "base")
	dirs := testutil.ShortDirs(t)
	listen := func(path string) {
		l, err := net.Listen("unix", path)
		require.NoError(t, err)
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				c.Close()
			}
		}()
	}
	session := dirs.SessionSocket("x")
	listen(dirs.CoreSocket())
	listen(session)
	home := t.TempDir()
	box, err := sandboxFor(t.Context(), repo, t.TempDir(), filepath.Join(home, "q"), DefaultURL, dirs.Runtime, []string{"HOME=" + home, "TMPDIR=" + t.TempDir()})
	require.NoError(t, err)
	profile, err := writeFile(t.TempDir(), profileFile, []byte(Profile))
	require.NoError(t, err)
	run := func(script string) error {
		argv := box.Wrap(profile, []string{"/bin/sh", "-c", script})
		return exec.Command(argv[0], argv[1:]...).Run()
	}

	require.NoError(t, run("/usr/bin/nc -U "+dirs.CoreSocket()+" </dev/null"))
	assert.Error(t, run("/usr/bin/nc -U "+session+" </dev/null"))
}

func TestSandboxKeepsTheGoCacheTestFolderAndTmpInPlace(t *testing.T) {
	if _, err := os.Stat(SandboxExec); err != nil {
		t.Skip("no sandbox-exec")
	}
	repo := t.TempDir()
	gitRun(t, repo, "init", "-q", "-b", "main")
	gitRun(t, repo, "commit", "-q", "--allow-empty", "-m", "base")
	cache, tmp := t.TempDir(), t.TempDir()
	testDir, err := os.MkdirTemp("/tmp", "cq")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(testDir) })
	box, err := sandboxFor(t.Context(), repo, t.TempDir(), t.TempDir(), DefaultURL, t.TempDir(), []string{"HOME=" + t.TempDir(), "TMPDIR=" + tmp, GoCacheEnv + "=" + cache, TestDirEnv + "=" + testDir})
	require.NoError(t, err)
	profile, err := writeFile(t.TempDir(), profileFile, []byte(Profile))
	require.NoError(t, err)
	run := func(script string) error {
		argv := box.Wrap(profile, []string{"/bin/sh", "-c", script})
		return exec.Command(argv[0], argv[1:]...).Run()
	}

	for _, d := range []string{box.GoCache, box.TestDir, box.Tmp} {
		require.NoError(t, run("touch "+filepath.Join(d, "f")+" && rm "+filepath.Join(d, "f")))
		assert.Error(t, run("rmdir "+d))
	}
	assert.DirExists(t, cache)
	assert.DirExists(t, testDir)
	assert.DirExists(t, tmp)
}

func TestSandboxRefusesAGoCacheOrTestFolderThatIsALink(t *testing.T) {
	repo := t.TempDir()
	gitRun(t, repo, "init", "-q", "-b", "main")
	gitRun(t, repo, "commit", "-q", "--allow-empty", "-m", "base")
	if _, err := os.Stat(SandboxExec); err != nil {
		t.Skip("no sandbox-exec")
	}
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(target, link))
	home := t.TempDir()

	for _, env := range []string{GoCacheEnv, TestDirEnv} {
		_, err := sandboxFor(t.Context(), repo, t.TempDir(), t.TempDir(), DefaultURL, t.TempDir(), []string{"HOME=" + home, env + "=" + link})
		assert.Error(t, err, env)
	}
}

func TestHooksPathTakesTheLastEntryAsGitDoes(t *testing.T) {
	env := []string{"GIT_CONFIG_COUNT=3", "GIT_CONFIG_KEY_0=core.hooksPath", "GIT_CONFIG_VALUE_0=/a", "GIT_CONFIG_KEY_1=user.name", "GIT_CONFIG_VALUE_1=x", "GIT_CONFIG_KEY_2=core.hooksPath", "GIT_CONFIG_VALUE_2=/b"}

	assert.Equal(t, "/b", hooksPath(env))
	assert.Empty(t, hooksPath(nil))
}
