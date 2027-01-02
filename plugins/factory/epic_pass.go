package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"clubmate/pkg/texts"
	"clubmate/plugins/internal/backlogapi"
)

const (
	epicBranchKey = "epicBranch/"
	epicTreeKey   = "epicTree/"
	removeWait    = time.Minute

	whyNoEpicBranch = "the shared branch was not made: "

	markEpicBranch = "made the branch %s"
	markEpicCards  = "made %s"
	markEpicDone   = "the epic is done"
	markEpicTree   = "%s keeps its worktree: %v"

	// The ends of an epic that epicNext gives beside waitDone and waitClosed.
	epicDrops  = "drops"
	epicChecks = "checks"

	reasonNothingDone = "no card of the epic was done"
	reasonNotAccepted = "its Accept and land was closed"
)

// needsBranch says that the shared branch has to be made, or opened again, before the cards can start.
func (e Epic) needsBranch() bool { return e.Lands == landsBranch && !e.BranchReady }

func makesCards(e Card) bool {
	return e.Epic != nil && e.State == stateEpic && e.Epic.Closing == nil && !e.Epic.needsBranch()
}

// epicNext says what the cards of an epic ask for now: waitDone or waitClosed end it, epicDrops closes an Accept and land that has nothing to land, epicChecks sends it to the Analyst. Empty means that it goes on.
func epicNext(cards []Card) string {
	if len(cards) == 0 || membersOpen(cards) != nil {
		return ""
	}
	accept, last := acceptOf(cards)
	switch {
	case last && accept.State == stateDone:
		return waitDone
	case last && closed(accept.State):
		return waitClosed
	case !someDone(cards) && last:
		return epicDrops
	case !someDone(cards):
		return waitClosed
	case !last:
		return epicChecks
	}
	return ""
}

func someDone(cards []Card) bool {
	return slices.ContainsFunc(cards, func(c Card) bool { return c.State == stateDone })
}

// finishEpic is the one way to end an epic. The caller stores the card and then calls epicEnded; the next pass frees the cards that wait for the epic and removes the folder of its shared branch. The branch stays.
func finishEpic(c *Card, b Board, cards []Card, end Ended) error {
	if err := stillOpen(openOf(cards)); err != nil {
		return err
	}
	if end.Why == backlogapi.WhyDone {
		if done, ok := doneStep(b); ok {
			enter(c, b, done)
		}
		c.State = stateDone
	} else {
		c.State = stateWontDo
	}
	c.Ended, c.Settled, c.Kept = &end, false, nil
	c.Ask, c.Why, c.LimitBack = "", "", nil
	c.noWait()
	return nil
}

// epicCards gives the cards of an epic with the lines that have no card yet, each as the open card that it will be.
func (s *store) epicCards(ws string, e Card) (cards []Card, unmade bool) {
	cards = s.membersOf(ws, e.ID)
	for _, l := range e.Epic.Cards {
		if _, ok := s.card(ws, l.ID); !ok {
			cards = append(cards, Card{ID: l.ID, Number: l.Number, Board: e.Board, Title: l.Title, State: stateQueued, InEpic: &InEpic{ID: e.ID, Last: l.Last}})
			unmade = true
		}
	}
	return cards, unmade
}

// epicHolds says that no agent may take this card now, because of its epic. It is true while a card of the list is not made, and it reads the cards themselves: a wait is for the eyes and the order, this is the check.
func (s *store) epicHolds(ws string, b Board, c Card) bool {
	e := c
	if c.Epic == nil {
		var ok bool
		if e, ok = s.epicOf(ws, c); !ok {
			return false
		}
	}
	cards, unmade := s.epicCards(ws, e)
	switch {
	case unmade || e.Epic.Closing != nil:
		return true
	case c.Epic != nil:
		return c.Step != analystStep(b).ID || len(openOf(cards)) > 0
	case c.accepts():
		return membersOpen(cards) != nil || !someDone(cards)
	}
	return false
}

// cutter gives the agent that gave the list of the epic. Its last run was that step.
func (s *store) cutter(ws, epic string) Address {
	runs := s.stepRuns(ws, epic)
	for _, p := range slices.Backward(runs) {
		if p.Agent != "" {
			return p.Agent
		}
	}
	return userLocal
}

