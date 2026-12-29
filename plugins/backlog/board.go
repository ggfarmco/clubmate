package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/backlogapi"
)

const (
	factoryPlugin      = "factory"
	pluginChangedTopic = "plugin.changed"

	sendTimeout = 10 * time.Second
	endTimeout  = 5 * time.Second
	syncTimeout = 5 * time.Second
)

type boardState struct {
	sync   sync.Mutex
	epoch  int64
	seq    int64
	boards []backlogapi.Board
}

type sendReply struct {
	Card   string `json:"card"`
	Number int    `json:"number"`
	Cursor string `json:"cursor,omitempty"`
}

func (b *backlog) boardState(workspaceID string) *boardState {
	b.mu.Lock()
	defer b.mu.Unlock()
	st, ok := b.boards[workspaceID]
	if !ok {
		st = &boardState{}
		b.boards[workspaceID] = st
	}
	return st
}

func (b *backlog) setBoards(st *boardState, boards []backlogapi.Board) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if slices.Equal(st.boards, boards) {
		return false
	}
	st.boards = slices.Clone(boards)
	return true
}

func (b *backlog) boardsOf(workspaceID string) []backlogapi.Board {
	st := b.boardState(workspaceID)
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(st.boards)
}

func (b *backlog) pluginEvent(ctx context.Context, ev pluginsdk.Event) {
	var p struct {
		ID      string `json:"id"`
		Running bool   `json:"running"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		logError(ev.Topic, err)
		return
	}
	if p.ID != factoryPlugin || p.Running {
		return
	}
	b.mu.Lock()
	for _, st := range b.boards {
		st.boards = nil
	}
	b.mu.Unlock()
	b.redrawAll(ctx)
	b.reconcileAllTalks(ctx)
}

func (b *backlog) boardSyncCmd(ctx context.Context, cmd pluginsdk.CommandRun, args backlogapi.SyncArgs) (any, error) {
	if cmd.Via != factoryPlugin || cmd.Caller != "" || cmd.Agent {
		return nil, fmt.Errorf("%w: %q", errUnknownCommand, cmd.ID)
	}
	ctx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	ws := cmd.WorkspaceID
	st := b.boardState(ws)
	st.sync.Lock()
	defer st.sync.Unlock()
	if args.Epoch < st.epoch || args.Epoch == st.epoch && args.Seq <= st.seq {
		return backlogapi.SyncReply{}, nil
	}
	st.epoch, st.seq = args.Epoch, args.Seq
	dirty := b.setBoards(st, args.Boards)
	reply, changed, err := b.applySync(ctx, ws, args)
	for id, kind := range changed {
		b.publishChange(ctx, ws, id, kind)
	}
	if dirty || len(changed) > 0 {
		b.render(ctx, ws)
		go b.sweepTalks(ctx, ws)
	}
	return reply, err
}

func (b *backlog) applySync(ctx context.Context, ws string, args backlogapi.SyncArgs) (backlogapi.SyncReply, map[int]string, error) {
	var reply backlogapi.SyncReply
	changed := map[int]string{}
	ends, err := b.store.ends(ctx, ws)
	if err != nil {
		return reply, changed, err
	}
	tasks, err := b.store.list(ctx, ws)
	if err != nil {
		return reply, changed, err
	}
	byID := make(map[int]Task, len(tasks))
	for _, t := range tasks {
		byID[t.ID] = t
	}
	var errs []error
	seen := map[string]bool{}
	for _, c := range args.Cards {
		seen[c.Card] = true
		if end, ok := ends[c.Card]; ok {
			if c.Ended == "" && holds(end, c) {
				reply.Ends = append(reply.Ends, end)
				continue
			}
			errs = append(errs, b.store.dropEnd(ctx, ws, c.Card))
		}
		t, known := byID[c.Task]
		if c.Ended == "" && (!known || t.Board != nil && t.Board.Card != c.Card) {
			continue
		}
		kind, err := "", error(nil)
		if known {
			kind, err = b.applyCard(ctx, ws, t, c, args.AsOf)
		}
		if err != nil && !errors.Is(err, errTaskNotFound) {
			errs = append(errs, err)
			continue
		}
		if kind != "" {
			changed[c.Task] = kind
		}
		if c.Ended != "" {
			reply.Settled = append(reply.Settled, c.Card)
		}
	}
	for _, t := range tasks {
		if t.Board == nil || seen[t.Board.Card] || !t.Board.At.Before(args.AsOf) {
			continue
		}
		lost := t.Board.Card
		_, _, err := b.store.mutate(ctx, ws, t.ID, edit{}, func(t *Task) error {
			if t.Board == nil || t.Board.Card != lost {
				return errUnchanged
			}
			t.leaveBoard(ctx, t.home(), whyStopped)
			return nil
		})
		if errors.Is(err, errUnchanged) {
			continue
		}
		errs = append(errs, err)
		changed[t.ID] = kindReleased
	}
	for card, end := range ends {
		if !seen[card] && end.At.Before(args.AsOf) {
			errs = append(errs, b.store.dropEnd(ctx, ws, card))
		}
	}
	return reply, changed, errors.Join(errs...)
}

func (b *backlog) applyCard(ctx context.Context, ws string, known Task, c backlogapi.Card, asOf time.Time) (string, error) {
	if !cardChanges(known, c) {
		return "", nil
	}
	kind := kindUpdated
	gone := b.goneOwner(ctx, ws, known.ID)
	_, _, err := b.store.mutate(ctx, ws, known.ID, edit{}, func(t *Task) error {
		mine := t.Board != nil && t.Board.Card == c.Card
		switch {
		case !cardChanges(*t, c):
			return errUnchanged
		case mine && c.Ended != "":
			kind = settle(ctx, t, c)
		case mine:
			next := boardCardOf(c, t.Board.At)
			t.Board = &next
			t.ClaimedBy = next.owner()
		case c.Ended != "":
			t.Note = withLine(t.Note, landedLine(c))
		default:
			ended, err := b.store.ended(ctx, ws, c)
			if err != nil {
				return err
			}
			if ended || b.store.busy(ws, t) || placeable(ctx, t, gone) != nil {
				return errUnchanged
			}
			t.toBoard(boardCardOf(c, asOf))
			kind = kindClaimed
		}
		return nil
	})
	switch {
	case errors.Is(err, errUnchanged):
		return "", nil
	case err != nil:
		return "", err
	}
	return kind, nil
}

func cardChanges(t Task, c backlogapi.Card) bool {
	switch {
	case t.Board != nil && t.Board.Card == c.Card:
		return c.Ended != "" || boardCardOf(c, t.Board.At) != *t.Board
	case c.Ended != "":
		return c.Commit != "" && !strings.Contains(t.Note, landedLine(c))
	}
	return t.Board == nil && !closed(t.Status)
}

func settle(ctx context.Context, t *Task, c backlogapi.Card) string {
	switch c.Ended {
	case backlogapi.WhyDone:
		line := fmt.Sprintf("Done on board %s as #%d", c.Title, c.Number)
		if c.Commit != "" {
			line += ", " + c.Commit
		}
		t.leaveBoard(ctx, statusDone, whyDone)
		t.Note = withLine(t.Note, line)
		return kindDone
	case backlogapi.WhyWontDo:
		reason := c.Reason
		if reason == "" {
			reason = fmt.Sprintf("Won't do on board %s as #%d", c.Title, c.Number)
		}
		t.leaveBoard(ctx, statusWontDo, whyWontDo)
		t.Note = withReason(t.Note, reason)
		return kindClosed
	}
	t.leaveBoard(ctx, t.home(), whyReturned)
	return kindReleased
}

func placeable(ctx context.Context, t *Task, gone func(string) bool) error {
	if err := boardHeld(ctx, t); err != nil {
		return err
	}
	switch {
	case t.Status == statusIdea || t.Status == statusTodo || t.Status == statusNotNow:
		return nil
	case t.Status == statusInProgress && (heldByPerson(t.ClaimedBy) || gone(t.ClaimedBy)):
		return nil
	case t.Status == statusInProgress:
		return fmt.Errorf("task #%d is in progress by %s: take it back first", t.ID, holderWords(t.ClaimedBy))
	}
	return fmt.Errorf("task #%d is %s and cannot go to a board", t.ID, t.Status)
}

func (b *backlog) sendCmd(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs) (any, error) {
	if err := b.notUser(ctx, cmd); err != nil {
		return nil, err
	}
	if !pluginsdk.MayOn(ctx, args.Board, contract.RightBoardAct) {
		return nil, pluginsdk.ErrBoardRight
	}
	ws := cmd.WorkspaceID
	gone := b.goneOwner(ctx, ws, args.ID)
	e := args.edit(stateFields...)
	t, release, err := b.store.reserve(ctx, ws, args.ID, e, func(t *Task) error { return placeable(ctx, t, gone) })
	if err != nil && t.Board != nil && (errors.Is(err, errRepeated) || t.Board.Board == args.Board) {
		return sendReply{Card: t.Board.Card, Number: t.Board.Number}, nil
	}
	if errors.Is(err, errRepeated) {
		return sendReply{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer release()
	var res struct {
		Placed backlogapi.Card `json:"placed"`
	}
	sendCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	err = b.h.RunCommand(sendCtx, cmdid.FactoryCardFromBacklog, ws, map[string]any{"task": args.ID, "board": args.Board}, &res)
	cancel()
	if err != nil {
		return nil, err
	}
	card := boardCardOf(res.Placed, time.Now().UTC())
	gone = b.goneOwner(ctx, ws, args.ID)
	_, cursor, err := b.change(ctx, ws, args.ID, edit{request: e.request}, kindClaimed, "", func(t *Task) error {
		if t.Board != nil && t.Board.Card == card.Card {
			return errUnchanged
		}
		if err := placeable(ctx, t, gone); err != nil {
			return err
		}
		t.toBoard(card)
		return nil
	})
	if err != nil && !errors.Is(err, errUnchanged) {
		end := backlogapi.End{Card: card.Card, Why: backlogapi.WhyReturned, At: time.Now().UTC()}
		logError("end card "+card.Card, b.store.setEnd(ctx, ws, end))
		b.endCard(ctx, ws, end)
		return nil, err
	}
	return sendReply{Card: card.Card, Number: card.Number, Cursor: cursor}, nil
}

func (b *backlog) returnCmd(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs) (any, error) {
	if err := b.notUser(ctx, cmd); err != nil {
		return nil, err
	}
	t, cursor, err := b.change(ctx, cmd.WorkspaceID, args.ID, args.edit(stateFields...), kindReleased, "", func(t *Task) error {
		if t.Board == nil {
			return fmt.Errorf("task #%d: %w", t.ID, errNotOnBoard)
		}
		t.leaveBoard(ctx, t.home(), whyReturned)
		return nil
	})
	if failed(err) {
		return nil, err
	}
	return b.taskReply(ctx, cmd.WorkspaceID, t, cursor), nil
}

func (b *backlog) change(ctx context.Context, ws string, id int, e edit, kind, reason string, fn func(*Task) error) (Task, string, error) {
	var end *backlogapi.End
	talk := ""
	t, cursor, err := b.store.mutate(ctx, ws, id, e, func(t *Task) error {
		before, talked := t.Board, t.Discussion
		if err := fn(t); err != nil {
			return err
		}
		if t.Status != statusIdea && t.Status != statusTodo {
			t.Discussion = nil
		}
		if talked != nil && t.Discussion == nil {
			talk = talked.Session
		}
		if before == nil || t.Board != nil {
			return nil
		}
		if !pluginsdk.MayOn(ctx, before.Board, contract.RightBoardAct) {
			return pluginsdk.ErrBoardRight
		}
		end = &backlogapi.End{Card: before.Card, Why: endWhy(t.Status), Reason: reason, At: time.Now().UTC()}
		return b.store.setEnd(ctx, ws, *end)
	})
	if err != nil {
		if end != nil {
			logError("keep card "+end.Card, b.store.dropEnd(ctx, ws, end.Card))
		}
		return t, cursor, err
	}
	b.changed(ctx, ws, id, kind)
	if end != nil {
		b.endCard(ctx, ws, *end)
	}
	if talk != "" {
		b.endTalk(ctx, ws, talk)
	}
	return t, cursor, nil
}

func (b *backlog) deleteTask(ctx context.Context, ws string, id int) error {
	t, err := b.store.get(ctx, ws, id)
	if err != nil {
		return err
	}
	var end *backlogapi.End
	if t.Board != nil {
		if !pluginsdk.MayOn(ctx, t.Board.Board, contract.RightBoardAct) {
			return pluginsdk.ErrBoardRight
		}
		end = &backlogapi.End{Card: t.Board.Card, Why: backlogapi.WhyDeleted, At: time.Now().UTC()}
		if err := b.store.setEnd(ctx, ws, *end); err != nil {
			return err
		}
	}
	if err := b.store.remove(ctx, ws, id); err != nil {
		if end != nil {
			logError("keep card "+end.Card, b.store.dropEnd(ctx, ws, end.Card))
		}
		return err
	}
	b.changed(ctx, ws, id, kindDeleted)
	if end != nil {
		b.endCard(ctx, ws, *end)
	}
	if t.Discussion != nil {
		b.endTalk(ctx, ws, t.Discussion.Session)
	}
	return nil
}

func (b *backlog) endCard(ctx context.Context, ws string, end backlogapi.End) {
	ctx, cancel := context.WithTimeout(ctx, endTimeout)
	defer cancel()
	logError("end card "+end.Card, b.h.RunCommand(ctx, cmdid.FactoryCardEnd, ws, end, nil))
}

func (t *Task) leaveBoard(ctx context.Context, status, why string) {
	releaseClaim(ctx, t, why)
	t.Status = status
}

func landedLine(c backlogapi.Card) string {
	return fmt.Sprintf("Card #%d on %s landed as %s", c.Number, c.Title, c.Commit)
}
