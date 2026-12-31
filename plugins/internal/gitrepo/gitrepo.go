package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	timeout       = 10 * time.Second
	fetchTimeout  = 2 * time.Minute
	waitDelay     = 2 * time.Second
	branchTimeout = 2 * time.Second
	saidBytes     = 16 << 10
	originPrefix  = "origin/"
	filterKey     = `filter\..*\.(clean|smudge|process|required)`
	hookKey       = `hook\..*\.command`
	headRef       = "ref: refs/heads/"
	noHead        = ".invalid"
	detachedAt    = "(detached "
	detachedEnd   = ")"
)

var (
	errLimit         = errors.New("output limit reached")
	errNoIndex       = errors.New("no index to read")
	ErrNoDefaultBase = errors.New("no default base branch")
	ErrBusy          = errors.New("another git operation is running")
)

func Run(ctx context.Context, repo string, args ...string) ([]byte, error) {
	return runWith(ctx, repo, nil, args...)
}

func RunInput(ctx context.Context, repo, input string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := command(ctx, repo, args...)
	cmd.Stdin = strings.NewReader(input)
	return cmd.Output()
}

func runWith(ctx context.Context, repo string, env []string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := command(ctx, repo, args...)
	cmd.Env = append(cmd.Env, env...)
	return cmd.Output()
}

func Mutate(ctx context.Context, repo string, args ...string) ([]byte, error) {
	return command(ctx, repo, args...).Output()
}

func MutateNotice(ctx context.Context, repo string, args ...string) ([]byte, string, error) {
	var stderr bytes.Buffer
	cmd := command(ctx, repo, args...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		ee.Stderr = stderr.Bytes()
	}
	return out, stderr.String(), err
}

func RunEnv(ctx context.Context, repo string, env []string, args ...string) ([]byte, error) {
	cmd := command(ctx, repo, args...)
	cmd.Env = append(cmd.Env, env...)
	return cmd.Output()
}

func Inert(ctx context.Context, repo string, args ...string) ([]byte, error) {
	return inertWith(ctx, repo, nil, args...)
}

func InertRunner(ctx context.Context, repo string) (func(context.Context, ...string) ([]byte, error), error) {
	filters, err := filterOverrides(ctx, repo)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, args ...string) ([]byte, error) {
		return inertRun(ctx, repo, filters, args...)
	}, nil
}

func inertWith(ctx context.Context, repo string, env []string, args ...string) ([]byte, error) {
	filters, err := filterOverrides(ctx, repo)
	if err != nil {
		return nil, err
	}
	return inertRun(ctx, repo, append(filters, env...), args...)
}

func inertRun(ctx context.Context, repo string, env []string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := command(ctx, repo, append([]string{"-c", "log.showSignature=false"}, args...)...)
	cmd.Env = append(cmd.Env, "GIT_NO_LAZY_FETCH=1")
	cmd.Env = append(cmd.Env, env...)
	return cmd.Output()
}

func MutateInert(ctx context.Context, repo string, args ...string) ([]byte, error) {
	cmd := command(ctx, repo, append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...)
	cmd.Env = append(cmd.Env, "GIT_NO_LAZY_FETCH=1")
	env, err := overrides(ctx, repo, "^("+filterKey+"|"+hookKey+")$")
	if err != nil {
		return nil, err
	}
	cmd.Env = append(cmd.Env, env...)
	return cmd.Output()
}

func filterOverrides(ctx context.Context, repo string) ([]string, error) {
	return overrides(ctx, repo, "^"+filterKey+"$")
}

func overrides(ctx context.Context, repo, keys string) ([]string, error) {
	return cachedOverrides(repo, keys, func() ([]string, error) {
		return lookupOverrides(ctx, repo, keys)
	})
}

func lookupOverrides(ctx context.Context, repo, keys string) ([]string, error) {
	out, err := Run(ctx, repo, "config", "--null", "--name-only", "--get-regexp", keys)
	if ee, ok := errors.AsType[*exec.ExitError](err); ok && ee.ExitCode() == 1 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	names := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	env := make([]string, 0, 2*len(names)+1)
	env = append(env, "GIT_CONFIG_COUNT="+strconv.Itoa(len(names)))
	for i, name := range names {
		key, value := override(name)
		env = append(env, "GIT_CONFIG_KEY_"+strconv.Itoa(i)+"="+key, "GIT_CONFIG_VALUE_"+strconv.Itoa(i)+"="+value)
	}
	return env, nil
}

func override(name string) (string, string) {
	if hook, ok := strings.CutSuffix(name, ".command"); ok {
		return hook + ".enabled", "false"
	}
	if strings.HasSuffix(name, ".required") {
		return name, "false"
	}
	return name, ""
}

func RunLimited(ctx context.Context, repo string, limit int, args ...string) ([]byte, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out := &limitWriter{limit: limit}
	var stderr bytes.Buffer
	cmd := command(ctx, repo, args...)
	cmd.Stdout, cmd.Stderr = out, &stderr
	err := cmd.Run()
	if out.full {
		return out.buf, true, nil
	}
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		ee.Stderr = stderr.Bytes()
	}
	return out.buf, false, err
}

func command(ctx context.Context, repo string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.fsmonitor=false", "-C", repo}, args...)...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0", "GIT_CEILING_DIRECTORIES="+filepath.Dir(repo))
	cmd.WaitDelay = waitDelay
	return cmd
}

type tail struct {
	buf  []byte
	most int
}

func (w *tail) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	if extra := len(w.buf) - w.most; extra > 0 {
		w.buf = w.buf[extra:]
	}
	return len(p), nil
}

