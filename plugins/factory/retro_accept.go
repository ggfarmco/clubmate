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
	errAcceptTarget   = errors.New("invalid_params: name a note or pass all, not both")
)

type retroAcceptArgs struct {
	Agent string `json:"agent"`
	Note  string `json:"note,omitempty"`
	All   bool   `json:"all,omitempty"`
}

type retroAcceptReply struct {
	memoryReply
	Count int `json:"count"`
}

func retroAcceptCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args retroAcceptArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyAccept
	}
	if args.All == (args.Note != "") {
		return nil, errAcceptTarget
	}
	copies, err := a.copiesOf(ctx, cmd.WorkspaceID, args.Agent, args.Note)
	if err != nil {
		return nil, err
	}
	var note Note
	var count int
	_, _, err = a.changeNotes(ctx, cmd.WorkspaceID, copies.agents, "", func(nb map[string][]Note) (string, error) {
		mine := nb[args.Agent]
		if !args.All {
			i := slices.IndexFunc(mine, func(n Note) bool { return n.ID == args.Note })
			if i < 0 {
				return "", errNoteNotFound
			}
			if !freshNote(mine[i]) {
				return "", errNothingAccept
			}
			mine, note = mine[i:i+1], acceptedNote(mine[i])
		}
		for _, n := range slices.Clone(mine) {
			if !freshNote(n) {
				continue
			}
			count++
			for agent, id := range copies.of(nb, n.ID) {
				i := slices.IndexFunc(nb[agent], func(c Note) bool { return c.ID == id })
				nb[agent][i] = acceptedNote(nb[agent][i])
			}
		}
		return "", nil
	})
	if err != nil {
		return nil, err
	}
	ag, _ := a.store.agent(cmd.WorkspaceID, args.Agent)
	return retroAcceptReply{memoryReply: memoryReply{Agent: a.viewAgent(ag), Note: note}, Count: count}, nil
}

func acceptedNote(n Note) Note {
	n.New, n.Prev, n.PrevSource, n.PrevRun = false, "", "", ""
	return n
}
