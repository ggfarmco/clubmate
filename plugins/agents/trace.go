package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/provenance"
	"clubmate/plugins/internal/gitrepo"
)

type traceArgs struct {
	Rev string `json:"rev"`
	Cwd string `json:"cwd"`
}

type traceResult struct {
	Records []provenance.TraceRecord `json:"records"`
}

func (a *app) traceCommand(ctx context.Context, cmd pluginsdk.CommandRun) (traceResult, error) {
	var args traceArgs
	if err := decode(cmd.Args, &args); err != nil {
		return traceResult{}, err
	}
	dir := a.callerDir(cmd, args.Cwd)
	if !filepath.IsAbs(dir) {
		return traceResult{}, errBlameDir
	}
	root, ok := gitrepo.RepoRoot(dir)
	if !ok {
		return traceResult{}, provenance.ErrNotRepo
	}
	records, err := provenance.Trace(ctx, root, cmp.Or(args.Rev, "HEAD"))
	return traceResult{Records: records}, err
}

func (a *app) endSnapshot(s *session, rec record, turn int, checkpointSha string) {
	if checkpointSha == "" {
		return
	}
	ctx, cancel := context.WithTimeout(a.host.Own("close the checkpoint of a turn"), checkpointLimit)
	defer cancel()
	if _, err := provenance.EndCheckpoint(ctx, rec.Worktree, rec.ID, turn); err != nil {
		fmt.Fprintln(os.Stderr, "agents: end checkpoint:", err)
	}
	s.mu.Lock()
	deleted := s.deleted
	s.mu.Unlock()
	if deleted {
		if err := provenance.DeleteCheckpoints(ctx, rec.Worktree, rec.ID); err != nil {
			fmt.Fprintln(os.Stderr, "agents: delete checkpoints:", err)
		}
	}
}
