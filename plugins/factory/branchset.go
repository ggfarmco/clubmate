package main

import (
	"context"
	"errors"
	"strings"

	"clubmate/pkg/pluginsdk"
)

var (
	errUserOnlyBranches = errors.New("only the user can change the branches of a board: propose them with factory_board_write")
	errBranchesStale    = errors.New("the branches of this board changed: read them again")
)

type branchesSetArgs struct {
	Board      string  `json:"board"`
	Base       string  `json:"base"`
	BranchName string  `json:"branchName"`
	ExpectBase *string `json:"expectBase,omitempty"`
	ExpectName *string `json:"expectName,omitempty"`
}

func branchesSetCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args branchesSetArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyBranches
	}
	base, name := strings.TrimSpace(args.Base), cleanTemplate(args.BranchName)
	if err := checkTemplate(branchTemplate(Board{BranchName: name})); err != nil {
		return nil, err
	}
	ws := cmd.WorkspaceID
	b, ok := a.store.board(ws, args.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	if base != b.Base {
		if err := a.checkBase(ctx, ws, b.Repo, base, b.Ends == endsPR); err != nil {
			return nil, err
		}
	}
	b, _, err := a.store.mutateBoardCards(ctx, ws, args.Board, a.editorOf(ctx, cmd), func(b *Board, cards []Card) ([]Card, error) {
		if args.ExpectBase != nil && *args.ExpectBase != b.Base || args.ExpectName != nil && cleanTemplate(*args.ExpectName) != b.BranchName {
			return nil, errBranchesStale
		}
		b.Base, b.BranchName = base, name
		if b.Pending != nil {
			b.Pending.Base, b.Pending.BranchName = base, name
		}
		return unstuck(*b, cards), nil
	})
	if err != nil {
		return nil, err
	}
	a.pokeSettle(ws)
	return b, nil
}

func unstuck(b Board, cards []Card) []Card {
	var out []Card
	for _, c := range cards {
		if unstick(&c, b) {
			out = append(out, c)
		}
	}
	return out
}

func cleanTemplate(name string) string {
	name = strings.TrimSpace(name)
	if name == defaultBranchName {
		return ""
	}
	return name
}
