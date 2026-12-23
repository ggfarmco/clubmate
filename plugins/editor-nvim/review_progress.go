package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorapi"
)

const (
	factoryPlugin       = "factory"
	progressTimeout     = 8 * time.Second
	progressItemTimeout = 3 * time.Second
)

var (
	errOnlyFactory  = errors.New("only the Factory asks for this")
	errProgressItem = errors.New("review-progress: an item needs an absolute cwd and commit shas")
)

type nrevFiles struct {
	Files []nrevFile `json:"files"`
}

type nrevFile struct {
	Category string `json:"category"`
	Reviewed bool   `json:"reviewed"`
	Stale    bool   `json:"stale"`
}

func (a *app) progressCommand(ctx context.Context, cmd pluginsdk.CommandRun) (editorapi.ProgressReply, error) {
	if agentCall(cmd) || cmd.Via != factoryPlugin {
		return editorapi.ProgressReply{}, errOnlyFactory
	}
	var args editorapi.ProgressArgs
	if err := json.Unmarshal(cmd.Args, &args); err != nil {
		return editorapi.ProgressReply{}, fmt.Errorf("review-progress args: %w", err)
	}
	for _, item := range args.Items {
		if !filepath.IsAbs(item.Cwd) || !shaPattern.MatchString(item.Rev) || item.Head != "" && !shaPattern.MatchString(item.Head) {
			return editorapi.ProgressReply{}, errProgressItem
		}
	}
	ctx, cancel := context.WithTimeout(ctx, progressTimeout)
	defer cancel()
	reply := editorapi.ProgressReply{Items: make([]editorapi.Progress, len(args.Items))}
	for i, item := range args.Items {
		p, err := a.progressOf(ctx, item)
		if err != nil {
			logError("review progress", err)
			p = editorapi.Progress{Error: shortError(err.Error())}
		}
		reply.Items[i] = p
	}
	return reply, nil
}

func (a *app) progressOf(ctx context.Context, item editorapi.ProgressItem) (editorapi.Progress, error) {
	worktree := worktreeOf(item.Cwd)
	call := []string{"files", "--json", "--base", item.Rev, "--scope", item.Scope}
	if item.Head != "" {
		call = append(call, "--head", item.Head)
	}
	out, err := runNrev(ctx, a.nrev, worktree, progressItemTimeout, call...)
	if err != nil {
		return editorapi.Progress{}, err
	}
	var list nrevFiles
	if err := json.Unmarshal(out, &list); err != nil {
		return editorapi.Progress{}, fmt.Errorf("nrev files: %w", err)
	}
	return countFiles(list.Files, a.filtersOf(worktree, item.Scope)), nil
}

func (a *app) filtersOf(worktree, scope string) reviewFilters {
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	for _, r := range a.reviews {
		if r.Card != nil && r.Key.Worktree == worktree && r.Key.Scope == scope {
			return r.Filters
		}
	}
	return defaultFilters()
}

func countFiles(files []nrevFile, shown reviewFilters) editorapi.Progress {
	var p editorapi.Progress
	for _, f := range files {
		switch {
		case f.Category == categoryTest && !shown.Tests.Shown:
			p.Tests++
			continue
		case f.Category == categoryGen && !shown.Generated.Shown:
			p.Generated++
			continue
		case f.Category != categoryTest && f.Category != categoryGen && !shown.Code.Shown:
			continue
		}
		p.Total++
		if f.Reviewed && !f.Stale {
			p.Reviewed++
		}
	}
	return p
}
