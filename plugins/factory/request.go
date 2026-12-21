package main

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
)

const (
	requestGate     = "gate"
	requestQuestion = "question"

	markGivenBack = "given back"
)

var (
	errUserOnlyGiveBack  = errors.New("only the user can take a gate back")
	errUserOnlyMarkRead  = errors.New("only the user can mark a verdict read")
	errNothingToGiveBack = errors.New("no gate of this card was decided by a fallback")
	errNothingToRead     = errors.New("no verdict of a fallback on this card waits to be read")
)

type Request struct {
	ID            string        `json:"id"`
	Card          string        `json:"card"`
	Step          string        `json:"step"`
	Kind          string        `json:"kind"`
	From          Address       `json:"from,omitempty"`
	To            Address       `json:"to"`
	Decider       Address       `json:"decider,omitempty"`
	Ran           string        `json:"ran,omitempty"`
	Fallback      *Fallback     `json:"fallback,omitempty"`
	Created       time.Time     `json:"created"`
	Deadline      *time.Time    `json:"deadline,omitempty"`
	Paused        bool          `json:"paused,omitempty"`
	PausedLeft    time.Duration `json:"pausedLeft,omitempty"`
	WaitsForLimit bool          `json:"waitsForLimit,omitempty"`
	LimitBack     *time.Time    `json:"limitBack,omitempty"`
	Verdict       *Verdict      `json:"verdict,omitempty"`
	GivenBack     bool          `json:"givenBack,omitempty"`
	Read          bool          `json:"read,omitempty"`
	Run           string        `json:"run,omitempty"`
	ExecRequest   string        `json:"execRequest,omitempty"`
	DeciderRun    string        `json:"deciderRun,omitempty"`
	Started       bool          `json:"started,omitempty"`
	Ask           string        `json:"ask,omitempty"`
	Form          *Question     `json:"form,omitempty"`
	StartFails    int           `json:"startFails,omitempty"`
}

type Verdict struct {
	Kind       string    `json:"kind"`
	To         string    `json:"to,omitempty"`
	Notes      string    `json:"notes,omitempty"`
	By         Address   `json:"by"`
	At         time.Time `json:"at"`
	ByFallback bool      `json:"byFallback,omitempty"`
	Ran        string    `json:"ran,omitempty"`
}

func (a *app) dueRequests(ctx context.Context, ws string, now time.Time, away, limited bool) ([]Request, error) {
	return a.dueRequestsBy(ctx, ws, now, away, func(Address) bool { return limited })
}

func (a *app) dueRequestsBy(ctx context.Context, ws string, now time.Time, away bool, limited func(Address) bool) ([]Request, error) {
	due, err := a.handOver(ctx, ws, now, away, limited)
	for _, r := range due {
		a.emitGateWaits(ctx, ws, r)
	}
	return due, err
}

func giveBackCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args cardArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyGiveBack
	}
	ws := cmd.WorkspaceID
	now := a.now()
	var opened Request
	c, _, err := a.store.mutateGate(ctx, ws, args.Card, func(c *Card, put func(Request) Request) error {
		old, ok := a.lastByFallback(ws, c.ID, func(r Request) bool { return !r.GivenBack })
		if !ok {
			return errNothingToGiveBack
		}
		old.GivenBack = true
		old.Read = true
		put(old)
		opened = put(Request{
			Card:      c.ID,
			Step:      old.Step,
			Kind:      requestGate,
			From:      old.From,
			To:        userLocal,
			Decider:   userLocal,
			Created:   now,
			GivenBack: true,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	stored, err := a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: userLocal, Step: opened.Step, Text: markGivenBack}})
	if err != nil {
		return nil, err
	}
	a.emitGateWaits(ctx, ws, opened)
	return gateReply{Card: a.withColumn(ws, c), Request: opened, Entries: stored}, nil
}

func markReadCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args cardArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyMarkRead
	}
	ws := cmd.WorkspaceID
	var read Request
	c, _, err := a.store.mutateGate(ctx, ws, args.Card, func(c *Card, put func(Request) Request) error {
		r, ok := a.lastByFallback(ws, c.ID, func(r Request) bool { return !r.Read })
		if !ok {
			if c.Landing != nil && c.Landing.Gateless && !c.Landing.Read && c.Landing.Commit != "" {
				c.Landing.Read = true
				return nil
			}
			return errNothingToRead
		}
		r.Read = true
		read = put(r)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return gateReply{Card: a.withColumn(ws, c), Request: read, Entries: []Entry{}}, nil
}

func (a *app) handOver(ctx context.Context, ws string, now time.Time, away bool, limited func(Address) bool) ([]Request, error) {
	if err := a.store.ensure(ctx, ws); err != nil {
		return nil, err
	}
	defer a.store.lock(ws)()
	var changed, due []Request
	var stands []stoodMark
	for _, r := range a.store.allRequests(ws) {
		if r.Verdict != nil || r.Paused || r.Fallback == nil || !a.cardOpen(ws, r.Card) {
			continue
		}
		passed := r.Deadline != nil && !now.Before(*r.Deadline)
		if !passed && away && isUserAddress(r.To) && r.Deadline != nil {
			r.Deadline = &now
			passed = true
		}
		held := limited(r.Fallback.To)
		var runtime string
		var back *time.Time
		if held {
			runtime, _ = a.runtimeOf(ws, r.Fallback.To)
			_, back = a.limitedFor(runtime)
		}
		switch {
		case !passed && r.WaitsForLimit && !held:
			r.WaitsForLimit, r.LimitBack = false, nil
			changed = append(changed, r)
			stands = append(stands, stoodMark{card: r.Card})
		case !passed:
		case held && !r.WaitsForLimit:
			r.WaitsForLimit, r.LimitBack = true, back
			changed = append(changed, r)
			stands = append(stands, stoodMark{card: r.Card, runtime: runtime, start: true})
		case held:
		default:
			stands = append(stands, stoodMark{card: r.Card})
			r.WaitsForLimit, r.LimitBack = false, nil
			r.To = r.Fallback.To
			r.Deadline = nil
			changed = append(changed, r)
			due = append(due, r)
		}
	}
	if err := a.store.logHandOverLocked(ctx, ws, changed, now); err != nil {
		return nil, err
	}
	if err := a.store.writeRequests(ctx, ws, changed); err != nil {
		return nil, err
	}
	a.store.keepRequests(ws, changed)
	for _, m := range stands {
		if m.start {
			a.store.standStartLocked(ctx, ws, m.card, m.runtime, now)
			continue
		}
		a.store.standEndLocked(ctx, ws, m.card, now)
	}
	return due, nil
}

type stoodMark struct {
	card    string
	runtime string
	start   bool
}

func (a *app) cardOpen(ws, card string) bool {
	c, ok := a.store.card(ws, card)
	return ok && c.State != stateDone && c.State != stateWontDo
}

func (a *app) lastByFallback(ws, card string, keep func(Request) bool) (Request, bool) {
	for _, r := range slices.Backward(a.store.requestsOf(ws, card)) {
		if r.Kind == requestGate && r.Verdict != nil && r.Verdict.ByFallback && keep(r) {
			return r, true
		}
	}
	return Request{}, false
}

func (a *app) emitGateWaits(ctx context.Context, ws string, r Request) {
	c, ok := a.store.card(ws, r.Card)
	if !ok {
		return
	}
	a.emit(ctx, topicGateWaits, GateWaits{
		Workspace: ws,
		Card:      r.Card,
		Board:     c.Board,
		Step:      r.Step,
		Decider:   string(r.To),
		Deadline:  r.Deadline,
	})
}

func (s *store) request(ws, id string) (Request, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return Request{}, false
	}
	r, ok := st.requests[id]
	return r.clone(), ok
}

func (s *store) requestsOf(ws, card string) []Request {
	return s.requestsWhere(ws, func(r Request) bool { return r.Card == card })
}

func (s *store) allRequests(ws string) []Request {
	return s.requestsWhere(ws, func(Request) bool { return true })
}

func (s *store) requestsWhere(ws string, keep func(Request) bool) []Request {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return nil
	}
	var out []Request
	for _, r := range st.requests {
		if keep(r) {
			out = append(out, r.clone())
		}
	}
	slices.SortFunc(out, func(x, y Request) int {
		return cmp.Or(x.Created.Compare(y.Created), cmp.Compare(x.ID, y.ID))
	})
	return out
}

func (s *store) mutateGate(ctx context.Context, ws, cardID string, fn func(c *Card, put func(Request) Request) error) (Card, []Request, error) {
	if err := s.ensure(ctx, ws); err != nil {
		return Card{}, nil, err
	}
	defer s.lock(ws)()
	c, ok := s.card(ws, cardID)
	if !ok {
		return Card{}, nil, errCardNotFound
	}
	var puts []Request
	put := func(r Request) Request {
		if r.ID == "" {
			r.ID = id.New("fr")
		}
		r.Card = cardID
		puts = append(puts, r.clone())
		return r
	}
	if err := fn(&c, put); err != nil {
		return Card{}, nil, err
	}
	if err := s.writeRequests(ctx, ws, puts); err != nil {
		return Card{}, nil, err
	}
	c.ID = cardID
	c.Updated = s.now()
	if err := s.putCardLocked(ctx, ws, c, c.Updated, puts); err != nil {
		s.restoreRequests(ctx, ws, puts)
		return Card{}, nil, err
	}
	s.keepRequests(ws, puts)
	s.touched(ws, cardID, "")
	return c, puts, nil
}

func (s *store) writeRequests(ctx context.Context, ws string, rs []Request) error {
	for i, r := range rs {
		if err := s.h.StorageSet(ctx, reqKey(ws, r.ID), r); err != nil {
			s.restoreRequests(ctx, ws, rs[:i])
			return err
		}
	}
	return nil
}

func (s *store) restoreRequests(ctx context.Context, ws string, rs []Request) {
	for _, r := range rs {
		if old, ok := s.request(ws, r.ID); ok {
			_ = s.h.StorageSet(ctx, reqKey(ws, r.ID), old)
			continue
		}
		_ = s.h.StorageDelete(ctx, reqKey(ws, r.ID))
	}
}

func (s *store) keepRequests(ws string, rs []Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range rs {
		s.state[ws].requests[r.ID] = r.clone()
		s.touched(ws, r.Card, "")
	}
}

func (r Request) clone() Request {
	if r.Fallback != nil {
		fallback := *r.Fallback
		r.Fallback = &fallback
	}
	if r.Deadline != nil {
		at := *r.Deadline
		r.Deadline = &at
	}
	if r.LimitBack != nil {
		at := *r.LimitBack
		r.LimitBack = &at
	}
	if r.Verdict != nil {
		v := *r.Verdict
		r.Verdict = &v
	}
	return r
}

func isUserAddress(a Address) bool {
	kind, _, err := ParseAddress(string(a))
	return err == nil && kind == addrUser
}
