package qwen

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/internal/paths"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/agent/npm"
)

const (
	ID            = "qwen"
	Package       = "@qwen-code/qwen-code"
	Version       = "0.29.5"
	Bin           = "qwen"
	Dir           = "qwen-code"
	MinNode       = 22
	BaseURLEnv    = "CLUBMATE_QWEN_BASE_URL"
	ModelEnv      = "CLUBMATE_QWEN_MODEL"
	DefaultsEnv   = "QWEN_CODE_SYSTEM_DEFAULTS_PATH"
	HomeEnv       = "QWEN_HOME"
	DefaultURL    = "http://127.0.0.1:8000/v1"
	ModelS        = "trymirai/Qwen4-35B-A3B-S"
	ModelM        = "trymirai/Qwen4-35B-A3B-M"
	DefaultModel  = ModelS
	ContextWindow = 131072
	label         = "Qwen (local)"
	askTool       = "ask_user_question"
	sessionEnv    = "CLUBMATE_AGENT_SESSION"
	defaultsFile  = "system-defaults.json"
	homeDir       = "home"
	rulesFile     = "QWEN.md"
	hookFile      = "shellhook.js"
	hookName      = "clubmate-shell-rules"
	hookTimeout   = 10
	shellTool     = "run_shell_command"
	homesDir      = "homes"
	goCacheDir    = "gocache"
	GoCacheEnv    = "GOCACHE"
	TestDirEnv    = "CLUBMATE_TEST_DIR"
	WorktreeEnv   = "CLUBMATE_QWEN_WORKTREE"
	testDirName   = "cmq"
	localKey      = "local"
	probeTimeout  = 3 * time.Second
)

//go:embed rules.md
var Rules string

//go:embed shellhook.js
var ShellHook string

var (
	Models     = []string{ModelS, ModelM}
	npmPackage = npm.Package{Name: Package, Version: Version, Bin: Bin, Label: label}
	errNoMirai = errors.New("mirai is not installed: brew install --cask mirai, or the release from github.com/trymirai/uzu")
	miraiDirs  = []string{".local/bin", "/opt/homebrew/bin", "/usr/local/bin"}
	Allow      = []string{
		"Bash(go test *)", "Bash(go vet *)", "Bash(go build *)", "Bash(gofmt *)", "Bash(make lint-tests)",
		"Bash(git status)", "Bash(git status *)", "Bash(git diff)", "Bash(git diff *)", "Bash(git log)", "Bash(git log *)",
		"Bash(git show *)", "Bash(git blame *)", "Bash(git add *)", "Bash(git commit *)",
		"Bash(cd *)", "Bash(pwd)", "Bash(ls)", "Bash(ls *)", "Bash(cat *)", "Bash(cp *)", "Bash(head *)", "Bash(tail *)", "Bash(wc *)",
		"Bash(grep *)", "Bash(rg *)", "Bash(sort)", "Bash(sort *)", "Bash(uniq)", "Bash(uniq *)", "Bash(echo *)", "Bash(unset *)",
		"mcp__clubmate__agents_rename", "mcp__clubmate__backlog_get", "mcp__clubmate__wiki_search",
	}
	Deny = []string{
		"Bash(git stash *)", "Bash(git push *)", "Bash(git reset * --hard *)", "Bash(git clean *)",
		"Bash(sleep *)", "Bash(do sleep *)", "Bash(nohup *)",
		"Bash(rg * --pre *)", "Bash(rg * --pre=*)", "Bash(rg * --hostname-bin*)", "Bash(sort * --co*)",
	}
)

type Agent struct{}

func New() Agent { return Agent{} }

func (Agent) ID() string                 { return ID }
func (Agent) Label() string              { return label }
func (Agent) Bin() string                { return Bin }
func (Agent) Scope() agent.Scope         { return agent.PerSession }
func (Agent) Auth() agent.Auth           { return agent.Auth{} }
func (Agent) ToolNames() agent.ToolNames { return agent.ToolNames{Ask: askTool} }
func (Agent) InstallSize() string        { return "about 270 MB" }
func (Agent) AgentOnly()                 {}
func (Agent) ModelAtLaunch()             {}
func (Agent) StopsOnRefusal()            {}
func (Agent) Sandboxed()                 {}

