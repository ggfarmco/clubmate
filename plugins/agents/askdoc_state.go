package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/docrender"
)

const (
	kindAskDoc    = "ask-doc"
	kindAskPicked = "ask-doc/picked"
	kindAskClosed = "ask-doc/closed"
	entryAskDoc   = "askdoc"

	askWaiting   = "waiting"
	askAnswered  = "answered"
	askDismissed = "dismissed"
	askCancelled = "cancelled"
	askHeld      = "held"
	askRejected  = "rejected"

	askSingle = "single"
	askMulti  = "multi"
	askFree   = "text"

	opPick         = "pick"
	opNone         = "none"
	opOther        = "other"
	opText         = "text"
	opNote         = "note"
	opComment      = "comment"
	opDocNote      = "docNote"
	opAside        = "aside"
	opAsideOpen    = "asideOpen"
	opSend         = "send"
	opSkipRest     = "skipRest"
	opDismiss      = "dismiss"
	opNext         = "next"
	opBack         = "back"
	opMermaidError = "mermaidError"
	opOpenFile     = "openFile"
	opCopy         = "copy"
	opUndo         = "undo"
	opSendNow      = "sendNow"
	opReject       = "reject"
	opReopen       = "reopen"
	opChange       = "change"
	opCancelChange = "cancelChange"
	opSentSeen     = "sentSeen"

	askRequestPrefix = "ask-"
	askCommentPrefix = "c"
	askBlockRemark   = "remark"
	askBlockHeading  = "heading"
)

var (
	errAskClosed    = errors.New("this ask doc is not waiting any more")
	errAskQuestion  = errors.New("not a question of this ask doc")
	errAskOption    = errors.New("not an option of this question")
	errAskKind      = errors.New("this event does not fit the kind of the question")
	errAskBlock     = errors.New("not a block of this ask doc that takes a comment")
	errAskOp        = errors.New("unknown event of an ask doc")
	errAskReason    = errors.New("a dismissed ask doc needs a reason")
	errAskUser      = errors.New("only the user answers an ask doc")
	errAskNoDoc     = errors.New("no such ask doc in this session")
	errAskFigure    = errors.New("not a figure of this ask doc")
	errAskExcerpt   = errors.New("not an excerpt of this ask doc")
	errAskAsideTo   = errors.New("an aside of this ask doc goes to its first target or to the doc's note")
	errAskAsideAnch = errors.New("an aside of an ask doc needs a question, an option or a block")
	errAskNotHeld   = errors.New("this ask doc is not being sent")
	errAskNoReject  = errors.New("this ask doc is not closed for a reason")
	errAskNoChange  = errors.New("the answers of this ask doc can not change now")
	errAskSame      = errors.New("no answer changed")
)

type askEvent struct {
	Op      string `json:"op"`
	Q       string `json:"q,omitempty"`
	Value   string `json:"value,omitempty"`
	Text    string `json:"text,omitempty"`
	B       string `json:"b,omitempty"`
	Quote   string `json:"quote,omitempty"`
	Session string `json:"session,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Fig     string `json:"fig,omitempty"`
	Message string `json:"message,omitempty"`
	X       string `json:"x,omitempty"`
	Add     bool   `json:"add,omitempty"`
	Card    bool   `json:"card,omitempty"`
}

type askAnswer struct {
	Picks   []string `json:"picks,omitempty"`
	None    bool     `json:"none,omitempty"`
	Other   string   `json:"other,omitempty"`
	Text    string   `json:"text,omitempty"`
	Note    string   `json:"note,omitempty"`
	Skipped bool     `json:"skipped,omitempty"`
	Card    bool     `json:"card,omitempty"`
	Changed bool     `json:"changed,omitempty"`
}

type askComment struct {
	ID    string `json:"id"`
	Block string `json:"block"`
	Text  string `json:"text"`
}

type askDocPayload struct {
	Request  string           `json:"request"`
	Title    string           `json:"title"`
	Path     string           `json:"path"`
	Source   string           `json:"source"`
	Doc      docrender.AskDoc `json:"doc"`
	Carry    *askCarry        `json:"carry,omitempty"`
	ChangeOf string           `json:"changeOf,omitempty"`
}

type askPicked struct {
	Request string   `json:"request"`
	Event   askEvent `json:"event"`
}

type askClosed struct {
	Request   string    `json:"request"`
	State     string    `json:"state"`
	Prompt    string    `json:"prompt,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	By        string    `json:"by,omitempty"`
	Other     bool      `json:"other,omitempty"`
	Withdrawn bool      `json:"withdrawn,omitempty"`
	HoldUntil time.Time `json:"holdUntil,omitzero"`
}

