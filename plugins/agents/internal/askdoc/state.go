package askdoc

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/docrender"
	"clubmate/plugins/internal/agentsapi"
)

const (
	Waiting   = "waiting"
	Answered  = "answered"
	Dismissed = "dismissed"
	Cancelled = "cancelled"
	Held      = "held"
	Rejected  = "rejected"

	Single = "single"
	Multi  = "multi"
	Free   = "text"

	OpPick         = "pick"
	OpNone         = "none"
	OpOther        = "other"
	OpText         = "text"
	OpNote         = "note"
	OpComment      = "comment"
	OpDocNote      = "docNote"
	OpAside        = "aside"
	OpAsideOpen    = "asideOpen"
	OpSend         = "send"
	OpSkipRest     = "skipRest"
	OpDismiss      = "dismiss"
	OpNext         = "next"
	OpBack         = "back"
	OpMermaidError = "mermaidError"
	OpOpenFile     = "openFile"
	OpCopy         = "copy"
	OpUndo         = "undo"
	OpSendNow      = "sendNow"
	OpReject       = "reject"
	OpReopen       = "reopen"
	OpChange       = "change"
	OpCancelChange = "cancelChange"
	OpSentSeen     = "sentSeen"

	RequestPrefix = "ask-"
	CommentPrefix = "c"
	BlockRemark   = "remark"
	BlockHeading  = "heading"
)

var (
	ErrClosed   = errors.New("this ask doc is not waiting any more")
	ErrQuestion = errors.New("not a question of this ask doc")
	ErrOption   = errors.New("not an option of this question")
	ErrKind     = errors.New("this event does not fit the kind of the question")
	ErrBlock    = errors.New("not a block of this ask doc that takes a comment")
	ErrOp       = errors.New("unknown event of an ask doc")
	ErrFigure   = errors.New("not a figure of this ask doc")
)

type Event struct {
	// Key comes from the authenticated action envelope, never the editable value.
	Key      string `json:"-"`
	Device   string `json:"-"`
	Op       string `json:"op"`
	Q        string `json:"q,omitempty"`
	Value    string `json:"value,omitempty"`
	Text     string `json:"text,omitempty"`
	B        string `json:"b,omitempty"`
	Quote    string `json:"quote,omitempty"`
	Session  string `json:"session,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Fig      string `json:"fig,omitempty"`
	Message  string `json:"message,omitempty"`
	X        string `json:"x,omitempty"`
	Previous string `json:"previous,omitempty"`
	Add      bool   `json:"add,omitempty"`
	Card     bool   `json:"card,omitempty"`
}

type Answer struct {
	Picks   []string `json:"picks,omitempty"`
	None    bool     `json:"none,omitempty"`
	Other   string   `json:"other,omitempty"`
	Text    string   `json:"text,omitempty"`
	Note    string   `json:"note,omitempty"`
	Skipped bool     `json:"skipped,omitempty"`
	Card    bool     `json:"card,omitempty"`
	Changed bool     `json:"changed,omitempty"`
}

type Comment struct {
	ID    string `json:"id"`
	Block string `json:"block"`
	Text  string `json:"text"`
}

type Payload struct {
	Request  string           `json:"request"`
	Title    string           `json:"title"`
	Path     string           `json:"path"`
	Source   string           `json:"source"`
	Doc      docrender.AskDoc `json:"doc"`
	Carry    *Carry           `json:"carry,omitempty"`
	ChangeOf string           `json:"changeOf,omitempty"`
}

type Picked struct {
	ID      string `json:"id,omitempty"`
	Request string `json:"request"`
	Event   Event  `json:"event"`
}

type Closed struct {
	ID        string    `json:"id,omitempty"`
	Request   string    `json:"request"`
	State     string    `json:"state"`
	Prompt    string    `json:"prompt,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	By        string    `json:"by,omitempty"`
	Person    string    `json:"person,omitempty"`
	Other     bool      `json:"other,omitempty"`
	Withdrawn bool      `json:"withdrawn,omitempty"`
	HoldUntil time.Time `json:"holdUntil,omitzero"`
}

type State struct {
	Agent     string // the name of the agent that asks, for our own words
	AnswerID  string
	Person    string
	Applied   map[string]bool
	Request   string
	Title     string
	Path      string
	Doc       docrender.AskDoc
	At        time.Time
	ClosedAt  time.Time
	Turn      int
	Rev       int
	State     string
	Prompt    string
	Reason    string
	By        string
	Other     bool
	Withdrawn bool
	HoldUntil time.Time
	ChangeOf  string
	Base      string
	ChangedAt time.Time
	SentTurn  int
	Rejected  bool
	Answers   map[string]Answer
	Comments  []Comment
	NextNote  int
	DocNote   string
	Mermaid   map[string]string
}

