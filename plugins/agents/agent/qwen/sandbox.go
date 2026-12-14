package qwen

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"clubmate/internal/paths"
)

const (
	SandboxExec = "/usr/bin/sandbox-exec"
	profileFile = "sandbox.sb"
	detachedRef = "/nonexistent/clubmate-detached-head"
	VerdictsEnv = "CLUBMATE_LAND_VERDICTS"
	gitTimeout  = 10 * time.Second
)

const Profile = `(version 1)
(allow default)
(deny file-write*)
(allow file-write*
    (subpath (param "WORKTREE"))
    (subpath (param "GIT_OBJECTS"))
    (subpath (param "TMP"))
    (subpath (param "QWEN_HOME"))
    (subpath (param "GO_CACHE"))
    (subpath (param "TEST_DIR"))
    (literal "/dev/null") (literal "/dev/stdout") (literal "/dev/stderr")
    (literal "/dev/tty") (literal "/dev/ptmx") (regex #"^/dev/ttys[0-9]+$"))
(deny file-write*
    (regex (param "NESTED_GIT"))
    (literal (param "WORKTREE_GIT")))
(allow file-write*
    (subpath (param "GIT_DIR")))
(deny file-write*
    (subpath (param "GIT_HOOKS"))
    (subpath (param "GIT_INFO"))
    (subpath (param "GIT_REFS"))
    (literal (param "GIT_CONFIG"))
    (literal (param "GIT_PACKED_REFS"))
    (literal (param "GIT_WORKTREE_CONFIG"))
    (literal (param "GIT_COMMONDIR"))
    (literal (param "GIT_GITDIR"))
    (literal (param "WORKTREE"))
    (literal (param "GIT_DIR"))
    (literal (param "QWEN_HOME"))
    (literal (param "GO_CACHE"))
    (literal (param "TEST_DIR"))
    (literal (param "TMP"))
    (subpath (param "GIT_MODULES"))
    (subpath (param "GIT_WORKTREES"))
    (subpath (param "NESTED_WORKTREES"))
    (regex (param "CONTROL"))
    (literal (param "QWEN_SETTINGS"))
    (subpath (param "QWEN_SKILLS"))
    (subpath (param "QWEN_MEMORIES"))
    (subpath (param "QWEN_EXTENSIONS"))
    (subpath (param "QWEN_AGENTS")))
(allow file-write*
    (literal (param "BRANCH_REF"))
    (literal (string-append (param "BRANCH_REF") ".lock"))
    (literal (param "BRANCH_LOG"))
    (literal (string-append (param "GIT_PACKED_REFS") ".lock")))
(allow file-write-create
    (require-all (regex (param "REF_DIRS")) (vnode-type DIRECTORY)))
(deny network-outbound)
(allow network-outbound
    (remote ip "localhost:*")
    (remote unix-socket (literal (string-append (param "RUNTIME") "/core.sock")))
    (remote unix-socket (subpath (param "TEST_DIR"))))
(deny process-exec
    (literal "/usr/bin/open")
    (literal "/usr/bin/osascript")
    (literal "/usr/bin/osacompile")
    (literal "/usr/bin/automator")
    (literal "/usr/bin/shortcuts")
    (literal "/bin/launchctl")
    (literal "/usr/bin/at")
    (literal "/usr/bin/batch")
    (literal "/usr/bin/crontab")
    (literal "/usr/bin/lsappinfo"))
(deny job-creation)
(deny appleevent-send)
(deny mach-lookup
    (global-name "com.apple.coreservices.launchservicesd")
    (global-name "com.apple.coreservices.appleevents")
    (global-name "com.apple.mDNSResponder")
    (global-name "com.apple.SecurityServer")
    (global-name "com.apple.pasteboard.1")
    (global-name-regex #"^com\.apple\.lsd\."))
(deny file-read-data
    (subpath (string-append (param "HOME") "/.ssh"))
    (subpath (string-append (param "HOME") "/.gnupg"))
    (subpath (string-append (param "HOME") "/.aws"))
    (subpath (string-append (param "HOME") "/.config/gh"))
    (subpath (string-append (param "HOME") "/.docker"))
    (subpath (string-append (param "HOME") "/.kube"))
    (literal (string-append (param "HOME") "/.netrc"))
    (literal (string-append (param "HOME") "/.git-credentials"))
    (subpath (string-append (param "HOME") "/Library/Keychains"))
    (subpath (string-append (param "HOME") "/Library/Cookies"))
    (subpath (string-append (param "HOME") "/.qwen"))
    (subpath (string-append (param "HOME") "/.claude"))
    (literal (string-append (param "HOME") "/.claude.json"))
    (subpath (string-append (param "HOME") "/.codex"))
    (subpath (string-append (param "HOME") "/.gemini"))
    (literal (string-append (param "HOME") "/.npmrc"))
    (literal (string-append (param "HOME") "/.pypirc"))
    (subpath (string-append (param "HOME") "/.config"))
    (subpath (string-append (param "HOME") "/Library/Application Support"))
    (subpath (string-append (param "HOME") "/Library/Group Containers")))
(allow file-read-data file-read-metadata file-read-xattr
    (subpath (string-append (param "HOME") "/.config/git"))
    (literal (string-append (param "HOME") "/Library/Application Support/go/env"))
    (subpath (param "QWEN_DIR"))
    (subpath (param "HOOKS"))
    (subpath (param "VERDICTS")))
(deny file-read-data
    (literal (string-append (param "HOME") "/.config/git/credentials")))
`