// makeCards makes each card of the list that is not there yet, with the number that the epic has for it, and gives the new ones. It only writes to the store, so it runs before the waits are read.
func (s *store) makeCards(ctx context.Context, ws, id string) (made []Card, by Address, err error) {
	if err := s.mayWrite(ctx, ws); err != nil {
		return nil, "", err
	}
	defer s.lock(ws)()
	e, ok := s.card(ws, id)
	b, known := s.board(ws, e.Board)
	if !ok || !known || !makesCards(e) || len(b.Steps) == 0 {
		return nil, "", nil
	}
	if err := s.numberLinesLocked(ctx, ws, &e); err != nil {
		return nil, "", err
	}
	by = s.cutter(ws, id)
	cards, _ := s.epicCards(ws, e)
	for i, l := range e.Epic.Cards {
		if _, ok := s.card(ws, l.ID); ok {
			continue
		}
		c, err := s.putNewLocked(ctx, ws, lineCard(e, b, i, by, cards, s.now()))
		if err != nil {
			return made, by, err
		}
		made = append(made, c)
	}
	if len(e.openWaits()) == 0 {
		return made, by, nil
	}
	// The cards that start first have these waits now.
	e.After = slices.DeleteFunc(e.After, CardWait.open)
	return made, by, s.putEpicLocked(ctx, ws, &e)
}

// numberLinesLocked gives each new line its id and its number. They are in the epic before the first card is stored, so a restart makes the same cards.
func (s *store) numberLinesLocked(ctx context.Context, ws string, e *Card) error {
	fresh := 0
	for _, l := range e.Epic.Cards {
		if l.ID == "" {
			fresh++
		}
	}
	if fresh == 0 {
		return nil
	}
	next, err := s.reserveNumbersLocked(ctx, ws, fresh)
	if err != nil {
		return err
	}
	for i := range e.Epic.Cards {
		if l := &e.Epic.Cards[i]; l.ID == "" {
			l.ID, l.Number = epicID(e.ID, i+1), next
			next++
		}
	}
	return s.putEpicLocked(ctx, ws, e)
}

func (s *store) putEpicLocked(ctx context.Context, ws string, e *Card) error {
	e.Updated = s.now()
	if err := s.putCardLocked(ctx, ws, e, e.Updated, nil); err != nil {
		return err
	}
	s.touched(ws, e.ID, "")
	return nil
}

// lineCard builds the card of one line of an epic. Cards are all cards of the epic. Its waits are in the same write, so it never stands free for a moment.
func lineCard(e Card, b Board, at int, by Address, cards []Card, now time.Time) Card {
	l := e.Epic.Cards[at]
	c := Card{
		ID: l.ID, Number: l.Number, Board: e.Board, Title: l.Title, Text: l.Text, AcceptWhen: l.AcceptWhen,
		Step: b.Steps[0].ID, State: stateQueued, Requester: e.Requester, BroughtBy: by, Priority: e.Priority,
		BoardVersion: b.Version, Since: now,
	}
	// Only a later check adds cards after the first list, and it counts itself before.
	in := InEpic{By: by, At: now, Last: l.Last, FromCut: e.Epic.Checks == 0}
	if !in.FromCut {
		in.Why = l.Why
	}
	enterEpic(&c, e, in)
	if !c.landsShared() {
		c.Conditions = keepLabels(b.Risk, e.Conditions, nil)
	}
	if l.Last {
		if code, ok := developerStep(b); ok {
			c.Step = code.ID
		}
		c.keepAcceptWaits(cards, now)
		return c
	}
	for _, other := range e.Epic.Cards {
		if slices.Contains(l.After, other.Key) {
			c.After = append(c.After, CardWait{Card: other.ID, No: other.Number, Step: c.Step, By: by, At: now})
		}
	}
	if len(c.After) == 0 {
		c.After = e.openWaits()
	}
	return c
}

