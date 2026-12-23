package main

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/internal/gitrepo"
)

type placeArgs struct {
	Worktree string `json:"worktree"`
	Selected bool   `json:"selected"`
}

type placeResult struct {
	Worktree   string `json:"worktree"`
	Label      string `json:"label"`
	Agent      string `json:"agent"`
	AgentLabel string `json:"agentLabel"`
	Blocked    string `json:"blocked,omitempty"`
}

func (a *app) placeCommand(ctx context.Context, cmd pluginsdk.CommandRun, args placeArgs) (any, error) {
	pick := a.pick()
	out := placeResult{Agent: pick, AgentLabel: agentLabel(pick)}
	p, root, err := workspaceRoot(ctx, a.host, cmd.WorkspaceID)
	switch {
	case errors.Is(err, errNoFolder):
		out.Blocked = err.Error()
		return out, nil
	case err != nil:
		return nil, err
	case args.Worktree != "" && a.workspaceWorktree(ctx, p, args.Worktree) == nil:
		root = args.Worktree
	case args.Selected:
		root = a.selectedRoot(ctx, p, cmd.WorkspaceID, root)
	}
	out.Worktree, out.Label = root, cmp.Or(gitrepo.BranchAt(ctx, root), filepath.Base(root))
	if ag, ok := agent.Get(pick); ok {
		if err := a.toolGated(ctx, ag, root, a.gatesOrLast(ctx)); err != nil {
			out.Blocked = err.Error()
		}
	}
	return out, nil
}
