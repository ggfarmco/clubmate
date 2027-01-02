package main

import (
	"context"
	"errors"
	"slices"
	"time"

	"clubmate/pkg/id"
	councils "clubmate/plugins/factory/internal/council"
)

const (
	markFewVoters = "fewer than 2 experts can vote, so you decide"
	markNoWayOn   = "The board has no way on for this vote, so you decide."
)

var errVoteCap = errors.New("the experts sent it back too often")

func committeeOf(step string) Address {
	return Address(addrCommittee + ":" + step)
}

func isCommittee(a Address) bool {
	kind, _, err := ParseAddress(string(a))
	return err == nil && kind == addrCommittee
}

func voters(c Card, s Step) []string {
	return slices.DeleteFunc(slices.Clone(votersOf(s)), func(role string) bool {
		_, skipped := skipOf(c, s, role)
		return skipped
	})
}

func (a *app) gateRequest(ws string, c *Card, b Board, s Step, by Address, now time.Time, put func(Request) Request) (Request, []Entry) {
	g := *s.Gate
	g.Decider = gateDecider(b, *c, s)
	r := openGate(*c, g, by, now)
	if s.Gate.Committee == nil {
		return put(r), nil
	}
	who := voters(*c, s)
	if len(who) < leastSeats {
		return put(r), []Entry{{Kind: entryMark, By: committeeOf(s.ID), Step: s.ID, Text: markFewVoters}}
	}
	r.To, r.Decider, r.Deadline = committeeOf(s.ID), committeeOf(s.ID), nil
	r = put(r)
	a.openBallot(ws, c, b, s, r, now)
	return r, nil
}

func (a *app) openBallot(ws string, c *Card, b Board, s Step, r Request, now time.Time) {
	c.State = stateWorking
	if c.ballot != nil && !c.ballot.Posted {
		c.ballot.leave()
		return
	}
	c.ballot = &council{
		Council: councils.Council{ID: id.New("fk"), Opened: now, Seats: a.seatsFor(ws, b, *c, s, voters(*c, s))},
		Kind:    councilVotes, Step: s.ID, Request: r.ID, Rule: s.Gate.Committee.Rule,
	}
	c.settleSeats(c.ballot)
}

func (a *app) lostBallot(ws string, c Card) bool {
	r, ok := a.store.openGateOf(ws, c)
	return ok && isCommittee(r.To) && r.Step == c.Step && c.State == stateWorking && (c.ballot == nil || c.ballot.Over || c.ballot.Request != r.ID)
}

func (a *app) mendBallot(ctx context.Context, ws, card string) error {
	c, _ := a.store.card(ws, card)
	if a.lostBallot(ws, c) {
		b, _ := a.store.board(ws, c.Board)
		s, ok := stepOf(b, c.Step)
		r, _ := a.store.openGateOf(ws, c)
		if !ok || s.Gate == nil || s.Gate.Committee == nil || len(voters(c, s)) < leastSeats || c.ballot != nil && c.ballot.Request == r.ID {
			return a.voteToUser(ctx, ws, card, r.ID)
		}
		_, err := a.store.mutateCard(ctx, ws, card, func(c *Card) error {
			if !a.lostBallot(ws, *c) || c.ballot != nil && !c.ballot.Posted {
				return errNoChange
			}
			r, _ := a.store.openGateOf(ws, *c)
			a.openBallot(ws, c, b, s, r, a.now())
			return nil
		})
		return err
	}
	if !a.halfReturned(ws, c) {
		return nil
	}
	_, err := a.store.mutateCard(ctx, ws, card, func(c *Card) error {
		if !a.halfReturned(ws, *c) {
			return errNoChange
		}
		c.State = stateWaitsForApproval
		return nil
	})
	return err
}

func (a *app) halfReturned(ws string, c Card) bool {
	if c.ballot == nil || c.State != stateWorking || c.ballot.Step != c.Step {
		return false
	}
	r, ok := a.store.request(ws, c.ballot.Request)
	_, held := a.store.claim(ws, c.ID)
	return ok && !held && r.Verdict == nil && isHuman(r.To)
}

func (a *app) settleBallot(ctx context.Context, ws, card string) error {
	c, _ := a.store.card(ws, card)
	k := c.ballot
	if k == nil || !k.Closed || !k.Posted || k.Over {
		return nil
	}
	r, ok := a.store.request(ws, k.Request)
	if !ok || r.Verdict != nil || !isCommittee(r.To) {
		return nil
	}
	if k.Outcome == outcomeUser {
		return a.voteToUser(ctx, ws, card, r.ID)
	}
	kind := verdictApprove
	if k.Outcome == outcomeBack {
		kind = verdictRevise
	}
	pick := func(c Card) (Request, error) {
		cur, ok := a.store.request(ws, r.ID)
		switch {
		case !ok || cur.Verdict != nil || !isCommittee(cur.To):
			return Request{}, errNoChange
		case kind == verdictRevise && c.Loops[r.Step+reviseKey] >= reviseCap:
			return Request{}, errVoteCap
		}
		return cur, nil
	}
	_, err := a.settle(ctx, ws, card, "", pick, func(cur Request) Verdict {
		return Verdict{Kind: kind, Notes: k.summary(), By: cur.To, At: a.now()}
	})
	if errors.Is(err, ErrNotAllowed) {
		mark := Entry{ID: councilEntryID(k.ID, "you/"), Kind: entryMark, By: committeeOf(k.Step), Step: k.Step, Council: k.ID, Text: markNoWayOn}
		if _, err := a.record(ctx, ws, c, []Entry{mark}); err != nil {
			return err
		}
	}
	if errors.Is(err, errVoteCap) || errors.Is(err, ErrNotAllowed) {
		return a.voteToUser(ctx, ws, card, r.ID)
	}
	return err
}

func (a *app) voteToUser(ctx context.Context, ws, card, request string) error {
	now := a.now()
	var back Request
	_, _, err := a.store.mutateGate(ctx, ws, card, func(c *Card, put func(Request) Request) error {
		r, ok := a.store.request(ws, request)
		if !ok || r.Verdict != nil || !isCommittee(r.To) {
			return errNoChange
		}
		b, _ := a.store.board(ws, c.Board)
		r.To = humanDecider(b, *c, r.Step)
		r.Decider = r.To
		if r.Fallback != nil {
			deadline := now.Add(r.Fallback.After)
			r.Deadline = &deadline
		}
		back = put(r)
		if c.ballot != nil && c.ballot.Request == r.ID {
			c.ballot.Outcome = outcomeUser
			c.ballot.stop()
		}
		if c.Step == r.Step && c.State == stateWorking {
			c.State = stateWaitsForApproval
		}
		return nil
	})
	if err != nil {
		return err
	}
	a.emitGateWaits(ctx, ws, back)
	return nil
}
