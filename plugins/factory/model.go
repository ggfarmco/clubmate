package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

type Address string

var ErrRemoteAddress = errors.New("remote addresses are not supported yet")

const (
	addrUser    = "user"
	addrAgent   = "agent"
	addrModel   = "model"
	addrSession = "session"
	addrCron    = "cron"
	addrTrigger = "trigger"

	userLocal Address = "user:local"

	defaultRuntime = "claude"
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
	case addrUser, addrAgent, addrSession, addrCron, addrTrigger, addrPerson:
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
	return defaultRuntime, ref
}

func fillerKind(a Address) bool {
	kind, _, err := ParseAddress(string(a))
	return err == nil && (kind == addrUser || kind == addrAgent || kind == addrModel)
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
	stateDone             = "done"
	stateWontDo           = "wontDo"
)

const (
	entryMove    = "move"
	entryPost    = "post"
	entryVerdict = "verdict"
	entryMark    = "mark"
	entryRetro   = "retro"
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
	Edit           int               `json:"edit"`
	Edited         *Editor           `json:"edited,omitempty"`
	PendingBy      []Editor          `json:"pendingBy,omitempty"`
	OnAsk          string            `json:"onAsk,omitempty"`
}

type Editor struct {
	By Address   `json:"by"`
	At time.Time `json:"at,omitzero"`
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

	SameAgentAs string `json:"sameAgentAs,omitempty"`
}

type Gate struct {
	Decider  Address   `json:"decider"`
	When     []string  `json:"when,omitempty"`
	Fallback *Fallback `json:"fallback,omitempty"`
	Final    bool      `json:"final,omitempty"`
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
	From         string         `json:"from,omitempty"`
	Branch       string         `json:"branch,omitempty"`
	Loops        map[string]int `json:"loops,omitempty"`
	OutsideWakes int            `json:"outsideWakes,omitempty"`
	Marks        Marks          `json:"marks"`
	Since        time.Time      `json:"since"`
	Updated      time.Time      `json:"updated"`
	Stopped      time.Time      `json:"stopped,omitzero"`
	BoardVersion int            `json:"boardVersion"`
	Ask          string         `json:"ask,omitempty"`
	Why          string         `json:"why,omitempty"`
	LimitBack    *time.Time     `json:"limitBack,omitempty"`
	Waits        string         `json:"waits,omitempty"`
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

	held *hold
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
	Read       bool      `json:"read,omitempty"`
	TaskClosed bool      `json:"taskClosed,omitempty"`
	Reverted   bool      `json:"reverted,omitempty"`
	ByUser     bool      `json:"byUser,omitempty"`
	UnreadAt   time.Time `json:"unreadAt,omitzero"`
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
	return state == stateAsksYou || state == stateWaitsForApproval || state == stateCapReached
}

func (b Board) clone() Board {
	b.Columns = slices.Clone(b.Columns)
	b.Steps = slices.Clone(b.Steps)
	for i := range b.Steps {
		b.Steps[i].Gate = b.Steps[i].Gate.clone()
	}
	b.Moves = slices.Clone(b.Moves)
	b.Roles = slices.Clone(b.Roles)
	for i := range b.Roles {
		b.Roles[i] = b.Roles[i].clone()
	}
	b.Source = maps.Clone(b.Source)
	b.Risk = slices.Clone(b.Risk)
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
	return &out
}

func (c Card) clone() Card {
	c.Conditions = slices.Clone(c.Conditions)
	c.Loops = maps.Clone(c.Loops)
	c.Attachments = slices.Clone(c.Attachments)
	if c.Marks.SkippedByHand != nil {
		skip := *c.Marks.SkippedByHand
		c.Marks.SkippedByHand = &skip
	}
	if c.LimitBack != nil {
		at := *c.LimitBack
		c.LimitBack = &at
	}
	if c.Landing != nil {
		landing := *c.Landing
		c.Landing = &landing
	}
	if c.Risk != nil {
		risk := *c.Risk
		risk.Marks = slices.Clone(risk.Marks)
		c.Risk = &risk
	}
	if c.Ended != nil {
		ended := *c.Ended
		c.Ended = &ended
	}
	if c.Kept != nil {
		kept := *c.Kept
		c.Kept = &kept
	}
	return c
}
