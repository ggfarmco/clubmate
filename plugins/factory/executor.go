package main

import (
	"context"
	"errors"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/factory/internal/dayretro"
	"clubmate/plugins/factory/internal/dossier"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
)

const (
	execStarted     = "started"
	execAsks        = "asks"
	execAnswered    = "answered"
	execQuiet       = "quiet"
	execAskGone     = "askGone"
	execLimit       = "limit"
	execLimitOver   = "limitOver"
	execEnded       = "ended"
	execLandWaits   = "landWaits"
	execLanded      = "landed"
	execLandRefused = "landRefused"
	execFailed      = "failed"
	execReady       = "ready"
	execNewsRead    = "newsRead"
	execDiff        = "diff"
	execDoc         = "doc"
	execIdle        = "idle"
	execSession     = "session"
	execResult      = "result"
	execAskAnswered = "askAnswered"
	execTalk        = "talk"
	execPerson      = "person"
	execPeople      = "people"
	execHanded      = "handed"

	whereLocal = "local"

	runtimeReady   = "ready"
	runtimeInstall = "install"
	runtimeHard    = "hard"
	runtimeSignIn  = "signIn"

	actionRevealSession = "revealSession"
	actionOpenSession   = "openSession"
	actionStepTimes     = "stepTimes"
	actionStepOpen      = "stepOpen"

	timesPage = "times:"
)

var (
	ErrNotReady      = errors.New("not ready")
	ErrResultRefused = errors.New("the result was refused")
)

type Executor interface {
	StartStep(ctx context.Context, s StepStart) (Run, error)
	Deliver(ctx context.Context, d Delivery) error
	Reopen(ctx context.Context, run string) error
	Answer(ctx context.Context, run, request string, reply Reply) error
	AskDoc(ctx context.Context, card, run, request string) (AskDocPage, error)
	AskPress(ctx context.Context, ev pluginsdk.UIEvent, card string, press AskPress) error
	AskEvent(ctx context.Context, ev pluginsdk.UIEvent, card, run, request, event string) (AskReply, error)
	AskWait(run string) *agentsapi.AskWait
	AnswerOf(ctx context.Context, ws, ref string) (agentsapi.Asked, error)
	Look(run string)
	TranscriptLink(run string) (Link, bool)
	OpenSession(ctx context.Context, run string, phone bool) (any, error)
	Agents(ctx context.Context, ws string) (agentpick.Catalog, error)
	OpenTimes(ctx context.Context, ws, session string, phone bool) (any, error)
	Branches(ctx context.Context, ws, repo string) (BranchList, error)
	OpenBase(ctx context.Context, ws, repo, base string) (Place, error)
	// MakeBase makes the shared branch of an epic and opens it in a folder of its own. A branch that is there is taken, so a second call makes no other.
	MakeBase(ctx context.Context, b EpicBase) error
	// Merged tells whether the branch of the card has all of the other branch. An error is no answer.
	Merged(ctx context.Context, ws, card, branch string) (bool, error)
	Diff(ctx context.Context, card, base string) (DiffStat, error)
	ReadDiff(ctx context.Context, card, base string) (DiffStat, error)
	FileDiff(ctx context.Context, card string, d DiffStat, f dossier.FileRow) (DiffStat, error)
	Changed(ctx context.Context, card, base string) (tip string, files []string, err error)
	ReviewBases(ctx context.Context, card, base string, commits []string) (ReviewBases, error)
	PutResult(ctx context.Context, run string, words ResultWords) error
	Result(ctx context.Context, run string) (StepResult, error)
	// Capacity tells whether a run of the model can start on the runtime. An empty model is the default one of the runtime.
	Capacity(runtime, model string) CapacityState
	Runtimes(ctx context.Context, ws, repo string) []RuntimeInfo
	RuntimesNow(ws, repo string) ([]RuntimeInfo, bool)
	Land(ctx context.Context, run, into, more string) error
	AskPR(ctx context.Context, run, text string) error
	Asked(run string) bool
	Access(ctx context.Context, at PRPlace) (PRAccess, error)
	OpenPR(ctx context.Context, o PROpen) (PROpened, error)
	ReadPR(ctx context.Context, at PRPlace, p PullRequest) (forgePR, error)
	Unpushed(ctx context.Context, at PRPlace, base string) (int, error)
	Undo(ctx context.Context, at PRPlace, p PullRequest) (Undo, error)
	CommitFiles(ctx context.Context, at PRPlace, span dossier.Span) (dossier.FileList, error)
	DropBranch(ctx context.Context, at PRPlace, p PullRequest) (*LeftWork, error)
	Stop(ctx context.Context, run string) error
	RemoveWorktree(ctx context.Context, card string) error
	CloseDone(ctx context.Context, run string) (bool, error)
	CardSession(card string) (CardSession, bool)
	RunsOf(card string) []string
	Turn(run string) int
	TurnOver(ctx context.Context, run string) (bool, error)
	Tell(ctx context.Context, run string)
	Findings(ctx context.Context, ws string, runs []string) ([]dayretro.Finding, error)
	Events() <-chan ExecEvent
	RunOf(session string) (string, bool)
	RunFor(ctx context.Context, ws, session string) (string, bool, error)
	Works(session, card string) bool
	// RunsOn tells in which session the run goes on now.
	RunsOn(run string) (runsOn, bool)
	// HandsOver tells whether the session of the run gives its work to the next one now.
	HandsOver(ctx context.Context, run string) (bool, error)
	Talk(run string) (TalkNow, bool)
	SetTalk(ctx context.Context, run string, d agentsapi.CardDiscussion) error
	LiveLine(run string) string
	Adopt(ctx context.Context, ws, session, runtime string) (string, error)
	AskUser(ctx context.Context, ws string, ask agentsapi.PluginAskArgs) (agentsapi.PluginAskReply, error)
	ForgetAsk(ctx context.Context, ws, session, request string) error
	AskPerson(ctx context.Context, ws string, ask agentsapi.AskPerson) (agentsapi.Question, error)
	WithdrawQuestion(ctx context.Context, ws string, ref agentsapi.QuestionRef) (agentsapi.Question, error)
	Rests(run string) bool
	Prompt(ctx context.Context, ws, session, text string) error
	SetNeeds(ctx context.Context, ws string, needs []Need) error
	SetStops(ctx context.Context, ws string, stops []agentsapi.CardStop) error
	SetNews(ctx context.Context, ws string, news News) ([]agentsapi.NewsRead, error)
}

