package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/landgate"
	"clubmate/plugins/internal/secretsapi"
)

var errNoGateEnv = errors.New("Clubmate could not read the land gate of this repo, try again")

func (a *app) sessionEnvCommand(ctx context.Context, cmd pluginsdk.CommandRun, args sessionArgs) (any, error) {
	if err := secretsCaller(cmd); err != nil {
		return nil, err
	}
	s := a.session(args.Session)
	if s == nil {
		return nil, fmt.Errorf("%w: %s", errNoSession, args.Session)
	}
	rec := s.snapshot()
	if rec.closed() {
		return nil, errClosed
	}
	set, err := a.checkedGateEnv(ctx, rec)
	if err != nil {
		return nil, err
	}
	maps.Copy(set, map[string]string{agentSessionEnv: rec.ID, contract.WorkspaceEnv: rec.Workspace})
	return secretsapi.SessionEnv{Drop: slices.Concat(droppedEnv, landgate.Inherited, agentOf(rec).Auth().Unset), Set: set, Dir: rec.Worktree}, nil
}

func (a *app) checkedGateEnv(ctx context.Context, rec record) (map[string]string, error) {
	repo, err := primaryRead(ctx, rec.Worktree)
	if err != nil {
		return nil, errNoGateEnv
	}
	if repo == "" || rec.Night != "" {
		return map[string]string{}, nil
	}
	if _, err := a.gates(ctx); err != nil {
		return nil, errNoGateEnv
	}
	env := a.gateEnv(ctx, rec)
	if len(env) == 0 {
		return nil, errNoGateEnv
	}
	return env, nil
}
