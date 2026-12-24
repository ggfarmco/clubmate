package main

import (
	"context"
	"errors"
	"slices"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

var (
	errAskedArgs = errors.New("invalid_params: give session and exactly one of request and turn")
	errAskedLog  = errors.New("the log of the session could not be read")
)

func (a *app) askedCommand(_ context.Context, cmd pluginsdk.CommandRun, args agentsapi.AskedArgs) (any, error) {
	if err := askCaller(cmd); err != nil {
		return nil, err
	}
	if args.Session == "" || (args.Request == "") == (args.Turn <= 0) {
		return nil, errAskedArgs
	}
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if errors.Is(err, errNoSession) {
		return readAnswer(answerFacts{}), nil
	}
	if err != nil {
		return nil, err
	}
	facts, err := s.answerFacts(args)
	if err != nil {
		return nil, err
	}
	return readAnswer(facts), nil
}

func (s *session) answerFacts(args agentsapi.AskedArgs) (answerFacts, error) {
	defer s.lockLoaded()()
	if !s.loaded {
		return answerFacts{}, errAskedLog
	}
	f := answerFacts{Closed: s.rec.closed()}
	if args.Request == "" {
		queue := s.queue
		if s.sending != nil {
			queue = append(slices.Clone(queue), *s.sending)
		}
		f.Turn = turnFactsOf(s.turns, queue, args.Turn)
		return f, nil
	}
	if _, d := s.askDocs.Find(args.Request); d != nil {
		f.Doc = d.Clone()
		return f, nil
	}
	i, ok := s.index[key(entryElicitation, args.Request)]
	if !ok || s.entries[i].Elicitation == nil {
		return f, nil
	}
	en := s.entries[i]
	f.Card = &cardFacts{
		Asked: *en.Elicitation, Response: en.Response, At: en.AnsweredAt, By: en.answeredBy,
		Pending: s.perms[en.ID] != nil || en.replied, InDoc: len(en.pressed().presses) > 0, Completed: en.Completed,
	}
	return f, nil
}

func turnFactsOf(turns []turnInfo, queue []queuedPrompt, turn int) *turnFacts {
	at := slices.IndexFunc(turns, func(t turnInfo) bool { return t.Turn == turn })
	if at < 0 {
		return nil
	}
	f := &turnFacts{Ended: turns[at].endedAt}
	for _, t := range turns {
		if t.Turn <= turn || t.opener == nil {
			continue
		}
		if f.Next == nil {
			f.Next, f.NextEnded = t.opener, t.endedAt
		} else {
			f.Later = append(f.Later, *t.opener)
		}
		f.Later = append(f.Later, t.joined...)
	}
	for _, q := range queue {
		f.Queued = append(f.Queued, saidPrompt{At: q.At, Text: q.Text, Answers: q.Answers})
	}
	return f
}
