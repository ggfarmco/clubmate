package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"strings"
	"unicode"

	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/roles"
	"clubmate/plugins/agents/internal/turntimes"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/claudecli"
	"clubmate/plugins/internal/toolgate"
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
	// CallHook is the command of CallHook.CallHook for a session, or empty with no session.
	CallHook   string
	Installing func(bool)
}

type Launch struct {
	// Connect speaks the protocol of the program that Argv starts.
	Connect    harness.Connect
	Argv       []string
	Env        []string
	Registered bool
}

type Auth struct {
	Terminal bool
	MethodID string
	// NoBrowser is the method for a computer with no screen: the browser of the user cannot come back to it. Empty: MethodID.
	NoBrowser string
	Label     string
	Unset     []string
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
	Hooks           []HookPlugin
	Purpose         Purpose
}

// Purpose is what a session is for. An adapter with permission modes of its own picks the mode by it.
type Purpose string

const (
	PurposeWork   Purpose = ""
	PurposeReview Purpose = "review"
	PurposeVoice  Purpose = "voice"
)

// HookPlugin is a folder with hooks of Clubmate that the session loads.
type HookPlugin struct {
	Dir string
	ID  string
}

type SessionParams struct {
	// Start goes to the Conn as it is: the adapter made it for its own protocol.
	Start     any
	ExtraDirs []string
	// GitDirs are the git folder of the worktree and the one that all worktrees share.
	GitDirs []string
	McpEnv  map[string]string
}

type ToolNames struct {
	Ask string
}

type CallGates interface{ CallGates() }

// CallHook is an agent that runs one command of Clubmate before each tool call. The command decides alone, so a session needs no restart when its limits change.
type CallHook interface {
	// CallHook is the command: callpolicy.Command with the id of the agent, by which the hook program finds this adapter.
	// Bin is the hook program, and root has a policy folder for each session.
	CallHook(bin, root string) string
	// Uses names what a call does in the words of the rules. Cwd stands for a folder that the input does not name.
	Uses(tool string, input json.RawMessage, cwd string) []toolgate.Use
	// HeldCall is the row of a call that waits, for the journal. Its rawInput is good for Uses.
	HeldCall(id, tool string, input json.RawMessage, cwd string) json.RawMessage
}

type Slots interface{ Slots() }

// Marked is an agent with processes that do not have its Bin in the command line. The marker finds those that a crash left.
type Marked interface{ Marker() string }

type ContextReader interface{ ContextReader() }

type Usage interface{ Usage() }

// LimitReader is an agent whose Conn is a harness.QuotaReader, also in a process with no session.
type LimitReader interface{ LimitReader() }

// PromptKeeper is an agent whose Conn is a harness.PromptFinder, also in a process with no session. PromptLost says that an error means
// that the thread is gone, and its prompts with it.
type PromptKeeper interface{ PromptLost(err error) bool }

type BackgroundTasks interface{ BackgroundTasks() }

type SteerHold interface{ SteerHold() }

type Asides interface{ Asides() }

type Service interface{ Service() }

// VoiceModer names the mode of a session that carries out voice commands: nobody can answer it, so Clubmate refuses what is not allowed beforehand.
type VoiceModer interface{ VoiceMode() string }

// TextReady is a TextMaker that writes short texts with another program than its sessions.
type TextReady interface{ TextsReady(in TextParts) bool }

type Reviewer interface{ Reviewer() }

type Discusser interface{ DiscussMode() string }

// DayOnly is an agent that can ask before each change and still may not run at night.
type DayOnly interface {
	// NotAtNight says why, after the name of the agent.
	NotAtNight() string
}

type ModeLabeler interface {
	ModeLabels() map[string]string
}

// ModeLister names the modes of an agent that has not run here yet.
type ModeLister interface {
	ModeList() []agentsapi.Option
}

// Branded names the maker of the models, for the glyph of a session.
type Branded interface{ Brand() string }

// Timed tells how to read the times of the tool calls in the journal of an agent.
type Timed interface{ CallTimes() turntimes.Traits }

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
	// Provider is the company that gets the text of a session.
	Provider() string
}

// ModelNamer names a model that the catalog of the agent may not have.
type ModelNamer interface {
	ModelName(value string) string
}

type Sized interface {
	InstallSize() string
}

// TextMaker is an agent that writes short texts with no session.
type TextMaker interface {
	Texts(in TextParts) harness.TextRunner
}

// TextParts is what a TextMaker works with.
type TextParts struct {
	CLI *claudecli.Finder
	// Serve lends a process of the agent that belongs to no session. It never installs the agent.
	Serve func(ctx context.Context, do func(ctx context.Context, c harness.Conn) error) error
}

// RoleModeler names the model and the effort for a role whose model nobody picked. Empty is what a new session of the agent takes.
type RoleModeler interface {
	RoleModel(role roles.Role) (model, effort string)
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
	_, context := a.(ContextReader)
	_, usage := a.(Usage)
	f := FactsOf(a)
	return agentsapi.Can{CallGates: f.CallGates, Slots: f.Slots, Context: context, Usage: usage, Aside: f.Asides, Discuss: f.Discusses, Finish: true, Actions: refusals(f)}
}

func CommandEnv(id string) string {
	if id == first {
		return commandEnv
	}
	return commandEnv + "_" + strings.ToUpper(id)
}
