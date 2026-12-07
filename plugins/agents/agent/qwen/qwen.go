package qwen

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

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
	DefaultURL    = "http://127.0.0.1:8000/v1"
	DefaultModel  = "trymirai/Qwen4-35B-A3B-S"
	ContextWindow = 131072
	label         = "Qwen (local)"
	askTool       = "ask_user_question"
	sessionEnv    = "CLUBMATE_AGENT_SESSION"
	defaultsFile  = "system-defaults.json"
	localKey      = "local"
	probeTimeout  = 3 * time.Second
)

var npmPackage = npm.Package{Name: Package, Version: Version, Bin: Bin, Label: label}

type Agent struct{}

func New() Agent { return Agent{} }

func (Agent) ID() string                 { return ID }
func (Agent) Label() string              { return label }
func (Agent) Bin() string                { return Bin }
func (Agent) Scope() agent.Scope         { return agent.PerSession }
func (Agent) Auth() agent.Auth           { return agent.Auth{} }
func (Agent) ToolNames() agent.ToolNames { return agent.ToolNames{Ask: askTool} }
func (Agent) InstallSize() string        { return "about 270 MB" }

func (Agent) Installed(stateDir string) bool {
	return npm.Installed(filepath.Join(stateDir, Dir), npmPackage)
}

type ServerError struct {
	URL   string
	Model string
	Err   error
}

func (e ServerError) Error() string {
	return fmt.Sprintf("Qwen needs a local model server at %s (%v); start it with: mirai server --model %s", e.URL, e.Err, e.Model)
}

func (e ServerError) Unwrap() error { return e.Err }

func (Agent) Launch(ctx context.Context, in agent.LaunchInput) (agent.Launch, error) {
	url, model := endpoint(in.Env)
	env := agent.DropEnv(in.Env, openAIVars(in.Env)...)
	for k, v := range in.SessionEnv {
		env = append(agent.DropEnv(env, k), k+"="+v)
	}
	defaults, err := writeDefaults(filepath.Join(in.StateDir, Dir))
	if err != nil {
		return agent.Launch{}, err
	}
	env = append(agent.DropEnv(env, DefaultsEnv), DefaultsEnv+"="+defaults)
	if in.Command != "" {
		return agent.Launch{Argv: []string{in.Command}, Env: env}, nil
	}
	if err := probe(ctx, url); err != nil {
		return agent.Launch{}, ServerError{URL: url, Model: model, Err: err}
	}
	node, err := npm.Node(ctx, MinNode, label)
	if err != nil {
		return agent.Launch{}, err
	}
	env = npm.WithPathDir(env, filepath.Dir(node))
	ictx, cancel := context.WithTimeout(ctx, npm.InstallTimeout)
	defer cancel()
	script, err := npm.Install(ictx, filepath.Join(in.StateDir, Dir), npmPackage, env, in.Installing)
	if err != nil {
		return agent.Launch{}, err
	}
	return agent.Launch{Argv: append([]string{node, script}, Args(url, model)...), Env: env}, nil
}

func Args(url, model string) []string {
	return []string{"--acp", "--auth-type", "openai", "--openai-base-url", url, "--openai-api-key", localKey, "--model", model, "--approval-mode", "auto-edit"}
}

func endpoint(env []string) (string, string) {
	var url, model string
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		switch k {
		case BaseURLEnv:
			url = v
		case ModelEnv:
			model = v
		}
	}
	return strings.TrimSuffix(cmp.Or(url, DefaultURL), "/"), cmp.Or(model, DefaultModel)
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

func Defaults() map[string]any {
	return map[string]any{
		"model":     map[string]any{"generationConfig": map[string]any{"contextWindowSize": ContextWindow}},
		"context":   map[string]any{"fileName": []string{"QWEN.md", "AGENTS.md", "CLAUDE.md"}},
		"privacy":   map[string]any{"usageStatisticsEnabled": false},
		"telemetry": map[string]any{"enabled": false},
		"general":   map[string]any{"enableAutoUpdate": false},
	}
}

func writeDefaults(dir string) (string, error) {
	raw, err := json.Marshal(Defaults())
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, defaultsFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return "", err
	}
	return path, os.Rename(tmp, path)
}

func probe(ctx context.Context, url string) error {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/models", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET /models: %s", resp.Status)
	}
	return nil
}

func (Agent) Session(in agent.SessionInput) agent.SessionParams {
	return agent.SessionParams{McpEnv: map[string]string{sessionEnv: in.RecordID}}
}