func (Agent) OwnTurns() (string, string) { return "_qwencode/start_turn", "_qwencode/end_turn" }

func (Agent) Installed(stateDir string) bool {
	return npm.Installed(filepath.Join(stateDir, Dir), npmPackage)
}

func (Agent) Start(stateDir string) {
	server.Adopt(filepath.Join(stateDir, Dir))
}

func (Agent) Unavailable(env []string) string {
	url, model := endpoint(env)
	if url != DefaultURL {
		return ""
	}
	if Mirai(env) == "" {
		return label + " can't run: " + errNoMirai.Error()
	}
	if !Downloaded(envValue(env, "HOME"), model) {
		return fmt.Sprintf("%s can't run: the model %s is not downloaded; run: mirai --model %s -m hi", label, model, model)
	}
	return ""
}

type ServerError struct {
	URL   string
	Model string
	Err   error
}

func (e ServerError) Error() string {
	return fmt.Sprintf("Qwen needs a local model server at %s for %s: %v", e.URL, e.Model, e.Err)
}

func (e ServerError) Unwrap() error { return e.Err }

func (Agent) Launch(ctx context.Context, in agent.LaunchInput) (agent.Launch, error) {
	url, model := endpoint(in.Env)
	if in.Model != "" {
		model = in.Model
	}
	if url == DefaultURL && !slices.Contains(Models, model) {
		return agent.Launch{}, fmt.Errorf("qwen offers the models %s, not %s", strings.Join(Models, ", "), model)
	}
	dir := filepath.Join(in.StateDir, Dir)
	home := homeFor(dir, in.SessionEnv[sessionEnv])
	env := agent.DropEnv(in.Env, openAIVars(in.Env)...)
	for k, v := range in.SessionEnv {
		env = append(agent.DropEnv(env, k), k+"="+v)
	}
	hook, err := writeFile(dir, hookFile, []byte(ShellHook))
	if err != nil {
		return agent.Launch{}, err
	}
	defaults, err := writeDefaults(dir, hook)
	if err != nil {
		return agent.Launch{}, err
	}
	for _, d := range append([]string{home}, lockedDirs(home)...) {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return agent.Launch{}, err
		}
	}
	if _, err := writeFile(home, rulesFile, []byte(Rules)); err != nil {
		return agent.Launch{}, err
	}
	cache := filepath.Join(dir, goCacheDir)
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return agent.Launch{}, err
	}
	if err := checkOwnDir(cache); err != nil {
		return agent.Launch{}, err
	}
	testDir := filepath.Join("/tmp", testDirName+"-"+strconv.Itoa(os.Getuid()))
	if err := os.MkdirAll(testDir, 0o700); err != nil {
		return agent.Launch{}, err
	}
	if err := paths.CheckPrivate(testDir); err != nil {
		return agent.Launch{}, err
	}
	env = append(agent.DropEnv(env, DefaultsEnv, HomeEnv, GoCacheEnv, TestDirEnv, WorktreeEnv), DefaultsEnv+"="+defaults, HomeEnv+"="+home, GoCacheEnv+"="+cache, TestDirEnv+"="+testDir, WorktreeEnv+"="+in.Root)
	if in.Command != "" {
		return agent.Launch{Argv: []string{in.Command}, Env: env}, nil
	}
	release, err := server.Acquire(ctx, dir, url, model, env)
	if err != nil {
		return agent.Launch{}, err
	}
	l, err := launch(ctx, in, dir, home, url, model, env)
	if err != nil {
		release()
		return agent.Launch{}, err
	}
	l.Release = release
	return l, nil
}

func launch(ctx context.Context, in agent.LaunchInput, dir, home, url, model string, env []string) (agent.Launch, error) {
	node, err := npm.Node(ctx, MinNode, label)
	if err != nil {
		return agent.Launch{}, err
	}
	env = npm.WithPathDir(env, filepath.Dir(node))
	ictx, cancel := context.WithTimeout(ctx, npm.InstallTimeout)
	defer cancel()
	script, err := npm.Install(ictx, dir, npmPackage, env, in.Installing)
	if err != nil {
		return agent.Launch{}, err
	}
	runtime, err := paths.Resolve()
	if err != nil {
		return agent.Launch{}, err
	}
	box, err := sandboxFor(ctx, in.Root, dir, home, url, runtime.Runtime, env)
	if err != nil {
		return agent.Launch{}, err
	}
	profile, err := writeFile(dir, profileFile, []byte(Profile))
	if err != nil {
		return agent.Launch{}, err
	}
	return agent.Launch{Argv: box.Wrap(profile, append([]string{node, script}, Args(url, model)...)), Env: env}, nil
}

