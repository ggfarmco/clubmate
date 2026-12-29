package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/backlogapi"
)

const (
	partsAtOnce = 5
	removeWait  = time.Minute

	markPlanChanged = "the plan changed: the developer of the card builds this"
	markLeftOut     = "left out"
	markPartBlocked = "blocked: "
)

var (
	errPartFollows = errors.New("a part follows its card: move or change")
	errPartClose   = errors.New("a part of a card has no close: write in the notes what is not needed and end the step with next")
	errPartLeft    = errors.New("this part is closed already")
)

func partFollows(parent Card) error {
	return fmt.Errorf("%w #%s", errPartFollows, cardNo(parent))
}

func (a *app) parentOf(ws string, part Card) (Card, bool) {
	if part.Part == nil {
		return Card{}, false
	}
	return a.store.card(ws, part.Part.Parent)
}

func (a *app) partHalted(ws string, c Card) bool {
	if c.Part == nil || partClosed(c) {
		return false
	}
	parent, ok := a.parentOf(ws, c)
	return !ok || parent.State != stateParts
}

func (a *app) swarmPass(ctx context.Context, ws string) error {
	var errs []error
	for _, c := range a.store.cards(ws, "") {
		if c.Split == nil {
			continue
		}
		if err := a.passParts(ctx, ws, c); err != nil {
			errs = append(errs, fmt.Errorf("parts of card #%d: %w", c.Number, err))
		}
	}
	return errors.Join(errs...)
}

func (a *app) passParts(ctx context.Context, ws string, c Card) error {
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return nil
	}
	if splits(b, c) && b.Live {
		from, ok, err := a.readBranches(ctx, ws, b, c, c.Step, userLocal)
		if err != nil || !ok {
			return err
		}
		dropped, err := a.store.makeParts(ctx, ws, c.ID, from)
		for _, id := range dropped {
			a.dropDossier(ctx, ws, id)
		}
		return err
	}
	if c.State != stateDone && c.State != stateWontDo {
		a.readLanded(ctx, ws, c)
	}
	parts := a.store.partsOf(ws, c.ID)
	if c.State == stateParts {
		if err := a.backOnRoute(ctx, ws, partBoard(b, c), parts); err != nil {
			return err
		}
		if len(parts) == 0 || slices.ContainsFunc(parts, func(p Card) bool { return !partClosed(p) }) {
			return nil
		}
		_, err := a.store.mutateCard(ctx, ws, c.ID, func(cur *Card) error {
			if cur.State != stateParts {
				return errNoChange
			}
			cur.Split.Done, cur.State = true, stateQueued
			return nil
		})
		return ignoreNoChange(err)
	}
	var errs []error
	for _, p := range parts {
		if partClosed(p) {
			continue
		}
		errs = append(errs, a.haltPart(ctx, ws, p))
		if c.Split.Done {
			errs = append(errs, a.endCard(ctx, ws, p.ID, Ended{Why: backlogapi.WhyWontDo, At: a.now()}, markPlanChanged, nil))
		}
	}
	return errors.Join(errs...)
}

func (a *app) giveConditions(ctx context.Context, ws, id string) error {
	part, ok := a.store.card(ws, id)
	if !ok || part.Part == nil || part.State == stateDone {
		return nil
	}
	_, err := a.store.mutateCard(ctx, ws, part.Part.Parent, func(c *Card) error {
		had := len(c.Conditions)
		for _, cond := range part.Conditions {
			if !slices.Contains(c.Conditions, cond) {
				c.Conditions = append(c.Conditions, cond)
			}
		}
		if len(c.Conditions) == had {
			return errNoChange
		}
		return nil
	})
	return ignoreNoChange(err)
}

