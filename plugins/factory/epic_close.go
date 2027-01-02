package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/backlogapi"
)

const (
	reasonWithEpic = "closed with epic #%d"
	postTaskClosed = "Its backlog task was closed. Close the epic here if nobody needs it."
	fromBacklog    = "the backlog"
)

var (
	errEpicChanged = errors.New("the cards of this epic changed: look at the list again")
	errEpicAlone   = errors.New("invalid_params: an epic closes and comes back in a call of its own: leave title, text, priority and base out")
	errEpicNoCard  = errors.New("no card of this epic can come back: add a new card to the board")
)

// mayClose refuses to close an epic when a card is open that the person did not see on the list.
func mayClose(open []Card, seen []string) error {
	switch {
	case !slices.ContainsFunc(open, func(c Card) bool { return !slices.Contains(seen, c.ID) }):
	case len(seen) == 0:
		return fmt.Errorf("%w. Won't do closes them with the epic: do it on the page of the epic, or give their ids in closes", stillOpen(open))
	default:
		return errEpicChanged
	}
	if slices.ContainsFunc(open, func(c Card) bool { return c.accepts() && c.Landing != nil && !c.Landing.Let.IsZero() }) {
		return errAcceptLands
	}
	return nil
}

// setEpic closes an epic or brings it back, for a card-set on the epic or on its Accept and land.
func (a *app) setEpic(ctx context.Context, ws string, c Card, edit cardEdit, closes []string) (any, error) {
	if edit.Title != nil || edit.Text != nil || edit.Priority != nil || edit.Base != nil {
		return nil, errEpicAlone
	}
	e, ok := a.store.wholeEpic(ws, c)
	if !ok {
		return nil, errCardNotFound
	}
	var err error
	if edit.Back {
		err = a.bringBackEpic(ctx, ws, e)
	} else {
		err = a.closeEpic(ctx, ws, e, closes, Ended{Why: backlogapi.WhyWontDo, By: actorOf(ctx), At: a.now()})
	}
	if err != nil {
		return nil, err
	}
	c, _ = a.store.card(ws, c.ID)
	return a.withColumn(ws, c), nil
}

// wholeEpic gives the epic that ends with this card: the card itself, or the one that it accepts.
func (s *store) wholeEpic(ws string, c Card) (Card, bool) {
	if c.Epic != nil {
		return c, true
	}
	return s.epicOf(ws, c)
}

// closeEpic stores the intent to close an epic and starts on it. A pass goes on with what is left, also after a restart.
func (a *app) closeEpic(ctx context.Context, ws string, e Card, closes []string, end Ended) error {
	e, left, err := a.store.startClosing(ctx, ws, e.ID, closes, end)
	if err != nil {
		return ignoreNoChange(err)
	}
	defer a.poke(ws)
	if left {
		_, err := a.record(ctx, ws, e, []Entry{{Kind: entryPost, By: Address(addrSession + ":" + sessionAgent), From: fromBacklog, Step: e.Step, Text: postTaskClosed}})
		return err
	}
	if err := a.closingPass(ctx, ws, e); err != nil {
		fmt.Fprintf(os.Stderr, "factory: close epic #%d, a pass tries again: %v\n", e.Number, err)
	}
	return nil
}

// startClosing takes the work off the epic itself and writes which cards close with it. Left says that the end of the backlog task closed nothing: nobody saw the list of the open cards.
func (s *store) startClosing(ctx context.Context, ws, id string, closes []string, end Ended) (_ Card, left bool, err error) {
	e, _, err := s.mutateGate(ctx, ws, id, func(c *Card, put func(Request) Request) error {
		switch {
		case c.State == stateDone && !end.Backlog:
			return errCardDone
		case closed(c.State), c.Epic.Closing != nil, c.Opened.After(end.At), end.Backlog && !end.At.After(c.Epic.TaskEnd):
			return errNoChange
		}
		open := s.openMembers(ws, c.ID)
		if end.Backlog {
			// The backlog sends one end many times, so the same write keeps its time.
			c.Epic.TaskEnd = end.At
			if _, unmade := s.epicCards(ws, *c); unmade || len(open) > 0 {
				left = true
				return nil
			}
		} else if err := mayClose(open, closes); err != nil {
			return err
		}
		cl, _ := s.claim(ws, c.ID)
		if err := s.endWorkLocked(ctx, ws, c.ID, heldWork{claim: cl}); err != nil {
			return err
		}
		s.endRequests(ws, c.ID, "", markWontDo, end, put)
		s.endLimitLocked(ctx, ws, c)
		backToEpic(c)
		c.Epic.Result = ""
		c.Epic.Closing = &EpicClosing{End: end, Cards: idsOf(open)}
		return nil
	})
	return e, left, err
}

