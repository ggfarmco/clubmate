package agentsapi

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/id"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/backlogapi"
)

const (
	IDPrefix = "agt"

	TopicTurn     = "agents.turn"
	TopicChanged  = "agents.changed"
	TopicReady    = "agents.ready"
	TopicUsage    = "agents.usage"
	TopicProgress = "agents.progress"
	TopicLanded   = "agents.landed"

	TopicSuccessor = "agents.successor"

	TopicSessionStarted = "agents.session.started"

	TopicSetup = "agents.setup.changed"
	// TopicRoles says that agents.roles gives something else now.
	TopicRoles = "agents.roles.changed"

	ModelsForJob = "job"

	ClaudeSignIn = "signIn"
	ClaudeOther  = "other"

	ChangeCreated  = "created"
	ChangeStatus   = "status"
	ChangeDeleted  = "deleted"
	ChangeResolved = "resolved"
	ChangeReview   = "review"
	ChangeUsage    = "usage"
	ChangeLinks    = "links"
	ChangeBelow    = "below"
	ChangeTitle    = "title"
	ChangeAway     = "away"
	ChangeNeeds    = "needs"
	ChangeTalk     = "talk"

	RequestPermission = "permission"
	RequestGate       = "gate"
	RequestEnd        = "end"

	StatusClosed = "closed"

	// LegacyAgent is the agent of a stored record that names none. A new record always names its agent.
	LegacyAgent = "claude"
)

type SetupClaude struct {
	CLI     []string `json:"cli,omitempty"`
	Blocked string   `json:"blocked,omitempty"`
}

type Session struct {
	ID            string `json:"id"`
	Workspace     string `json:"workspace"`
	Worktree      string `json:"worktree"`
	Title         string `json:"title"`
	ParentSession string `json:"parentSession"`
	HandoffFrom   string `json:"handoffFrom"`
	HandoffTo     string `json:"handoffTo,omitempty"`
	Handing       string `json:"handing,omitempty"`
	Status        string `json:"status"`
	Reminding     bool   `json:"reminding,omitempty"`
	Mode          string `json:"mode"`
	CronJob       string `json:"cronJob,omitempty"`
	Trigger       string `json:"trigger,omitempty"`
	Card          *Card  `json:"card,omitempty"`
	WorkCard      *Card  `json:"workCard,omitempty"`

	LimitWait  *LimitWait  `json:"limitWait,omitempty"`
	Discussion *Discussion `json:"discussion,omitempty"`

	CardDiscussion *CardDiscussion `json:"cardDiscussion,omitempty"`

	Agent           string      `json:"agent,omitempty"`
	StartModel      string      `json:"startModel,omitempty"`
	StartEffort     string      `json:"startEffort,omitempty"`
	Kind            string      `json:"kind,omitempty"`
	Run             *Run        `json:"run,omitempty"`
	Turns           int         `json:"turns,omitempty"`
	CreatedAt       time.Time   `json:"createdAt,omitzero"`
	UpdatedAt       time.Time   `json:"updatedAt,omitzero"`
	CardShown       bool        `json:"cardShown,omitempty"`
	Active          bool        `json:"active,omitempty"`
	Service         bool        `json:"service,omitempty"`
	Asks            bool        `json:"asks,omitempty"`
	Question        string      `json:"question,omitempty"`
	NeedsYou        bool        `json:"needsYou,omitempty"`
	NeedsYouSince   *time.Time  `json:"needsYouSince,omitempty"`
	NotifyEffective string      `json:"notifyEffective,omitempty"`
	Pending         []string    `json:"pending,omitempty"`
	PendingSummary  *Pending    `json:"pendingSummary,omitempty"`
	AskWait         *AskWait    `json:"askWait,omitempty"`
	AskedPeople     []PersonAsk `json:"askedPeople,omitempty"`
	Failure         *Failure    `json:"failure,omitempty"`
	LandQueue       *QueuePlace `json:"landQueue,omitempty"`
	Landing         *Landing    `json:"landing,omitempty"`
}

type Pending struct {
	Kind    string    `json:"kind"`
	Text    string    `json:"text"`
	Subject string    `json:"subject,omitempty"`
	At      time.Time `json:"at,omitzero"`
}

