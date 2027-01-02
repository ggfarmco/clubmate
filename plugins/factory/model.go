package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	councils "clubmate/plugins/factory/internal/council"
	"clubmate/plugins/internal/agentsapi"
)

type Address = councils.Address

var ErrRemoteAddress = errors.New("remote addresses are not supported yet")

const (
	addrUser    = "user"
	addrAgent   = "agent"
	addrPerson  = "person"
	addrModel   = "model"
	addrSession = "session"
	addrCron    = "cron"
	addrTrigger = "trigger"

	addrCommittee = "committee"

	userLocal Address = "user:local"

	// legacyRuntime runs an old record that names no runtime. A new record names its own.
	legacyRuntime = agentsapi.LegacyAgent
)

func ParseAddress(s string) (kind, ref string, err error) {
	kind, ref, ok := strings.Cut(s, ":")
	if !ok || kind == "" || ref == "" {
		return "", "", fmt.Errorf("invalid address %q: want kind:ref", s)
	}
	switch kind {
	case addrModel:
		if runtime, model, long := strings.Cut(ref, "/"); long && (runtime == "" || model == "") {
			return "", "", fmt.Errorf("invalid address %q: want model:<runtime>/<model>", s)
		}
		return kind, ref, nil
	case addrUser, addrAgent, addrSession, addrCron, addrTrigger, addrPerson, addrCommittee:
		return kind, ref, nil
	}
	return "", "", fmt.Errorf("address %q: %w", s, ErrRemoteAddress)
}

func modelOf(a Address) (runtime, model string) {
	kind, ref, err := ParseAddress(string(a))
	if err != nil || kind != addrModel {
		return "", ""
	}
	if runtime, model, long := strings.Cut(ref, "/"); long {
		return runtime, model
	}
	return legacyRuntime, ref
}

func fillerKind(a Address) bool {
	kind, _, err := ParseAddress(string(a))
	return err == nil && (kind == addrUser || kind == addrPerson || kind == addrAgent || kind == addrModel)
}

const (
	columnNeedsYou = "needsYou"
	columnBacklog  = "backlog"
	columnProgress = "progress"
	columnBlocked  = "blocked"
	columnMerge    = "merge"
	columnDone     = "done"
	columnArchive  = "archive"
)

const (
	stateQueued           = "queued"
	stateWorking          = "working"
	stateAsksYou          = "asksYou"
	stateWaitsForApproval = "waitsForApproval"
	stateWaitsForLimit    = "waitsForLimit"
	stateBlocked          = "blocked"
	stateCapReached       = "capReached"
	statePullRequest      = "pullRequest"
	statePRClosed         = "prClosed"
	stateDone             = "done"
	stateWontDo           = "wontDo"
	stateParts            = "parts"
	stateCouncil          = "council"
	stateWaitsForCard     = "waitsForCard"
	stateEpic             = "epic"
)

const (
	entryMove    = "move"
	entryPost    = "post"
	entryVerdict = "verdict"
	entryMark    = "mark"
	entryRetro   = "retro"
	entryOpinion = "opinion"
	entryVote    = "vote"
)

const (
	sourceWords      = "words"
	sourceAssumption = "assumption"
)

type Board struct {
	ID             string            `json:"id"`
	Title          string            `json:"title"`
	Template       string            `json:"template"`
	Repo           string            `json:"repo,omitempty"`
	Base           string            `json:"base,omitempty"`
	BranchName     string            `json:"branchName,omitempty"`
	Columns        []Column          `json:"columns"`
	Steps          []Step            `json:"steps"`
	Moves          []Move            `json:"moves"`
	Roles          []Role            `json:"roles"`
	Live           bool              `json:"live"`
	Version        int               `json:"version"`
	Pending        *Board            `json:"pending,omitempty"`
	Source         map[string]Source `json:"source,omitempty"`
	Automation     Automation        `json:"automation"`
	OutsideWakeCap int               `json:"outsideWakeCap"`
	Risk           []RiskRule        `json:"risk,omitempty"`
	Ends           string            `json:"ends,omitempty"`
	EndsProposed   *EndsProposal     `json:"endsProposed,omitempty"`
	Edit           int               `json:"edit"`
	Edited         *Editor           `json:"edited,omitempty"`
	PendingBy      []Editor          `json:"pendingBy,omitempty"`
	OnAsk          string            `json:"onAsk,omitempty"`
}

