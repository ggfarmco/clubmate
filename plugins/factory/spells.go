package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"clubmate/pkg/id"
	councils "clubmate/plugins/factory/internal/council"
	"clubmate/plugins/internal/agentsapi"
)

const (
	stateDraft = "draft"

	maxSpells  = 500
	dropSpells = 100
)

type spell struct {
	At    time.Time `json:"at"`
	Step  string    `json:"step"`
	State string    `json:"state"`

	Limit *agentsapi.Limit `json:"limit,omitempty"`
}

type storedCard struct {
	Card
	Log     []spell  `json:"log,omitempty"`
	Council *council `json:"council,omitempty"`
	Ballot  *council `json:"ballot,omitempty"`
	Acts    acts     `json:"acts,omitzero"`
}

func (s *store) log(ws, card string) []spell {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return nil
	}
	return slices.Clone(st.logs[card])
}

func (s *store) putCardLocked(ctx context.Context, ws string, c *Card, at time.Time, puts []Request) error {
	s.settleWaitLocked(ctx, ws, c, at)
	*c = c.keepLimits()
	c.CapID = capIDOf(*c)
	c.Stopped = s.stoppedAt(ws, *c, at)
	log, _ := nextLog(s.log(ws, c.ID), *c, s.requestsWith(ws, c.ID, puts), at)
	if err := s.h.StorageSet(ctx, cardKey(ws, c.ID), storedCard{Card: *c, Log: log, Council: c.council, Ballot: c.ballot, Acts: c.acts}); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state[ws].cards[c.ID] = c.clone()
	s.state[ws].logs[c.ID] = log
	return nil
}

func capIDOf(c Card) string {
	if c.State != stateCapReached {
		return ""
	}
	return cmp.Or(c.CapID, id.New("fcap"))
}

func (s *store) stoppedAt(ws string, c Card, at time.Time) time.Time {
	if !stopped(c.State) {
		return time.Time{}
	}
	if old, ok := s.card(ws, c.ID); ok && stopped(old.State) {
		return old.Stopped
	}
	return at
}

func (s *store) logHandOverLocked(ctx context.Context, ws string, changed []Request, at time.Time) error {
	seen := map[string]bool{}
	for _, r := range changed {
		c, ok := s.card(ws, r.Card)
		if !ok || seen[r.Card] {
			continue
		}
		seen[r.Card] = true
		if _, moved := nextLog(s.log(ws, c.ID), c, s.requestsWith(ws, c.ID, changed), at); !moved {
			continue
		}
		if err := s.putCardLocked(ctx, ws, &c, at, changed); err != nil {
			return err
		}
	}
	return nil
}

func (s *store) startLogs(ctx context.Context, ws string) error {
	var missing []string
	for _, c := range s.cardsAll(ws) {
		if len(s.log(ws, c.ID)) == 0 && !closed(c.State) && (s.guard == nil || s.guard(noWait(ctx), ws, c.Board) == nil) {
			missing = append(missing, c.ID)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	defer s.lock(ws)()
	var errs []error
	for _, card := range missing {
		c, ok := s.card(ws, card)
		if !ok || len(s.log(ws, card)) > 0 || closed(c.State) {
			continue
		}
		if err := s.putCardLocked(ctx, ws, &c, s.now(), nil); err != nil {
			errs = append(errs, fmt.Errorf("card #%d: %w", c.Number, err))
			continue
		}
		s.touched(ws, card, "")
	}
	return errors.Join(errs...)
}

func (a *app) startLogs(ctx context.Context, ws string) {
	if err := a.store.startLogs(ctx, ws); err != nil {
		fmt.Fprintf(os.Stderr, "factory: start the time log in %s: %v\n", ws, err)
	}
}

func (s *store) requestsWith(ws, card string, puts []Request) []Request {
	reqs := s.requestsOf(ws, card)
	for _, p := range puts {
		if p.Card != card {
			continue
		}
		if i := slices.IndexFunc(reqs, func(r Request) bool { return r.ID == p.ID }); i >= 0 {
			reqs[i] = p
			continue
		}
		reqs = append(reqs, p)
	}
	return reqs
}

func nextLog(log []spell, c Card, reqs []Request, at time.Time) ([]spell, bool) {
	next := spell{At: at, Step: c.Step, State: spellState(c, reqs, at)}
	if next.State == stateWaitsForLimit {
		next.Limit = councils.CloneOf(cardLimit(c))
	}
	if len(log) > 0 {
		last := log[len(log)-1]
		if last.Step == next.Step && last.State == next.State {
			if next.Limit == nil || councils.SameLimit(last.Limit, next.Limit) {
				return log, false
			}
			log = slices.Clone(log)
			log[len(log)-1].Limit = next.Limit
			return log, true
		}
		if next.At.Before(last.At) {
			next.At = last.At
		}
	}
	if len(log) >= maxSpells {
		log = log[dropSpells:]
	}
	return append(slices.Clone(log), next), true
}

func spellState(c Card, reqs []Request, now time.Time) string {
	if c.Draft {
		return stateDraft
	}
	if k := c.atWork(); k != nil {
		return seatsState(c, k, reqs, now)
	}
	var kind string
	switch c.State {
	case stateWaitsForApproval:
		kind = requestGate
	case stateAsksYou:
		if _, closing := openClose(reqs); closing {
			return c.State
		}
		kind = requestQuestion
	default:
		return c.State
	}
	asked := false
	for _, r := range reqs {
		if r.Kind != kind || r.Step != c.Step || r.Verdict != nil || r.GivenBack {
			continue
		}
		if isUserAddress(r.To) {
			return c.State
		}
		asked = true
	}
	if asked {
		return stateWorking
	}
	return c.State
}

func closed(state string) bool {
	return state == stateDone || state == stateWontDo
}