type CloseArgs struct {
	Session string `json:"session"`
	IfDone  bool   `json:"ifDone,omitempty"`
}

type CloseReply struct {
	Closed bool `json:"closed"`
}

const (
	AskWaitWriting = "writing"
	AskWaitWaits   = "waits"
	AskWaitHeld    = "held"
	AskWaitWhy     = "why"
	AskWaitNone    = "none"
)

type AskWait struct {
	State       string       `json:"state"`
	Request     string       `json:"request"`
	Title       string       `json:"title,omitempty"`
	Questions   int          `json:"questions"`
	Answered    int          `json:"answered"`
	Carried     int          `json:"carried,omitempty"`
	Comments    int          `json:"comments,omitempty"`
	Since       time.Time    `json:"since"`
	HoldUntil   time.Time    `json:"holdUntil,omitzero"`
	HoldMs      int64        `json:"holdMs,omitempty"`
	Notice      string       `json:"notice,omitempty"`
	NoticeUntil time.Time    `json:"noticeUntil,omitzero"`
	Words       AskWaitWords `json:"words"`
}

type AskWaitWords struct {
	Open       string `json:"open,omitempty"`
	Missing    string `json:"missing,omitempty"`
	AskAgain   string `json:"askAgain,omitempty"`
	AnswerHere string `json:"answerHere,omitempty"`
	Saved      string `json:"saved,omitempty"`
	Line       string `json:"line,omitempty"`
}

type Failure struct {
	Badge string `json:"badge"`
	Line  string `json:"line"`
}

type QueuePlace struct {
	State string `json:"state"`
	Why   string `json:"why"`
}

type Landing struct {
	Verdict string `json:"verdict"`
	Asking  bool   `json:"asking"`
}

type Discussion struct {
	Task    int              `json:"task"`
	Title   string           `json:"title,omitempty"`
	Updated time.Time        `json:"updated,omitzero"`
	Ways    []backlogapi.Way `json:"ways,omitempty"`
}

type LimitWait struct {
	At    time.Time `json:"at"`
	Reset time.Time `json:"reset,omitzero"`
	Name  string    `json:"name,omitempty"`
	Since time.Time `json:"since,omitzero"`
	LimitOf
}

type Card struct {
	Board      string `json:"board"`
	BoardTitle string `json:"boardTitle,omitempty"`
	ID         string `json:"id"`
	Number     int    `json:"number,omitempty"`
	Part       int    `json:"part,omitempty"`
	Title      string `json:"title,omitempty"`
	Role       string `json:"role,omitempty"`
	Step       string `json:"step,omitempty"`
	StepTitle  string `json:"stepTitle,omitempty"`
	Expert     bool   `json:"expert,omitempty"`
	Quiet      bool   `json:"quiet,omitempty"`
}

func (c Card) Ref() string {
	switch {
	case c.Number == 0:
		return ""
	case c.Part > 0:
		return fmt.Sprintf("#%d.%d", c.Number, c.Part)
	}
	return "#" + strconv.Itoa(c.Number)
}

func PartID(card string, n int) string {
	return card + "." + strconv.Itoa(n)
}

func (c Card) Root() string {
	parent, ok := strings.CutSuffix(c.ID, PartID("", c.Part))
	if c.Part <= 0 || !ok {
		return c.ID
	}
	return parent
}

func (c Card) WorksOn(card string) bool {
	return c.ID == card || c.Part > 0 && c.ID == PartID(card, c.Part)
}

