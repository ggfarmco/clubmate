package main

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"clubmate/plugins/agents/internal/askdoc"
	"clubmate/plugins/internal/agentsapi"
)

const (
	kindAskDoc    = "ask-doc"
	kindAskPicked = "ask-doc/picked"
	kindAskClosed = "ask-doc/closed"
	entryAskDoc   = "askdoc"
)

var (
	errAskReason    = errors.New("a dismissed ask doc needs a reason")
	errAskUser      = errors.New("only the user answers an ask doc")
	errAskNoDoc     = errors.New("no such ask doc in this session")
	errAskExcerpt   = errors.New("not an excerpt of this ask doc")
	errAskAsideTo   = errors.New("an aside of this ask doc goes to its first target or to the doc's note")
	errAskAsideAnch = errors.New("an aside of an ask doc needs a question, an option or a block")
	errAskNotHeld   = errors.New("this ask doc is not being sent")
	errAskNoReject  = errors.New("this ask doc is not closed for a reason")
	errAskNoChange  = errors.New("the answers of this ask doc can not change now")
	errAskSame      = errors.New("no answer changed")
)

type askDocState = askdoc.State

type askPress struct {
	Request string `json:"request"`
	Last    int    `json:"last"`
}

type askedFacts struct {
	Press    elicitationPress
	Turn     int
	Doc      bool
	AnyDoc   bool
	Reopened bool
	Here     bool
	Working  bool
	Latest   bool
}

func askedOf(f askedFacts) (state string, waits bool) {
	waits = f.Latest && !f.AnyDoc && !f.Reopened && !f.Press.Over
	switch {
	case f.Doc:
		return askedLanded, waits
	case f.Here:
		return askedHere, waits
	case f.Reopened, !f.Latest:
		return askedClosed, waits
	case f.Working && f.Press.inWindow(f.Turn):
		return askedWriting, waits
	}
	return askedNone, waits
}

func (s *session) applyAskDoc(e envelope) {
	var p askdoc.Payload
	if json.Unmarshal(e.Payload, &p) != nil || p.Request == "" {
		return
	}
	if !s.askDocs.Add(p, e.TS, e.Turn) {
		return
	}
	if _, d := s.askDocs.Find(p.Request); d != nil {
		d.Agent = agentLabel(s.rec.Agent)
	}
	s.upsert(entryAskDoc, p.Request, e.Turn).AskDoc = &askDocEntry{Request: p.Request}
	s.syncAskDocs()
	s.rec.awaitDoc(s.waitingPress())
}

func (s *session) applyAskPicked(e envelope) {
	var p askdoc.Picked
	if json.Unmarshal(e.Payload, &p) != nil {
		return
	}
	if s.askDocs.Pick(p) {
		s.touchAskDoc(p.Request)
	}
}

func (s *session) applyAskClosed(e envelope) {
	var p askdoc.Closed
	if json.Unmarshal(e.Payload, &p) != nil {
		return
	}
	touched := s.askDocs.Close(p, e.TS, e.Turn)
	for _, request := range touched {
		s.touchAskDoc(request)
	}
	if len(touched) > 0 {
		s.syncAskDocs()
	}
}

func (s *session) touchAskDoc(request string) {
	if i, ok := s.index[key(entryAskDoc, request)]; ok {
		s.touch(s.entries[i])
	}
}

func (s *session) syncAskDocs() {
	sum := s.askDocs.Summary()
	s.rec.AskHoldUntil = sum.HoldUntil
	s.rec.AskDocs = sum.Requests
	s.rec.AskDocLine = ""
	switch {
	case sum.Rejected:
		s.rec.AskDocLine = askWriteWhy
	case sum.Questions > 0:
		s.rec.AskDocLine = counted(sum.Questions, "question")
	}
}