// Named puts the name of the agent that asks in one of our texts.
func (d *State) Named(text string) string { return agentsapi.InAgentName(text, d.Agent) }

func (d *State) Clone() *State {
	c := *d
	c.Applied = nil // receipts belong only to the locked log projection
	c.Answers = maps.Clone(d.Answers)
	c.Comments = slices.Clone(d.Comments)
	c.Mermaid = maps.Clone(d.Mermaid)
	return &c
}

func (d *State) Waits() bool {
	return d.State == Waiting
}

func (d *State) Held() bool {
	return d.State == Held
}

func (d *State) Question(id string) (docrender.AskQuestion, bool) {
	i := slices.IndexFunc(d.Doc.Questions, func(q docrender.AskQuestion) bool { return q.ID == id })
	if i < 0 {
		return docrender.AskQuestion{}, false
	}
	return d.Doc.Questions[i], true
}

func (d *State) Block(id string) (docrender.AskBlock, bool) {
	i := slices.IndexFunc(d.Doc.Blocks, func(b docrender.AskBlock) bool { return b.ID == id })
	if i < 0 {
		return docrender.AskBlock{}, false
	}
	return d.Doc.Blocks[i], true
}

func (d *State) Answered(q docrender.AskQuestion) bool {
	a := d.Answers[q.ID]
	switch q.Kind {
	case Free:
		return strings.TrimSpace(a.Text) != ""
	case Multi:
		return len(a.Picks) > 0 || a.None || a.Other != ""
	}
	return len(a.Picks) > 0 || a.Other != ""
}

func (d *State) Skipped(q docrender.AskQuestion) bool {
	return d.Answers[q.ID].Skipped && !d.Answered(q)
}

func (d *State) Open() []docrender.AskQuestion {
	var out []docrender.AskQuestion
	for _, q := range d.Doc.Questions {
		if !d.Answered(q) && !d.Skipped(q) {
			out = append(out, q)
		}
	}
	return out
}

func (d *State) Counts() (answered, skipped int) {
	for _, q := range d.Doc.Questions {
		switch {
		case d.Answered(q):
			answered++
		case d.Skipped(q):
			skipped++
		}
	}
	return answered, skipped
}

func (d *State) LiveComments() []Comment {
	return slices.DeleteFunc(slices.Clone(d.Comments), func(c Comment) bool { return strings.TrimSpace(c.Text) == "" })
}

func (d *State) Notes() int {
	n := 0
	for _, a := range d.Answers {
		if a.Note != "" {
			n++
		}
	}
	if d.DocNote != "" {
		n++
	}
	return n
}

func (d *State) Remarks() int {
	return len(slices.DeleteFunc(slices.Clone(d.Doc.Blocks), func(b docrender.AskBlock) bool { return b.Kind != BlockRemark }))
}

// PrepareEdit runs after receipt lookup under the session lock. An empty
// starting field means an independent addition. Store the resolved operation
// so log replay never has to guess what was on screen.
func (d *State) PrepareEdit(ev *Event) error {
	var current string
	switch ev.Op {
	case OpComment:
		for _, c := range d.Comments {
			if c.Block == ev.B {
				current = c.Text
				break
			}
		}
	case OpNote:
		current = d.Answers[ev.Q].Note
	case OpDocNote:
		current = d.DocNote
	default:
		return nil
	}
	if !ev.Add && ev.Previous != current {
		if ev.Previous != "" || strings.TrimSpace(ev.Text) == "" {
			return errors.New("this note changed on another device. Reopen it before editing")
		}
		ev.Add = true
	}
	ev.Previous = ""
	return nil
}

func (d *State) Check(ev Event) error {
	return d.Clone().Change(ev)
}

