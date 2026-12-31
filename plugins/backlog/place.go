package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/backlogapi"
)

const (
	whySent     = "sent to a board"
	whyReturned = "returned"
)

var errNotOnBoard = errors.New("it is not on a board")

type BoardCard struct {
	Board    string    `json:"board"`
	Title    string    `json:"title"`
	Card     string    `json:"card"`
	Number   int       `json:"number"`
	State    string    `json:"state,omitempty"`
	Branch   string    `json:"branch,omitempty"`
	Working  bool      `json:"working,omitempty"`
	NeedsYou bool      `json:"needsYou,omitempty"`
	At       time.Time `json:"at"`
}

func boardCardOf(c backlogapi.Card, at time.Time) BoardCard {
	return BoardCard{Board: c.Board, Title: c.Title, Card: c.Card, Number: c.Number, State: c.State, Branch: c.Branch, Working: c.Working, NeedsYou: c.NeedsYou, At: at}
}

func (c BoardCard) owner() string {
	if c.closed() {
		return closedBoard
	}
	return fmt.Sprintf("%s · card #%d", c.Title, c.Number)
}

func boardHeld(ctx context.Context, t *Task) error {
	if t.Board == nil {
		return nil
	}
	if !pluginsdk.MayOn(ctx, t.Board.Board, contract.RightBoardWatch) {
		return errClosedBoard(t.ID)
	}
	return fmt.Errorf("task #%d is on %s as card #%d: return it first", t.ID, t.Board.Title, t.Board.Number)
}

func errClosedBoard(id int) error {
	return fmt.Errorf("task #%d is on a board that is closed to you", id)
}

func (t *Task) home() string {
	if t.Board != nil {
		return cmp.Or(t.ClaimedFrom, statusTodo)
	}
	return cmp.Or(t.ClaimedFrom, statusIdea)
}

func (t *Task) toBoard(c BoardCard) {
	if t.Status == statusInProgress {
		t.LastClaimedBy = t.ClaimedBy
	} else {
		t.ClaimedFrom = t.Status
	}
	t.Status = statusInProgress
	t.ClaimedBy = c.owner()
	t.ClaimedAt = c.At
	t.Board = &c
	t.Discussion = nil
	t.move(OwnerMove{Owner: t.ClaimedBy, At: c.At, Why: whySent})
}

func endWhy(status string) string {
	switch status {
	case statusDone:
		return backlogapi.WhyDone
	case statusWontDo:
		return backlogapi.WhyWontDo
	}
	return backlogapi.WhyReturned
}

func withLine(note, line string) string {
	if note = strings.TrimRightFunc(note, unicode.IsSpace); note == "" {
		return line
	}
	return note + "\n\n" + line
}