type NeedEntry struct {
	ID string `json:"id"`
	// To is the person whom the entry waits for; empty means the owner. One id may wait for several people.
	To       string    `json:"to,omitempty"`
	Title    string    `json:"title"`
	Label    string    `json:"label,omitempty"`
	Text     string    `json:"text"`
	Since    time.Time `json:"since"`
	Session  string    `json:"session,omitempty"`
	Request  string    `json:"request,omitempty"`
	Card     *Card     `json:"card,omitempty"`
	Settings string    `json:"settings,omitempty"`

	Kind           string `json:"kind,omitempty"`
	FactoryRequest string `json:"factoryRequest,omitempty"`
	Wait           string `json:"wait,omitempty"`

	Answered time.Time `json:"answered,omitzero"`
	Reply    string    `json:"reply,omitempty"`

	Doc  string `json:"doc,omitempty"`
	Held bool   `json:"held,omitempty"`

	Page       string     `json:"page,omitempty"`
	Question   string     `json:"question,omitempty"`
	Deadline   *time.Time `json:"deadline,omitempty"`
	DeadlineBy string     `json:"deadlineBy,omitempty"`

	Talk *NeedTalk `json:"talk,omitempty"`
	// Closing: a step of the card asks to close it. Kind stays DecideYours.
	Closing bool `json:"closing,omitempty"`
}

const (
	DecideGate      = "gate"
	DecideGivenBack = "givenBack"
	DecideCap       = "cap"
	DecideQuestion  = "question"
	DecideYours     = "yours"
)

func CardNeedKey(request string) string {
	return "card/" + request
}

// NeedKey is the key of an entry that a plugin lists: needsKey of its waiting row.
func NeedKey(home string, e NeedEntry) string {
	if home == HomeFactory && e.FactoryRequest != "" {
		switch e.Kind {
		case DecideGate, DecideGivenBack, DecideQuestion:
			return CardNeedKey(e.FactoryRequest)
		case DecideCap:
			return "cap/" + e.ID + "/" + e.FactoryRequest
		}
	}
	return "entry/" + home + "/" + e.ID
}

// Answered is the reply of a press that answered a waiting thing. The iPhone and the iPad open the next one on it.
func Answered(key, word string) map[string]any {
	said := map[string]string{"key": key}
	if word != "" {
		said["word"] = word
	}
	return map[string]any{"answered": said}
}

type Decision struct {
	Kind        string         `json:"kind"`
	Epic        *sdui.EpicLink `json:"epic,omitempty"`
	Decided     bool           `json:"decided,omitempty"`
	Verdict     string         `json:"verdict,omitempty"`
	DecidedBy   string         `json:"decidedBy,omitempty"`
	Who         string         `json:"who,omitempty"`
	Step        string         `json:"step,omitempty"`
	Next        string         `json:"next,omitempty"`
	Into        string         `json:"into,omitempty"`
	End         *DecisionEnd   `json:"end,omitempty"`
	Rounds      int            `json:"rounds,omitempty"`
	Timed       bool           `json:"timed,omitempty"`
	Why         string         `json:"why,omitempty"`
	Note        string         `json:"note,omitempty"`
	Docs        []DecisionDoc  `json:"docs,omitempty"`
	Waits       []DecisionCard `json:"waits,omitempty"`
	Review      bool           `json:"review,omitempty"`
	Diff        string         `json:"diff,omitempty"`
	DiffPending bool           `json:"diffPending,omitempty"`
	SummaryBy   string         `json:"summaryBy,omitempty"`
	Summary     string         `json:"summary,omitempty"`
	BackSteps   []DecisionStep `json:"backSteps,omitempty"`
	Earlier     []DecisionStep `json:"earlier,omitempty"`
	Choices     []string       `json:"choices,omitempty"`
	Paused      bool           `json:"paused,omitempty"`
	Talk        []DecisionTalk `json:"talk,omitempty"`
	Ask         DecisionAsk    `json:"ask,omitzero"`
	AskRuns     []DecisionRun  `json:"askRuns,omitempty"`
	Reviews     *ReviewList    `json:"reviews,omitempty"`

	Discuss *DecisionDiscuss `json:"discuss,omitempty"`
}

const LabelHideReviews = "Hide list"

type ReviewList struct {
	Rows    []ReviewRow `json:"rows"`
	Outside string      `json:"outside,omitempty"`
	Foot    string      `json:"foot,omitempty"`
}

type ReviewRow struct {
	View   string `json:"view"`
	Name   string `json:"name"`
	Detail string `json:"detail,omitempty"`
	Icon   string `json:"icon"`
	Picked bool   `json:"picked,omitempty"`
}

type DecisionAsk struct {
	Line string        `json:"line"`
	Hint string        `json:"hint,omitempty"`
	Pick []DecisionRun `json:"pick,omitempty"`
	// Mentions is the list that @ opens in the field.
	Mentions []sdui.Mention `json:"mentions,omitempty"`
}

