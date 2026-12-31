package main

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"clubmate/internal/paths"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/agent/claude"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/environ"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/landgate"
)

const (
	agentClaude     = claude.ID
	agentQwen       = "qwen"
	probeTimeout    = 15 * time.Second
	mcpName         = "clubmate"
	agentSessionEnv = "CLUBMATE_AGENT_SESSION"
)

var commandEnv = agent.CommandEnv(agent.Default())

func dropQwenCaches(stateDir string) error {
	dir := filepath.Join(stateDir, "qwen-code")
	if info, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
		return nil
	} else if err != nil {
		return err
	}
	var errs []error
	for _, name := range []string{"gocache", "node_modules"} {
		path := filepath.Join(dir, name)
		switch info, err := os.Lstat(path); {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			errs = append(errs, err)
		case info.IsDir():
			errs = append(errs, os.RemoveAll(path))
		}
	}
	return errors.Join(errs...)
}

func agentOf(rec record) agent.Agent {
	return routed(agentByID(rec.Agent), rec.Route)
}

func agentByID(id string) agent.Agent {
	if ag, ok := agent.Get(cmp.Or(id, agentsapi.LegacyAgent)); ok {
		return ag
	}
	return agent.Gone(id)
}

func gone(rec record) bool {
	_, ok := agent.Get(cmp.Or(rec.Agent, agentsapi.LegacyAgent))
	return !ok
}

func goneText(rec record) string {
	return agent.GoneText(agentLabel(rec.Agent))
}

func launcherFor(ctx context.Context, stateDir string, ag agent.Agent, workspace, root string, sessionEnv map[string]string, drop []string, confined bool, installing func(bool)) (launch, error) {
	cmd := os.Getenv(agent.CommandEnv(ag.ID()))
	mcp := []harness.McpServer{}
	if cmd == "" {
		mcp = clubmateMCP(workspace)
	}
	l, err := ag.Launch(ctx, agent.LaunchInput{StateDir: stateDir, Workspace: workspace, Root: root, Command: cmd, MCP: len(mcp) > 0, Env: agentEnv(workspace, drop...), SessionEnv: sessionEnv, Confined: confined, CallHook: callHookOf(stateDir, ag, sessionEnv), Installing: installing})
	if err != nil {
		return launch{}, err
	}
	return launch{connect: l.Connect, argv: l.Argv, env: l.Env, mcp: mcp, registered: l.Registered}, nil
}

var droppedEnv = []string{"CREDENTIALS_DIRECTORY", contract.WorkspaceEnv, contract.MCPToolsEnv, "CLUBMATE_PLUGIN_ID", "CLUBMATE_PLUGIN_STATE_DIR", "CLUBMATE_PLUGIN_RUNTIME_DIR", "CLUBMATE_FLAVOR", "CLUBMATE_RESOURCES", contract.SecretsCallerEnv, contract.SecretsURLEnv}

func agentEnv(workspace string, drop ...string) []string {
	out := paths.StripDefaults(slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(droppedEnv, name) || slices.Contains(landgate.Inherited, name) || slices.Contains(drop, name)
	}))
	if dir, wrapped := os.LookupEnv(userZdotdirEnv); wrapped {
		out = environ.Drop(out, zdotdirEnv, userZdotdirEnv)
		if dir != "" {
			out = append(out, zdotdirEnv+"="+dir)
		}
	}
	if workspace != "" {
		out = append(out, contract.WorkspaceEnv+"="+workspace)
	}
	if tools := pluginsdk.ToolsDir(); tools != "" {
		out = appendTools(out, tools)
	}
	return out
}

func appendTools(env []string, tools string) []string {
	i := slices.IndexFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "PATH=") })
	if i < 0 {
		return append(env, "PATH="+tools)
	}
	parts := slices.DeleteFunc(strings.Split(strings.TrimPrefix(env[i], "PATH="), ":"), func(p string) bool { return p == "" || p == tools })
	env[i] = "PATH=" + strings.Join(append(parts, tools), ":")
	return env
}