// restoreEpics makes the cards that an epic has on its list and not on the board. It goes before the waits: a card that waits for one of them must find it.
func (a *app) restoreEpics(ctx context.Context, ws string) error {
	var errs []error
	for _, e := range a.store.cardsWhere(ws, makesCards) {
		if _, unmade := a.store.epicCards(ws, e); !unmade && len(e.openWaits()) == 0 {
			continue
		}
		made, by, err := a.store.makeCards(ctx, ws, e.ID)
		if err != nil {
			errs = append(errs, fmt.Errorf("make the cards of epic #%d: %w", e.Number, err))
		}
		if len(made) == 0 {
			continue
		}
		names, ids := make([]string, len(made)), make([]string, len(made))
		for i, c := range made {
			names[i], ids[i] = "#"+cardNo(c), c.ID
		}
		_, err = a.record(ctx, ws, e, []Entry{{Kind: entryMark, By: by, Step: e.Step, Text: fmt.Sprintf(markEpicCards, texts.And(names)), Cards: ids}})
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// epicPass makes the next step of each epic. Each step is stored, so a pass after a restart goes on with it. Git runs apart from the pass.
func (a *app) epicPass(ctx context.Context, ws string) error {
	var errs []error
	for _, e := range a.store.cardsWhere(ws, func(c Card) bool { return c.Epic != nil }) {
		if err := errors.Join(a.leaveLostStep(ctx, ws, e), a.passEpic(ctx, ws, e)); err != nil {
			errs = append(errs, fmt.Errorf("epic #%d: %w", e.Number, err))
		}
	}
	return errors.Join(errs...)
}

// leaveLostStep moves an open epic to the Analyst's step when a change of the board took its step away. A check that goes on there ends, and the next pass starts it again.
func (a *app) leaveLostStep(ctx context.Context, ws string, e Card) error {
	if b, ok := a.store.board(ws, e.Board); !ok || !lostStep(b, e) {
		return nil
	}
	var held heldBack
	c, _, err := a.store.mutateGate(ctx, ws, e.ID, func(c *Card, put func(Request) Request) error {
		b, ok := a.store.board(ws, c.Board)
		if !ok || !lostStep(b, *c) {
			return errNoChange
		}
		if c.State != stateEpic && !c.Epic.needsBranch() {
			w := heldWork{Mark: Entry{Kind: entryMark, By: userLocal, Step: c.Step, Text: markCheckLost}}
			if w.claim, ok = a.store.claim(ws, c.ID); ok {
				w.Turn = a.exec.Turn(w.Run)
			}
			var err error
			if held.Entries, err = a.store.takeBackLocked(ctx, ws, c, b, w, put); err != nil {
				return err
			}
			held.Stop = w.Run
		}
		c.Step = analystStep(b).ID
		return nil
	})
	if err != nil {
		return ignoreNoChange(err)
	}
	held.Card = c
	a.letGo(ctx, ws, held)
	a.poke(ws)
	return nil
}

func lostStep(b Board, e Card) bool {
	return !closed(e.State) && e.Epic.Closing == nil && len(b.Steps) > 0 && !hasStep(b, e.Step)
}

func (a *app) passEpic(ctx context.Context, ws string, e Card) error {
	switch {
	case closed(e.State):
		a.leaveTree(ws, e)
		return nil
	case e.Epic.Closing != nil:
		return a.closingPass(ctx, ws, e)
	case e.State != stateEpic:
		return nil
	case e.Epic.needsBranch():
		key := epicBranchKey + e.ID
		a.launchAsync(ws, key, func(ctx context.Context) error { return a.makeBranch(ctx, ws, e.ID) }, func(err error, tries int) {
			if tries < maxStartFails && !errors.Is(err, errBaseGone) && !errors.Is(err, errNoRepo) {
				a.touch(ws, e.ID, "")
				return
			}
			ctx, cancel := context.WithTimeout(context.WithoutCancel(a.pl.bg), writeTimeout)
			defer cancel()
			c, cause := e, err
			if c, err = a.store.changeEpic(ctx, ws, e.ID, func(c *Card) error {
				c.State, c.Why = stateBlocked, whyNoEpicBranch+cause.Error()
				return nil
			}); err == nil {
				_, err = a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: userLocal, Step: c.Step, Text: c.Why}})
			}
			if ignoreNoChange(err) != nil {
				fmt.Fprintf(os.Stderr, "factory: note why epic #%d stands: %v\n", e.Number, err)
			}
			a.forgetFails(key)
		})
		return nil
	}
	cards, unmade := a.store.epicCards(ws, e)
	if unmade {
		return nil
	}
	accept, last := acceptOf(cards)
	if last && !closed(accept.State) {
		if err := a.store.syncAcceptWaits(ctx, ws, accept); err != nil {
			return err
		}
	}
	switch epicNext(cards) {
	case epicDrops:
		return a.endCardBy(ctx, ws, accept.ID, "", Ended{Why: backlogapi.WhyWontDo, Reason: reasonNothingDone, By: userLocal, At: a.now()}, markWontDo, nil)
	case epicChecks:
		return a.store.startEndCheck(ctx, ws, e)
	case waitDone, waitClosed:
		c, err := a.store.endEpic(ctx, ws, e.ID)
		if err != nil {
			return ignoreNoChange(err)
		}
		return a.epicEnded(ctx, ws, c)
	}
	return nil
}

// syncAcceptWaits brings the waits of Accept and land to the open cards of its epic.
func (s *store) syncAcceptWaits(ctx context.Context, ws string, accept Card) error {
	if now := accept.clone(); !now.keepAcceptWaits(s.membersOf(ws, accept.InEpic.ID), s.now()) || waitRefusal(now) != nil {
		return nil
	}
	_, err := s.mutateCard(ctx, ws, accept.ID, func(c *Card) error {
		if waitRefusal(*c) != nil || !c.keepAcceptWaits(s.membersOf(ws, c.InEpic.ID), s.now()) {
			return errNoChange
		}
		return nil
	})
	return ignoreNoChange(err)
}

