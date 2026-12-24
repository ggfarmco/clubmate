package claude

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/agent/npm"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/claudecli"
	"clubmate/plugins/internal/environ"
)

const (
	ID            = "claude"
	Package       = "@agentclientprotocol/claude-agent-acp"
	Version       = "0.119.2"
	SDK           = "@anthropic-ai/claude-agent-sdk"
	SDKVersion    = "0.3.355"
	Bin           = "claude-agent-acp"
	Dir           = "claude-acp"
	APIKeyEnv     = claudecli.APIKeyEnv
	MinNode       = 22
	label         = "Claude"
	chromeFlag    = "chrome"
	autoMemoryEnv = "CLAUDE_CODE_DISABLE_AUTO_MEMORY"
	advisorOffEnv = "CLAUDE_CODE_DISABLE_ADVISOR_TOOL"
	pluginType    = "local"
	mcpName       = "clubmate"
	probeTimeout  = 15 * time.Second
	askTool       = "AskUserQuestion"
)

var (
	npmPackage  = npm.Package{Name: Package, Version: Version, Bin: Bin, Label: label, Overrides: map[string]string{SDK: SDKVersion}}
	arms        = []string{"opus", "sonnet"}
	settled     = map[string]string{"fix": "sonnet", "ui-check": "sonnet"}
	shortModels = map[string]string{"opus": "opus", "sonnet": "son", "haiku": "hai"}
	modeLabels  = func() map[string]string {
		labels := make(map[string]string, len(agentsapi.ClaudeModes))
		for _, m := range agentsapi.ClaudeModes {
			labels[m.ID] = m.Label
		}
		return labels
	}()
)

type Agent struct{}

func New() Agent { return Agent{} }

