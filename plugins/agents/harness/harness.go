// Package harness is the port between the agents plugin and the programs that run a session: an adapter under agent/ turns one protocol into it.
package harness

import (
	"context"
	"encoding/json"
	"io"
	"time"
)

// Conn is one running agent process. A thread is the agent's own id of a session.
type Conn interface {
	// Init greets the process once, before any other call.
	Init(ctx context.Context) (Info, error)
	Open(ctx context.Context, in OpenInput) (Opened, error)
	// Prompt runs one turn and returns at its end.
	Prompt(ctx context.Context, thread string, p Prompt) (Ended, error)
	// Steer puts a prompt into the turn that runs.
	Steer(ctx context.Context, thread string, p Prompt) (SteerEnd, error)
	// Cancel stops the turn of a thread. The thread can be a subagent.
	Cancel(ctx context.Context, thread string) error
	Set(ctx context.Context, thread string, o Option) ([]ConfigOption, error)
	// Close lets go of a thread. With forget the agent also deletes its own copy.
	Close(ctx context.Context, thread string, forget bool) error
	Done() <-chan struct{}
}

// Events is what a running process tells and asks. Update, Withdrawn and Answered come in the order of the process; Permission and Ask wait for the answer, each in its own goroutine.
type Events interface {
	Update(thread string, u Update)
	Permission(ctx context.Context, thread string, r PermissionRequest) PermissionOutcome
	Ask(ctx context.Context, thread string, q Question) Answer
	// Withdrawn says that the agent waits no more for the answer to a request.
	Withdrawn(request string)
	// Answered says that a question with a link got its answer in the browser. The id is Question.ElicitationID.
	Answered(question string)
	// Quota may tell only a part: what is empty or missing has not changed.
	Quota(q []Quota)
}

// The interfaces below are what only some agents can do. A caller asks the Conn for them.

type Compacter interface {
	Compact(ctx context.Context, thread string) error
}

type SignIner interface {
	// SignIn returns when the user is signed in. The end of ctx takes the sign-in back. An agent that does not open the browser itself gives the step of the user to show.
	SignIn(ctx context.Context, method string, show func(SignInStep) error) error
}

// SignInStep is the page that the user opens. Code is empty, or what the user types there.
type SignInStep struct {
	URL  string
	Code string
}

type QuotaReader interface {
	// Quotas reads all quotas of the account that is signed in and runs no turn. An Error with CodeAuthRequired says that nobody is.
	Quotas(ctx context.Context) ([]Quota, error)
}

type AccountAsker interface {
	// HasAccount says if somebody is signed in, and runs no turn. It is true for an account with no name.
	HasAccount(ctx context.Context) (bool, error)
}

type PromptFinder interface {
	// HasPrompt reads from the disk if a thread has the prompt with Clubmate's id, and does not open the thread.
	HasPrompt(ctx context.Context, thread, prompt string) (bool, error)
}

type ModelLister interface {
	// Models returns the choices of model and effort in the form of a session's options.
	Models(ctx context.Context) ([]ConfigOption, error)
}

type HookChecker interface {
	// HookOff says why the agent does not run the hook of Clubmate before its tool calls. It is empty when the agent runs it.
	HookOff() string
}

type TextRunner interface {
	// Text makes one short text with no tools and no project. Nothing of it goes to a log or to the events of the process.
	Text(ctx context.Context, in TextInput) (string, error)
	// Warm gets ready for one Text with the same model, effort and system, so that it starts sooner. What nobody uses goes away by itself.
	Warm(ctx context.Context, in TextInput) error
}

// Stream is the pipes of a started process.
type Stream struct {
	In  io.Writer
	Out io.Reader
	// BadLine gets a line that is not of the protocol.
	BadLine func(line []byte)
}

// Connect starts to read the pipes of a process and gives its events to ev.
type Connect func(s Stream, ev Events) Conn

type Info struct {
	Caps Caps
	Auth []AuthMethod
}

// Caps is what this version of the agent can do.
type Caps struct {
	Resume    bool
	Fork      bool
	Steer     bool
	ExtraDirs bool
	Prompt    PromptCaps
}

type PromptCaps struct {
	Image           bool
	Audio           bool
	EmbeddedContext bool
}