type limitWriter struct {
	buf   []byte
	limit int
	full  bool
}

func (w *limitWriter) Write(p []byte) (int, error) {
	if room := w.limit - len(w.buf); len(p) > room {
		w.buf = append(w.buf, p[:room]...)
		w.full = true
		return room, errLimit
	}
	w.buf = append(w.buf, p...)
	return len(p), nil
}

func Dirs(ctx context.Context, repo string) (string, string, error) {
	out, err := Run(ctx, repo, "rev-parse", "--absolute-git-dir", "--git-common-dir")
	if err != nil {
		return "", "", err
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != 2 {
		return "", "", fmt.Errorf("unexpected rev-parse output: %q", out)
	}
	gitDir, commonDir := lines[0], lines[1]
	if !filepath.IsAbs(commonDir) {
		commonDir = filepath.Join(repo, commonDir)
	}
	return Canonical(gitDir), Canonical(commonDir), nil
}

func Branch(ctx context.Context, repo string) (string, error) {
	if name, ok := headBranch(repo); ok {
		return name, nil
	}
	if out, err := Run(ctx, repo, "symbolic-ref", "--short", "-q", "HEAD"); err == nil {
		return strings.TrimSpace(string(out)), nil
	}
	out, err := Run(ctx, repo, "rev-parse", "--short", "HEAD")
	if err != nil {
		return "", err
	}
	return detachedAt + strings.TrimSpace(string(out)) + detachedEnd, nil
}

// Detached says whether a name from Branch stands for a commit on no branch.
func Detached(name string) bool {
	return strings.HasPrefix(name, detachedAt)
}

// DetachedCommit is the short commit in a name for which Detached holds.
func DetachedCommit(name string) string {
	return strings.TrimSuffix(strings.TrimPrefix(name, detachedAt), detachedEnd)
}

func headBranch(repo string) (string, bool) {
	if os.Getenv("GIT_DIR") != "" {
		return "", false
	}
	gitDir, _, ok := resolveDirs(repo)
	if !ok {
		return "", false
	}
	raw, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return "", false
	}
	name, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), headRef)
	return name, ok && name != "" && name != noHead
}

func BranchAt(ctx context.Context, dir string) string {
	repo, ok := RepoRoot(dir)
	if !ok {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, branchTimeout)
	defer cancel()
	branch, err := Branch(ctx, repo)
	if err != nil {
		return ""
	}
	return branch
}

func DefaultBase(ctx context.Context, repo string) (string, error) {
	return defaultBase(ctx, runWith, repo)
}

func defaultBase(ctx context.Context, git runner, repo string) (string, error) {
	if out, err := git(ctx, repo, nil, "symbolic-ref", "-q", "--short", "refs/remotes/origin/HEAD"); err == nil {
		if base := strings.TrimSpace(string(out)); base != "" {
			return base, nil
		}
	}
	for _, name := range []string{"main", "master"} {
		if _, err := git(ctx, repo, nil, "rev-parse", "-q", "--verify", "refs/heads/"+name); err == nil {
			return name, nil
		}
	}
	return "", ErrNoDefaultBase
}

func DefaultBranch(ctx context.Context, repo string) (string, error) {
	base, err := DefaultBase(ctx, repo)
	return strings.TrimPrefix(base, originPrefix), err
}

func Fetch(ctx context.Context, repo, remote string, refs ...string) error {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	return unattended(ctx, repo, append([]string{"-c", "core.hooksPath=/dev/null", "fetch", "--quiet", "--no-auto-maintenance", "--no-recurse-submodules", "--", remote}, refs...)...)
}

func Unattended(ctx context.Context, repo string, args ...string) (string, error) {
	cmd := command(ctx, repo, args...)
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	said := &tail{most: saidBytes}
	cmd.Stdout, cmd.Stderr = said, said
	err := cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	return strings.TrimSpace(string(said.buf)), err
}

func Clone(ctx context.Context, url, into string) error {
	return unattended(ctx, string(filepath.Separator), "clone", "--quiet", "--", url, into)
}

func unattended(ctx context.Context, repo string, args ...string) error {
	cmd := command(ctx, repo, args...)
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0")
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	if _, err := cmd.Output(); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return err
	}
	return nil
}

func Remotes(ctx context.Context, repo string) ([]string, error) {
	out, err := Run(ctx, repo, "remote")
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(out)), nil
}

func ValidBranchName(name string) bool {
	if name == "" || name == "@" || name == "HEAD" || strings.HasPrefix(name, "-") || strings.HasSuffix(name, ".") || strings.ContainsAny(name, " ~^:?*[\\\x7f") {
		return false
	}
	for _, bad := range []string{"..", "@{"} {
		if strings.Contains(name, bad) {
			return false
		}
	}
	for _, r := range name {
		if r < 0x20 {
			return false
		}
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

func RecentBranches(ctx context.Context, repo string) ([]string, []string, error) {
	out, err := Run(ctx, repo, "for-each-ref", "--format=%(refname)", "--sort=-committerdate", "refs/heads", "refs/remotes")
	if err != nil {
		return nil, nil, err
	}
	var local, remote []string
	for name := range strings.SplitSeq(string(out), "\n") {
		if short, ok := strings.CutPrefix(name, "refs/heads/"); ok {
			local = append(local, short)
		} else if short, ok := strings.CutPrefix(name, "refs/remotes/"); ok && !strings.HasSuffix(short, "/HEAD") {
			remote = append(remote, short)
		}
	}
	return local, remote, nil
}