type DecisionTalk struct {
	At    time.Time `json:"at"`
	By    string    `json:"by"`
	Text  string    `json:"text"`
	Back  bool      `json:"back,omitempty"`
	Post  string    `json:"post,omitempty"`
	Line  string    `json:"line,omitempty"`
	Tone  string    `json:"tone,omitempty"`
	Ask   bool      `json:"ask,omitempty"`
	Again string    `json:"again,omitempty"`
}

type DecisionRun struct {
	Run  string `json:"run"`
	Name string `json:"name"`
	Note string `json:"note,omitempty"`
}

type DecisionEnd struct {
	Shown   string         `json:"shown"`
	Heading string         `json:"heading,omitempty"`
	Approve string         `json:"approve,omitempty"`
	Lines   []DecisionLine `json:"lines,omitempty"`
	Reading bool           `json:"reading,omitempty"`
}

type DecisionLine struct {
	Text string `json:"text"`
	Tone string `json:"tone,omitempty"`
}

type DecisionDoc struct {
	Path  string `json:"path"`
	Title string `json:"title"`
	Rel   string `json:"rel,omitempty"`
}

type DecisionCard struct {
	Card  string `json:"card"`
	Title string `json:"title"`
	Text  string `json:"text"`
	Icon  string `json:"icon"`
}

type DecisionStep struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Worker string `json:"worker,omitempty"`
	Route  string `json:"route,omitempty"`
	Rounds string `json:"rounds,omitempty"`
}

type NeedsSet struct {
	Workspace string      `json:"workspace"`
	Home      string      `json:"home"`
	Entries   []NeedEntry `json:"entries"`
}

const (
	NewsBroken   = "broken"
	NewsDecided  = "decided"
	NewsLanded   = "landed"
	NewsFinished = "finished"

	HomeFactory = "factory"
	HomeCron    = "cron"
)

type AwayAct struct {
	Card string `json:"card,omitempty"`
	Act  string `json:"act"`
	Rev  string `json:"rev,omitempty"`
}

type NewsAct struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Icon    string `json:"icon,omitempty"`
	Caption string `json:"caption,omitempty"`
	Hint    string `json:"hint,omitempty"`
	Key     string `json:"key,omitempty"`
	Confirm string `json:"confirm,omitempty"`
}

type NewsEntry struct {
	ID     string    `json:"id"`
	Rev    string    `json:"rev"`
	Group  string    `json:"group"`
	Number int       `json:"number,omitempty"`
	Title  string    `json:"title"`
	Text   string    `json:"text,omitempty"`
	At     time.Time `json:"at"`
	Commit string    `json:"commit,omitempty"`
	Acts   []NewsAct `json:"acts,omitempty"`
}

type NewsSet struct {
	Workspace string      `json:"workspace"`
	Home      string      `json:"home"`
	Entries   []NewsEntry `json:"entries"`
	Notes     []string    `json:"notes,omitempty"`
	Stuck     int         `json:"stuck,omitempty"`
	StuckPage string      `json:"stuckPage,omitempty"`
}

type NewsRead struct {
	ID  string `json:"id"`
	Rev string `json:"rev"`
}

type NewsSetResult struct {
	Read []NewsRead `json:"read"`
}

type Landed struct {
	Workspace string `json:"workspace"`
	Session   string `json:"session"`
	Worktree  string `json:"worktree"`
	Into      string `json:"into"`
	Commit    string `json:"commit"`
	Card      *Card  `json:"card,omitempty"`
}

const (
	SpendChild   = "child"
	SpendGate    = "gate"
	SpendHandoff = "handoff"
)

type SpendPiece struct {
	From time.Time `json:"from"`
	At   time.Time `json:"at"`
	USD  float64   `json:"usd"`
}

type SpendWeek struct {
	From     int64   `json:"from"`
	To       int64   `json:"to"`
	ResetsAt int64   `json:"resetsAt"`
	Rate     float64 `json:"rate"`
	Used     float64 `json:"used,omitempty"`
	Open     bool    `json:"open,omitempty"`
}

