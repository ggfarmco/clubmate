package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/backlogapi"
)

const (
	backlogSource = "plugin:backlog"
	syncTimeout   = 5 * time.Second
	stopTimeout   = 5 * time.Second
	syncEvery     = pullTick / 2

	boardOffWords = " · the board is off"

	markReturned    = "returned to the backlog"
	markTaskDone    = "its task was marked done in the backlog"
	markTaskWontDo  = "its task was marked won't do in the backlog"
	markTaskDeleted = "its task was deleted from the backlog"
	markLandedLate  = " after the card had ended"
	markBroughtBack = "brought back"
)

var (
	errOnlyBacklog = errors.New("only the Backlog ends a card this way")
	errEndWhy      = errors.New("invalid_params: why must be returned, done, wont_do or deleted")
	endMarks       = map[string]string{
		backlogapi.WhyReturned: markReturned,
		backlogapi.WhyDone:     markTaskDone,
		backlogapi.WhyWontDo:   markTaskWontDo,
		backlogapi.WhyDeleted:  markTaskDeleted,
	}
	endStates = map[string]string{
		backlogapi.WhyReturned: "Returned to the backlog",
		backlogapi.WhyDone:     "Task marked done",
		backlogapi.WhyDeleted:  "Task deleted",
	}
)

type syncState struct {
	text string
	at   time.Time
	err  string
}

func (a *app) sendBacklog(ctx context.Context, ws string) {
	if !a.store.loaded(ws) {
		return
	}
	asOf := a.now()
	args := backlogapi.SyncArgs{Boards: a.store.backlogBoards(ws), Cards: a.backlogCards(ws)}
	raw, err := json.Marshal(args)
	if err != nil {
		return
	}
	pl := a.pl
	pl.mu.Lock()
	last, sent := pl.synced[ws]
	recent := a.now().Sub(last.at) < syncEvery
	idle := len(args.Boards) == 0 && len(args.Cards) == 0
	if sent && (recent && (last.err != "" || last.text == string(raw)) || idle && last.text == string(raw)) {
		pl.mu.Unlock()
		return
	}
	pl.seq++
	args.Epoch, args.Seq, args.AsOf = pl.epoch, pl.seq, asOf
	pl.mu.Unlock()

	var reply backlogapi.SyncReply
	syncCtx, cancel := context.WithTimeout(ctx, syncTimeout)
	err = a.host.RunCommand(syncCtx, cmdid.BacklogBoardSync, ws, args, &reply)
	cancel()
	next := syncState{text: string(raw), at: a.now()}
	if err != nil {
		next.err = err.Error()
		if next.err != last.err {
			fmt.Fprintf(os.Stderr, "factory: tell the backlog about %s: %v\n", ws, err)
		}
	}
	pl.mu.Lock()
	pl.synced[ws] = next
	pl.mu.Unlock()
	if err != nil {
		return
	}
	for _, id := range reply.Settled {
		a.store.settled(ctx, ws, id, args.Cards)
	}
	for _, end := range reply.Ends {
		if err := a.endCard(ctx, ws, end.Card, Ended{Why: end.Why, Reason: end.Reason, By: userLocal, At: end.At, Backlog: true}, endMarks[end.Why], nil); err != nil {
			fmt.Fprintf(os.Stderr, "factory: end card %s: %v\n", end.Card, err)
		}
	}
}

func (a *app) forgetSync() {
	a.pl.mu.Lock()
	clear(a.pl.synced)
	a.pl.mu.Unlock()
	for _, ws := range a.store.workspaces() {
		a.poke(ws)
	}
}

func (s *store) backlogBoards(ws string) []backlogapi.Board {
	out := []backlogapi.Board{}
	for _, b := range s.boards(ws) {
		if len(b.Steps) > 0 {
			out = append(out, backlogapi.Board{ID: b.ID, Title: b.Title, FirstStep: firstStepWords(b)})
		}
	}
	return out
}

func firstStepWords(b Board) string {
	role := roleTitle(b, b.Steps[0])
	if !b.Live {
		return role + boardOffWords
	}
	return role
}

func (a *app) backlogCards(ws string) []backlogapi.Card {
	out := []backlogapi.Card{}
	for _, b := range a.store.boards(ws) {
		for _, c := range a.store.cardsAll(ws, b.ID) {
			if c.Backlog > 0 && !(final(c) && c.settled()) {
				out = append(out, a.backlogCard(ws, b, c))
			}
		}
	}
	return out
}

func (a *app) backlogCard(ws string, b Board, c Card) backlogapi.Card {
	out := backlogapi.Card{Task: c.Backlog, Board: b.ID, Title: b.Title, Card: c.ID, Number: c.Number, Branch: c.Branch, Opened: c.Opened}
	if final(c) {
		out.Ended = endedWhy(c)
		if c.Ended != nil {
			out.Reason = c.Ended.Reason
		}
		if c.Landing != nil {
			out.Commit = short(c.Landing.Commit)
		}
		return out
	}
	out.State, _ = a.stateLine(ws, b, c)
	if c.State == stateQueued && !c.Draft && !b.Live {
		s, _ := stepOf(b, c.Step)
		out.State = holderTitle(b, s) + boardOffWords
	}
	_, held := a.store.claim(ws, c.ID)
	out.Working = held || c.State == stateWorking || c.State == stateCouncil
	need, waits := a.needOf(ws, b, c)
	out.NeedsYou = waits && !need.Held
	return out
}

