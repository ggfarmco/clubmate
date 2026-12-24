package main

import (
	"context"
	"errors"
	"fmt"
)

func keepRef(ev ExecEvent, r *Request) {
	if ev.Ref != "" {
		r.Ref = ev.Ref
	}
}

func (a *app) readAnswers(ctx context.Context, ws string) (more bool, err error) {
	var errs []error
	for _, r := range a.store.allRequests(ws) {
		if ctx.Err() != nil {
			break
		}
		if !r.answerUnread() || a.answerWaits(r.ID) {
			continue
		}
		acting, ok := a.cardAction(ctx, ws, r.Card)
		if !ok {
			continue
		}
		got, err := a.exec.AnswerOf(acting, ws, r.Ref)
		answer := readAsked(got, err, r.Verdict.At, a.now(), a.answerPause(r.ID))
		if answer == nil {
			a.answerLater(r.ID)
			if err != nil {
				errs = append(errs, fmt.Errorf("the answer to request %s: %w", r.ID, err))
			}
			if errors.Is(err, context.DeadlineExceeded) {
				break
			}
			continue
		}
		if err := a.store.keepAnswer(acting, ws, r, answer); err != nil {
			a.answerLater(r.ID)
			errs = append(errs, fmt.Errorf("save the answer to request %s: %w", r.ID, err))
			continue
		}
		a.answerRead(r.ID)
	}
	return false, errors.Join(errs...)
}

func (a *app) answerWaits(request string) bool {
	return a.now().Before(a.answerPause(request).until)
}

func (a *app) answerPause(request string) pause {
	a.pl.mu.Lock()
	defer a.pl.mu.Unlock()
	return a.pl.unread[request]
}

func (a *app) answerLater(request string) {
	a.pl.mu.Lock()
	defer a.pl.mu.Unlock()
	a.pl.unread[request] = a.pl.unread[request].longer(a.now(), answerFirst, answerMost)
}

func (a *app) answerRead(request string) {
	a.pl.mu.Lock()
	defer a.pl.mu.Unlock()
	delete(a.pl.unread, request)
}

func (s *store) keepAnswer(ctx context.Context, ws string, read Request, answer *RequestAnswer) error {
	err := s.changeRequest(ctx, ws, read, func(cur *Request) bool {
		if !cur.answerUnread() || cur.Ref != read.Ref {
			return false
		}
		cur.Answer = answer
		return true
	})
	if errors.Is(err, errCardNotFound) {
		return nil
	}
	return err
}
