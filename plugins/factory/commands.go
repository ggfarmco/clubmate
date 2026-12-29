package main

import (
	"context"
	"fmt"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/factoryapi"
)

const (
	defaultTimelinePage = 50
	maxTimelinePage     = 200
)

type boardsRow struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Live     bool   `json:"live"`
	NeedsYou int    `json:"needsYou"`
}

type boardNewArgs struct {
	Template string `json:"template"`
	Title    string `json:"title"`
	Repo     string `json:"repo"`
	Base     string `json:"base"`
}

type boardArgs struct {
	Board string `json:"board"`
}

type cardArgs struct {
	Card   string `json:"card"`
	Before int    `json:"before"`
	Limit  int    `json:"limit"`
}

type cardReply struct {
	Card     Card      `json:"card"`
	Timeline []Entry   `json:"timeline"`
	Total    int       `json:"total"`
	Requests []Request `json:"requests"`
	Parts    []partRow `json:"parts,omitempty"`

	Council *councilView `json:"council,omitempty"`
	Ballot  *councilView `json:"ballot,omitempty"`

	cardDossier
}

func boardsCommand(a *app, _ context.Context, cmd pluginsdk.CommandRun) (any, error) {
	boards := a.store.boards(cmd.WorkspaceID)
	cards := a.store.cards(cmd.WorkspaceID, "")
	rows := make([]boardsRow, 0, len(boards))
	for _, b := range boards {
		row := boardsRow{ID: b.ID, Title: b.Title, Live: b.Live}
		for _, c := range cards {
			if c.Board == b.ID && a.waitsForMe(cmd.WorkspaceID, c) && a.cardNeedsYou(cmd.WorkspaceID, c) {
				row.NeedsYou++
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func boardNewCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args boardNewArgs) (any, error) {
	b, ok := newBoardFromTemplate(args.Template)
	if !ok {
		return nil, fmt.Errorf("invalid_params: template must be %s or %s", templateDevelopment, templateBlank)
	}
	b.Title = strings.TrimSpace(args.Title)
	if b.Title == "" {
		b.Title = strings.ToUpper(b.Template[:1]) + b.Template[1:]
	}
	if len([]rune(b.Title)) > maxTitle {
		return nil, errTitleLong
	}
	b.Repo = strings.TrimSpace(args.Repo)
	b.Base = strings.TrimSpace(args.Base)
	if err := a.checkBase(ctx, cmd.WorkspaceID, b.Repo, b.Base, true); err != nil {
		return nil, err
	}
	b, asked, err := a.createBoard(ctx, cmd, b, nil)
	if err != nil || asked != nil {
		return asked, err
	}
	return a.boardAnswer(cmd, Board{}, b), nil
}

func (a *app) createBoard(ctx context.Context, cmd pluginsdk.CommandRun, b Board, unknown []string) (made Board, asked any, err error) {
	if !agentCall(cmd) && !isUser(cmd) {
		return Board{}, nil, errUserOnlyBoardNew
	}
	ws := cmd.WorkspaceID
	key, writer, byWriter := a.writerOf(ctx, cmd)
	byWriter = byWriter && key == writerNew
	if agentCall(cmd) && !byWriter {
		asked, err = a.askNew(ctx, cmd, b, unknown)
		return Board{}, asked, err
	}
	made, err = a.addBoard(ctx, ws, b, a.editorOf(ctx, cmd))
	if err == nil && byWriter {
		a.bindWriter(ctx, ws, writer.Run, made.ID)
	}
	return made, nil, err
}

func (a *app) addBoard(ctx context.Context, ws string, b Board, by Editor) (Board, error) {
	b, err := a.store.addBoard(ctx, ws, b, by)
	if err == nil {
		a.emit(ctx, topicBoardChanged, BoardChanged{Workspace: ws, Board: b.ID, Version: b.Version, Live: b.Live})
	}
	return b, err
}

func presenceCommand(a *app, ctx context.Context, _ pluginsdk.CommandRun) (any, error) {
	if err := a.loadKnown(ctx); err != nil {
		return nil, err
	}
	out := map[string]factoryapi.Presence{}
	for _, ws := range a.store.workspaces() {
		if n := len(a.store.boards(ws)); n > 0 {
			out[ws] = factoryapi.Presence{Boards: n}
		}
	}
	return out, nil
}

func boardCommand(a *app, _ context.Context, cmd pluginsdk.CommandRun, args boardArgs) (any, error) {
	b, ok := a.store.board(cmd.WorkspaceID, args.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	return b, nil
}

func cardCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args cardArgs) (any, error) {
	ws := cmd.WorkspaceID
	c, ok := a.store.card(ws, args.Card)
	if !ok {
		return nil, errCardNotFound
	}
	if err := a.tl.load(ctx, ws, c.ID); err != nil {
		return nil, err
	}
	limit := args.Limit
	if limit <= 0 {
		limit = defaultTimelinePage
	}
	entries := a.tl.list(ws, c.ID, args.Before, min(limit, maxTimelinePage))
	if entries == nil {
		entries = []Entry{}
	}
	requests := a.store.requestsOf(ws, c.ID)
	if requests == nil {
		requests = []Request{}
	}
	reply := cardReply{Card: a.withColumn(ws, c), Timeline: entries, Total: a.tl.count(ws, c.ID), Requests: requests, Parts: a.partRows(ws, c), cardDossier: a.dossierReply(ws, c)}
	a.councilsFor(ctx, cmd, c, &reply)
	return reply, nil
}

type cardsArgs struct {
	Board string `json:"board"`
	Slim  bool   `json:"slim"`
	Full  bool   `json:"full"`
	After string `json:"after"`
}

type slimCard struct {
	ID     string `json:"id"`
	Number int    `json:"number"`
	Title  string `json:"title"`
}

func cardsCommand(a *app, _ context.Context, cmd pluginsdk.CommandRun, args cardsArgs) (any, error) {
	if args.Board != "" {
		if _, ok := a.store.board(cmd.WorkspaceID, args.Board); !ok {
			return nil, errBoardNotFound
		}
	}
	cards := a.store.cards(cmd.WorkspaceID, args.Board)
	if args.Slim {
		slim := make([]slimCard, 0, len(cards))
		for _, c := range cards {
			slim = append(slim, slimCard{ID: c.ID, Number: c.Number, Title: c.Title})
		}
		return slim, nil
	}
	if cards == nil {
		cards = []Card{}
	}
	for i := range cards {
		cards[i] = a.withColumn(cmd.WorkspaceID, cards[i])
		if cards[i].Split != nil {
			cards[i].Split.Plan = nil
		}
	}
	if agentCall(cmd) {
		return cardRows(cards, args.After, args.Full, cardsBudget)
	}
	return cards, nil
}
