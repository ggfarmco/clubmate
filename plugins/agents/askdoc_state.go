package main

import (
	"encoding/json"
	"errors"

	"clubmate/plugins/agents/internal/askdoc"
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

func (s *session) applyAskDoc(e envelope) {
	var p askdoc.Payload
	if json.Unmarshal(e.Payload, &p) != nil || p.Request == "" {
		return
	}
	if !s.askDocs.Add(p, e.TS, e.Turn) {
		return
	}
	s.upsert(entryAskDoc, p.Request, e.Turn).AskDoc = &askDocEntry{Request: p.Request}
	s.syncAskDocs()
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

func (r record) askDocWaits() bool {
	return r.turnEnded() && len(r.AskDocs) > 0
}