func idsOf(cards []Card) []string {
	out := make([]string, len(cards))
	for i, c := range cards {
		out[i] = c.ID
	}
	return out
}

// closingPass closes the open cards of an epic and then the epic. Accept and land goes first, so that it does not start when the others are closed. What is closed already stays as it is.
func (a *app) closingPass(ctx context.Context, ws string, e Card) error {
	with := e.Epic.Closing
	cards := a.store.openMembers(ws, e.ID)
	slices.SortStableFunc(cards, func(x, y Card) int {
		if x.accepts() == y.accepts() {
			return 0
		}
		if x.accepts() {
			return -1
		}
		return 1
	})
	end := Ended{Why: backlogapi.WhyWontDo, Reason: fmt.Sprintf(reasonWithEpic, e.Number), By: with.End.By, At: with.End.At}
	for _, c := range cards {
		if !slices.Contains(with.Cards, c.ID) {
			continue
		}
		if err := a.endCardBy(ctx, ws, c.ID, "", end, markWontDo, nil); err != nil {
			return fmt.Errorf("close card #%s: %w", cardNo(c), err)
		}
	}
	stopCtx, cancel := context.WithTimeout(ctx, stopTimeout)
	err := a.stopRuns(stopCtx, ws, e.ID)
	cancel()
	if err != nil || a.startsRun(ws, e.ID) {
		return err
	}
	c, err := a.store.finishClosing(ctx, ws, e.ID)
	if err != nil {
		return ignoreNoChange(err)
	}
	_, err = a.finish(ctx, ws, c, nil)
	return err
}

func (s *store) finishClosing(ctx context.Context, ws, id string) (Card, error) {
	return s.mutateCard(ctx, ws, id, func(c *Card) error {
		if closed(c.State) || c.Epic.Closing == nil {
			return errNoChange
		}
		b, _ := s.board(ws, c.Board)
		cards, end := s.membersOf(ws, c.ID), c.Epic.Closing.End
		if epicNext(cards) == waitDone {
			// Accept and land landed before it could be closed.
			end.Why, end.Reason = backlogapi.WhyDone, ""
		}
		return finishEpic(c, b, cards, end)
	})
}

// closedWith gives the cards that come back with an epic: those that closed with it. An epic that ended by itself ended with Accept and land, and when nothing was done also with the card that closed last.
func closedWith(e Card, cards []Card) []Card {
	var last time.Time
	if !someDone(cards) {
		for _, c := range cards {
			if mayBringBack(c) && !c.accepts() && c.Ended != nil && c.Ended.At.After(last) {
				last = c.Ended.At
			}
		}
	}
	return slices.DeleteFunc(slices.Clone(cards), func(c Card) bool {
		switch with := e.Epic.Closing; {
		case !mayBringBack(c):
			return true
		case with != nil:
			return !slices.Contains(with.Cards, c.ID)
		}
		return !c.accepts() && (c.Ended == nil || last.IsZero() || !c.Ended.At.Equal(last))
	})
}

// waitAgain opens the waits for cards that come back too. A pass could end them while the epic was closing.
func (c *Card) waitAgain(back []string) {
	for i, w := range c.After {
		if w.End == waitClosed && slices.Contains(back, w.Card) {
			c.After[i].End, c.After[i].EndAt, c.After[i].EndBy, c.After[i].Told = "", time.Time{}, "", ""
		}
	}
}

// bringBackEpic opens an epic that was closed, with the cards that closed with it.
func (a *app) bringBackEpic(ctx context.Context, ws string, e Card) error {
	if e.State != stateWontDo {
		return nil
	}
	b, ok := a.store.board(ws, e.Board)
	if !ok {
		return errBoardNotFound
	}
	all := append([]Card{e}, closedWith(e, a.store.membersOf(ws, e.ID))...)
	for _, c := range all {
		if err := mayEnter(ctx, b, c.Step); err != nil {
			return err
		}
	}
	for _, c := range all {
		if err := a.freeTask(ctx, ws, c, c.Step); err != nil {
			return fmt.Errorf("card #%s: %w", cardNo(c), err)
		}
	}
	back, err := a.store.reopenEpic(ctx, ws, e.ID)
	if err != nil {
		return ignoreNoChange(err)
	}
	a.poke(ws)
	for _, c := range back {
		if _, err := a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: actorOf(ctx), Step: c.Step, Text: markBroughtBack}}); err != nil {
			return err
		}
	}
	return nil
}