func (a *app) backOnRoute(ctx context.Context, ws string, b Board, parts []Card) error {
	var errs []error
	for _, p := range parts {
		if partClosed(p) || hasStep(b, p.Step) {
			continue
		}
		from := p.Step
		c, _, err := a.store.mutateGate(ctx, ws, p.ID, func(c *Card, put func(Request) Request) error {
			if partClosed(*c) || hasStep(b, c.Step) {
				return errNoChange
			}
			a.dropGates(ws, *c, put, a.now(), askBoardChanged)
			enter(c, b, b.Steps[0].ID)
			return nil
		})
		if err != nil {
			errs = append(errs, ignoreNoChange(err))
			continue
		}
		_, err = a.record(ctx, ws, c, []Entry{{Kind: entryMove, By: userLocal, From: from, To: c.Step, Why: "the board changed", Back: true}})
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func splits(b Board, c Card) bool {
	code, ok := developerStep(b)
	return ok && c.State == stateQueued && c.Step == code.ID && c.Split != nil && !c.Split.Done && (c.Split.Made || len(c.Split.Plan) > 0)
}

func (s *store) makeParts(ctx context.Context, ws, id string, from branchFrom) (dropped []string, err error) {
	defer s.lock(ws)()
	c, ok := s.card(ws, id)
	b, known := s.board(ws, c.Board)
	if _, held := s.claim(ws, id); !ok || !known || held || !splits(b, c) {
		return nil, nil
	}
	now, taken := s.now(), from.taken
	if c.Branch == "" {
		if startBase(c, b) != from.base {
			return nil, nil
		}
		takeBranch(&c, b, branchName(b, c, taken))
	}
	taken = append(slices.Clone(taken), c.Branch)
	if !c.Split.Made {
		ids := map[string]string{}
		for i, p := range c.Split.Plan {
			ids[p.Key] = agentsapi.PartID(c.ID, i+1)
		}
		for i, p := range c.Split.Plan {
			part := Card{
				ID: ids[p.Key], Number: c.Number, Board: partBoardID(b.ID, c.ID), Title: p.Title, Text: p.Text, Conditions: slices.Clone(c.Conditions),
				Step: c.Step, State: stateQueued, Requester: c.Requester, BroughtBy: c.BroughtBy, Since: now, Updated: now, BoardVersion: b.Version,
				Part: &Part{Parent: c.ID, N: i + 1, Files: p.Files, Lines: p.Lines, Why: p.Why},
			}
			for _, key := range p.After {
				part.Part.After = append(part.Part.After, ids[key])
			}
			takeBranch(&part, partBoard(b, c), branchName(b, part, taken))
			taken = append(taken, part.Branch)
			if err := s.putCardLocked(ctx, ws, &part, now, nil); err != nil {
				return dropped, err
			}
			s.touched(ws, part.ID, "")
		}
		for _, old := range s.partsOf(ws, c.ID) {
			if old.Part.N <= len(c.Split.Plan) {
				continue
			}
			if err := s.dropCardLocked(ctx, ws, old.ID); err != nil {
				return dropped, err
			}
			dropped = append(dropped, old.ID)
		}
	}
	c.Split = &Split{Made: true}
	c.State, c.Updated = stateParts, now
	c.noWait()
	if err := s.putCardLocked(ctx, ws, &c, now, nil); err != nil {
		return dropped, err
	}
	s.touched(ws, c.ID, "")
	return dropped, nil
}

func (a *app) haltPart(ctx context.Context, ws string, part Card) error {
	cl, held := a.store.claim(ws, part.ID)
	open := slices.ContainsFunc(a.store.pastRuns(ws, part.ID), func(p pastRun) bool { return !p.Ended })
	quiet := part.State == stateQueued || part.State == stateWaitsForCard || part.State == stateBlocked || part.State == stateCapReached
	if !held && !open && quiet {
		return nil
	}
	if held && a.isStarting(cl.Run) || a.startsRun(ws, part.ID) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, stopTimeout)
	defer cancel()
	if held {
		if err := a.exec.Stop(ctx, cl.Run); err != nil {
			return fmt.Errorf("stop run %s: %w", cl.Run, err)
		}
	}
	if err := a.stopRuns(ctx, ws, part.ID); err != nil {
		return err
	}
	_, _, err := a.store.mutateGate(ctx, ws, part.ID, func(c *Card, put func(Request) Request) error {
		for _, r := range a.store.requestsOf(ws, c.ID) {
			if r.Verdict == nil {
				r.Verdict = &Verdict{Kind: verdictDropped, Notes: whyRunEnded, By: userLocal, At: a.now()}
				put(r)
			}
		}
		a.endLimitLocked(ctx, ws, c)
		if c.State != stateBlocked && c.State != stateCapReached && !partClosed(*c) {
			c.State = stateQueued
		}
		c.Ask = ""
		c.noWait()
		if c.Landing != nil {
			c.Landing.Asked, c.Landing.Waits = false, ""
		}
		cur, still := a.store.claim(ws, c.ID)
		if !still || cur.Run != cl.Run {
			return nil
		}
		past := cur.past()
		past.Ended = true
		if err := a.store.setPastLocked(ctx, ws, c.ID, past); err != nil {
			return err
		}
		return a.store.dropClaimLocked(ctx, ws, c.ID)
	})
	return err
}

func (a *app) partWorks(ws string, p Card) bool {
	if partClosed(p) {
		return false
	}
	_, held := a.store.claim(ws, p.ID)
	return held || p.Landing != nil && p.Landing.Asked
}

func landsNext(p Card) bool {
	return p.Landing != nil && p.Landing.Go && !p.Landing.Asked && p.State == stateQueued
}

func (a *app) partReady(ws string, part Card) bool {
	parent, ok := a.parentOf(ws, part)
	if !ok || parent.State != stateParts || partClosed(part) || len(a.partHeld(ws, parent, part)) > 0 {
		return false
	}
	works, open := 0, 0
	for _, p := range a.store.partsOf(ws, parent.ID) {
		switch {
		case p.ID == part.ID:
			continue
		case slices.Contains(part.Part.After, p.ID) && (p.State != stateDone || p.Landing == nil || p.Landing.Commit == ""):
			return false
		}
		if a.partWorks(ws, p) || landsNext(p) {
			works++
		}
		if !p.Part.Started.IsZero() && !partClosed(p) && !stopped(p.State) && p.State != stateWaitsForCard {
			open++
		}
	}
	return works < partsAtOnce && (!part.Part.Started.IsZero() || open < partsAtOnce)
}

func (a *app) partMayLand(ws string, part Card) bool {
	if part.Part == nil {
		return true
	}
	if a.partHalted(ws, part) {
		return false
	}
	works := 0
	for _, p := range a.store.partsOf(ws, part.Part.Parent) {
		if p.ID != part.ID && a.partWorks(ws, p) {
			works++
		}
	}
	return works < partsAtOnce
}

func (a *app) pullLines(ws string) [][]pullItem {
	lines := make([][]pullItem, 4)
	for _, b := range a.store.boards(ws) {
		cards := a.store.cards(ws, b.ID)
		boards := map[string]Board{}
		var later []Card
		for _, c := range slices.Clone(cards) {
			if c.State != stateParts {
				continue
			}
			first := true
			for _, p := range a.store.partsOf(ws, c.ID) {
				if a.partWorks(ws, p) || landsNext(p) {
					first = false
				}
			}
			for _, p := range a.store.partsOf(ws, c.ID) {
				if !a.partReady(ws, p) {
					continue
				}
				if _, ok := boards[p.Board]; !ok {
					boards[p.Board], _ = a.store.board(ws, p.Board)
				}
				p.Priority, p.Since = c.Priority, c.Since
				switch {
				case !p.Part.Started.IsZero():
					cards = append(cards, p)
				case first && p.State == stateQueued:
					cards, first = append(cards, p), false
				default:
					later = append(later, p)
				}
			}
		}
		for i, list := range [][]Card{cards, later} {
			held := a.heldForLimit(ws, list)
			for j, cards := range [][]Card{pullable(list), held} {
				for _, c := range cards {
					if !b.Live && !c.Draft {
						continue
					}
					item := pullItem{Board: b, Card: c}
					if c.Part != nil {
						item.Board = boards[c.Board]
					}
					lines[2*i+j] = append(lines[2*i+j], item)
				}
			}
		}
	}
	return lines
}

func (a *app) under(ws string, c Card) Under {
	parent, ok := a.parentOf(ws, c)
	if !ok {
		return Under{}
	}
	b, _ := a.store.board(ws, parent.Board)
	out := Under{Card: parent.ID, Branch: parent.Branch, Base: startBase(parent, b)}
	if endsOf(b, parent) == endsPR {
		out.Remote = prBase(b, parent)
	}
	return out
}

func (a *app) mayLeaveOut(ws string, part Card) error {
	if partClosed(part) {
		return errPartLeft
	}
	parent, ok := a.parentOf(ws, part)
	if !ok {
		return errCardNotFound
	}
	for _, p := range a.store.partsOf(ws, parent.ID) {
		if !partClosed(p) && slices.Contains(p.Part.After, part.ID) {
			return fmt.Errorf("%s builds on this part; leave that one out first, or move #%s back to the plan", cardNo(p), cardNo(parent))
		}
	}
	return nil
}

func (a *app) tellParent(ctx context.Context, ws string, part Card, by Address, text string) {
	parent, ok := a.parentOf(ws, part)
	if !ok {
		return
	}
	ctx = pluginsdk.AsPlugin(ctx, "a part of the card tells the card")
	if _, err := a.record(ctx, ws, parent, []Entry{{Kind: entryMark, By: cmp.Or(by, userLocal), Step: parent.Step, Text: cardNo(part) + " " + text}}); err != nil {
		fmt.Fprintf(os.Stderr, "factory: tell card #%d about its part %d: %v\n", part.Number, part.part(), err)
	}
}

func (a *app) removeLeftWorktrees(ws string, parent Card) {
	if a.pl == nil || a.pl.bg.Err() != nil || parent.Split == nil {
		return
	}
	a.pl.wg.Add(1)
	go func() {
		defer a.pl.wg.Done()
		for _, p := range a.store.partsOf(ws, parent.ID) {
			if !p.Part.over() {
				continue
			}
			ctx, cancel := context.WithTimeout(a.pl.bg, removeWait)
			err := a.exec.RemoveWorktree(ctx, p.ID)
			cancel()
			if err != nil && a.pl.bg.Err() == nil {
				a.tellParent(context.WithoutCancel(a.pl.bg), ws, p, userLocal, "keeps its worktree: "+err.Error())
			}
		}
	}()
}
