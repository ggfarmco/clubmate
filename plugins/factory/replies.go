package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"unicode/utf8"

	"clubmate/pkg/lists"
	"clubmate/pkg/pluginsdk"
)

const (
	boardDraft   = "draft"
	boardLive    = "live"
	boardPending = "pending"
	boardOff     = "off"

	cardsBudget = 24000

	textEndsAsked = "How the cards end did not change: ends is a proposal, and only the user switches it on, in the Merge settings."
)

var errCardsAfter = errors.New("invalid_params: after is the next of the reply before, a card number")

type boardReply struct {
	Board         string   `json:"board"`
	Title         string   `json:"title"`
	Edit          int      `json:"edit"`
	State         string   `json:"state"`
	Changes       []string `json:"changes"`
	UnknownAgents []string `json:"unknownAgents,omitempty"`
	MissingBase   string   `json:"missingBase,omitempty"`
	Note          string   `json:"note,omitempty"`
}

type cardsReply struct {
	Cards []any  `json:"cards"`
	Total int    `json:"total"`
	Next  string `json:"next,omitempty"`
}

type cardRow struct {
	ID     string `json:"id"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	Step   string `json:"step"`
	State  string `json:"state"`
	Column string `json:"column"`
}

func (a *app) boardAnswer(cmd pluginsdk.CommandRun, before, after Board) any {
	if !agentCall(cmd) {
		return after
	}
	return a.boardReplyOf(cmd.WorkspaceID, before, after)
}

func (a *app) boardReplyOf(ws string, before, after Board) boardReply {
	old, next := before, after
	if after.Pending != nil {
		old, next = after, *after.Pending
	}
	note := ""
	if p := after.EndsProposed; p != nil && (before.EndsProposed == nil || *before.EndsProposed != *p) {
		note = textEndsAsked
	}
	return boardReply{
		Board:   after.ID,
		Title:   after.Title,
		Edit:    after.Edit,
		State:   boardState(after),
		Changes: changeTexts(boardChanges(old, next, a.agentNamesOf(ws))),
		Note:    note,
	}
}

func boardState(b Board) string {
	switch {
	case b.Pending != nil:
		return boardPending
	case b.Live:
		return boardLive
	case b.Version > 0:
		return boardOff
	}
	return boardDraft
}

func cardRows(cards []Card, after string, full bool, budget int) (cardsReply, error) {
	page := cardsReply{Cards: []any{}, Total: len(cards)}
	from := 0
	if after != "" {
		number, err := strconv.Atoi(after)
		if err != nil {
			return cardsReply{}, errCardsAfter
		}
		if from = slices.IndexFunc(cards, func(c Card) bool { return c.Number > number }); from < 0 {
			return page, nil
		}
	}
	size := 0
	for i, c := range cards[from:] {
		var row any = cardRow{ID: c.ID, Number: c.Number, Title: c.Title, Step: c.Step, State: c.State, Column: c.Column}
		if full {
			row = c
		}
		raw, err := json.Marshal(row)
		if err != nil {
			return cardsReply{}, err
		}
		size += utf8.RuneCount(raw) + 1
		if i > 0 && size > budget {
			page.Next = strconv.Itoa(cards[from+i-1].Number)
			break
		}
		page.Cards = append(page.Cards, row)
	}
	return page, nil
}

func (r importReply) forAgent(short any) any {
	reply, ok := short.(boardReply)
	if !ok {
		return r
	}
	reply.UnknownAgents, reply.MissingBase, reply.Note = lists.NonNil(r.UnknownAgents), r.MissingBase, cmp.Or(r.Note, reply.Note)
	return reply
}