type EndsProposal struct {
	Ends string    `json:"ends"`
	By   Address   `json:"by"`
	From string    `json:"from,omitempty"`
	At   time.Time `json:"at"`
}

type Editor struct {
	By   Address   `json:"by"`
	At   time.Time `json:"at,omitzero"`
	From string    `json:"from,omitempty"`
}

type Automation struct {
	On     bool `json:"on"`
	PerDay int  `json:"perDay"`
}

type Column struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Kind  string `json:"kind"`
}

type Step struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Role   string `json:"role"`
	Column string `json:"column"`
	Kind   string `json:"kind,omitempty"`
	Code   bool   `json:"code,omitempty"`
	Gate   *Gate  `json:"gate,omitempty"`

	SameAgentAs  string   `json:"sameAgentAs,omitempty"`
	Experts      []string `json:"experts,omitempty"`
	Instructions string   `json:"instructions,omitempty"`
}

type Gate struct {
	Decider   Address    `json:"decider"`
	When      []string   `json:"when,omitempty"`
	Fallback  *Fallback  `json:"fallback,omitempty"`
	Final     bool       `json:"final,omitempty"`
	Committee *Committee `json:"committee,omitempty"`
}

type Committee struct {
	Roles []string `json:"roles,omitempty"`
	Rule  string   `json:"rule"`
}

type ExpertSkip struct {
	Role string `json:"role"`
	Why  string `json:"why"`
}

type Fallback struct {
	After time.Duration
	To    Address
}

type Move struct {
	From string `json:"from"`
	To   string `json:"to"`
	Back bool   `json:"back,omitempty"`
	Cap  int    `json:"cap,omitempty"`
}

type Role struct {
	ID     string    `json:"id"`
	Title  string    `json:"title"`
	Filler Address   `json:"filler,omitempty"`
	Agents *[]string `json:"agents,omitempty"`

	Instructions string `json:"instructions,omitempty"`
}

type Source struct {
	Kind  string `json:"kind"`
	Words string `json:"words,omitempty"`
}

type Card struct {
	ID           string         `json:"id"`
	Number       int            `json:"number"`
	Board        string         `json:"board"`
	Title        string         `json:"title"`
	Text         string         `json:"text,omitempty"`
	AcceptWhen   string         `json:"acceptWhen,omitempty"`
	Conditions   []string       `json:"conditions,omitempty"`
	Step         string         `json:"step"`
	State        string         `json:"state"`
	Column       string         `json:"column,omitempty"`
	Draft        bool           `json:"draft,omitempty"`
	Priority     int            `json:"priority,omitempty"`
	Requester    Address        `json:"requester"`
	BroughtBy    Address        `json:"broughtBy"`
	Unstarted    bool           `json:"unstarted,omitempty"`
	From         string         `json:"from,omitempty"`
	Branch       string         `json:"branch,omitempty"`
	Base         string         `json:"base,omitempty"`
	BaseFixed    bool           `json:"baseFixed,omitempty"`
	Stuck        *Stuck         `json:"stuck,omitempty"`
	Loops        map[string]int `json:"loops,omitempty"`
	OutsideWakes int            `json:"outsideWakes,omitempty"`
	Marks        Marks          `json:"marks"`
	Since        time.Time      `json:"since"`
	Updated      time.Time      `json:"updated"`
	Stopped      time.Time      `json:"stopped,omitzero"`
	BoardVersion int            `json:"boardVersion"`
	Ask          string         `json:"ask,omitempty"`
	HandBy       Address        `json:"handBy,omitempty"`
	Why          string         `json:"why,omitempty"`
	LimitBack    *time.Time     `json:"limitBack,omitempty"`
	Waits        string         `json:"waits,omitempty"`
	WaitsFor     []busyAgent    `json:"waitsFor,omitempty"`
	Attachments  []Attachment   `json:"attachments,omitempty"`
	Backlog      int            `json:"backlog,omitempty"`
	Ended        *Ended         `json:"ended,omitempty"`
	Kept         *Kept          `json:"kept,omitempty"`
	Settled      bool           `json:"settled,omitempty"`
	Opened       time.Time      `json:"opened,omitzero"`
	Where        string         `json:"where,omitempty"`
	Landing      *Landing       `json:"landing,omitempty"`
	LandRuns     []string       `json:"landRuns,omitempty"`
	CapID        string         `json:"capId,omitempty"`
	Risk         *CardRisk      `json:"risk,omitempty"`
	Split        *Split         `json:"split,omitempty"`
	Part         *Part          `json:"part,omitempty"`
	Epic         *Epic          `json:"epic,omitempty"`
	InEpic       *InEpic        `json:"inEpic,omitempty"`
	SkipExperts  []ExpertSkip   `json:"skipExperts,omitempty"`
	ResultRun    string         `json:"resultRun,omitempty"`
	PR           *PullRequest   `json:"pr,omitempty"`
	RevertPR     *PullRequest   `json:"revertPR,omitempty"`
	After        []CardWait     `json:"after,omitempty"`
	YesGone      *YesGone       `json:"yesGone,omitempty"`
	StepEndedRun string         `json:"stepEndedRun,omitempty"`
	Brief        *Brief         `json:"brief,omitempty"`
	Now          *NowLine       `json:"now,omitempty"`

	Limit *agentsapi.Limit `json:"limit,omitempty"`

	council *council
	ballot  *council
	acts    acts
}

