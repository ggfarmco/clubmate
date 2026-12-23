package main

import (
	"cmp"
	"errors"
	"fmt"
	"strings"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

const (
	whyAskedInDoc = "asked in a doc"
	whyAskedAnew  = "asked again on the card"

	badgeDoc     = "Doc"
	markAskedDoc = "asked for a doc"
	markInDoc    = "answered in the doc"
	docWhyText   = "Not this approach · Nothing sent."

	askOpSend         = "send"
	askOpSendNow      = "sendNow"
	askOpUndo         = "undo"
	askOpReject       = "reject"
	askOpReopen       = "reopen"
	askOpChange       = "change"
	askOpCancelChange = "cancelChange"
	askOpNext         = "next"
	askOpBack         = "back"
)

type askThen int

const (
	askThenStay askThen = iota
	askThenCard
	askThenNeeds
	askThenMoved
)

var (
	errAskedInDoc     = errors.New("the card asks in a doc: answer there")
	errAskedInDocGone = errors.New("stale: the card asks in another doc now, or in no doc")
	errAskOp          = errors.New("invalid_params: not an action of an ask doc")
	errFileOutside    = errors.New("the file is outside the card's worktree")
)

func afterAskOp(op string) askThen {
	switch op {
	case askOpSend, askOpReject, askOpCancelChange, askOpBack:
		return askThenCard
	case askOpNext:
		return askThenNeeds
	case askOpChange:
		return askThenMoved
	}
	return askThenStay
}

func docDoing(w agentsapi.AskWait) string {
	switch w.State {
	case agentsapi.AskWaitWriting:
		return "writing the doc"
	case agentsapi.AskWaitWaits:
		return "asks in a doc"
	case agentsapi.AskWaitHeld:
		return "sending answers"
	case agentsapi.AskWaitNone:
		return "no doc came"
	case agentsapi.AskWaitWhy:
		return agentsapi.AskDocWhyLine
	}
	return ""
}

func (d AskedDoc) badge() string {
	switch d.State {
	case agentsapi.AskWaitNone:
		return agentsapi.AskDocMissing
	case agentsapi.AskWaitWhy:
		return agentsapi.AskDocWhy
	}
	return joinRow(badgeDoc, countNoun(d.Questions, "question"))
}

func (r Request) docMark() string {
	if r.Kind != requestQuestion || r.Doc == nil || r.Verdict == nil || r.Verdict.Kind != verdictAnswer {
		return ""
	}
	switch r.Doc.State {
	case agentsapi.AskWaitWriting:
		return markAskedDoc
	case agentsapi.AskWaitHeld:
		return markInDoc + keySeparator + fmt.Sprintf("%d of %d", r.Doc.Answered, r.Doc.Questions)
	}
	return ""
}

func isDocMark(text string) bool {
	return text == markAskedDoc || strings.HasPrefix(text, markInDoc)
}

func (in lineInput) doc(w agentsapi.AskWait) lineWords {
	since := in.since(w.Since)
	line := lineWords{Icon: "questionmark.bubble", Tone: "warning", Text: joinRow(in.Role, docDoing(w)), Detail: since}
	switch w.State {
	case agentsapi.AskWaitWriting:
		line.Icon, line.Tone = "play.circle", ""
	case agentsapi.AskWaitHeld:
		line = lineWords{Icon: "clock", Tone: "success", Text: fmt.Sprintf(agentsapi.AskDocSending, agentsapi.AskHoldLeft(w.HoldUntil, in.Now)), Detail: in.Role, Until: w.HoldUntil, Total: time.Duration(w.HoldMs) * time.Millisecond}
	case agentsapi.AskWaitNone:
		line.Text = joinRow(in.Role, "asks you")
	case agentsapi.AskWaitWhy:
		line.Text = joinRow(in.Role, "waits for your reason")
	}
	return line
}

func docKeyLine(state string) string {
	switch keys := docKeys(state); {
	case keys == "":
		return cardKeyLine
	case state == agentsapi.AskWaitNone:
		return keys + " · Esc back"
	default:
		return joinRow(keys, cardKeyLine)
	}
}

func docKeys(state string) string {
	switch state {
	case agentsapi.AskWaitWaits:
		return "⌥Q open the doc"
	case agentsapi.AskWaitHeld:
		return "⌘Z undo"
	case agentsapi.AskWaitNone:
		return "⌥1 ask again · ⌥2 answer here"
	}
	return ""
}

func docCount(w agentsapi.AskWait) string {
	text := fmt.Sprintf("**%d of %d answered**", w.Answered, w.Questions)
	if w.Carried > 0 {
		text += fmt.Sprintf(" (%d from the card)", w.Carried)
	}
	return text
}

func docSending(w agentsapi.AskWait) string {
	text := countNoun(w.Answered, "answer")
	if w.Comments > 0 {
		text = joinRow(text, countNoun(w.Comments, "comment"))
	}
	return text
}

func (d AskedDoc) wait(since time.Time) agentsapi.AskWait {
	return agentsapi.AskWait{State: d.State, Request: d.Request, Title: d.Title, Questions: d.Questions, Answered: d.Answered, Since: since}
}

func askedDocOf(w *agentsapi.AskWait) *AskedDoc {
	if w == nil {
		return nil
	}
	return &AskedDoc{State: w.State, Request: w.Request, Title: w.Title, Questions: w.Questions, Answered: w.Answered}
}

func askDocKey(w agentsapi.AskWait, row agentsapi.Session) string {
	return fmt.Sprintf("doc/%s/%s/%d/%t", w.State, w.Request, row.Turns, turnEnded(row))
}

func askWaitText(row agentsapi.Session) string {
	if row.PendingSummary != nil && row.PendingSummary.Text != "" {
		return row.PendingSummary.Text
	}
	return cmp.Or(row.AskWait.Title, row.AskWait.Words.Missing)
}

func (ev ExecEvent) outlivesStep() bool {
	return ev.Request != "" && (ev.Doc == nil || ev.Doc.State == agentsapi.AskWaitHeld)
}

func (d *AskedDoc) held() bool {
	return d != nil && d.State == agentsapi.AskWaitHeld
}

func (r Request) asksNow() bool {
	return r.Kind == requestQuestion && r.Verdict == nil && !r.Doc.held()
}

func (r Request) docOpen() bool {
	return r.Doc != nil && r.Doc.State != agentsapi.AskWaitNone
}

func (r Request) toOpen() string {
	if r.onCard() || r.docOpen() {
		return r.ExecRequest
	}
	return ""
}

func (r Request) sameDoc(doc *AskedDoc) bool {
	if r.Doc == nil || doc == nil {
		return r.Doc == doc
	}
	return r.Doc.State == doc.State && r.Doc.Request == doc.Request
}

func (r Request) goneTo(w *agentsapi.AskWait, now time.Time) Request {
	r.Verdict = &Verdict{Kind: verdictAnswer, By: userLocal, At: now}
	switch {
	case r.Doc.held(), w == nil && !r.docOpen():
	case w == nil:
		r.Verdict.Kind, r.Verdict.Notes = verdictDropped, whyAskedAnew
	case w.State == agentsapi.AskWaitNone:
		r.Doc = askedDocOf(w)
		r.Doc.State = agentsapi.AskWaitWriting
	default:
		r.Verdict.Kind, r.Verdict.Notes = verdictDropped, whyAskedInDoc
	}
	return r
}

func holdDoc(c *Card, q Request, works bool, w agentsapi.AskWait, put func(Request) Request) error {
	if q.Doc == nil || q.Doc.Request != w.Request || q.Doc.held() {
		return errNoChange
	}
	q.Doc = askedDocOf(&w)
	put(q)
	if works {
		c.State, c.Ask = stateWorking, ""
	}
	return nil
}