var (
	errNoSandbox = errors.New("sandbox-exec is not available")
	Control      = []string{".qwen", ".claude", ".mcp.json", ".envrc", ".vscode", ".idea", ".zed", ".codex", ".gemini", ".cursor", ".githooks", ".husky"}
)

type Sandbox struct {
	Worktree string
	GitDir   string
	Common   string
	Branch   string
	Tmp      string
	QwenHome string
	GoCache  string
	TestDir  string
	Runtime  string
	Home     string
	QwenDir  string
	Hooks    string
	Verdicts string
}

func (b Sandbox) Params() map[string]string {
	ref, log := detachedRef, detachedRef
	if b.Branch != "" && b.Branch != "HEAD" {
		ref = filepath.Join(b.Common, "refs", "heads", filepath.FromSlash(b.Branch))
		log = filepath.Join(b.Common, "logs", "refs", "heads", filepath.FromSlash(b.Branch))
	}
	worktrees := detachedRef
	if b.GitDir == b.Common {
		worktrees = filepath.Join(b.Common, "worktrees")
	}
	return map[string]string{
		"WORKTREE":            b.Worktree,
		"GIT_DIR":             b.GitDir,
		"GIT_OBJECTS":         filepath.Join(b.Common, "objects"),
		"GIT_HOOKS":           filepath.Join(b.Common, "hooks"),
		"GIT_INFO":            filepath.Join(b.Common, "info"),
		"GIT_REFS":            filepath.Join(b.Common, "refs"),
		"GIT_CONFIG":          filepath.Join(b.Common, "config"),
		"GIT_PACKED_REFS":     filepath.Join(b.Common, "packed-refs"),
		"GIT_WORKTREE_CONFIG": filepath.Join(b.GitDir, "config.worktree"),
		"BRANCH_REF":          ref,
		"BRANCH_LOG":          log,
		"REF_DIRS":            b.refDirs(),
		"WORKTREE_GIT":        filepath.Join(b.Worktree, ".git"),
		"NESTED_GIT":          "^" + regexp.QuoteMeta(b.Worktree) + "/(.+/)?\\.git(/|$)",
		"CONTROL":             "^" + regexp.QuoteMeta(b.Worktree) + "/(" + controlNames() + ")(/|$)",
		"GIT_COMMONDIR":       filepath.Join(b.GitDir, "commondir"),
		"GIT_GITDIR":          filepath.Join(b.GitDir, "gitdir"),
		"GIT_MODULES":         filepath.Join(b.GitDir, "modules"),
		"GIT_WORKTREES":       worktrees,
		"NESTED_WORKTREES":    filepath.Join(b.Worktree, ".worktrees"),
		"TMP":                 b.Tmp,
		"QWEN_HOME":           b.QwenHome,
		"QWEN_SETTINGS":       filepath.Join(b.QwenHome, "settings.json"),
		"QWEN_SKILLS":         filepath.Join(b.QwenHome, "skills"),
		"QWEN_MEMORIES":       filepath.Join(b.QwenHome, "memories"),
		"QWEN_EXTENSIONS":     filepath.Join(b.QwenHome, "extensions"),
		"QWEN_AGENTS":         filepath.Join(b.QwenHome, "agents"),
		"GO_CACHE":            b.GoCache,
		"TEST_DIR":            b.TestDir,
		"RUNTIME":             b.Runtime,
		"HOME":                b.Home,
		"QWEN_DIR":            b.QwenDir,
		"HOOKS":               b.Hooks,
		"VERDICTS":            b.Verdicts,
	}
}