type CardWait struct {
	Card  string    `json:"card"`
	No    int       `json:"no"`
	Step  string    `json:"step"`
	Why   string    `json:"why,omitempty"`
	By    Address   `json:"by"`
	At    time.Time `json:"at"`
	End   string    `json:"end,omitempty"`
	EndAt time.Time `json:"endAt,omitzero"`
	EndBy Address   `json:"endBy,omitempty"`
	Told  string    `json:"told,omitempty"`
	// Epic says that Factory wrote this wait: Accept and land waits for a card of its epic. It counts in no limit, and nobody takes it off by hand.
	Epic bool `json:"epic,omitempty"`
}

// Epic is on a card that became an epic: it has no code, and the cards of its list do the work.
type Epic struct {
	// Name is short and in English, for the branch.
	Name  string `json:"name"`
	Lands string `json:"lands"`
	// Branch is the shared branch; empty when each card lands by itself.
	Branch string `json:"branch,omitempty"`
	// Base is where the result of the epic lands. It is taken at Approve and, as a fixed Card.Base, empty means the default branch of the repo.
	Base        string    `json:"base,omitempty"`
	Asked       time.Time `json:"asked,omitzero"`
	BranchReady bool      `json:"branchReady,omitempty"`
	// Cards are all lines in order, those of a later check too. A line has its id and number before its card is stored.
	Cards   []CutCard    `json:"cards,omitempty"`
	Next    string       `json:"next,omitempty"`
	Checks  int          `json:"checks,omitempty"`
	Result  string       `json:"result,omitempty"`
	Closing *EpicClosing `json:"closing,omitempty"`
	// TaskEnd is the time of the last end of the backlog task that was handled. The backlog sends one end many times.
	TaskEnd time.Time `json:"taskEnd,omitzero"`
}

// InEpic is on a card of an epic. Shared and Last stand here, so a rule about the card needs no other card; the way to land never changes after the start.
type InEpic struct {
	ID      string    `json:"id"`
	Why     string    `json:"why,omitempty"`
	By      Address   `json:"by,omitempty"`
	At      time.Time `json:"at,omitzero"`
	Shared  bool      `json:"shared,omitempty"`
	Last    bool      `json:"last,omitempty"`
	FromCut bool      `json:"fromCut,omitempty"`
}

// CutCard is one line of the list of an epic. After holds keys of the same list.
type CutCard struct {
	ID         string   `json:"id,omitempty"`
	Number     int      `json:"number,omitempty"`
	Key        string   `json:"key"`
	Title      string   `json:"title"`
	Text       string   `json:"text,omitempty"`
	AcceptWhen string   `json:"acceptWhen,omitempty"`
	Files      []string `json:"files,omitempty"`
	Lines      int      `json:"lines,omitempty"`
	After      []string `json:"after,omitempty"`
	Why        string   `json:"why,omitempty"`
	Last       bool     `json:"last,omitempty"`
}