type SpendSession struct {
	Session   string       `json:"session"`
	Card      string       `json:"card"`
	Step      string       `json:"step,omitempty"`
	Parent    string       `json:"parent,omitempty"`
	Under     string       `json:"under,omitempty"`
	Agent     string       `json:"agent"`
	Reports   bool         `json:"reports"`
	Build     string       `json:"build,omitempty"`
	CreatedAt time.Time    `json:"createdAt"`
	Closed    bool         `json:"closed,omitempty"`
	Rev       int64        `json:"rev"`
	Same      bool         `json:"same,omitempty"`
	Missing   bool         `json:"missing,omitempty"`
	Open      time.Time    `json:"open,omitzero"`
	Pieces    []SpendPiece `json:"pieces,omitempty"`
}

type SpendHave struct {
	Session string `json:"session"`
	Rev     int64  `json:"rev"`
}

type SpendArgs struct {
	Have []SpendHave `json:"have,omitempty"`
}

type Spend struct {
	Sessions []SpendSession `json:"sessions"`
	Weeks    []SpendWeek    `json:"weeks,omitempty"`
}

type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Short string `json:"short,omitempty"`
}

type Can struct {
	CallGates bool `json:"callGates"`
	Slots     bool `json:"slots"`
	Context   bool `json:"context"`
	Usage     bool `json:"usage"`
	Aside     bool `json:"aside"`
	Discuss   bool `json:"discuss,omitempty"`
	Finish    bool `json:"finish"`
	// Actions says why the session may not do an action. An action that is missing here is allowed.
	Actions map[string]Refusal `json:"actions,omitempty"`
}

// The keys of Can.Actions.
const (
	ActionHandoff   = "handoff"
	ActionReview    = "review"
	ActionAside     = "aside"
	ActionDiscuss   = "discuss"
	ActionNight     = "night"
	ActionCallGates = "callGates"
	ActionSlots     = "slots"
	ActionVoice     = "voice"
)

// Refusal is why an action is not possible. A client shows Text and decides nothing by it.
type Refusal struct {
	Code string `json:"code"`
	Text string `json:"text"`
}

type Run struct {
	ID     string     `json:"id"`
	Title  string     `json:"title"`
	Number int        `json:"number,omitempty"`
	After  []RunAfter `json:"after,omitempty"`
	Next   []string   `json:"next,omitempty"`

	CronJob string `json:"cronJob,omitempty"`
}

type RunNeed struct {
	Run     string    `json:"run"`
	Title   string    `json:"title"`
	Number  int       `json:"number,omitempty"`
	Kind    string    `json:"kind"`
	Request string    `json:"request"`
	Node    string    `json:"node"`
	Role    string    `json:"role,omitempty"`
	Edge    int       `json:"edge,omitempty"`
	Text    string    `json:"text"`
	Command string    `json:"command,omitempty"`
	Since   time.Time `json:"since"`
	Move    int       `json:"move,omitempty"`
	Rule    string    `json:"rule,omitempty"`
	Scope   string    `json:"scope,omitempty"`
}

type RunRow struct {
	ID       string   `json:"id"`
	Graph    string   `json:"graph"`
	Title    string   `json:"title"`
	Number   int      `json:"number,omitempty"`
	Worktree string   `json:"worktree,omitempty"`
	State    string   `json:"state"`
	Detail   string   `json:"detail"`
	NeedsYou bool     `json:"needsYou,omitempty"`
	Request  string   `json:"request,omitempty"`
	Pointer  string   `json:"pointer,omitempty"`
	Sessions []string `json:"sessions"`
	Home     string   `json:"home"`
	Group    string   `json:"group"`
	Status   string   `json:"status"`
	Numbered bool     `json:"numbered,omitempty"`

	ListGroupKey   string `json:"listGroupKey,omitempty"`
	ListGroupLabel string `json:"listGroupLabel,omitempty"`
	Needs          int    `json:"needs,omitempty"`
	Words          string `json:"words,omitempty"`
}

type ListGroup struct {
	Key   string `json:"key"`
	Fold  string `json:"fold"`
	Needs int    `json:"needs,omitempty"`
	Words string `json:"words,omitempty"`
}

