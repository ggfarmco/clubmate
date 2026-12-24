package main

import (
	"encoding/json"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

const (
	answerFirst = 5 * time.Second
	answerMost  = time.Hour
	answerKeep  = 24 * time.Hour

	whyAsksElse = "the session asks something else"
)

func askRef(session, request string, turn int) string {
	args := agentsapi.AskedArgs{Session: session, Request: request}
	if request == "" {
		args.Turn = turn
	}
	raw, err := json.Marshal(args)
	if err != nil || request == "" && turn <= 0 {
		return ""
	}
	return string(raw)
}

func refOf(ev ExecEvent, row agentsapi.Session) string {
	switch {
	case ev.Doc != nil && ev.Doc.State == agentsapi.AskWaitNone && row.Asks:
		return askRef(row.ID, "", row.Turns)
	case ev.Doc != nil:
		return askRef(row.ID, ev.Doc.Request, row.Turns)
	}
	return askRef(row.ID, ev.Request, row.Turns)
}

func (r Request) otherQuestion(ev ExecEvent) bool {
	if r.Doc != nil && ev.Doc != nil && r.Doc.State == agentsapi.AskWaitNone {
		return false
	}
	return r.ExecRequest != ev.Request || r.Ref != "" && ev.Ref != "" && r.Ref != ev.Ref
}

func (r Request) overtaken(now time.Time) Request {
	r.Verdict = &Verdict{Kind: verdictDropped, Notes: whyAsksElse, By: userLocal, At: now}
	return r
}

func (r Request) answerUnread() bool {
	return r.Kind == requestQuestion && r.Verdict != nil && r.Ref != "" && r.Answer == nil
}

func readAsked(got agentsapi.Asked, err error, closed, now time.Time, p pause) *RequestAnswer {
	switch {
	case err == nil && got.State != "" && got.State != agentsapi.AskedOpen:
		return &got
	case now.Sub(closed) >= answerKeep && p.step >= answerMost:
		return &RequestAnswer{State: agentsapi.AskedGone}
	}
	return nil
}