// Cut is on a gate request that asks the user about a list of cards, not about the result of a step. End says that the end check of an epic found the list, or that only its end is asked when the list is empty.
type Cut struct {
	Name     string    `json:"name,omitempty"`
	Lands    string    `json:"lands"`
	LandsWhy string    `json:"landsWhy,omitempty"`
	Next     string    `json:"next,omitempty"`
	Cards    []CutCard `json:"cards,omitempty"`
	// Branch is the name that the shared branch gets, and Base is where the result lands.
	Branch string `json:"branch,omitempty"`
	Base   string `json:"base,omitempty"`
	End    bool   `json:"end,omitempty"`
}

// EpicClosing is the intent to close an epic with its open cards. It is stored before the first card closes, so a restart goes on with it, and it stays on the closed epic for Bring back.
type EpicClosing struct {
	End Ended `json:"end"`
	// Cards were open then. They close with the epic and come back with it.
	Cards []string `json:"cards,omitempty"`
}

type YesGone struct {
	Yes  time.Time `json:"yes"`
	At   time.Time `json:"at"`
	From string    `json:"from"`
	To   string    `json:"to"`
	Card string    `json:"card"`
	No   int       `json:"no"`
	Why  string    `json:"why"`
	// Joined says that the card came into the epic after the yes, which was not for it.
	Joined bool `json:"joined,omitempty"`
}

type Split struct {
	Made bool `json:"made,omitempty"`
	Done bool `json:"done,omitempty"`
}

type Part struct {
	Parent  string    `json:"parent"`
	N       int       `json:"n"`
	After   []string  `json:"after,omitempty"`
	Files   []string  `json:"files,omitempty"`
	Lines   int       `json:"lines,omitempty"`
	Why     string    `json:"why,omitempty"`
	Size    *PartSize `json:"size,omitempty"`
	Started time.Time `json:"started,omitzero"`
	Left    *PartLeft `json:"left,omitempty"`
}

type PartSize struct {
	Lines  int    `json:"lines"`
	Over   string `json:"over,omitempty"`
	Landed *int   `json:"landed,omitempty"`
}

type PartLeft struct {
	At time.Time `json:"at"`
	By Address   `json:"by,omitempty"`
}

type Ended struct {
	Why     string    `json:"why"`
	Reason  string    `json:"reason,omitempty"`
	By      Address   `json:"by"`
	At      time.Time `json:"at"`
	Stopped bool      `json:"stopped,omitempty"`
	Backlog bool      `json:"backlog,omitempty"`
}

type Landing struct {
	Go         bool      `json:"go,omitempty"`
	Asked      bool      `json:"asked,omitempty"`
	Refused    int       `json:"refused,omitempty"`
	Waits      string    `json:"waits,omitempty"`
	Gateless   bool      `json:"gateless,omitempty"`
	Commit     string    `json:"commit,omitempty"`
	At         time.Time `json:"at,omitzero"`
	TaskClosed bool      `json:"taskClosed,omitempty"`
	Reverted   bool      `json:"reverted,omitempty"`
	RevertedAt time.Time `json:"revertedAt,omitzero"`
	ByUser     bool      `json:"byUser,omitempty"`
	UnreadAt   time.Time `json:"unreadAt,omitzero"`
	Ends       string    `json:"ends,omitempty"`
	Account    string    `json:"account,omitempty"`
	Repo       string    `json:"repo,omitempty"`
	Base       string    `json:"base,omitempty"`
	Fail       *PRFail   `json:"fail,omitempty"`
	Run        string    `json:"run,omitempty"`
	RevertRun  string    `json:"revertRun,omitempty"`
	RevertBy   string    `json:"revertBy,omitempty"`
	Over       bool      `json:"over,omitempty"`
	// Let is set from the last yes of factory.may-land until the landing ends. The commit follows at once, so no card joins the epic then.
	Let time.Time `json:"let,omitzero"`
}

