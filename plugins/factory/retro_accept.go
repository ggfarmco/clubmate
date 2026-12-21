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
	var note Note
	var count int
	_, _, err := a.changeNotes(ctx, cmd.WorkspaceID, []string{args.Agent}, "", func(nb map[string][]Note) (string, error) {
		notes := nb[args.Agent]
		if args.All {
			for i, n := range notes {
				if freshNote(n) {
					notes[i] = acceptedNote(n)
					count++
				}
			}
			return "", nil
		}
		i := slices.IndexFunc(notes, func(n Note) bool { return n.ID == args.Note })
		if i < 0 {
			return "", errNoteNotFound
		}
		if !freshNote(notes[i]) {
			return "", errNothingAccept
		}
		notes[i] = acceptedNote(notes[i])
		note, count = notes[i], 1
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
