package main

import (
	"context"
	"encoding/json"
	"reflect"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/editorcall"
)

const (
	askPressDoc   = "askdoc"
	askPressAgain = "askagain"
	askPressHere  = "answerhere"
)

type AskDocPage struct {
	Title string          `json:"title"`
	Path  string          `json:"path"`
	HTML  string          `json:"html"`
	State json.RawMessage `json:"state"`
}

type AskPress struct {
	Run     string
	Request string
	Action  string
	Answers []FieldAnswer
}

func (e *localExecutor) AskDoc(ctx context.Context, card, run, request string) (AskDocPage, error) {
	rec, err := e.runOnCard(card, run)
	if err != nil {
		return AskDocPage{}, err
	}
	var page AskDocPage
	err = e.callWithin(ctx, sessionLookupTimeout, cmdid.AgentsAskDoc, rec.Workspace, map[string]string{"session": rec.Session, "request": request}, &page)
	return page, err
}

func (e *localExecutor) AskPress(ctx context.Context, ev pluginsdk.UIEvent, card string, press AskPress) error {
	rec, err := e.runOnCard(card, press.Run)
	if err != nil {
		return err
	}
	answers := press.Answers
	if answers == nil {
		answers = []FieldAnswer{}
	}
	args := map[string]any{"session": rec.Session, "request": press.Request, "action": press.Action, "answers": answers}
	return e.askCall(ctx, ev, cmdid.AgentsElicitation, rec.Workspace, args, nil)
}

type AskReply struct {
	Request string          `json:"request"`
	Opened  json.RawMessage `json:"opened"`
}

func (e *localExecutor) AskEvent(ctx context.Context, ev pluginsdk.UIEvent, card, run, request, event string) (AskReply, error) {
	rec, err := e.runOnCard(card, run)
	if err != nil {
		return AskReply{}, err
	}
	var reply AskReply
	args := map[string]string{"session": rec.Session, "request": request, "event": event, "from": editorcall.From(ev), "requestId": ev.RequestID}
	err = e.askCall(ctx, ev, cmdid.AgentsAskDocEvent, rec.Workspace, args, &reply)
	return reply, err
}

func (e *localExecutor) askCall(ctx context.Context, ev pluginsdk.UIEvent, id, ws string, args, out any) error {
	if !ev.IsOwner() {
		return errUserOnlyAnswerCard
	}
	ctx, cancel := context.WithTimeout(ctx, execCallTimeout)
	defer cancel()
	return e.h.RunCommandFor(ctx, ev.Caller, id, ws, args, out)
}

func (e *localExecutor) runOnCard(card, run string) (runRecord, error) {
	rec, ok := e.recordOf(run)
	if !ok || card == "" || rec.Card != card {
		return runRecord{}, errUnknownRun
	}
	return rec, nil
}

func (e *localExecutor) AskWait(run string) *agentsapi.AskWait {
	e.mu.Lock()
	defer e.mu.Unlock()
	st, ok := e.runs[run]
	if !ok || st.doc == nil {
		return nil
	}
	w := *st.doc
	return &w
}

func (e *localExecutor) Look(run string) {
	rec, ok := e.recordOf(run)
	if !ok || !rec.Started || rec.Ended {
		return
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.refresh(e.ctx, rec.Session)
	}()
}

func (e *localExecutor) docEvent(run string, row agentsapi.Session) {
	changed := false
	rec := e.update(run, func(st *runState) {
		changed, st.doc = !reflect.DeepEqual(st.doc, row.AskWait), row.AskWait
	})
	if changed {
		e.emit(ExecEvent{Kind: execDoc, Workspace: rec.Workspace, Card: rec.Card, Run: run})
	}
}
