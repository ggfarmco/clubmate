package main

import (
	"context"
	"errors"
	"slices"

	"clubmate/pkg/pluginsdk"
)

var (
	errUserOnlyAccept = errors.New("only the user accepts a retro note")
	errNothingAccept  = errors.New("this note was not added or changed by a retro")
)

type retroAcceptArgs struct {
	Agent string `json:"agent"`
	Note  string `json:"note"`
}

func retroAcceptCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args retroAcceptArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyAccept
	}
	var note Note
	_, _, err := a.changeNotes(ctx, cmd.WorkspaceID, []string{args.Agent}, "", func(nb map[string][]Note) (string, error) {
		notes := nb[args.Agent]
		i := slices.IndexFunc(notes, func(n Note) bool { return n.ID == args.Note })
		if i < 0 {
			return "", errNoteNotFound
		}
		n := notes[i]
		if !n.New && n.Prev == "" {
			return "", errNothingAccept
		}
		n.New, n.Prev, n.PrevSource, n.PrevRun = false, "", "", ""
		notes[i] = n
		note = n
		return "", nil
	})
	if err != nil {
		return nil, err
	}
	ag, _ := a.store.agent(cmd.WorkspaceID, args.Agent)
	return memoryReply{Agent: a.viewAgent(ag), Note: note}, nil
}
