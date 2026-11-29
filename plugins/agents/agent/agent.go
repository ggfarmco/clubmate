package agent

import (
	"context"
	"slices"
	"strings"

	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/api"
)

const commandEnv = "CLUBMATE_AGENTS_COMMAND"

type Scope int

const (
	PerWorktree Scope = iota
	PerSession
)

type Agent interface {
	ID() string
	Label() string
	Bin() string
	Scope() Scope
	Launch(ctx context.Context, in LaunchInput) (Launch, error)
	Auth() Auth
	Session(in SessionInput) SessionParams
}

type LaunchInput struct {
	StateDir   string
	Workspace  string
	Root       string
	Command    string
	MCP        bool
	Env        []string
	SessionEnv map[string]string
	Installing func(bool)
}

type Launch struct {
	Argv       []string
	Env        []string
	Registered bool
}

type Auth struct {
	Terminal bool
	MethodID string
	Label    string
	Unset    []string
}

type SelfParts struct {
	Prompt    string
	PluginDir string
}

type Night struct {
	Tools    []string
	MaxTurns int
	Allow    []string
}

type SessionInput struct {
	RecordID        string
	Worktree        string
	SystemText      string
	Advisor         string
	HookDir         string
	GitCommonDir    string
	Env             map[string]string
	Self            SelfParts
	Chrome          bool
	Lean            bool
	Restricted      bool
	DisallowedTools []string
	Night           *Night
}

type SessionParams struct {
	Meta         *acp.SessionMeta
	SystemPrompt *acp.SystemPrompt
	ExtraDirs    []string
	McpEnv       map[string]string
}

type ToolNames struct {
	Ask string
}

type CallGates interface{ CallGates() }

type Slots interface{ Slots() }

type Advisor interface{ Advisor() }

type ContextReader interface{ ContextReader() }

type Usage interface{ Usage() }

type BackgroundTasks interface{ BackgroundTasks() }

type SteerHold interface{ SteerHold() }

type Asides interface{ Asides() }

type Service interface{ Service() }

type Reviewer interface{ Reviewer() }

type ModeLabeler interface {
	ModeLabels() map[string]string
}

type Armed interface {
	Arms() []string
}

type ToolNamer interface {
	ToolNames() ToolNames
}

func Can(a Agent) api.Can {
	_, gates := a.(CallGates)
	_, slots := a.(Slots)
	_, advisor := a.(Advisor)
	_, context := a.(ContextReader)
	_, usage := a.(Usage)
	_, aside := a.(Asides)
	return api.Can{CallGates: gates, Slots: slots, Advisor: advisor, Context: context, Usage: usage, Aside: aside, Finish: true}
}

func DropEnv(env []string, names ...string) []string {
	return slices.DeleteFunc(env, func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(names, name)
	})
}

func CommandEnv(id string) string {
	if id == first {
		return commandEnv
	}
	return commandEnv + "_" + strings.ToUpper(id)
}
