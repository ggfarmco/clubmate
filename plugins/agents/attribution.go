package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/provenance"
)

var (
	errBlameTarget = errors.New("pass path or commit")
	errBlameDir    = errors.New("pass cwd (absolute) or call from an agent session")
)

type blameArgs struct {
	Path      string `json:"path"`
	Commit    string `json:"commit"`
	Cwd       string `json:"cwd"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
}

type blameResult struct {
	Attributions []provenance.Attribution `json:"attributions"`
}

type commitsPayload struct {
	Turn    int      `json:"turn"`
	Commits []string `json:"commits"`
}

func (a *app) blameCommand(ctx context.Context, cmd pluginsdk.CommandRun) (blameResult, error) {
	var args blameArgs
	if err := decode(cmd.Args, &args); err != nil {
		return blameResult{}, err
	}
	if (args.Path == "") == (args.Commit == "") {
		return blameResult{}, errBlameTarget
	}
	dir := a.callerDir(cmd, args.Cwd)
	if args.Path != "" && filepath.IsAbs(args.Path) {
		ranges, err := provenance.Blame(ctx, args.Path, args.StartLine, args.EndLine)
		return blameResult{Attributions: a.withBuilders(ranges)}, err
	}
	if !filepath.IsAbs(dir) {
		return blameResult{}, errBlameDir
	}
	if args.Path != "" {
		ranges, err := provenance.Blame(ctx, filepath.Join(dir, args.Path), args.StartLine, args.EndLine)
		return blameResult{Attributions: a.withBuilders(ranges)}, err
	}
	at, err := provenance.OfCommit(ctx, dir, args.Commit)
	if err != nil {
		return blameResult{}, err
	}
	at.Builder = a.buildersOf([]string{at.Commit})[at.Commit]
	if at.Session == "" && at.Builder == "" {
		return blameResult{}, nil
	}
	return blameResult{Attributions: []provenance.Attribution{at}}, nil
}

func (a *app) callerDir(cmd pluginsdk.CommandRun, cwd string) string {
	if cwd == "" && cmd.Caller != "" {
		if s, err := a.lookup(cmd.WorkspaceID, cmd.Caller); err == nil {
			return s.snapshot().Worktree
		}
	}
	return cwd
}

func (a *app) attributeTurn(rec record, turn int, checkpointSha, prompt string) []string {
	if checkpointSha == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), checkpointLimit)
	defer cancel()
	commits, err := provenance.Attribute(ctx, rec.Worktree, provenance.Attribution{
		Session:    rec.ID,
		Turn:       turn,
		Agent:      rec.Agent,
		Title:      rec.Title,
		Prompt:     titleOf(prompt),
		Checkpoint: checkpointSha,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: attribute:", err)
	}
	return commits
}