func (s *store) settled(ctx context.Context, ws, id string, sent []backlogapi.Card) {
	i := slices.IndexFunc(sent, func(c backlogapi.Card) bool { return c.Card == id })
	if i < 0 {
		return
	}
	_, err := s.mutateCard(ctx, ws, id, func(c *Card) error {
		commit := ""
		if c.Landing != nil {
			commit = short(c.Landing.Commit)
		}
		if !final(*c) || c.settled() || endedWhy(*c) != sent[i].Ended || commit != sent[i].Commit {
			return errNoChange
		}
		c.Settled = true
		return nil
	})
	if err != nil && !errors.Is(err, errNoChange) {
		fmt.Fprintf(os.Stderr, "factory: settle card %s: %v\n", id, err)
	}
}

func cardEndCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args backlogapi.End) (any, error) {
	if cmd.Via != viaBacklog || cmd.Caller != "" || cmd.Agent {
		return nil, errOnlyBacklog
	}
	if endMarks[args.Why] == "" {
		return nil, errEndWhy
	}
	return nil, a.endCard(ctx, cmd.WorkspaceID, args.Card, Ended{Why: args.Why, Reason: args.Reason, By: actorOf(ctx), At: cmp.Or(args.At, a.now()), Backlog: true}, endMarks[args.Why], nil)
}

// endCard ends a card. A card that ends its epic ends with it.
func (a *app) endCard(ctx context.Context, ws, id string, end Ended, mark string, check cardCheck) error {
	if c, _ := a.store.card(ws, id); c.endsEpic() {
		e, _ := a.store.wholeEpic(ws, c)
		return a.closeEpic(ctx, ws, e, nil, end)
	}
	return a.endCardBy(ctx, ws, id, "", end, mark, check)
}

// endRequests answers all open requests of a card that ends. The one that asked to close it gets the reason of the end.
func (s *store) endRequests(ws, card, request, mark string, end Ended, put func(Request) Request) {
	by := cmp.Or(end.By, userLocal)
	for _, r := range s.requestsOf(ws, card) {
		switch {
		case r.Verdict != nil:
			continue
		case r.ID == request:
			r.Verdict = &Verdict{Kind: verdictClose, Notes: end.Reason, By: by, At: end.At}
		default:
			r.Verdict = &Verdict{Kind: verdictDropped, Notes: mark, By: by, At: s.now()}
		}
		put(r)
	}
}

// endCardBy ends this card alone, also an Accept and land whose epic ends.
func (a *app) endCardBy(ctx context.Context, ws, id, request string, end Ended, mark string, check cardCheck) error {
	by := cmp.Or(end.By, userLocal)
	c, _, err := a.store.mutateGate(ctx, ws, id, func(c *Card, put func(Request) Request) error {
		if err := check.run(*c); err != nil {
			return err
		}
		if final(*c) || c.Opened.After(end.At) {
			return errNoChange
		}
		if r, ok := a.store.closingOf(ws, c.ID); request != "" && (!ok || r.ID != request) {
			return errNoChange
		}
		cl, held := a.store.claim(ws, c.ID)
		a.store.endRequests(ws, c.ID, request, mark, end, put)
		c.State, c.Ended, c.Settled, c.Kept = stateWontDo, &end, false, nil
		c.Ask, c.Why, c.LimitBack = "", "", nil
		c.noWait()
		dropUncommittedLanding(c)
		c.council.stop()
		c.ballot.stop()
		if !held {
			return nil
		}
		if err := a.store.setPastLocked(ctx, ws, c.ID, cl.past()); err != nil {
			return err
		}
		return a.store.dropClaimLocked(ctx, ws, c.ID)
	})
	if errors.Is(err, errNoChange) || errors.Is(err, errCardNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	why := ""
	switch {
	case request != "":
		why = end.Reason
	case end.Reason != "":
		mark += ": " + end.Reason
	}
	if _, err := a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: by, Step: c.Step, Text: mark, Why: why}}); err != nil {
		return err
	}
	a.cardDone(pluginsdk.AsPlugin(ctx, "an ended card frees the cards that wait for it"), ws, c, "", true)
	a.poke(ws)
	return nil
}