type ClosedGroup struct {
	Key   string      `json:"key"`
	Kind  string      `json:"kind"`
	Label string      `json:"label"`
	Count int         `json:"count"`
	Rows  []ClosedRow `json:"rows,omitempty"`
	Runs  []string    `json:"runs,omitempty"`
	Needs int         `json:"needs,omitempty"`
	Words string      `json:"words,omitempty"`
}

type ClosedRow struct {
	Key     string    `json:"key"`
	Label   string    `json:"label"`
	Count   int       `json:"count"`
	Graph   bool      `json:"graph,omitempty"`
	Changed time.Time `json:"changed"`
	Needs   int       `json:"needs,omitempty"`
	Words   string    `json:"words,omitempty"`
}

type DockRow struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Icon        string `json:"icon"`
	Detail      string `json:"detail"`
	PhoneDetail string `json:"phoneDetail"`
	State       string `json:"state,omitempty"`
	Which       string `json:"which,omitempty"`
	Attention   bool   `json:"attention,omitempty"`
}

type RunAfter struct {
	Role    string `json:"role"`
	On      string `json:"on"`
	Outcome string `json:"outcome,omitempty"`
}

type Turn struct {
	Workspace string `json:"workspace"`
	Session   string `json:"session"`
	Worktree  string `json:"worktree,omitempty"`
	Turn      int    `json:"turn"`
	Status    string `json:"status"`
	Asks      bool   `json:"asks"`
	Finished  bool   `json:"finished"`
	Reply     string `json:"reply"`
	Continues bool   `json:"continues,omitempty"`
	Stopped   bool   `json:"stopped,omitempty"`
	CronJob   string `json:"cronJob,omitempty"`
	Trigger   string `json:"trigger,omitempty"`

	HandoffFrom string  `json:"handoffFrom,omitempty"`
	Served      *Served `json:"served,omitempty"`
}

type Served struct {
	Runtime string    `json:"runtime"`
	Model   string    `json:"model,omitempty"`
	Since   time.Time `json:"since"`
	// Account is the hash of the provider and the account that served the turn, empty when it is not known.
	Account string `json:"account,omitempty"`
}

type SessionStarted struct {
	Workspace     string `json:"workspace"`
	Session       string `json:"session"`
	Worktree      string `json:"worktree"`
	ParentSession string `json:"parentSession,omitempty"`
	ByUser        bool   `json:"byUser"`
}

type Progress struct {
	Workspace string `json:"workspace"`
	Session   string `json:"session"`
	Turn      int    `json:"turn"`
	Text      string `json:"text,omitempty"`
	Tool      string `json:"tool,omitempty"`
}

type Changed struct {
	Workspace   string `json:"workspace"`
	Session     string `json:"session"`
	Kind        string `json:"kind"`
	Status      string `json:"status,omitempty"`
	Request     string `json:"request,omitempty"`
	RequestKind string `json:"requestKind,omitempty"`
	// To is the person whose request ended; empty means the owner.
	To string `json:"to,omitempty"`
}

type Successor struct {
	Workspace string `json:"workspace"`
	Old       string `json:"old"`
	New       string `json:"new"`
}

type PermissionArgs struct {
	Session string `json:"session"`
	Request string `json:"request"`
	Option  string `json:"option"`
}

type ElicitationArgs struct {
	Session string   `json:"session"`
	Request string   `json:"request"`
	Action  string   `json:"action"`
	Answers []Answer `json:"answers"`
}

type Answer struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type BuiltinHook struct {
	Event   string `json:"event"`
	Matcher string `json:"matcher"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
	What    string `json:"what"`
}

func (s Session) Closed() bool {
	return s.Status == StatusClosed
}

func Valid(s string) bool {
	return id.Valid(IDPrefix, s)
}

func FullID(s string) bool {
	return Valid(s) && len(s) == len(IDPrefix)+17
}

func AgentName(id string) string {
	if id == "" {
		return ""
	}
	return strings.ToUpper(id[:1]) + id[1:]
}

func NeedTitleFirst(kind string) bool {
	return kind == DecideGate || kind == DecideGivenBack
}