func (t *transcriptState) waitingPress() *askPress {
	en, p := t.lastPress()
	if en == nil {
		return nil
	}
	if _, waits := askedOf(t.askedFacts(en, *p)); !waits {
		return nil
	}
	return &askPress{Request: en.ID, Last: p.last()}
}

func (r *record) awaitDoc(p *askPress) { r.AskPress = p }

func (r record) askDocWaits() bool {
	return r.turnEnded() && slices.ContainsFunc(r.AskDocs, func(request string) bool { return !slices.Contains(r.ParkedDocs, request) })
}

func (r record) askDocOpen() bool {
	return r.turnEnded() && len(r.AskDocs) > 0
}

func (r *record) parkDocs() { r.ParkedDocs = slices.Clone(r.AskDocs) }

func (r *record) raiseDocs() { r.ParkedDocs = nil }

func (r record) askNoDoc() bool {
	return r.Card != nil && r.AskPress != nil && !r.askDocWaits() && r.AskHoldUntil.IsZero() && (r.Status == statusDone || r.Status == statusIdle)
}

func (r record) askKeepsOpen(stepOver bool) bool {
	return !r.AskHoldUntil.IsZero() || (r.askDocOpen() || r.askNoDoc()) && !(stepOver && r.Card != nil)
}

func (r record) askMayWait() bool {
	return r.Card != nil && !r.closed() && (r.AskPress != nil || len(r.AskDocs) > 0 || !r.AskHoldUntil.IsZero())
}

func (s *session) askWait() *agentsapi.AskWait {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if !s.rec.askMayWait() {
		return nil
	}
	for _, d := range slices.Backward(s.askDocs) {
		if w := askDocWait(d, s.rec.turnEnded() || s.turn > d.Turn); w != nil {
			w.Notice, w.NoticeUntil = s.askUI.notice(d.Request)
			return w
		}
	}
	en, p := s.lastPress()
	if en == nil || s.rec.AskPress == nil {
		return nil
	}
	w := &agentsapi.AskWait{Request: en.ID, Questions: p.Questions, Answered: len(p.Picks), Since: p.At, Words: askWaitWords(*p, agentLabel(s.rec.Agent))}
	switch {
	case s.rec.askNoDoc():
		w.State = agentsapi.AskWaitNone
		if s.rec.Asks {
			w.Title = s.rec.Question
		}
		if s.lastEnd.After(w.Since) {
			w.Since = s.lastEnd
		}
	case !s.rec.turnEnded() && p.inWindow(s.turn):
		w.State = agentsapi.AskWaitWriting
	default:
		return nil
	}
	return w
}

func askDocCount(d *askDocState) [2]int {
	answered, _ := d.Counts()
	return [2]int{answered, len(d.LiveComments())}
}

func askDocWait(d *askDocState, sent bool) *agentsapi.AskWait {
	answered, _ := d.Counts()
	w := &agentsapi.AskWait{Request: d.Request, Title: d.Title, Questions: len(d.Doc.Questions), Answered: answered, Carried: d.FromCard(), Comments: len(d.LiveComments()), Since: d.At, Words: agentsapi.AskWaitWords{Open: askCardOpen}}
	switch {
	case d.Held():
		w.State, w.HoldUntil, w.HoldMs = agentsapi.AskWaitHeld, d.HoldUntil, askHold.Milliseconds()
	case !sent:
		return nil
	case d.State == askdoc.Rejected:
		w.State, w.Since = agentsapi.AskWaitWhy, d.ClosedAt
	case d.Waits() && d.ChangeOf == "":
		w.State = agentsapi.AskWaitWaits
	default:
		return nil
	}
	return w
}

func (ui *askSessionUI) notice(request string) (string, time.Time) {
	if ui == nil || ui.Notice == nil || ui.Notice.Request != request {
		return "", time.Time{}
	}
	until := ui.At.Add(askNoticeShown)
	if !time.Now().Before(until) {
		return "", time.Time{}
	}
	return ui.Notice.Text, until
}