func Args(url, model string) []string {
	return []string{"--acp", "--auth-type", "openai", "--openai-base-url", url, "--openai-api-key", localKey, "--model", model, "--approval-mode", "auto-edit"}
}

func Mirai(env []string) string {
	home := envValue(env, "HOME")
	for _, d := range append(filepath.SplitList(envValue(env, "PATH")), miraiDirs...) {
		if d == "" {
			continue
		}
		if !filepath.IsAbs(d) {
			d = filepath.Join(home, d)
		}
		p := filepath.Join(d, "mirai")
		if info, err := os.Stat(p); err == nil && info.Mode().Perm()&0o111 != 0 {
			return p
		}
	}
	return ""
}

func Downloaded(home, model string) bool {
	v, ok := variant(model)
	if !ok || home == "" {
		return false
	}
	matches, _ := filepath.Glob(filepath.Join(home, ".cache", "mirai", "models", "mirai", "*qwen4-35b-a3b-mirai-mirai-"+v+"-*", "*", "config.json"))
	return len(matches) > 0
}

func endpoint(env []string) (string, string) {
	return strings.TrimSuffix(cmp.Or(envValue(env, BaseURLEnv), DefaultURL), "/"), cmp.Or(envValue(env, ModelEnv), DefaultModel)
}

func openAIVars(env []string) []string {
	var out []string
	for _, kv := range env {
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "OPENAI_") {
			out = append(out, k)
		}
	}
	return out
}

func Defaults(hook string) map[string]any {
	shell := map[string]any{"type": "command", "command": "node", "args": []string{hook}, "name": hookName, "timeout": hookTimeout}
	onShell := []any{map[string]any{"matcher": shellTool, "hooks": []any{shell}}}
	return map[string]any{
		"hooks":       map[string]any{"PreToolUse": onShell, "PermissionRequest": onShell},
		"model":       map[string]any{"generationConfig": map[string]any{"contextWindowSize": ContextWindow}},
		"context":     map[string]any{"fileName": []string{"QWEN.md", "AGENTS.md", "CLAUDE.md"}},
		"permissions": map[string]any{"allow": Allow, "deny": Deny},
		"privacy":     map[string]any{"usageStatisticsEnabled": false},
		"telemetry":   map[string]any{"enabled": false},
		"general":     map[string]any{"enableAutoUpdate": false},
	}
}

func writeDefaults(dir, hook string) (string, error) {
	raw, err := json.Marshal(Defaults(hook))
	if err != nil {
		return "", err
	}
	return writeFile(dir, defaultsFile, raw)
}

func writeFile(dir, name string, raw []byte) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, name+".*.tmp")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(raw)
	if err := errors.Join(err, tmp.Chmod(0o644), tmp.Close()); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	return path, os.Rename(tmp.Name(), path)
}

func (Agent) Session(in agent.SessionInput) agent.SessionParams {
	return agent.SessionParams{McpEnv: map[string]string{sessionEnv: in.RecordID}}
}

func lockedDirs(home string) []string {
	return []string{filepath.Join(home, "skills"), filepath.Join(home, "memories"), filepath.Join(home, "extensions"), filepath.Join(home, "agents")}
}

func homeFor(dir, session string) string {
	if !ownHome(session) {
		return filepath.Join(dir, homeDir)
	}
	return filepath.Join(dir, homesDir, session)
}

func ownHome(session string) bool {
	return session != "" && !strings.ContainsAny(session, `/\.`)
}

func RemoveHome(stateDir, session string) error {
	if !ownHome(session) {
		return nil
	}
	return os.RemoveAll(homeFor(filepath.Join(stateDir, Dir), session))
}