// reopenEpic opens the cards first and the epic last. When a write fails, the epic is still closed: no card of it starts, and the next press goes on.
func (s *store) reopenEpic(ctx context.Context, ws, id string) ([]Card, error) {
	if err := s.mayWrite(ctx, ws); err != nil {
		return nil, err
	}
	defer s.lock(ws)()
	e, ok := s.card(ws, id)
	b, known := s.board(ws, e.Board)
	switch {
	case !ok:
		return nil, errCardNotFound
	case !known:
		return nil, errBoardNotFound
	case e.State != stateWontDo:
		return nil, errNoChange
	case !mayBringBack(e):
		return nil, errTaskDeleted
	}
	if err := mayChange(ctx, e.Board, contract.RightBoardAct); err != nil {
		return nil, err
	}
	members := s.membersOf(ws, id)
	back := closedWith(e, members)
	if e.Epic.Closing == nil && len(back) == 0 {
		return nil, errEpicNoCard
	}
	ids, now := idsOf(back), s.now()
	if e.Epic.Closing != nil {
		ids = e.Epic.Closing.Cards
	}
	for i := range back {
		c := &back[i]
		if err := bringBack(c, cardEditFacts{Board: b, OnBoard: true}, now); err != nil {
			return nil, fmt.Errorf("card #%s: %w", cardNo(*c), err)
		}
		c.waitAgain(ids)
		members = withCard(members, *c)
	}
	for i := range back {
		if back[i].accepts() {
			back[i].keepAcceptWaits(members, now)
		}
		if err := s.putEpicLocked(ctx, ws, &back[i]); err != nil {
			return nil, err
		}
	}
	reopened(&e, now)
	backToEpic(&e)
	e.Epic.Closing = nil
	if err := s.putEpicLocked(ctx, ws, &e); err != nil {
		return nil, err
	}
	return append(back, e), nil
}

// endEpicText is the title of the question before an epic closes, and what closes and what stays. Names says that the person may read the names of branches.
func endEpicText(e Card, open []Card, names bool) (title, text string) {
	text = e.Title
	switch n := len(open); n {
	case 0:
	case 1:
		text += " and this open card"
	default:
		text += fmt.Sprintf(" and these %d open cards", n)
	}
	text += " will close as Won't do."
	switch branch := e.Epic.Branch; {
	case branch == "":
	case names:
		text += " The branch " + branch + " will stay in git."
	default:
		text += " The shared branch will stay in git."
	}
	return "Stop work on epic #" + cardNo(e) + "?", text
}

// endEpicForm asks before an epic closes and lists the cards that close with it. The press sends the ids of this list, so a card that came later does not close unseen. ID is the id of the form on its page.
func endEpicForm(id string, e Card, open []Card, names bool, action string, cancel sdui.Node) sdui.Node {
	if err := epicTakes(e); errors.Is(err, errEpicClosed) {
		return section(sdui.Empty(capital(err.Error())), cancel)
	}
	title, text := endEpicText(e, open, names)
	nodes := []sdui.Node{sdui.WithLines(sdui.StrongText(title), wholeTitle), sdui.WithLines(sdui.MutedText(text), wholeTitle)}
	if len(open) > 0 {
		items := make([]sdui.Item, len(open))
		for i, c := range open {
			items[i] = sdui.Item{ID: c.ID, Lead: "#" + cardNo(c), Label: c.Title}
		}
		nodes = append(nodes, sdui.List(id+"/cards", items, ""))
	}
	event := titledEvent(action, "Stop and close", "close this epic")
	event.Value, event.Offline = map[string]any{"closes": idsOf(open)}, sdui.OfflineRefuse
	stop := onTap(sdui.WithVariant(sdui.Button(id+"/stop", "Stop and close", ""), sdui.VariantDanger), event)
	return section(append(nodes, spaced(cancel, stop))...)
}