func clubmateMCP(workspace string) []harness.McpServer {
	exe, err := os.Executable()
	if err != nil {
		return []harness.McpServer{}
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return []harness.McpServer{}
	}
	cli := filepath.Join(filepath.Dir(exe), "..", "..", "clubmate")
	if info, err := os.Stat(cli); err != nil || info.Mode().Perm()&0o111 == 0 {
		return []harness.McpServer{}
	}
	return []harness.McpServer{{Name: mcpName, Command: cli, Args: []string{"mcp"}, Env: append([]harness.EnvVariable{{Name: contract.WorkspaceEnv, Value: workspace}}, coreDirs()...)}}
}

func coreDirs() []harness.EnvVariable {
	var env []string
	for _, name := range []string{"CLUBMATE_STATE_DIR", "CLUBMATE_RUNTIME_DIR"} {
		if dir := os.Getenv(name); dir != "" {
			env = append(env, name+"="+dir)
		}
	}
	var out []harness.EnvVariable
	for _, kv := range paths.StripDefaults(env) {
		name, dir, _ := strings.Cut(kv, "=")
		out = append(out, harness.EnvVariable{Name: name, Value: dir})
	}
	return out
}

func sessionInput(stateDir string, ag agent.Agent, rec record, self selfParts, chrome, plain bool) agent.SessionInput {
	in := agent.SessionInput{RecordID: rec.ID, Worktree: rec.Worktree, Env: map[string]string{agentSessionEnv: rec.ID}, Chrome: chrome && runtime.GOOS == "darwin", Lean: rec.lean(), NoAdvisor: rec.lean(), Restricted: rec.restricted(), DisallowedTools: rec.DisallowedTools, Reads: cardReads(stateDir, rec), Delegated: rec.ParentSession != "" && !rec.isAside()}
	in.Night, in.Purpose = rec.confined(), purposeOf(rec)
	if rec.SystemPrompt != "" {
		in.SystemText = rec.SystemPrompt
		return in
	}
	in.Self = self
	text := openItemsText
	switch {
	case rec.isAside():
		text = asideSystemText
	case rec.quiet():
		text = ""
	case rec.Card != nil:
		text = strings.TrimSpace(askUserFor(askTool(ag)))
	case rec.ParentSession == "":
		text = askUserFor(askTool(ag)) + needsYouText + resultText + openItemsText
	}
	if !rec.isAside() {
		text += "\n\n" + languageRule
	}
	if plain {
		text += "\n\n" + plainRule
	}
	if self.Prompt != "" {
		text += "\n\n" + self.Prompt
	}
	in.SystemText = strings.TrimSpace(text)
	return in
}

// purposeOf finds the sessions that nobody watches: a gate reviewer, and a helper that a plugin starts with its own prompt or mode.
func purposeOf(rec record) agent.Purpose {
	switch {
	case rec.GateFor != nil:
		return agent.PurposeReview
	case rec.Night == "" && rec.restricted():
		return agent.PurposeVoice
	}
	return agent.PurposeWork
}

func cardReads(stateDir string, rec record) []string {
	if stateDir == "" || rec.Card == nil {
		return nil
	}
	factory := filepath.Join(filepath.Dir(stateDir), factoryPlugin)
	var out []string
	for _, card := range []string{rec.Card.ID, rec.Card.Root()} {
		if dir := factoryapi.DossierFolder(factory, rec.Workspace, card); card != "" && dir != "" {
			out = appendNew(out, dir)
		}
	}
	return out
}

func askTool(ag agent.Agent) string {
	if n, ok := ag.(agent.ToolNamer); ok {
		return n.ToolNames().Ask
	}
	return ""
}

func liveAgentsWithout(sessions []*session, has func(agentsapi.Can) bool) []string {
	var out []string
	for _, s := range sessions {
		rec := s.snapshot()
		if rec.closed() || has(agent.Can(agentOf(rec))) {
			continue
		}
		if label := agentLabel(rec.Agent); !slices.Contains(out, label) {
			out = append(out, label)
		}
	}
	slices.Sort(out)
	return out
}
