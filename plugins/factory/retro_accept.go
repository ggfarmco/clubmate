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
	agents, err := a.store.mutateAgents(ctx, cmd.WorkspaceID, []string{args.Agent}, "", func(m map[string]*Agent, _ *Retro) error {
		ag := m[args.Agent]
		i := slices.IndexFunc(ag.Memory, func(n Note) bool { return n.ID == args.Note })
		if i < 0 {
			return errNoteNotFound
		}
		n := ag.Memory[i]
		if !n.New && n.Prev == "" {
			return errNothingAccept
		}
		n.New, n.Prev, n.PrevSource, n.PrevRun = false, "", "", ""
		ag.Memory[i] = n
		note = n
		return nil
	})
	if err != nil {
		return nil, err
	}
	return memoryReply{Agent: agents[0], Note: note}, nil
}