func (b Sandbox) Wrap(profile string, argv []string) []string {
	params := b.Params()
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := []string{SandboxExec, "-f", profile}
	for _, k := range keys {
		out = append(out, "-D", k+"="+params[k])
	}
	return append(out, argv...)
}

func sandboxFor(ctx context.Context, root, qwenDir, qwenHome, modelURL, runtime string, env []string) (Sandbox, error) {
	if _, err := os.Stat(SandboxExec); err != nil {
		return Sandbox{}, errNoSandbox
	}
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", root, "rev-parse", "--path-format=absolute", "--git-common-dir", "--absolute-git-dir", "--abbrev-ref", "HEAD")
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		return Sandbox{}, fmt.Errorf("read git dirs of %s: %w", root, err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != 3 {
		return Sandbox{}, fmt.Errorf("read git dirs of %s: %q", root, out)
	}
	if err := checkLocal(modelURL); err != nil {
		return Sandbox{}, err
	}
	if cache := envValue(env, GoCacheEnv); cache != "" {
		if err := checkOwnDir(cache); err != nil {
			return Sandbox{}, err
		}
	}
	if testDir := envValue(env, TestDirEnv); testDir != "" {
		if err := paths.CheckPrivate(testDir); err != nil {
			return Sandbox{}, err
		}
	}
	home := envValue(env, "HOME")
	b := Sandbox{
		Worktree: real(root),
		Common:   real(lines[0]),
		GitDir:   real(lines[1]),
		Branch:   lines[2],
		Tmp:      real(cmp.Or(envValue(env, "TMPDIR"), os.TempDir())),
		QwenHome: real(qwenHome),
		GoCache:  real(cmp.Or(envValue(env, "GOCACHE"), filepath.Join(home, "Library", "Caches", "go-build"))),
		TestDir:  real(envValue(env, TestDirEnv)),
		Runtime:  real(runtime),
		Home:     real(home),
		QwenDir:  real(qwenDir),
		Hooks:    real(hooksPath(env)),
		Verdicts: real(envValue(env, VerdictsEnv)),
	}
	return b, nil
}

func (b Sandbox) refDirs() string {
	var dirs []string
	if b.Branch != "HEAD" {
		parts := strings.Split(b.Branch, "/")
		for i := 1; i < len(parts); i++ {
			dir := filepath.Join(parts[:i]...)
			for _, root := range []string{"refs", filepath.Join("logs", "refs")} {
				dirs = append(dirs, regexp.QuoteMeta(filepath.Join(b.Common, root, "heads", dir)))
			}
		}
	}
	if len(dirs) == 0 {
		dirs = []string{detachedRef}
	}
	return "^(" + strings.Join(dirs, "|") + ")$"
}

func checkLocal(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Port() == "" {
		return fmt.Errorf("%s has no port", raw)
	}
	if !slices.Contains([]string{"127.0.0.1", "::1", "localhost"}, u.Hostname()) {
		return fmt.Errorf("%s is not a local server", raw)
	}
	return nil
}

func portOf(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if u.Port() == "" {
		return "", fmt.Errorf("%s has no port", raw)
	}
	return u.Port(), nil
}

func checkOwnDir(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || !fi.IsDir() || int(st.Uid) != os.Getuid() {
		return fmt.Errorf("%s is not a folder of the user", dir)
	}
	return nil
}

func real(path string) string {
	if path == "" {
		return detachedRef
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		return r
	}
	dir, base := filepath.Split(abs)
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		return filepath.Join(r, base)
	}
	return abs
}

func envValue(env []string, name string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(env[i], name+"="); ok {
			return v
		}
	}
	return ""
}

func controlNames() string {
	quoted := make([]string, len(Control))
	for i, name := range Control {
		quoted[i] = regexp.QuoteMeta(name)
	}
	return strings.Join(quoted, "|")
}

func hooksPath(env []string) string {
	n, err := strconv.Atoi(envValue(env, "GIT_CONFIG_COUNT"))
	if err != nil {
		return ""
	}
	var path string
	for i := range n {
		if strings.EqualFold(envValue(env, fmt.Sprintf("GIT_CONFIG_KEY_%d", i)), "core.hooksPath") {
			path = envValue(env, fmt.Sprintf("GIT_CONFIG_VALUE_%d", i))
		}
	}
	return path
}