type PullRequest struct {
	forgePR
	Kind      string    `json:"kind"`
	Host      string    `json:"host"`
	Repo      string    `json:"repo,omitempty"`
	Account   string    `json:"account,omitempty"`
	OpenedAt  time.Time `json:"openedAt"`
	EndedAt   time.Time `json:"endedAt,omitzero"`
	PushedAt  time.Time `json:"pushedAt"`
	Pushed    string    `json:"pushed"`
	ReadAt    time.Time `json:"readAt"`
	ChangedAt time.Time `json:"changedAt"`
	Unread    *PRUnread `json:"unread,omitempty"`
	Notified  string    `json:"notified,omitempty"`
	Undo      *Undo     `json:"undo,omitempty"`
	UndoTries int       `json:"undoTries,omitempty"`
	DropTries int       `json:"dropTries,omitempty"`
	Dropped   bool      `json:"dropped,omitempty"`
	Left      *LeftWork `json:"left,omitempty"`
}

type PRUnread struct {
	Since time.Time `json:"since"`
	Kind  string    `json:"kind"`
	Why   string    `json:"why"`
}

type PRFail struct {
	Kind    string `json:"kind"`
	Host    string `json:"host,omitempty"`
	Tool    string `json:"tool,omitempty"`
	Account string `json:"account,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

type Undo struct {
	Kind   string `json:"kind"`
	Commit string `json:"commit,omitempty"`
	Count  int    `json:"count,omitempty"`
}

type LeftWork struct {
	Path    string `json:"path"`
	Commits int    `json:"commits,omitempty"`
}

type Marks struct {
	DecidedForYou bool  `json:"decidedForYou,omitempty"`
	SkippedByHand *Skip `json:"skippedByHand,omitempty"`
}

type Skip struct {
	By   Address   `json:"by"`
	At   time.Time `json:"at"`
	Gate string    `json:"gate"`
}

type Attachment struct {
	Kind  string `json:"kind"`
	Path  string `json:"path"`
	Title string `json:"title"`
}

func (f Fallback) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		After string  `json:"after"`
		To    Address `json:"to"`
	}{f.After.String(), f.To})
}

func (f *Fallback) UnmarshalJSON(raw []byte) error {
	var in struct {
		After string  `json:"after"`
		To    Address `json:"to"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return err
	}
	after, err := time.ParseDuration(in.After)
	if err != nil {
		return fmt.Errorf("fallback after: %w", err)
	}
	*f = Fallback{After: after, To: in.To}
	return nil
}

func needsYou(state string) bool {
	return state == stateAsksYou || state == stateWaitsForApproval || state == stateCapReached || state == statePRClosed
}

func (b Board) clone() Board {
	b.Columns = slices.Clone(b.Columns)
	b.Steps = slices.Clone(b.Steps)
	for i := range b.Steps {
		b.Steps[i].Gate = b.Steps[i].Gate.clone()
		b.Steps[i].Experts = slices.Clone(b.Steps[i].Experts)
	}
	b.Moves = slices.Clone(b.Moves)
	b.Roles = slices.Clone(b.Roles)
	for i := range b.Roles {
		b.Roles[i] = b.Roles[i].clone()
	}
	b.Source = maps.Clone(b.Source)
	b.Risk = slices.Clone(b.Risk)
	if b.EndsProposed != nil {
		proposed := *b.EndsProposed
		b.EndsProposed = &proposed
	}
	b.PendingBy = slices.Clone(b.PendingBy)
	if b.Edited != nil {
		edited := *b.Edited
		b.Edited = &edited
	}
	if b.Pending != nil {
		pending := b.Pending.clone()
		b.Pending = &pending
	}
	return b
}

func (r Role) clone() Role {
	if r.Agents != nil {
		r.Agents = agentSet(*r.Agents)
	}
	return r
}

func agentSet(ids []string) *[]string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, strings.TrimPrefix(strings.TrimSpace(id), addrAgent+":"))
	}
	return &out
}

