package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	askCardHead     = "Claude is asking in a doc"
	askCardOpen     = "Open the doc"
	askBarOpenWord  = "Open"
	askOpenKey      = "⌥Q"
	askPromptLink   = "What Claude got"
	askSentKept     = "Sent to Claude as your reply · the %s you had picked stay in the doc, not sent"
	askSentReply    = "Sent to Claude as your reply"
	askAnsweredHead = "✓ Answered"
	askDismissHead  = "✕ Dismissed"
	askCancelHead   = "✕ Cancelled"
	askMarkFromCard = "from the card"
	askMarkChanged  = "changed"
	askReplacedHead = "↻ Sent again"
	askReplacedLine = "answers moved to the new copy"
	askOtherHead    = "↻ Replaced"
	askOtherLine    = "a newer doc took its place"
)

type askDocEntry struct {
	Request string         `json:"request"`
	Card    *askCardView   `json:"card,omitempty"`
	Record  *askRecordView `json:"record,omitempty"`
}

type askCardView struct {
	Head  string   `json:"head"`
	Title string   `json:"title"`
	Line  string   `json:"line"`
	Bars  []string `json:"bars"`
	Count string   `json:"count"`
	Open  string   `json:"open"`
	Key   string   `json:"key"`
}

type askRecordView struct {
	State      string         `json:"state"`
	Head       string         `json:"head"`
	Rows       []askRecordRow `json:"rows,omitempty"`
	Comments   string         `json:"comments,omitempty"`
	DocNote    string         `json:"docNote,omitempty"`
	Reason     string         `json:"reason,omitempty"`
	Sent       string         `json:"sent,omitempty"`
	Prompt     string         `json:"prompt,omitempty"`
	PromptLink string         `json:"promptLink"`
	Open       string         `json:"open"`
	Key        string         `json:"key"`
}

type askRecordRow struct {
	Number int    `json:"number"`
	Header string `json:"header"`
	Prefix string `json:"prefix,omitempty"`
	Text   string `json:"text"`
	Note   string `json:"note,omitempty"`
}

type askBarView struct {
	Request string `json:"request"`
	Title   string `json:"title"`
	Line    string `json:"line"`
	Open    string `json:"open"`
	Key     string `json:"key"`
}

func (a *app) withAskDocContent(v *transcriptView, s *session) {
	if v.Session.Night != "" || v.Session.ParentSession != "" {
		withoutAskDocAction(v.Entries)
	}
	docs := s.askAll()
	if len(docs) == 0 {
		return
	}
	many := askMany(docs)
	for _, en := range v.Entries {
		if en.Kind != entryAskDoc {
			continue
		}
		if i := slices.IndexFunc(docs, func(d *askDocState) bool { return d.Request == en.ID }); i >= 0 {
			en.AskDoc = askEntryOf(docs[i], many)
		}
	}
	for _, d := range docs {
		if d.waits() {
			v.AskBar = askBarOf(d, many)
			return
		}
	}
}

func withoutAskDocAction(entries []*entry) {
	for _, en := range entries {
		if en.Elicitation != nil && en.Elicitation.AskDoc != nil {
			el := *en.Elicitation
			el.AskDoc = nil
			en.Elicitation = &el
		}
	}
}

func askMany(docs []*askDocState) bool {
	n := 0
	for _, d := range docs {
		if d.waits() {
			n++
		}
	}
	return n > 1
}

func askWhich(d *askDocState, many bool) []string {
	if !many {
		return nil
	}
	return []string{d.Request, filepath.Base(d.Path)}
}

func (s *session) askAll() []*askDocState {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	out := make([]*askDocState, 0, len(s.askDocs))
	for _, d := range s.askDocs {
		out = append(out, d.clone())
	}
	return out
}

func (s *session) askSendRequest(attachments int) string {
	if attachments > 0 {
		return ""
	}
	waiting := s.askWaiting()
	if len(waiting) == 0 {
		return ""
	}
	return waiting[0].Request
}

func askEntryOf(d *askDocState, many bool) *askDocEntry {
	e := &askDocEntry{Request: d.Request}
	if d.waits() {
		e.Card = askCardOf(d, many)
		return e
	}
	e.Record = askRecordOf(d)
	return e
}

