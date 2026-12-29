package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/backlogapi"
)

const (
	markSkippedByHand = "skipped by hand"
	markCapReached    = "round cap reached"
	markWontDo        = "won't do"
	markMovedByHand   = "moved by hand"

	maxPriority = 3
)

var (
	ErrNotAllowed = errors.New("the board does not allow this move")
	ErrPastGate   = errors.New("only the user can move a card past the board's route")

	errUserOnlyCardSet = errors.New("only the user can change a card")
	errSameStep        = errors.New("the card is already on this step")
	errCardDone        = errors.New("the card is done")
	errTaskDeleted     = errors.New("the backlog task of this card was deleted: move the card or add a new one")
)

type moveArgs struct {
	Card string `json:"card"`
	Step string `json:"step"`
	Why  string `json:"why"`
}

type cardSetArgs struct {
	Seen     string  `json:"seen,omitempty"`
	Card     string  `json:"card"`
	Title    *string `json:"title"`
	Text     *string `json:"text"`
	Priority *int    `json:"priority"`
	WontDo   *bool   `json:"wontDo"`
	Base     *string `json:"base"`
}

type moveReply struct {
	Card    Card    `json:"card"`
	Entries []Entry `json:"entries"`
}

func allowed(b Board, from, to string) (Move, bool) {
	for _, m := range b.Moves {
		if m.From == from && m.To == to {
			return m, true
		}
	}
	return Move{}, false
}

func moveCard(c *Card, b Board, to string, by Address, why string) (Entry, error) {
	m, ok := allowed(b, c.Step, to)
	if !ok {
		return Entry{}, ErrNotAllowed
	}
	if c.State == stateWaitsForApproval && !m.Back {
		return Entry{}, ErrPastGate
	}
	e := Entry{Kind: entryMove, By: by, From: c.Step, To: to, Why: why, Back: m.Back}
	if m.Back {
		key := c.Step + ">" + to
		if c.Loops[key] >= m.Cap {
			c.State = stateCapReached
			e.Kind = entryMark
			e.Step = c.Step
			e.Text = markCapReached
			return e, nil
		}
		if c.Loops == nil {
			c.Loops = map[string]int{}
		}
		c.Loops[key]++
	}
	enter(c, b, to)
	c.movedBy(by)
	return e, nil
}

func cardColumn(c Card, b Board) string {
	switch {
	case c.State == stateWontDo:
		return columnOf(b, columnArchive)
	case needsYou(c.State):
		return columnOf(b, columnNeedsYou)
	case c.State == stateBlocked, c.State == stateWaitsForCard:
		return columnOf(b, columnBlocked)
	}
	if s, ok := stepOf(b, c.Step); ok {
		return s.Column
	}
	return columnOf(b, columnNeedsYou)
}

func moveCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args moveArgs) (any, error) {
	if !isUser(cmd) {
		return nil, ErrPastGate
	}
	return a.moveByHand(ctx, cmd.WorkspaceID, args, actOf(cmd), nil)
}

func (a *app) moveByHand(ctx context.Context, ws string, args moveArgs, act string, check cardCheck) (any, error) {
	if c, entries, ok, err := a.repeated(ctx, ws, args.Card, act); ok {
		return moveReply{Card: a.withColumn(ws, c), Entries: entries}, err
	}
	if len([]rune(args.Why)) > maxText {
		return nil, fmt.Errorf("invalid_params: why is longer than %d characters", maxText)
	}
	card, ok := a.store.card(ws, args.Card)
	if !ok {
		return nil, errCardNotFound
	}
	if parent, part := a.parentOf(ws, card); part {
		return nil, partFollows(parent)
	}
	if err := a.tl.load(ctx, ws, args.Card); err != nil {
		return nil, err
	}
	history := a.tl.list(ws, args.Card, 0, a.tl.count(ws, args.Card))
	if err := a.mayMove(ctx, ws, card, history, args.Step); err != nil {
		return nil, err
	}
	if old, _ := a.store.card(ws, args.Card); old.State == stateWontDo {
		if err := a.freeTask(ctx, ws, old, args.Step); err != nil {
			return nil, err
		}
	}
	if c, _ := a.store.card(ws, args.Card); c.Step != args.Step {
		b, _ := a.store.board(ws, c.Board)
		if s, ok := stepOf(b, args.Step); ok && isFinal(s) {
			a.nameRepo(ctx, ws, b, c)
		}
	}
	now := a.now()
	var entries []Entry
	c, _, err := a.store.mutateGate(ctx, ws, args.Card, func(c *Card, put func(Request) Request) error {
		if c.acts.state(act) != "" {
			return errActTwice
		}
		if err := check.run(*c); err != nil {
			return err
		}
		b, ok := a.store.board(ws, c.Board)
		if !ok {
			return errBoardNotFound
		}
		if _, ok := stepOf(b, args.Step); !ok {
			return fmt.Errorf("invalid_params: the board has no step %q", args.Step)
		}
		if c.Step == args.Step {
			return errSameStep
		}
		if err := a.mayMove(ctx, ws, *c, history, args.Step); err != nil {
			return err
		}
		order := routeOrder(b)
		move := Entry{
			Kind: entryMove,
			By:   actorOf(ctx),
			From: c.Step,
			To:   args.Step,
			Why:  args.Why,
			Back: slices.Index(order, args.Step) < slices.Index(order, c.Step),
		}
		entries = append(entries, move)
		skipped := gatesPast(b, history, c.Step, args.Step)
		for _, gate := range skipped {
			entries = append(entries, Entry{Kind: entryMark, By: actorOf(ctx), Step: gate, Text: markSkippedByHand})
		}
		if len(skipped) > 0 {
			c.Marks.SkippedByHand = &Skip{By: actorOf(ctx), At: now, Gate: skipped[0]}
		}
		a.dropGates(ws, *c, put, now, markMovedByHand)
		was := final(*c)
		enter(c, b, args.Step)
		c.movedBy(actorOf(ctx))
		c.StepEndedRun = movedByHandRun
		enterFinalByHand(c, b)
		if c.Landing.asksPR() {
			a.bind(ws, b, c)
		}
		if was && !final(*c) {
			reopened(c, now)
		}
		c.acts, entries = c.acts.start(act, entries, now)
		return nil
	})
	if errors.Is(err, errActTwice) {
		c, entries, _, err := a.repeated(ctx, ws, args.Card, act)
		return moveReply{Card: a.withColumn(ws, c), Entries: entries}, err
	}
	if err != nil {
		return nil, err
	}
	stored, err := a.finish(ctx, ws, c, entries)
	if err != nil {
		return nil, err
	}
	a.closeAsks(ctx, ws, c.ID)
	a.actDone(ctx, ws, c.ID, act)
	return moveReply{Card: a.withColumn(ws, c), Entries: stored}, nil
}

func cardSetCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args cardSetArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyCardSet
	}
	var title string
	if args.Title != nil {
		title = strings.TrimSpace(*args.Title)
		switch {
		case title == "":
			return nil, errTitleNeeded
		case len([]rune(title)) > maxTitle:
			return nil, errTitleLong
		}
	}
	if args.Text != nil && len([]rune(*args.Text)) > maxText {
		return nil, errTextLong
	}
	if args.Priority != nil && (*args.Priority < 0 || *args.Priority > maxPriority) {
		return nil, fmt.Errorf("invalid_params: priority must be from 0 to %d", maxPriority)
	}
	ws := cmd.WorkspaceID
	wontDo := args.WontDo != nil && *args.WontDo
	back := args.WontDo != nil && !*args.WontDo
	old, _ := a.store.card(ws, args.Card)
	if parent, part := a.parentOf(ws, old); part && (back || args.Priority != nil) {
		return nil, partFollows(parent)
	}
	if b, _ := a.store.board(ws, old.Board); back {
		if err := mayEnter(ctx, b, old.Step); err != nil {
			return nil, err
		}
		if err := a.freeTask(ctx, ws, old, old.Step); err != nil {
			return nil, err
		}
	}
	args.Base = trimmed(args.Base)
	if err := a.checkCardBase(ctx, ws, args.Card, "", args.Base); err != nil {
		return nil, err
	}
	now := a.now()
	var branchMark string
	c, err := a.store.mutateCard(ctx, ws, args.Card, func(c *Card) error {
		if args.Seen != "" {
			b, ok := a.store.board(ws, c.Board)
			if !ok || args.Seen != editRevision(*c, b) {
				return errFormChanged
			}
		}
		if wontDo && c.Part != nil {
			if err := a.mayLeaveOut(ws, *c); err != nil {
				return err
			}
		}
		if args.Base != nil {
			b, ok := a.store.board(ws, c.Board)
			if !ok {
				return errBoardNotFound
			}
			var err error
			if branchMark, err = setBase(c, b, *args.Base); err != nil {
				return err
			}
		}
		switch {
		case wontDo && c.State == stateDone:
			return errCardDone
		case back && c.State == stateWontDo && endedWhy(*c) == backlogapi.WhyDeleted:
			return errTaskDeleted
		case back && c.State == stateWontDo && !a.stepStands(ws, *c):
			return errStepGone
		case back && c.State == stateWontDo:
			b, _ := a.store.board(ws, c.Board)
			if err := mayEnter(ctx, b, c.Step); err != nil {
				return err
			}
			c.State = stateQueued
			if onFinal(b, *c) && prIsOpen(c.PR) {
				c.State = statePullRequest
			}
			reopened(c, now)
		default:
			back = false
		}
		if args.Title != nil {
			c.Title = title
		}
		if args.Text != nil {
			c.Text = *args.Text
		}
		if args.Priority != nil {
			c.Priority = *args.Priority
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if branchMark != "" {
		if _, err := a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: actorOf(ctx), Step: c.Step, Text: branchMark}}); err != nil {
			return nil, err
		}
	}
	switch {
	case wontDo:
		if err := a.endCard(ctx, ws, c.ID, Ended{Why: backlogapi.WhyWontDo, By: actorOf(ctx), At: now}, markWontDo, nil); err != nil {
			return nil, err
		}
		c, _ = a.store.card(ws, c.ID)
	case back:
		if _, err := a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: actorOf(ctx), Step: c.Step, Text: markBroughtBack}}); err != nil {
			return nil, err
		}
		a.poke(ws)
	}
	return a.withColumn(ws, c), nil
}

