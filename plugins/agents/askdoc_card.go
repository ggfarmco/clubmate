package main

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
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
	askWithdrawHead = "✕ Withdrawn"
	askWithdrawLine = "Claude closed it, no answers sent"
	askHoldLine     = "Sending in %d s…"
	askHoldWord     = "sending %d s"
	askUndoWord     = "Undo"
	askUndoKey      = "⌘Z"
	askChangeWord   = "Change answers"
	askReopenWord   = "Reopen doc"
	askSendNowWord  = "Send now"
	askNextKey      = "⌥N"
	askNextWord     = "Next waiting →"
	askNextLead     = "Next waiting: "
	askRejectHead   = "✕ Not this approach"
	askRejectWaits  = "waiting for your reason · nothing sent"
	askRejectSent   = "no answers sent · reason sent"
	askChangedHead  = "✎ Changed answers"
	askChangedAfter = "sent after the first answers"
	askChangedAt    = "changed %s"
	askWriteWhy     = "write why"
	askWhyLead      = "Not this approach:"
	askDockHeld     = "Sending your answers in %d s"
	askDockSent     = "Sent · Claude has your answers"
	askDockReason   = "Doc closed · Claude waits for your reason"
	askWhyChip      = "Why not this approach · goes to Claude"
	askWhySend      = "Send to Claude"
	askQueueWord    = "Queue"
	askQueueCaption = "Queued after your answers · Undo keeps it here, unsent"
	askUndoneText   = "Send undone · nothing went to Claude"
	askHeaderHeld   = "Sending in %d s"
	askHeaderWhy    = "Write why"
	askDockShort    = "Sending in %d s"
	askNextLine     = "Next: "
	askWhyCaption   = "Sends with a line that you rejected the doc · × on the chip reopens it"
	askQueuedHead   = "Queued after your answers"

	askDockKindHeld   = "held"
	askDockKindSent   = "sent"
	askDockKindReason = "reason"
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
	State      string          `json:"state"`
	HoldUntil  time.Time       `json:"holdUntil,omitzero"`
	HoldMs     int64           `json:"holdMs,omitempty"`
	HoldLine   string          `json:"holdLine,omitempty"`
	Actions    []askActionView `json:"actions,omitempty"`
	Head       string          `json:"head"`
	Rows       []askRecordRow  `json:"rows,omitempty"`
	Comments   string          `json:"comments,omitempty"`
	DocNote    string          `json:"docNote,omitempty"`
	Reason     string          `json:"reason,omitempty"`
	Sent       string          `json:"sent,omitempty"`
	Prompt     string          `json:"prompt,omitempty"`
	PromptLink string          `json:"promptLink"`
	Open       string          `json:"open"`
	Key        string          `json:"key"`
}

type askRecordRow struct {
	Number int    `json:"number"`
	Header string `json:"header"`
	Prefix string `json:"prefix,omitempty"`
	Text   string `json:"text"`
	Note   string `json:"note,omitempty"`
	Was    string `json:"was,omitempty"`
}

type askActionView struct {
	Op    string `json:"op"`
	Label string `json:"label"`
	Key   string `json:"key,omitempty"`
}

type askDockNext struct {
	Session string `json:"session"`
	Label   string `json:"label"`
	Key     string `json:"key"`
	Line    string `json:"line,omitempty"`
}

type askDockView struct {
	Kind      string          `json:"kind"`
	Request   string          `json:"request"`
	Title     string          `json:"title"`
	Line      string          `json:"line,omitempty"`
	Short     string          `json:"short,omitempty"`
	HoldUntil time.Time       `json:"holdUntil,omitzero"`
	HoldMs    int64           `json:"holdMs,omitempty"`
	Next      *askDockNext    `json:"next,omitempty"`
	Actions   []askActionView `json:"actions,omitempty"`
	Close     bool            `json:"close,omitempty"`
}

type askComposerView struct {
	Request string `json:"request"`
	Chip    string `json:"chip,omitempty"`
	Send    string `json:"send"`
	Caption string `json:"caption,omitempty"`
}

type askDraftView struct {
	Request string `json:"request"`
	Text    string `json:"text"`
	ID      string `json:"id"`
}

type askNoticeView struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Request string `json:"-"`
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
	now := time.Now()
	live := !v.Session.closed() && v.Session.HandoffTo == ""
	v.Entries = slices.DeleteFunc(v.Entries, func(en *entry) bool {
		if en.Kind != entryAskDoc {
			return false
		}
		i := slices.IndexFunc(docs, func(d *askDocState) bool { return d.Request == en.ID })
		if i < 0 {
			return false
		}
		if askHidden(docs[i]) {
			return true
		}
		en.AskDoc = askEntryOf(docs[i], many, askEntryCtx{Docs: docs, Now: now, Live: live})
		return false
	})
	ui := s.askUIView()
	if ui.Draft != nil {
		v.AskDraft = ui.Draft
	}
	if ui.Notice != nil && now.Sub(ui.At) < askNoticeShown {
		v.AskNotice = ui.Notice
	}
	v.AskDock, v.AskComposer = a.askDockOf(v, s, docs, ui, now)
	if v.AskDock != nil {
		return
	}
	for _, d := range docs {
		if d.waits() {
			v.AskBar = askBarOf(d, many)
			return
		}
	}
}