type askDocState struct {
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
	Answers   map[string]askAnswer
	Comments  []askComment
	NextNote  int
	DocNote   string
	Mermaid   map[string]string
}

func (d *askDocState) clone() *askDocState {
	c := *d
	c.Answers = maps.Clone(d.Answers)
	c.Comments = slices.Clone(d.Comments)
	c.Mermaid = maps.Clone(d.Mermaid)
	return &c
}

func (d *askDocState) waits() bool {
	return d.State == askWaiting
}

func (d *askDocState) held() bool {
	return d.State == askHeld
}

func (d *askDocState) question(id string) (docrender.AskQuestion, bool) {
	i := slices.IndexFunc(d.Doc.Questions, func(q docrender.AskQuestion) bool { return q.ID == id })
	if i < 0 {
		return docrender.AskQuestion{}, false
	}
	return d.Doc.Questions[i], true
}

func (d *askDocState) block(id string) (docrender.AskBlock, bool) {
	i := slices.IndexFunc(d.Doc.Blocks, func(b docrender.AskBlock) bool { return b.ID == id })
	if i < 0 {
		return docrender.AskBlock{}, false
	}
	return d.Doc.Blocks[i], true
}

func (d *askDocState) answered(q docrender.AskQuestion) bool {
	a := d.Answers[q.ID]
	switch q.Kind {
	case askFree:
		return strings.TrimSpace(a.Text) != ""
	case askMulti:
		return len(a.Picks) > 0 || a.None || a.Other != ""
	}
	return len(a.Picks) > 0 || a.Other != ""
}

func (d *askDocState) skipped(q docrender.AskQuestion) bool {
	return d.Answers[q.ID].Skipped && !d.answered(q)
}

func (d *askDocState) open() []docrender.AskQuestion {
	var out []docrender.AskQuestion
	for _, q := range d.Doc.Questions {
		if !d.answered(q) && !d.skipped(q) {
			out = append(out, q)
		}
	}
	return out
}

func (d *askDocState) counts() (answered, skipped int) {
	for _, q := range d.Doc.Questions {
		switch {
		case d.answered(q):
			answered++
		case d.skipped(q):
			skipped++
		}
	}
	return answered, skipped
}

func (d *askDocState) liveComments() []askComment {
	return slices.DeleteFunc(slices.Clone(d.Comments), func(c askComment) bool { return strings.TrimSpace(c.Text) == "" })
}