func (d *State) Change(ev Event) error {
	if !d.Waits() {
		return ErrClosed
	}
	switch ev.Op {
	case OpPick, OpNone, OpOther, OpText, OpNote:
		return d.changeAnswer(ev)
	case OpComment:
		return d.changeComment(ev)
	case OpDocNote:
		d.DocNote = joinText(d.DocNote, ev.Text, ev.Add)
	case OpSkipRest:
		for _, q := range d.Open() {
			a := d.Answers[q.ID]
			a.Skipped = true
			d.Answers[q.ID] = a
		}
	case OpMermaidError:
		if !slices.ContainsFunc(d.Doc.Figures, func(f docrender.AskFigure) bool { return f.ID == ev.Fig }) {
			return fmt.Errorf("%w: %s", ErrFigure, ev.Fig)
		}
		if d.Mermaid == nil {
			d.Mermaid = map[string]string{}
		}
		d.Mermaid[ev.Fig] = strings.TrimSpace(ev.Message)
	default:
		return fmt.Errorf("%w: %s", ErrOp, ev.Op)
	}
	d.Rev++
	return nil
}

func (d *State) changeAnswer(ev Event) error {
	q, ok := d.Question(ev.Q)
	if !ok {
		return fmt.Errorf("%w: %s", ErrQuestion, ev.Q)
	}
	if ev.Op != OpNote && (ev.Op == OpText) != (q.Kind == Free) || ev.Op == OpNone && q.Kind != Multi {
		return fmt.Errorf("%w: %s on %s", ErrKind, ev.Op, q.Kind)
	}
	a := d.Answers[q.ID]
	switch ev.Op {
	case OpPick:
		if n, err := strconv.Atoi(ev.Value); err != nil || n < 1 || n > len(q.Options) {
			return fmt.Errorf("%w: %q", ErrOption, ev.Value)
		}
		d.pick(&a, q, ev.Value)
	case OpNone:
		a.None = !a.None
		if a.None {
			a.Picks, a.Other = nil, ""
		}
	case OpOther:
		text := strings.TrimSpace(ev.Text)
		a.Other = text
		if text != "" {
			a.None = false
			if q.Kind == Single {
				a.Picks = nil
			}
		}
	case OpText:
		a.Text = strings.TrimSpace(ev.Text)
	case OpNote:
		a.Note = joinText(a.Note, ev.Text, ev.Add)
	}
	if ev.Op != OpNote {
		a.Skipped = false
		a.Changed = a.Changed || a.Card && !ev.Card
		a.Card = a.Card || ev.Card
	}
	d.Answers[q.ID] = a
	d.Rev++
	return nil
}

func (d *State) pick(a *Answer, q docrender.AskQuestion, value string) {
	a.None = false
	if q.Kind == Single {
		a.Picks, a.Other = []string{value}, ""
		return
	}
	if i := slices.Index(a.Picks, value); i >= 0 {
		a.Picks = slices.Delete(slices.Clone(a.Picks), i, i+1)
		return
	}
	a.Picks = append(slices.Clone(a.Picks), value)
}

func (d *State) changeComment(ev Event) error {
	b, ok := d.Block(ev.B)
	if !ok || b.Kind == BlockHeading || slices.ContainsFunc(d.Doc.Questions, func(q docrender.AskQuestion) bool { return q.Block == b.ID }) {
		return fmt.Errorf("%w: %s", ErrBlock, ev.B)
	}
	i := slices.IndexFunc(d.Comments, func(c Comment) bool { return c.Block == ev.B })
	if i < 0 {
		if strings.TrimSpace(ev.Text) == "" {
			d.Rev++
			return nil
		}
		d.NextNote++
		d.Comments = append(slices.Clone(d.Comments), Comment{ID: cmp.Or(ev.Key, CommentPrefix+strconv.Itoa(d.NextNote)), Block: ev.B, Text: strings.TrimSpace(ev.Text)})
		d.Rev++
		return nil
	}
	d.Comments = slices.Clone(d.Comments)
	d.Comments[i].Text = joinText(d.Comments[i].Text, ev.Text, ev.Add)
	d.Rev++
	return nil
}

func (d *State) ClosesTo(state string) bool {
	switch state {
	case Waiting:
		return !d.Waits()
	case Cancelled:
		return d.State != Cancelled
	case Held, Rejected:
		return d.Waits()
	case Answered:
		return d.Waits() || d.Held()
	case Dismissed:
		return d.Waits() || d.State == Rejected
	}
	return false
}

func (d *State) FromCard() int {
	n := 0
	for _, a := range d.Answers {
		if a.Card {
			n++
		}
	}
	return n
}

func (d *State) RootRequest() string {
	return cmp.Or(d.ChangeOf, d.Request)
}

func joinText(old, text string, add bool) string {
	text = strings.TrimSpace(text)
	if !add || old == "" {
		return text
	}
	if text == "" {
		return old
	}
	return old + "\n\n" + text
}