func askHidden(d *askDocState) bool {
	return d.ChangeOf != "" && d.State == askCancelled
}

func askLeftSeconds(until, now time.Time) int {
	left := until.Sub(now)
	return max(0, int((left+time.Second-1)/time.Second))
}

func (a *app) askDockOf(v *transcriptView, s *session, docs []*askDocState, ui askSessionUI, now time.Time) (*askDockView, *askComposerView) {
	rec := v.Session
	var next *askNextDoc
	nextOf := func() *askNextDoc {
		if next == nil {
			next = askNextOf(rec, a.infos(rec.Workspace))
		}
		return next
	}
	for _, d := range docs {
		if !d.held() {
			continue
		}
		dock := &askDockView{
			Kind: askDockKindHeld, Request: d.Request, Title: askDockHeld, Short: askDockShort, Line: askHeldParts(d, docs), HoldUntil: d.HoldUntil, HoldMs: askHold.Milliseconds(),
			Actions: []askActionView{{Op: opUndo, Label: askUndoWord, Key: askUndoKey}, {Op: opSendNow, Label: askSendNowWord}},
		}
		if n := nextOf(); n != nil {
			dock.Next = &askDockNext{Session: n.Session, Label: askNextWord, Key: askNextKey}
		}
		return dock, &askComposerView{Request: d.Request, Send: askQueueWord, Caption: askQueueCaption}
	}
	for _, d := range docs {
		if d.State == askRejected {
			dock := &askDockView{Kind: askDockKindReason, Request: d.Request, Title: askDockReason, Actions: []askActionView{{Op: opReopen, Label: askReopenWord}}}
			return dock, &askComposerView{Request: d.Request, Chip: askWhyChip, Send: askWhySend, Caption: askWhyCaption}
		}
	}
	d := askLastAnswered(docs)
	if d == nil || ui.Seen[d.Request] || s.askReplied(d.SentTurn) {
		return nil, nil
	}
	dock := &askDockView{Kind: askDockKindSent, Request: d.Request, Title: askDockSent, Close: true}
	if n := nextOf(); n != nil {
		dock.Next = &askDockNext{Session: n.Session, Label: askNextLead + strings.TrimPrefix(n.Label, "→ "), Key: askNextKey, Line: askNextLine + n.Title}
	}
	return dock, nil
}

func askLastAnswered(docs []*askDocState) *askDocState {
	var last *askDocState
	for _, d := range docs {
		if d.State == askAnswered && (last == nil || d.ClosedAt.After(last.ClosedAt)) {
			last = d
		}
	}
	return last
}

func (s *session) askReplied(turn int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.entries, func(en *entry) bool {
		return en.Turn > turn && en.Kind == entryAgent && strings.TrimSpace(en.Text) != ""
	})
}

func askHeldParts(d *askDocState, docs []*askDocState) string {
	if base := askBaseOf(d, docs); d.ChangeOf != "" && base != nil {
		return counted(askChangeCount(base, d), "change")
	}
	return askSentParts(d)
}

func askHeaderWord(rec record) string {
	switch {
	case rec.closed():
		return ""
	case !rec.AskHoldUntil.IsZero():
		return askHeaderHeld
	case rec.AskDocLine == askWriteWhy:
		return askHeaderWhy
	}
	return ""
}

func askHolding(rec record) bool {
	return !rec.closed() && !rec.AskHoldUntil.IsZero()
}