func (a *app) record(ctx context.Context, ws string, c Card, entries []Entry) ([]Entry, error) {
	stored := make([]Entry, 0, len(entries))
	for _, e := range entries {
		if e.Kind == entryMove && e.At.IsZero() {
			e.At = c.Updated
		}
		saved, err := a.tl.append(ctx, ws, c.ID, e)
		if err != nil {
			return stored, err
		}
		stored = append(stored, saved)
		if e.Kind == entryMark && c.Part != nil && (c.State == stateBlocked || c.State == stateCapReached) && (c.Why == "" || strings.Contains(e.Text, c.Why)) {
			a.tellParent(ctx, ws, c, e.By, markPartBlocked+e.Text)
		}
		if e.Kind == entryMove && c.Part == nil {
			a.emit(ctx, topicCardMoved, CardMoved{
				Workspace: ws,
				Card:      c.ID,
				Number:    c.Number,
				Board:     c.Board,
				From:      e.From,
				To:        e.To,
				By:        string(e.By),
				Back:      e.Back,
			})
		}
	}
	return stored, nil
}

func (a *app) withColumn(ws string, c Card) Card {
	if b, ok := a.store.board(ws, c.Board); ok {
		c.Column = a.columnFor(ws, c, b)
	}
	return c
}

func enter(c *Card, b Board, to string) {
	c.Step = to
	if developer, ok := lastCodeStep(b); ok && to == developer.ID {
		c.ResultRun = ""
	}
	c.State = stateQueued
	c.Ask = ""
	c.noWait()
	c.Draft = false
	c.Risk = nil
	c.Kept = nil
	dropUncommittedLanding(c)
	c.council.leave()
	c.ballot.leave()
	c.BoardVersion = b.Version
	if s, ok := stepOf(b, to); ok && columnKind(b, s.Column) == columnDone {
		c.State = stateDone
	}
}

func gatesPast(b Board, history []Entry, from, to string) []string {
	order := routeOrder(b)
	start, end := slices.Index(order, from), slices.Index(order, to)
	if start < 0 || end <= start {
		return nil
	}
	var out []string
	for _, id := range order[start:end] {
		if s, ok := stepOf(b, id); ok && isGate(s) && !gatePassed(order, history, id) {
			out = append(out, id)
		}
	}
	return out
}

func gatePassed(order []string, history []Entry, gate string) bool {
	at := slices.Index(order, gate)
	for _, e := range slices.Backward(history) {
		switch {
		case e.Kind == entryMark && e.Text == markSkippedByHand && e.Step == gate:
			return true
		case e.Kind == entryMove && !e.Back && e.From == gate:
			return true
		case e.Kind == entryMove && e.Back && slices.Index(order, e.To) <= at:
			return false
		}
	}
	return false
}

func isGate(s Step) bool {
	return s.Gate != nil && (s.Gate.Decider != "" || s.Gate.Final)
}

func mainRoute(b Board) []string {
	if len(b.Steps) == 0 {
		return nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(b.Steps))
	for step := b.Steps[0].ID; step != ""; {
		seen[step] = true
		out = append(out, step)
		step = nextOnRoute(b, step, seen)
	}
	return out
}

func nextOnRoute(b Board, step string, seen map[string]bool) string {
	if s, _ := stepOf(b, step); isGate(s) {
		next, _ := mainNext(b, step)
		if seen[next] {
			return ""
		}
		return next
	}
	end := ""
	for _, m := range b.Moves {
		if m.From != step || m.Back || seen[m.To] {
			continue
		}
		if s, ok := stepOf(b, m.To); !ok || !endStep(b, s) {
			return m.To
		}
		end = cmp.Or(end, m.To)
	}
	return end
}

func routeOrder(b Board) []string {
	out := mainRoute(b)
	main := len(out)
	for _, s := range b.Steps {
		if !slices.Contains(out[:main], s.ID) {
			out = append(out, s.ID)
		}
	}
	return out
}

func stepOf(b Board, id string) (Step, bool) {
	i := slices.IndexFunc(b.Steps, func(s Step) bool { return s.ID == id })
	if i < 0 {
		return Step{}, false
	}
	return b.Steps[i], true
}

func columnOf(b Board, kind string) string {
	for _, col := range b.Columns {
		if col.Kind == kind {
			return col.ID
		}
	}
	return kind
}

func columnKind(b Board, id string) string {
	for _, col := range b.Columns {
		if col.ID == id {
			return col.Kind
		}
	}
	return ""
}
