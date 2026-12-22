package main

import (
	"context"
	"errors"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/selfrepo"
)

const maxSummaryRunes = 200

var (
	errNotNight  = errors.New("only a night session may declare changes")
	errNoSummary = errors.New("a change needs a summary")
)

type declareArgs struct {
	Summary string `json:"summary"`
	Why     string `json:"why"`
	Reverts string `json:"reverts"`
}

type declareResult struct {
	Change string `json:"change"`
}

func (ns *nightShift) selfDeclareCommand(ctx context.Context, cmd pluginsdk.CommandRun, args declareArgs) (any, error) {
	if !cmd.Agent {
		return nil, errNotNight
	}
	s, err := ns.core.lookup(cmd.WorkspaceID, cmd.Caller)
	if err != nil {
		return nil, errNotNight
	}
	rec := s.snapshot()
	if rec.Night == "" {
		return nil, errNotNight
	}
	ctx, cancel := context.WithTimeout(ctx, selfTimeout)
	defer cancel()
	change, err := ns.declare(ctx, rec, args)
	if err != nil {
		return nil, err
	}
	return declareResult{Change: change}, nil
}

func (ns *nightShift) declare(ctx context.Context, rec record, args declareArgs) (string, error) {
	summary := clipRunes(oneLine(args.Summary), maxSummaryRunes)
	if summary == "" {
		return "", errNoSummary
	}
	ns.declareMu.Lock()
	defer ns.declareMu.Unlock()
	if s := ns.core.session(rec.ID); s != nil && s.snapshot().NightSealed {
		return "", errNightApplied
	}
	return ns.self.Declare(ctx, selfrepo.Declaration{Dir: rec.Worktree, Workspace: rec.Workspace, Summary: summary, Why: args.Why, Reverts: args.Reverts})
}

func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}
