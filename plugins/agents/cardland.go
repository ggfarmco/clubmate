package main

import (
	"context"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/plugins/internal/gitrepo"
)

const (
	mayLandTimeout = 3 * time.Second
	mayLandPause   = 300 * time.Millisecond

	mayLandNoReply = "Clubmate could not check that this card may land, so nothing was committed. Call git_land again in this turn; if it says this again, end your turn and say so."
)

type mayLandReply struct {
	OK   bool   `json:"ok"`
	Text string `json:"text"`
}

func (a *app) factoryMayLand(ctx context.Context, workspaceID string, args landGateArgs) (string, bool) {
	s := a.session(args.Session)
	if s == nil {
		return "", true
	}
	rec := s.snapshot()
	if rec.Card == nil || !rec.CardLand {
		return "", true
	}
	reply, err := a.askMayLand(ctx, workspaceID, mayLandCall(ctx, rec.Card.ID, args))
	switch {
	case err != nil:
		logError("ask if a card may land", err)
		return mayLandNoReply, false
	case !reply.OK:
		return reply.Text, false
	}
	return "", true
}

func mayLandCall(ctx context.Context, card string, args landGateArgs) map[string]any {
	files, err := landFilesErr(ctx, args)
	return map[string]any{"card": card, "session": args.Session, "into": args.Into, "files": files, "unread": err != nil}
}

func (a *app) askMayLand(ctx context.Context, workspaceID string, call map[string]any) (mayLandReply, error) {
	ctx, cancel := context.WithTimeout(ctx, mayLandTimeout)
	defer cancel()
	for {
		var reply mayLandReply
		err := a.host.RunCommand(ctx, cmdid.FactoryMayLand, workspaceID, call, &reply)
		if err == nil {
			return reply, nil
		}
		select {
		case <-ctx.Done():
			return mayLandReply{}, err
		case <-time.After(mayLandPause):
		}
	}
}

func landFilesErr(ctx context.Context, args landGateArgs) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, mayLandTimeout)
	defer cancel()
	return diffFiles(ctx, args.Target, args.Old, args.Tree)
}

func diffFiles(ctx context.Context, dir, old, tree string) ([]string, error) {
	out, err := gitrepo.Run(ctx, dir, "diff", "--name-only", "-z", "--no-renames", "--no-ext-diff", old, tree)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(strings.Split(string(out), "\x00"), func(name string) bool { return name == "" }), nil
}