func askSentParts(d *askDocState) string {
	answered, _ := d.counts()
	parts := []string{counted(answered, "answer")}
	if n := len(d.liveComments()); n > 0 {
		parts = append(parts, counted(n, "comment"))
	}
	if n := d.notes(); n > 0 {
		parts = append(parts, counted(n, "note"))
	}
	return strings.Join(parts, " · ")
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

type askEntryCtx struct {
	Docs []*askDocState
	Now  time.Time
	Live bool
}

func askEntryOf(d *askDocState, many bool, c askEntryCtx) *askDocEntry {
	e := &askDocEntry{Request: d.Request}
	if d.waits() {
		e.Card = askCardOf(d, many)
		return e
	}
	e.Record = askRecordOf(d, c)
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

func askRecordOf(d *askDocState, c askEntryCtx) *askRecordView {
	answered, skipped := d.counts()
	r := &askRecordView{State: d.State, Prompt: d.Prompt, PromptLink: askPromptLink, Open: askCardOpen, Key: askOpenKey}
	comments := d.liveComments()
	counts := func() []string {
		head := []string{fmt.Sprintf("%d of %d", answered+skipped, len(d.Doc.Questions))}
		if n := len(comments); n > 0 {
			head = append(head, counted(n, "comment"))
		}
		if n := d.notes(); n > 0 {
			head = append(head, counted(n, "note"))
		}
		return head
	}
	base := askBaseOf(d, c.Docs)
	switch {
	case d.ChangeOf != "" && base != nil && (d.State == askAnswered || d.held()):
		n := askChangeCount(base, d)
		head := []string{askChangedHead, d.Title, counted(n, "change"), askChangedAfter}
		if d.held() {
			head[0] = fmt.Sprintf(askHoldLine, askLeftSeconds(d.HoldUntil, c.Now))
			head = head[:3]
			askHoldOf(r, d)
		}
		r.Head = strings.Join(head, " · ")
		r.Rows = askChangeRows(base, d)
	case d.held():
		r.Head = strings.Join(append([]string{fmt.Sprintf(askHoldLine, askLeftSeconds(d.HoldUntil, c.Now)), d.Title}, counts()...), " · ")
		r.Rows = askRecordRows(d)
		askHoldOf(r, d)
	case d.State == askAnswered:
		head := append([]string{askAnsweredHead, d.Title}, counts()...)
		if !d.ChangedAt.IsZero() {
			head = append(head, fmt.Sprintf(askChangedAt, d.ChangedAt.Local().Format(clockForm)))
		}
		r.Head = strings.Join(head, " · ")
		r.Rows = askRecordRows(d)
		r.Comments = askRecordComments(d, comments)
		if d.DocNote != "" {
			r.DocNote = d.DocNote
		}
		if c.Live && askChangeable(d, c.Docs) {
			r.Actions = []askActionView{{Op: opChange, Label: askChangeWord}}
		}
	case d.State == askRejected:
		r.Head = strings.Join([]string{askRejectHead, d.Title, askRejectWaits}, " · ")
		r.Actions = []askActionView{{Op: opReopen, Label: askReopenWord}}
	case d.State == askDismissed && d.Rejected:
		r.Head = strings.Join([]string{askRejectHead, d.Title, askRejectSent}, " · ")
	case d.State == askDismissed:
		r.Head = strings.Join([]string{askDismissHead, d.Title, "no answers sent"}, " · ")
		r.Reason = strconv.Quote(d.Reason)
		r.Sent = askSentReply
		if answered > 0 {
			r.Sent = fmt.Sprintf(askSentKept, counted(answered, "answer"))
		}
	default:
		r.Head = askCancelHead + " · " + d.Title
		switch {
		case d.Withdrawn:
			r.Head = strings.Join([]string{askWithdrawHead, d.Title, askWithdrawLine}, " · ")
		case d.Other:
			r.Head = strings.Join([]string{askOtherHead, d.Title, askOtherLine}, " · ")
		case d.By != "":
			r.Head = strings.Join([]string{askReplacedHead, d.Title, askReplacedLine}, " · ")
		}
	}
	return r
}

func askHoldOf(r *askRecordView, d *askDocState) {
	r.HoldUntil, r.HoldMs, r.HoldLine = d.HoldUntil, askHold.Milliseconds(), askHoldLine
	r.Actions = []askActionView{{Op: opUndo, Label: askUndoWord, Key: askUndoKey}}
	r.Prompt = ""
}

func askBaseOf(d *askDocState, docs []*askDocState) *askDocState {
	if d.Base == "" {
		return nil
	}
	i := slices.IndexFunc(docs, func(o *askDocState) bool { return o.Request == d.Base })
	if i < 0 {
		return nil
	}
	return docs[i]
}

func askChangeable(d *askDocState, docs []*askDocState) bool {
	if d.State != askAnswered || d.ChangeOf != "" {
		return false
	}
	i := slices.IndexFunc(docs, func(o *askDocState) bool { return o.Request == d.Request })
	return i >= 0 && !slices.ContainsFunc(docs[i+1:], func(o *askDocState) bool { return o.ChangeOf != d.Request })
}

func askChangeRows(base, d *askDocState) []askRecordRow {
	var rows []askRecordRow
	for _, ch := range askChanges(base, d) {
		row := askRecordRow{Number: ch.q.Number, Header: ch.q.Header, Text: ch.now}
		if ch.was != ch.now {
			row.Was = ch.was
		}
		if ch.note {
			row.Note = cmp.Or(ch.noteNow, askNoteRemoved)
		}
		rows = append(rows, row)
	}
	return rows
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
