package main

import (
	"cmp"
	"context"
	"errors"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
)

const anyDepth = "**"

func validGlob(glob string) bool {
	if glob == "" || strings.HasPrefix(glob, "/") || strings.Contains(glob, ":") {
		return false
	}
	for seg := range strings.SplitSeq(glob, "/") {
		if seg == "" {
			return false
		}
		if _, err := path.Match(seg, ""); err != nil {
			return false
		}
	}
	return true
}

func matchGlob(glob, rel string) bool {
	return matchSegs(strings.Split(glob, "/"), strings.Split(rel, "/"))
}

func matchSegs(glob, parts []string) bool {
	g, p, deep, taken := 0, 0, -1, 0
	for p < len(parts) {
		switch {
		case g < len(glob) && glob[g] == anyDepth:
			deep, taken = g, p
			g++
		case g < len(glob) && matchSeg(glob[g], parts[p]):
			g++
			p++
		case deep >= 0:
			taken++
			g, p = deep+1, taken
		default:
			return false
		}
	}
	return !slices.ContainsFunc(glob[g:], func(seg string) bool { return seg != anyDepth })
}

func matchSeg(glob, part string) bool {
	ok, err := path.Match(glob, part)
	return err == nil && ok
}

const (
	maxPathFacts  = 3
	maxEditPaths  = 50
	pathPushTitle = "[Clubmate memory] About the files you just changed:"
)

type pathsArgs struct {
	In       string   `json:"in"`
	Session  string   `json:"session"`
	Worktree string   `json:"worktree"`
	Paths    []string `json:"paths"`
}

type pathsOut struct {
	Text string   `json:"text"`
	IDs  []string `json:"ids"`
}

func (a *app) pathsCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if !pluginCaller(cmd, viaAgents) {
		return nil, errPluginOnly
	}
	var args pathsArgs
	if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
		return nil, err
	}
	switch {
	case args.Session == "":
		return nil, errors.New("session is empty")
	case args.Worktree == "" || !filepath.IsAbs(args.Worktree):
		return nil, errors.New("worktree must be an absolute path")
	case len(args.Paths) > maxEditPaths:
		args.Paths = args.Paths[:maxEditPaths]
	}
	out := pathsOut{IDs: []string{}}
	if !a.on(args.In) || len(args.Paths) == 0 {
		return out, nil
	}
	repo, err := a.repoOf(ctx, args.Worktree)
	if err != nil || repo == "" {
		return out, err
	}
	rels := relPaths(args.Worktree, args.Paths)
	if len(rels) == 0 {
		return out, nil
	}
	facts, err := a.store.List(ctx, []string{pathPrefix + repo + ":*"})
	if err != nil {
		return nil, err
	}
	var hit []Fact
	for _, f := range facts {
		r, glob, ok := pathScopeParts(f.Scope)
		if ok && r == repo && validGlob(glob) && slices.ContainsFunc(rels, func(rel string) bool { return matchGlob(glob, rel) }) {
			hit = append(hit, f)
		}
	}
	if len(hit) == 0 {
		return out, nil
	}
	now := a.now()
	slices.SortStableFunc(hit, func(x, y Fact) int {
		if c := cmp.Compare(pushRank(x), pushRank(y)); c != 0 {
			return c
		}
		return cmp.Compare(readWeight(y, now), readWeight(x, now))
	})
	ids := make([]string, 0, len(hit))
	for _, f := range hit {
		ids = append(ids, f.ID)
	}
	fresh, err := a.store.NotTold(ctx, args.Session, ids)
	if err != nil {
		return nil, err
	}
	if len(fresh) > maxPathFacts {
		fresh = fresh[:maxPathFacts]
	}
	if fresh, err = a.store.Told(ctx, args.Session, fresh); err != nil || len(fresh) == 0 {
		return out, err
	}
	var b strings.Builder
	b.WriteString(pathPushTitle)
	for _, f := range hit {
		if slices.Contains(fresh, f.ID) {
			b.WriteString("\n- " + f.Title + ": " + cmp.Or(f.Description, f.Title))
		}
	}
	out.Text, out.IDs = b.String(), fresh
	logError("journal path push", a.store.Journal(ctx, Entry{Workspace: args.In, Session: args.Session, Kind: "push", Channel: "path", IDs: fresh, Tokens: len(out.Text) / charsPerTok}))
	return out, nil
}

func relPaths(worktree string, paths []string) []string {
	root := filepath.Clean(worktree)
	var out []string
	for _, p := range paths {
		if !filepath.IsAbs(p) {
			p = filepath.Join(root, p)
		}
		rel, err := filepath.Rel(root, filepath.Clean(p))
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		out = append(out, filepath.ToSlash(rel))
	}
	return out
}

func pushRank(f Fact) int {
	switch {
	case f.Pinned:
		return 0
	case f.Type == "feedback":
		return 1
	}
	return 2
}