func (a *app) stopEnded(ctx context.Context, ws string) {
	for _, c := range a.store.cardsAll(ws, "") {
		if c.State != stateWontDo || c.Ended == nil || c.Ended.Stopped {
			continue
		}
		stopCtx, cancel := context.WithTimeout(ctx, stopTimeout)
		err := a.stopRuns(stopCtx, ws, c.ID)
		cancel()
		if err != nil {
			fmt.Fprintf(os.Stderr, "factory: stop the sessions of card #%d: %v\n", c.Number, err)
			continue
		}
		if a.startsRun(ws, c.ID) {
			continue
		}
		if _, err := a.store.mutateCard(ctx, ws, c.ID, func(c *Card) error {
			if c.State != stateWontDo || c.Ended == nil {
				return errNoChange
			}
			ended := *c.Ended
			ended.Stopped = true
			c.Ended = &ended
			return nil
		}); err != nil && !errors.Is(err, errNoChange) {
			fmt.Fprintf(os.Stderr, "factory: mark card #%d stopped: %v\n", c.Number, err)
		}
	}
}

func (a *app) stopRuns(ctx context.Context, ws, card string) error {
	var errs []error
	for _, p := range a.store.pastRuns(ws, card) {
		if p.Ended {
			continue
		}
		if err := a.exec.Stop(ctx, p.Run); err != nil {
			errs = append(errs, err)
			continue
		}
		if !a.isStarting(p.Run) && !a.isStarting(seatKey(p.Run)) {
			errs = append(errs, a.store.endPast(ctx, ws, card, p.Run))
		}
	}
	for _, r := range a.store.requestsOf(ws, card) {
		if run := deciderRunOf(r); run != "" {
			errs = append(errs, a.exec.Stop(ctx, run))
		}
	}
	return errors.Join(errs...)
}

func (a *app) startsRun(ws, card string) bool {
	return slices.ContainsFunc(a.store.pastRuns(ws, card), func(p pastRun) bool { return a.isStarting(p.Run) || a.isStarting(seatKey(p.Run)) }) ||
		slices.ContainsFunc(a.store.requestsOf(ws, card), func(r Request) bool { return a.isStarting(deciderKey(r.ID)) })
}

func (a *app) isStarting(key string) bool {
	a.pl.mu.Lock()
	defer a.pl.mu.Unlock()
	return a.pl.starting[key]
}

func (a *app) freeTask(ctx context.Context, ws string, c Card, step string) error {
	if c.State != stateWontDo || c.Backlog <= 0 || endedWhy(c) == backlogapi.WhyDeleted {
		return nil
	}
	ctx = pluginsdk.AsPlugin(ctx, "the card comes back, so its backlog task is free again")
	task, err := a.readTask(ctx, ws, c.Backlog)
	if err != nil {
		return err
	}
	if other, ok := a.store.openCardOf(ws, c.Backlog); ok {
		return fmt.Errorf("backlog task #%d is already card #%d", c.Backlog, other.Number)
	}
	switch task.Status {
	case "idea", "todo", "not_now":
		return nil
	case "in_progress":
		if backlogapi.HeldByPerson(task.ClaimedBy) || task.OnBoard.Card == c.ID {
			return nil
		}
		return fmt.Errorf("backlog task #%d is in progress by %s: take it back first", c.Backlog, task.ClaimedBy)
	}
	b, _ := a.store.board(ws, c.Board)
	s, ok := stepOf(b, step)
	if task.Status != "wont_do" || endedWhy(c) != backlogapi.WhyWontDo || ok && columnKind(b, s.Column) == columnDone {
		return fmt.Errorf("backlog task #%d is closed: move it to Todo first", c.Backlog)
	}
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, backlogTimeout)
	defer cancel()
	if err := a.host.RunCommand(byRole(ctx, "reopen the task of a reopened card"), cmdid.BacklogUpdate, ws, map[string]any{"id": c.Backlog, "status": "todo"}, nil); err != nil {
		return fmt.Errorf("reopen backlog task #%d: %w", c.Backlog, err)
	}
	return nil
}

func (s *store) openCardOf(ws string, task int) (Card, bool) {
	for _, c := range s.cardsAll(ws, "") {
		if c.Backlog == task && !final(c) {
			return c, true
		}
	}
	return Card{}, false
}

func reopened(c *Card, now time.Time) {
	c.Ended, c.Settled, c.Opened = nil, false, now
	if c.Landing != nil {
		landing := *c.Landing
		landing.TaskClosed = false
		c.Landing = &landing
	}
}

func final(c Card) bool {
	return c.State == stateDone || c.State == stateWontDo
}

func (c Card) settled() bool {
	return c.Settled || c.Landing != nil && c.Landing.TaskClosed
}

func endedWhy(c Card) string {
	switch {
	case c.State == stateDone:
		return backlogapi.WhyDone
	case c.Ended != nil:
		return c.Ended.Why
	}
	return backlogapi.WhyWontDo
}

func cardContent(t backlogTask) (string, []Attachment) {
	text, _ := backlogapi.CardText(t.Source)
	fit, _ := backlogapi.CardAttachments(t.Source)
	attachments := make([]Attachment, 0, len(fit))
	for _, f := range fit {
		attachments = append(attachments, Attachment{Kind: f.Kind, Path: f.Path, Title: f.Title})
	}
	return strings.TrimSpace(text), attachments
}
