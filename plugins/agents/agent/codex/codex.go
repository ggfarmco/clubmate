package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/agent/acpconn"
	"clubmate/plugins/agents/agent/npm"
	"clubmate/plugins/agents/internal/turntimes"
	"clubmate/plugins/internal/environ"
)

const (
	ID         = "codex"
	Package    = "@agentclientprotocol/codex-acp"
	Version    = "2.12.1"
	Bin        = "codex-acp"
	Dir        = "codex-acp"
	MinNode    = 22
	ConfigEnv  = "CODEX_CONFIG"
	label      = "Codex"
	askTool    = "request_user_input"
	sessionEnv = "CLUBMATE_AGENT_SESSION"
)

var (
	dropped    = []string{"OPENAI_API_KEY", "CODEX_API_KEY"}
	npmPackage = npm.Package{Name: Package, Version: Version, Bin: Bin, Label: label}
)

// Agent runs Codex through codex-acp.
type Agent struct {
	// sameCodex gives codex-acp the Codex of the direct route: a thread that the newer Codex wrote stays with it.
	sameCodex bool
}

func New() Agent { return Agent{} }

func (Agent) ID() string                 { return ID }
func (Agent) Label() string              { return label }
func (Agent) Bin() string                { return Bin }
func (Agent) Scope() agent.Scope         { return agent.PerSession }
func (Agent) ToolNames() agent.ToolNames { return agent.ToolNames{Ask: askTool} }
func (Agent) ProfileShell()              {}

func (Agent) InstallSize() string { return "about 400 MB" }
func (Agent) Account() string     { return "a ChatGPT account" }
func (Agent) Provider() string    { return "OpenAI" }
func (Agent) Brand() string       { return "openai" }
func (Agent) CallTimes() turntimes.Traits {
	return turntimes.Traits{JoinsCalls: true}
}
func (Agent) DiscussMode() string { return "read-only" }
func (Agent) NotAtNight() string {
	return " can't run at night yet: Clubmate can't limit it to the few tools and folders of night work"
}

// Installed is true for each of the two routes: a look at the limits needs only one.
func (Agent) Installed(stateDir string) bool {
	return npm.Installed(filepath.Join(stateDir, Dir), npmPackage) || Direct{}.Installed(stateDir)
}

func (Agent) LimitReader() {}

func (Agent) Auth() agent.Auth {
	return agent.Auth{MethodID: "chat-gpt", NoBrowser: deviceMethod, Label: "Sign in with ChatGPT", Unset: dropped}
}

// Returned is codex-acp for a session that ran on the direct route.
func Returned() Agent { return Agent{sameCodex: true} }

func (a Agent) Launch(ctx context.Context, in agent.LaunchInput) (agent.Launch, error) {
	env, err := withSessionEnv(environ.Drop(in.Env, dropped...), in.SessionEnv)
	if err != nil {
		return agent.Launch{}, err
	}
	if in.Command == "" && len(in.SessionEnv) == 0 {
		return withNoSession(ctx, in)
	}
	if in.Command != "" {
		return agent.Launch{Connect: connectACP, Argv: []string{in.Command}, Env: env}, nil
	}
	l, err := install(ctx, agent.InstallInput{StateDir: in.StateDir, Env: env, Installing: in.Installing})
	if err != nil {
		return l, err
	}
	bin := codexBin(filepath.Join(in.StateDir, Dir))
	if a.sameCodex {
		prefix := filepath.Join(in.StateDir, directDir)
		if _, l.Env, err = npm.Setup(ctx, MinNode, prefix, directPackage, l.Env, in.Installing); err != nil {
			return agent.Launch{}, err
		}
		bin = codexBin(prefix)
		l.Env = append(environ.Drop(l.Env, pathEnv), pathEnv+"="+bin)
	}
	if in.Confined {
		l.Env, err = confine(ctx, bin, in, l.Env)
	}
	return l, err
}

func (Agent) Install(ctx context.Context, in agent.InstallInput) (agent.Launch, error) {
	in.Env = environ.Drop(in.Env, dropped...)
	return install(ctx, in)
}

func install(ctx context.Context, in agent.InstallInput) (agent.Launch, error) {
	argv, env, err := npm.Setup(ctx, MinNode, filepath.Join(in.StateDir, Dir), npmPackage, in.Env, in.Installing)
	return agent.Launch{Connect: connectACP, Argv: argv, Env: env}, err
}

func codexBin(prefix string) string {
	return filepath.Join(prefix, "node_modules", ".bin", ID)
}

func withSessionEnv(env []string, set map[string]string) ([]string, error) {
	if len(set) == 0 {
		return env, nil
	}
	env = environ.Drop(env, keys(set)...)
	for k, v := range set {
		env = append(env, k+"="+v)
	}
	return editConfig(env, func(config map[string]any) {
		policy, _ := config["shell_environment_policy"].(map[string]any)
		if policy == nil {
			policy = map[string]any{}
		}
		vars, _ := policy["set"].(map[string]any)
		if vars == nil {
			vars = map[string]any{}
		}
		for k, v := range set {
			vars[k] = v
		}
		policy["set"] = vars
		config["shell_environment_policy"] = policy
	})
}

func editConfig(env []string, edit func(map[string]any)) ([]string, error) {
	config := map[string]any{}
	for _, kv := range env {
		if raw, ok := strings.CutPrefix(kv, ConfigEnv+"="); ok {
			if err := json.Unmarshal([]byte(raw), &config); err != nil {
				return nil, fmt.Errorf("%s: %w", ConfigEnv, err)
			}
		}
	}
	if config == nil {
		config = map[string]any{}
	}
	edit(config)
	raw, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	return append(environ.Drop(env, ConfigEnv), ConfigEnv+"="+string(raw)), nil
}

func keys(m map[string]string) []string {
	return slices.Collect(maps.Keys(m))
}

func (Agent) Session(in agent.SessionInput) agent.SessionParams {
	var p agent.SessionParams
	if in.SystemText != "" {
		p.Start = acpconn.Start{SystemPrompt: acp.AppendSystemPrompt(in.SystemText)}
	}
	if in.GitCommonDir != "" {
		p.ExtraDirs = []string{in.GitCommonDir}
	}
	p.McpEnv = map[string]string{sessionEnv: in.RecordID}
	return p
}