func (d *askDocState) notes() int {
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

func (d *askDocState) remarks() int {
	return len(slices.DeleteFunc(slices.Clone(d.Doc.Blocks), func(b docrender.AskBlock) bool { return b.Kind != askBlockRemark }))
}

func (d *askDocState) check(ev askEvent) error {
	return d.clone().change(ev)
}

func (d *askDocState) change(ev askEvent) error {
	if !d.waits() {
		return errAskClosed
	}
	switch ev.Op {
	case opPick, opNone, opOther, opText, opNote:
		return d.changeAnswer(ev)
	case opComment:
		return d.changeComment(ev)
	case opDocNote:
		d.DocNote = joinText(d.DocNote, ev.Text, ev.Add)
	case opSkipRest:
		for _, q := range d.open() {
			a := d.Answers[q.ID]
			a.Skipped = true
			d.Answers[q.ID] = a
		}
	case opMermaidError:
		if !slices.ContainsFunc(d.Doc.Figures, func(f docrender.AskFigure) bool { return f.ID == ev.Fig }) {
			return fmt.Errorf("%w: %s", errAskFigure, ev.Fig)
		}
		if d.Mermaid == nil {
			d.Mermaid = map[string]string{}
		}
		d.Mermaid[ev.Fig] = strings.TrimSpace(ev.Message)
	default:
		return fmt.Errorf("%w: %s", errAskOp, ev.Op)
	}
	d.Rev++
	return nil
}

func (d *askDocState) changeAnswer(ev askEvent) error {
	q, ok := d.question(ev.Q)
	if !ok {
		return fmt.Errorf("%w: %s", errAskQuestion, ev.Q)
	}
	if ev.Op != opNote && (ev.Op == opText) != (q.Kind == askFree) || ev.Op == opNone && q.Kind != askMulti {
		return fmt.Errorf("%w: %s on %s", errAskKind, ev.Op, q.Kind)
	}
	a := d.Answers[q.ID]
	switch ev.Op {
	case opPick:
		if n, err := strconv.Atoi(ev.Value); err != nil || n < 1 || n > len(q.Options) {
			return fmt.Errorf("%w: %q", errAskOption, ev.Value)
		}
		d.pick(&a, q, ev.Value)
	case opNone:
		a.None = !a.None
		if a.None {
			a.Picks, a.Other = nil, ""
		}
	case opOther:
		text := strings.TrimSpace(ev.Text)
		a.Other = text
		if text != "" {
			a.None = false
			if q.Kind == askSingle {
				a.Picks = nil
			}
		}
	case opText:
		a.Text = strings.TrimSpace(ev.Text)
	case opNote:
		a.Note = joinText(a.Note, ev.Text, ev.Add)
	}
	if ev.Op != opNote {
		a.Skipped = false
		a.Changed = a.Changed || a.Card && !ev.Card
		a.Card = a.Card || ev.Card
	}
	d.Answers[q.ID] = a
	d.Rev++
	return nil
}

func (d *askDocState) pick(a *askAnswer, q docrender.AskQuestion, value string) {
	a.None = false
	if q.Kind == askSingle {
		a.Picks, a.Other = []string{value}, ""
		return
	}
	if i := slices.Index(a.Picks, value); i >= 0 {
		a.Picks = slices.Delete(slices.Clone(a.Picks), i, i+1)
		return
	}
	a.Picks = append(slices.Clone(a.Picks), value)
}

func (d *askDocState) changeComment(ev askEvent) error {
	b, ok := d.block(ev.B)
	if !ok || b.Kind == askBlockHeading || slices.ContainsFunc(d.Doc.Questions, func(q docrender.AskQuestion) bool { return q.Block == b.ID }) {
		return fmt.Errorf("%w: %s", errAskBlock, ev.B)
	}
	i := slices.IndexFunc(d.Comments, func(c askComment) bool { return c.Block == ev.B })
	if i < 0 {
		if strings.TrimSpace(ev.Text) == "" {
			d.Rev++
			return nil
		}
		d.NextNote++
		d.Comments = append(slices.Clone(d.Comments), askComment{ID: askCommentPrefix + strconv.Itoa(d.NextNote), Block: ev.B, Text: strings.TrimSpace(ev.Text)})
		d.Rev++
		return nil
	}
	d.Comments = slices.Clone(d.Comments)
	d.Comments[i].Text = joinText(d.Comments[i].Text, ev.Text, ev.Add)
	d.Rev++
	return nil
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

func (s *session) applyAskDoc(e envelope) {
	var p askDocPayload
	if json.Unmarshal(e.Payload, &p) != nil || p.Request == "" {
		return
	}
	if _, found := s.askDocFor(p.Request); found != nil {
		return
	}
	d := &askDocState{Request: p.Request, Title: p.Title, Path: p.Path, Doc: p.Doc, At: e.TS, Turn: e.Turn, Rev: 1, State: askWaiting, Answers: map[string]askAnswer{}, ChangeOf: p.ChangeOf}
	d.seed(p.Carry)
	if p.ChangeOf != "" && p.Carry != nil && len(p.Carry.From) > 0 {
		d.Base = p.Carry.From[0]
		if _, base := s.askDocFor(d.Base); base != nil {
			d.NextNote = base.NextNote
		}
	}
	s.askDocs = append(s.askDocs, d)
	s.upsert(entryAskDoc, p.Request, e.Turn).AskDoc = &askDocEntry{Request: p.Request}
	s.syncAskDocs()
}

func (s *session) applyAskPicked(e envelope) {
	var p askPicked
	if json.Unmarshal(e.Payload, &p) != nil {
		return
	}
	if _, d := s.askDocFor(p.Request); d != nil && d.change(p.Event) == nil {
		s.touchAskDoc(p.Request)
	}
}

func (s *session) applyAskClosed(e envelope) {
	var p askClosed
	if json.Unmarshal(e.Payload, &p) != nil {
		return
	}
	_, d := s.askDocFor(p.Request)
	if d == nil || !d.closesTo(p.State) {
		return
	}
	switch p.State {
	case askWaiting:
		d.State, d.Prompt, d.Reason, d.ClosedAt, d.HoldUntil, d.Rejected = askWaiting, "", "", time.Time{}, time.Time{}, false
	case askCancelled:
		d.State, d.Prompt, d.Reason, d.By, d.Other, d.Withdrawn, d.ClosedAt, d.HoldUntil = askCancelled, "", "", p.By, p.Other, p.Withdrawn, e.TS, time.Time{}
	case askHeld:
		d.State, d.Prompt, d.HoldUntil, d.ClosedAt = askHeld, p.Prompt, p.HoldUntil, e.TS
	case askRejected:
		d.State, d.Rejected, d.ClosedAt = askRejected, true, e.TS
	case askAnswered:
		d.State, d.Prompt, d.ClosedAt, d.HoldUntil, d.SentTurn = askAnswered, p.Prompt, e.TS, time.Time{}, e.Turn
		if _, orig := s.askDocFor(d.ChangeOf); orig != nil {
			orig.ChangedAt = e.TS
			orig.Rev++
			s.touchAskDoc(orig.Request)
		}
	default:
		d.State, d.Prompt, d.Reason, d.ClosedAt = p.State, p.Prompt, p.Reason, e.TS
	}
	d.Rev++
	s.touchAskDoc(p.Request)
	s.syncAskDocs()
}

func (d *askDocState) closesTo(state string) bool {
	switch state {
	case askWaiting:
		return !d.waits()
	case askCancelled:
		return d.State != askCancelled
	case askHeld, askRejected:
		return d.waits()
	case askAnswered:
		return d.waits() || d.held()
	case askDismissed:
		return d.waits() || d.State == askRejected
	}
	return false
}

func (s *session) touchAskDoc(request string) {
	if i, ok := s.index[key(entryAskDoc, request)]; ok {
		s.touch(s.entries[i])
	}
}

func (s *session) askDocFor(request string) (int, *askDocState) {
	i := slices.IndexFunc(s.askDocs, func(d *askDocState) bool { return d.Request == request })
	if i < 0 {
		return -1, nil
	}
	return i, s.askDocs[i]
}

func (s *session) syncAskDocs() {
	var ids []string
	questions := 0
	rejected := false
	s.rec.AskHoldUntil = time.Time{}
	for _, d := range s.askDocs {
		switch {
		case d.waits() && d.ChangeOf == "":
			ids = append(ids, d.Request)
			questions += len(d.Doc.Questions)
		case d.State == askRejected:
			ids = append(ids, d.Request)
			rejected = true
		case d.held():
			s.rec.AskHoldUntil = d.HoldUntil
		}
	}
	s.rec.AskDocs = ids
	s.rec.AskDocLine = ""
	switch {
	case rejected:
		s.rec.AskDocLine = askWriteWhy
	case questions > 0:
		s.rec.AskDocLine = counted(questions, "question")
	}
}

func (r record) askDocWaits() bool {
	return r.turnEnded() && len(r.AskDocs) > 0
}