const AuthTerminal = "terminal"

type AuthMethod struct {
	ID   string            `json:"id"`
	Name string            `json:"name"`
	Type string            `json:"type,omitempty"`
	Args []string          `json:"args,omitempty"`
	Env  map[string]string `json:"env,omitempty"`
}

type EnvVariable struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type McpServer struct {
	Name    string        `json:"name"`
	Command string        `json:"command"`
	Args    []string      `json:"args"`
	Env     []EnvVariable `json:"env"`
}

// OpenInput opens a new thread, or the thread Resume, or a branch of the thread Fork.
type OpenInput struct {
	Resume string
	Fork   string
	// Cursor, with Fork, ends the copy before that session cursor.
	Cursor string
	Cwd    string
	Dirs   []string
	// GitDirs are the git folder of the worktree and the one that all worktrees share. An agent with a sandbox of its own must let a session write there.
	GitDirs []string
	MCP     []McpServer
	// Start is agent.SessionParams.Start: what the adapter told itself.
	Start any
}

type Opened struct {
	SessionID     string         `json:"sessionId"`
	Modes         *ModeState     `json:"modes,omitempty"`
	ConfigOptions []ConfigOption `json:"configOptions,omitempty"`
	// Record is what the journal keeps. A replay reads the modes and the options from it.
	Record json.RawMessage `json:"-"`
}

type Prompt struct {
	// ID is Clubmate's id of the prompt. An agent that keeps it can say after a break if the prompt arrived.
	ID     string
	Blocks []ContentBlock
	// Answered is called when the agent ends the turn, before any later event.
	Answered func()
}

// TurnEnd is what the adapter knows about a prompt when Prompt returns.
type TurnEnd int

const (
	// TurnEnded: the agent ended the turn, also with an error.
	TurnEnded TurnEnd = iota
	// TurnNotSent: the prompt surely did not go out.
	TurnNotSent
	// TurnInterrupted: the prompt went out and the process went away in the turn.
	TurnInterrupted
	// TurnUnknown: nobody can say if the agent has the prompt.
	TurnUnknown
)

type Ended struct {
	End        TurnEnd
	StopReason string
	// Usage is nil when the agent did not count this turn.
	Usage *TurnUsage
}

// TurnUsage is the tokens of one turn. Input is without the cached ones.
type TurnUsage struct {
	Input      int `json:"input"`
	Output     int `json:"output"`
	CacheRead  int `json:"cacheRead"`
	CacheWrite int `json:"cacheWrite"`
}

// Cut says that the process went away before the agent ended the turn.
func (e Ended) Cut() bool { return e.End == TurnNotSent || e.End == TurnInterrupted }

// SteerEnd is what became of a prompt for a running turn.
type SteerEnd int

const (
	SteerSent SteerEnd = iota
	SteerRefused
	// SteerUnknown: a timeout or a closed connection says nothing about whether the agent has it.
	SteerUnknown
)

// Option sets one option of a thread, or its permission mode when Config is nil.
type Option struct {
	Config *ConfigOption
	Value  string
}

// Update is one event of a thread.
type Update struct {
	// Body is the event in the journal's format; UpdateHeader names its kind.
	Body json.RawMessage
	// Record is the UpdateRecord that the journal keeps.
	Record json.RawMessage
}

// NewUpdate makes the event of an adapter that builds the body itself.
func NewUpdate(thread string, body json.RawMessage) Update {
	raw, _ := json.Marshal(UpdateRecord{SessionID: thread, Update: body})
	return Update{Body: body, Record: raw}
}

// Quota is what one account has used, in the agent's own words. The plugin makes the ids and the labels.
type Quota struct {
	// Account is the agent's own id of the account. It never leaves the plugin.
	Account string
	// Email names the account to the owner of the computer, and to nobody else.
	Email string
	// Limit is the agent's own id of the limit. The limit that holds each model is empty or has the id of the agent.
	Limit   string
	Name    string
	Plan    string
	Windows []Window
}

type Window struct {
	Minutes int
	// Used is a percentage. It is nil when it is not known, which is not 0.
	Used     *int
	ResetsAt time.Time
	Status   string
}

type TextInput struct {
	Model  string
	Effort string
	System string
	Input  string
}
