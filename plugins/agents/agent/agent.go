package agent

import (
	"cmp"
	"context"
	"strings"
	"unicode"

	"clubmate/plugins/agents/acp"
	"clubmate/plugins/internal/agentsapi"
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
	Confined   bool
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
	NoAdvisor       bool
	Restricted      bool
	NoAutoMemory    bool
	DisallowedTools []string
	Reads           []string
	Night           *Night
	Delegated       bool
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

type Discusser interface{ DiscussMode() string }

type ModeLabeler interface {
	ModeLabels() map[string]string
}

type Armed interface {
	Arms() []string
}

type Settled interface {
	Settled(kind string) string
}

type ToolNamer interface {
	ToolNames() ToolNames
}

type EnvKeeper interface {
	KeepEnv() []string
}

type EnvFile interface{ EnvFile() }

type ProfileShell interface{ ProfileShell() }

type Installer interface {
	Installed(stateDir string) bool
	Install(ctx context.Context, in InstallInput) (Launch, error)
}

type InstallInput struct {
	StateDir   string
	Env        []string
	Installing func(bool)
}

type Accounter interface {
	Account() string
}

type Sized interface {
	InstallSize() string
}

type ShortNamer interface {
	ModelShort(value, label string) string
}

const maxShort = 5

func ModelShort(a Agent, value, label string) string {
	if s, ok := a.(ShortNamer); ok {
		if short := s.ModelShort(value, label); short != "" {
			return short
		}
	}
	return shortName(cmp.Or(label, value))
}

func shortName(label string) string {
	var digits, letters []rune
	for _, word := range strings.FieldsFunc(strings.ToLower(label), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if unicode.IsDigit([]rune(word)[0]) && len(letters) == 0 {
			for _, r := range word {
				if unicode.IsDigit(r) {
					digits = append(digits, r)
				}
			}
			continue
		}
		if len(letters) == 0 {
			letters = []rune(word)
		}
	}
	if len(letters) == 0 {
		return string(digits[:min(len(digits), maxShort)])
	}
	out := append(digits, letters[:min(len(letters), 3)]...)
	return string(out[:min(len(out), maxShort)])
}

func Can(a Agent) agentsapi.Can {
	_, gates := a.(CallGates)
	_, slots := a.(Slots)
	_, advisor := a.(Advisor)
	_, context := a.(ContextReader)
	_, usage := a.(Usage)
	_, aside := a.(Asides)
	_, discuss := a.(Discusser)
	return agentsapi.Can{CallGates: gates, Slots: slots, Advisor: advisor, Context: context, Usage: usage, Aside: aside, Discuss: discuss, Finish: true}
}

func CommandEnv(id string) string {
	if id == first {
		return commandEnv
	}
	return commandEnv + "_" + strings.ToUpper(id)
}
