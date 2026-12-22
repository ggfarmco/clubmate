package main

import (
	"context"

	"clubmate/plugins/agents/internal/provenance"
)

func reviewedCheckpoint(ctx context.Context, rec record, tree string) (string, error) {
	if rec.Night != "" {
		return "", nil
	}
	return provenance.Reviewed(ctx, rec.Worktree, rec.ID, tree)
}

func turnCheckpoint(ctx context.Context, rec record, turn int) (string, error) {
	if rec.Night != "" {
		return "", nil
	}
	return provenance.Checkpoint(ctx, rec.Worktree, rec.ID, turn)
}

func dropCheckpoints(ctx context.Context, rec record) error {
	if rec.Night != "" {
		return nil
	}
	return provenance.DeleteCheckpoints(ctx, rec.Worktree, rec.ID)
}