type ReviewBases struct {
	Whole    string
	Order    []string
	Parents  map[string]string
	Carried  string
	After    bool
	FromBase bool
	Outside  int
}

type CardRef = agentsapi.Card

type Page struct {
	Path string `json:"path"`
	Text string `json:"text"`
}

type BranchList struct {
	Local  []string
	Origin []string
}

type Place struct {
	Branch string
	Path   string
	Docs   string
	Change Change
}

type Change struct {
	Branch string
	Path   string
}

type StepStart struct {
	Workspace string
	Card      string
	Title     string
	Ref       CardRef
	Step      string
	Kind      string
	Size      string
	Model     string
	Effort    string
	Prompt    string
	Branch    string
	Base      string
	Remote    string
	Repo      string
	Worktree  string
	Knowledge []Page
	Run       string
	Runtime   string
	Handoff   string
	Talk      *agentsapi.CardDiscussion
}

type TalkNow struct {
	Session string
	State   string
	Since   time.Time
	Started bool
	Ended   bool
}

// Delivery is one message to a run. Key is the same for each try, so an agent that got it does not get it again.
type Delivery struct {
	Key  string
	Card string
	Run  string
	Text string
	Wake bool
}

type ExecEvent struct {
	Kind      string
	Workspace string
	Card      string
	Run       string
	// Session is the session that a limit or a failure is about. A run that was handed off goes on in another one.
	Session   string
	Request   string
	Text      string
	Commit    string
	At        time.Time
	Until     *time.Time
	Limit     *agentsapi.Limit
	Form      *Question
	Doc       *agentsapi.AskWait
	Turn      int
	Ref       string
	Questions []agentsapi.Question
}

type Run struct {
	ID    string `json:"id"`
	Where string `json:"where"`
}

type CardSession struct {
	Run     string
	Session string
	Status  string
	Needs   bool
	Kind    string
	Text    string
	Subject string
	Since   time.Time
	More    int
	Failure string
	Limit   time.Time
}

type Link struct {
	Session string
	Mac     sdui.Action
	Phone   sdui.Action
}

type DiffStat struct {
	ResolvedBase string `json:"resolvedBase,omitempty"`
	Truncated    bool   `json:"truncated,omitempty"`
	Tip          string `json:"tip"`
	Files        int    `json:"files"`
	Added        int    `json:"added"`
	Removed      int    `json:"removed"`
	Patch        string `json:"patch"`

	List dossier.FileList `json:"-"`

	base   string
	failed bool
}

type ResultWords struct {
	Changed string       `json:"changed,omitempty"`
	Check   []string     `json:"check,omitempty"`
	NotDone []string     `json:"notDone,omitempty"`
	Shots   []ResultShot `json:"shots,omitempty"`
}

// StepResult is the result that the last code step left: the words and the nodes of its screenshots.
type StepResult struct {
	Changed        string
	Check, NotDone []string
	Shots          []sdui.Node
}

type ResultShot struct {
	Label  string `json:"label,omitempty"`
	Before string `json:"before,omitempty"`
	After  string `json:"after"`
}

type CapacityState struct {
	Free       bool
	LimitUntil *time.Time
	Limit      *agentsapi.Limit
}

type RuntimeInfo struct {
	Name    string   `json:"name"`
	Models  []string `json:"models"`
	Efforts []string `json:"efforts,omitempty"`
	Default string   `json:"default"`
	Usable  bool     `json:"usable"`
	State   string   `json:"state,omitempty"`
	Why     string   `json:"why,omitempty"`
	// First is the agent of a job that names none.
	First bool `json:"-"`
	// Refused says why the agent can't do an action (Can.Actions of the catalog).
	Refused map[string]agentsapi.Refusal `json:"-"`
}

type Need struct {
	ID string
	// To is the id of the person whom it waits for; empty is the owner.
	To    string
	Title string
	Label string
	Text  string
	Since time.Time
	Run   string
	Card  CardRef

	Request string
	Kind    string
	Waits   string
	Wait    string
	Doc     string
	Held    bool

	Answered time.Time
	Reply    string

	Page       string
	Question   string
	Deadline   *time.Time
	DeadlineBy string

	Talk *agentsapi.NeedTalk
	// Closing: a step asks to close the card.
	Closing bool
}