func askCardOf(d *askDocState, many bool) *askCardView {
	answered, _ := d.counts()
	parts := append(askWhich(d, many), d.counts2()...)
	if n := d.fromCard(); n > 0 {
		parts = append(parts, fmt.Sprintf("%d answered · %s", n, askMarkFromCard))
	}
	if n := len(d.liveComments()); n > 0 {
		parts = append(parts, counted(n, "comment"))
	}
	return &askCardView{
		Head: askCardHead, Title: d.Title, Line: strings.Join(parts, " · "), Bars: askFooterBars(d),
		Count: fmt.Sprintf("%d of %d", answered, len(d.Doc.Questions)), Open: askCardOpen, Key: askOpenKey,
	}
}

func askFooterBars(d *askDocState) []string {
	bars := make([]string, 0, len(d.Doc.Questions))
	for _, q := range d.Doc.Questions {
		switch {
		case d.answered(q):
			bars = append(bars, askBarAnswered)
		case d.skipped(q):
			bars = append(bars, askBarSkipped)
		default:
			bars = append(bars, askBarOpen)
		}
	}
	return bars
}

func askBarOf(d *askDocState, many bool) *askBarView {
	answered, _ := d.counts()
	line := strings.Join(append(askWhich(d, many), fmt.Sprintf("%d of %d answered", answered, len(d.Doc.Questions))), " · ")
	if n := len(d.liveComments()); n > 0 {
		line += " · " + counted(n, "comment")
	}
	title := counted(len(d.Doc.Questions), "question")
	return &askBarView{Request: d.Request, Title: title + " · " + d.Title, Line: line, Open: askBarOpenWord, Key: askOpenKey}
}

func askRecordOf(d *askDocState) *askRecordView {
	answered, skipped := d.counts()
	r := &askRecordView{State: d.State, Prompt: d.Prompt, PromptLink: askPromptLink, Open: askCardOpen, Key: askOpenKey}
	comments := d.liveComments()
	switch d.State {
	case askAnswered:
		head := []string{askAnsweredHead, d.Title, fmt.Sprintf("%d of %d", answered+skipped, len(d.Doc.Questions))}
		if n := len(comments); n > 0 {
			head = append(head, counted(n, "comment"))
		}
		if n := d.notes(); n > 0 {
			head = append(head, counted(n, "note"))
		}
		r.Head = strings.Join(head, " · ")
		r.Rows = askRecordRows(d)
		r.Comments = askRecordComments(d, comments)
		if d.DocNote != "" {
			r.DocNote = d.DocNote
		}
	case askDismissed:
		r.Head = strings.Join([]string{askDismissHead, d.Title, "no answers sent"}, " · ")
		r.Reason = strconv.Quote(d.Reason)
		r.Sent = askSentReply
		if answered > 0 {
			r.Sent = fmt.Sprintf(askSentKept, counted(answered, "answer"))
		}
	default:
		r.Head = askCancelHead + " · " + d.Title
		switch {
		case d.Other:
			r.Head = strings.Join([]string{askOtherHead, d.Title, askOtherLine}, " · ")
		case d.By != "":
			r.Head = strings.Join([]string{askReplacedHead, d.Title, askReplacedLine}, " · ")
		}
	}
	return r
}

func askRecordRows(d *askDocState) []askRecordRow {
	rows := make([]askRecordRow, 0, len(d.Doc.Questions))
	for _, q := range d.Doc.Questions {
		a := d.Answers[q.ID]
		row := askRecordRow{Number: q.Number, Header: q.Header, Note: a.Note}
		if f := askFoldedOf(d, q, a); f != nil {
			row.Text = f.Text
			if f.Prefix != nil {
				row.Prefix = *f.Prefix
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func askRecordComments(d *askDocState, comments []askComment) string {
	if len(comments) == 0 {
		return ""
	}
	labels := make([]string, 0, len(comments))
	for _, c := range comments {
		label, reply := askBlockLabel(d, c.Block)
		if reply {
			labels = append(labels, askReplyLabel)
			continue
		}
		labels = append(labels, "on "+label)
	}
	return counted(len(comments), "comment") + ": " + strings.Join(labels, ", ")
}

func (d *askDocState) fromCard() int {
	n := 0
	for _, a := range d.Answers {
		if a.Card {
			n++
		}
	}
	return n
}