func (g *Gate) clone() *Gate {
	if g == nil {
		return nil
	}
	out := *g
	out.When = slices.Clone(g.When)
	if g.Fallback != nil {
		fallback := *g.Fallback
		out.Fallback = &fallback
	}
	out.Committee = g.Committee.clone()
	return &out
}

func (c *Card) noWait() { c.Waits, c.WaitsFor = "", nil }

func (m *Committee) equal(o *Committee) bool {
	if m == nil || o == nil {
		return m == o
	}
	return m.Rule == o.Rule && slices.Equal(m.Roles, o.Roles)
}

func (m *Committee) clone() *Committee {
	if m == nil {
		return nil
	}
	return &Committee{Roles: slices.Clone(m.Roles), Rule: m.Rule}
}

func (c Card) clone() Card {
	c.WaitsFor = councils.CloneBusy(c.WaitsFor)
	c.After = slices.Clone(c.After)
	if c.YesGone != nil {
		gone := *c.YesGone
		c.YesGone = &gone
	}
	c.SkipExperts = slices.Clone(c.SkipExperts)
	c.council, c.ballot, c.acts = c.council.clone(), c.ballot.clone(), c.acts.clone()
	c.Conditions = slices.Clone(c.Conditions)
	c.Loops = maps.Clone(c.Loops)
	c.Attachments = slices.Clone(c.Attachments)
	if c.Marks.SkippedByHand != nil {
		skip := *c.Marks.SkippedByHand
		c.Marks.SkippedByHand = &skip
	}
	c.Brief, c.Now = councils.CloneOf(c.Brief), councils.CloneOf(c.Now)
	c.LimitBack, c.Limit = councils.CloneOf(c.LimitBack), councils.CloneOf(c.Limit)
	if c.Landing != nil {
		landing := *c.Landing
		if landing.Fail != nil {
			fail := *landing.Fail
			landing.Fail = &fail
		}
		c.Landing = &landing
	}
	c.PR, c.RevertPR = c.PR.clone(), c.RevertPR.clone()
	if c.Risk != nil {
		risk := *c.Risk
		risk.Marks = slices.Clone(risk.Marks)
		c.Risk = &risk
	}
	if c.Stuck != nil {
		stuck := *c.Stuck
		c.Stuck = &stuck
	}
	if c.Ended != nil {
		ended := *c.Ended
		c.Ended = &ended
	}
	if c.Split != nil {
		split := *c.Split
		c.Split = &split
	}
	if c.Part != nil {
		part := c.Part.clone()
		c.Part = &part
	}
	c.Epic = c.Epic.clone()
	if c.InEpic != nil {
		in := *c.InEpic
		c.InEpic = &in
	}
	if c.Kept != nil {
		kept := *c.Kept
		c.Kept = &kept
	}
	return c
}

func (e *Epic) clone() *Epic {
	if e == nil {
		return nil
	}
	out := *e
	out.Cards = cloneCut(e.Cards)
	if e.Closing != nil {
		closing := *e.Closing
		closing.Cards = slices.Clone(closing.Cards)
		out.Closing = &closing
	}
	return &out
}

func cloneCut(cards []CutCard) []CutCard {
	cards = slices.Clone(cards)
	for i := range cards {
		cards[i].Files, cards[i].After = slices.Clone(cards[i].Files), slices.Clone(cards[i].After)
	}
	return cards
}

func (p Part) clone() Part {
	p.After = slices.Clone(p.After)
	p.Files = slices.Clone(p.Files)
	if p.Size != nil {
		size := *p.Size
		if size.Landed != nil {
			landed := *size.Landed
			size.Landed = &landed
		}
		p.Size = &size
	}
	if p.Left != nil {
		left := *p.Left
		p.Left = &left
	}
	return p
}

func (p *PullRequest) clone() *PullRequest {
	if p == nil {
		return nil
	}
	out := *p
	out.Failed, out.Said = slices.Clone(p.Failed), slices.Clone(p.Said)
	if p.Unread != nil {
		unread := *p.Unread
		out.Unread = &unread
	}
	if p.Undo != nil {
		undo := *p.Undo
		out.Undo = &undo
	}
	if p.Left != nil {
		left := *p.Left
		out.Left = &left
	}
	return &out
}