func (s *store) endEpic(ctx context.Context, ws, id string) (Card, error) {
	return s.mutateCard(ctx, ws, id, func(c *Card) error {
		b, ok := s.board(ws, c.Board)
		if !ok || !makesCards(*c) {
			return errNoChange
		}
		cards, _ := s.epicCards(ws, *c)
		end := Ended{Why: backlogapi.WhyDone, By: userLocal, At: s.now()}
		switch epicNext(cards) {
		case waitDone:
		case waitClosed:
			end.Why, end.Reason = backlogapi.WhyWontDo, reasonNothingDone
			if someDone(cards) {
				end.Reason = reasonNotAccepted
			}
		default:
			return errNoChange
		}
		return finishEpic(c, b, cards, end)
	})
}

// epicEnded tells about an epic that finishEpic ended, after the card is stored.
func (a *app) epicEnded(ctx context.Context, ws string, c Card) error {
	wontDo, mark := c.State == stateWontDo, markEpicDone
	if wontDo {
		mark = markWontDo
	}
	if c.Ended.Backlog {
		mark = cmp.Or(endMarks[c.Ended.Why], mark)
	}
	if c.Ended.Reason != "" {
		mark += ": " + c.Ended.Reason
	}
	commit := ""
	if out := epicOutcome(c, a.store.membersOf(ws, c.ID)); len(out.Commits) == 1 {
		commit = out.Commits[0]
	}
	_, err := a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: cmp.Or(c.Ended.By, userLocal), Step: c.Step, Text: mark}})
	a.cardDone(ctx, ws, c, commit, wontDo)
	a.poke(ws)
	return err
}

// changeEpic changes an epic that still waits for its shared branch.
func (s *store) changeEpic(ctx context.Context, ws, id string, fn func(c *Card) error) (Card, error) {
	return s.mutateCard(ctx, ws, id, func(c *Card) error {
		if c.State != stateEpic || c.Epic.Closing != nil || !c.Epic.needsBranch() {
			return errNoChange
		}
		return fn(c)
	})
}

// makeBranch makes the shared branch. The name is stored before git makes it, so a second try takes the same branch and not the next free name.
func (a *app) makeBranch(ctx context.Context, ws, id string) error {
	e, ok := a.store.card(ws, id)
	b, known := a.store.board(ws, e.Board)
	if !ok || !known || e.State != stateEpic || !e.Epic.needsBranch() {
		return nil
	}
	if e.Epic.Asked.IsZero() {
		list, err := a.branches(ctx, ws, b.Repo)
		if err != nil {
			return err
		}
		name := epicBranch(e.Number, e.Epic.Name, slices.Concat(list.Local, list.Origin))
		if e, err = a.store.changeEpic(ctx, ws, id, func(c *Card) error {
			if !c.Epic.Asked.IsZero() {
				return errNoChange
			}
			c.Epic.Branch, c.Epic.Asked = name, a.now()
			return nil
		}); err != nil {
			return ignoreNoChange(err)
		}
	}
	base := EpicBase{Workspace: ws, Repo: b.Repo, Key: e.ID + epicSuffix, Branch: e.Epic.Branch, Base: e.Epic.Base}
	lands := e
	lands.Base, lands.BaseFixed = e.Epic.Base, true
	if endsOf(b, lands) == endsPR {
		base.Remote = prBase(b, lands)
	}
	if err := a.exec.MakeBase(ctx, base); err != nil {
		return err
	}
	e, err := a.store.changeEpic(ctx, ws, id, func(c *Card) error { c.Epic.BranchReady = true; return nil })
	if err != nil {
		return ignoreNoChange(err)
	}
	_, err = a.record(ctx, ws, e, []Entry{{Kind: entryMark, By: userLocal, Step: e.Step, Text: fmt.Sprintf(markEpicBranch, e.Epic.Branch)}})
	return err
}

// leaveTree removes the folder of the shared branch of an epic that ended. BranchReady goes off with it, so an epic that comes back opens the branch again.
func (a *app) leaveTree(ws string, e Card) {
	if !e.Epic.BranchReady {
		return
	}
	key := epicTreeKey + e.ID
	left := func(ctx context.Context) error {
		_, err := a.store.mutateCard(ctx, ws, e.ID, func(c *Card) error { c.Epic.BranchReady = false; return nil })
		return err
	}
	a.launchAsync(ws, key, func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, removeWait)
		defer cancel()
		if err := a.exec.RemoveWorktree(ctx, e.ID+epicSuffix); err != nil {
			return err
		}
		return left(ctx)
	}, func(cause error, tries int) {
		if tries < maxStartFails {
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(a.pl.bg), writeTimeout)
		defer cancel()
		err := left(ctx)
		if err == nil {
			_, err = a.record(ctx, ws, e, []Entry{{Kind: entryMark, By: userLocal, Step: e.Step, Text: fmt.Sprintf(markEpicTree, e.Epic.Branch, cause)}})
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "factory: note the folder that epic #%d keeps: %v\n", e.Number, err)
		}
		a.forgetFails(key)
	})
}