func (Agent) ID() string                    { return ID }
func (Agent) Label() string                 { return label }
func (Agent) Bin() string                   { return Bin }
func (Agent) Scope() agent.Scope            { return agent.PerWorktree }
func (Agent) Auth() agent.Auth              { return agent.Auth{Terminal: true, Unset: []string{APIKeyEnv}} }
func (Agent) ModeLabels() map[string]string { return modeLabels }
func (Agent) Arms() []string                { return slices.Clone(arms) }
func (Agent) Settled(kind string) string    { return settled[kind] }
func (Agent) ToolNames() agent.ToolNames    { return agent.ToolNames{Ask: askTool} }
func (Agent) CallGates()                    {}
func (Agent) Slots()                        {}
func (Agent) EnvFile()                      {}
func (Agent) KeepEnv() []string {
	return []string{"AWS_*", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN"}
}
func (Agent) Advisor()         {}
func (Agent) ContextReader()   {}
func (Agent) Usage()           {}
func (Agent) BackgroundTasks() {}
func (Agent) SteerHold()       {}
func (Agent) Asides()          {}
func (Agent) Service()         {}
func (Agent) Reviewer()        {}

func (Agent) DiscussMode() string { return "default" }

func (Agent) Account() string { return "your Claude account" }

func (Agent) Installed(stateDir string) bool {
	return npm.Installed(filepath.Join(stateDir, Dir), npmPackage)
}

func (Agent) ModelShort(value, _ string) string {
	return shortModels[strings.TrimSuffix(value, "[1m]")]
}

func Env(env []string) []string {
	return environ.Drop(env, APIKeyEnv)
}

func Install(ctx context.Context, stateDir string, env []string, installing func(bool)) (string, error) {
	return npm.Install(ctx, filepath.Join(stateDir, Dir), npmPackage, env, installing)
}

func (Agent) Launch(ctx context.Context, in agent.LaunchInput) (agent.Launch, error) {
	env := Env(in.Env)
	if in.Command != "" {
		return agent.Launch{Argv: []string{in.Command}, Env: env}, nil
	}
	l, err := install(ctx, agent.InstallInput{StateDir: in.StateDir, Env: env, Installing: in.Installing})
	if err != nil {
		return agent.Launch{}, err
	}
	l.Registered = in.MCP && registered(ctx, in.Root, l.Env)
	return l, nil
}

func (Agent) Install(ctx context.Context, in agent.InstallInput) (agent.Launch, error) {
	in.Env = Env(in.Env)
	return install(ctx, in)
}

func install(ctx context.Context, in agent.InstallInput) (agent.Launch, error) {
	argv, env, err := npm.Setup(ctx, MinNode, filepath.Join(in.StateDir, Dir), npmPackage, in.Env, in.Installing)
	return agent.Launch{Argv: argv, Env: env}, err
}

func registered(ctx context.Context, root string, env []string) bool {
	claude, err := exec.LookPath("claude")
	if err != nil {
		return false
	}
	name := mcpName + "-dev"
	if pluginsdk.Flavor() == "release" {
		name = mcpName
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, claude, "mcp", "get", name)
	cmd.Dir = root
	cmd.Env = environ.Drop(slices.Clone(env), contract.WorkspaceEnv)
	return cmd.Run() == nil
}

func (Agent) Session(in agent.SessionInput) agent.SessionParams {
	env := map[string]string{}
	maps.Copy(env, in.Env)
	opts := acp.ClaudeCodeOptions{Env: env, DisallowedTools: in.DisallowedTools}
	if in.Delegated {
		opts.AskWhenAutoModeCannotCheck = new(bool)
	}
	if in.Chrome && !in.Restricted && chromeByDefault() {
		opts.ExtraArgs = map[string]*string{chromeFlag: nil}
	}
	switch {
	case in.Advisor != "":
		opts.Settings = &acp.ClaudeCodeSettings{AdvisorModel: in.Advisor}
	case in.NoAdvisor:
		opts.Env[advisorOffEnv] = "1"
	}
	if in.Restricted || in.NoAutoMemory {
		opts.Env[autoMemoryEnv] = "1"
	}
	if in.Restricted {
		opts.SettingSources = []string{}
		opts.StrictMcpConfig = true
	}
	var allow []string
	for _, dir := range in.Reads {
		allow = append(allow, ReadRule(dir))
	}
	if in.Night != nil {
		opts.Tools, opts.MaxTurns = in.Night.Tools, in.Night.MaxTurns
		allow = append(allow, in.Night.Allow...)
	}
	if in.Night != nil || len(allow) > 0 {
		if opts.Settings == nil {
			opts.Settings = &acp.ClaudeCodeSettings{}
		}
		opts.Settings.Permissions = &acp.ClaudeCodePermissions{Allow: allow}
	}
	if in.Self.PluginDir != "" {
		opts.Plugins = []acp.ClaudeCodePlugin{{Type: pluginType, Path: in.Self.PluginDir}}
	}
	if in.Lean {
		LeanOptions(&opts, UserPlugins())
	}
	meta := &acp.SessionMeta{ClaudeCode: acp.ClaudeCodeMeta{Options: opts}}
	if in.SystemText != "" {
		meta.SystemPrompt = &acp.SystemPromptMeta{Append: in.SystemText}
	}
	return agent.SessionParams{Meta: meta}
}

func ReadRule(dir string) string {
	return "Read(/" + dir + "/**)"
}

func LeanOptions(opts *acp.ClaudeCodeOptions, plugins []string) {
	if opts.Settings == nil {
		opts.Settings = &acp.ClaudeCodeSettings{}
	}
	opts.Settings.DisableClaudeAiConnectors = true
	if len(plugins) > 0 {
		opts.Settings.EnabledPlugins = make(map[string]bool, len(plugins))
		for _, id := range plugins {
			opts.Settings.EnabledPlugins[id] = false
		}
	}
	opts.StrictMcpConfig = true
}

func configDir(home func(string) string) string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return dir
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home(h)
}

func chromeByDefault() bool {
	dir := configDir(func(h string) string { return h })
	if dir == "" {
		return false
	}
	data, err := os.ReadFile(filepath.Join(dir, ".claude.json"))
	if err != nil {
		return false
	}
	var cfg struct {
		On bool `json:"claudeInChromeDefaultEnabled"`
	}
	return json.Unmarshal(data, &cfg) == nil && cfg.On
}

func UserPlugins() []string {
	dir := configDir(func(h string) string { return filepath.Join(h, ".claude") })
	if dir == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return nil
	}
	var cfg struct {
		Plugins map[string]json.RawMessage `json:"enabledPlugins"`
	}
	if json.Unmarshal(data, &cfg) != nil {
		return nil
	}
	out := make([]string, 0, len(cfg.Plugins))
	for id, on := range cfg.Plugins {
		if string(on) != "false" {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}
