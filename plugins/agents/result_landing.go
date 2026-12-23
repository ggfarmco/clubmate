package main

import (
	"slices"

	"clubmate/plugins/agents/internal/transcript"
	"clubmate/plugins/internal/gitrepo"
)

const worktreeCreatedTopic = "git.worktree.created"

type treeCreated struct {
	Workspace string `json:"workspace"`
	Worktree  string `json:"worktree"`
	Branch    string `json:"branch"`
	Session   string `json:"session"`
}

func (a *app) noteTree(t treeCreated) {
	s := a.session(t.Session)
	if s == nil {
		return
	}
	s.recordQuietly(kindWorkTree, transcript.Tree{Path: gitrepo.Canonical(t.Worktree), Branch: t.Branch})
	s.changed(changeUpdate, true)
}

func (a *app) noteLanding(args landGateArgs) {
	if args.Commit == "" {
		return
	}
	l := transcript.Landing{Commit: args.Commit, Into: args.Into, Default: args.Default, Source: args.Source, Repo: args.Target, SourceTree: args.SourceTree, Tested: args.Tested, Note: args.Note}
	for _, s := range a.landedFor(args) {
		if s.snapshot().ID == args.Session {
			a.addLanding(s, l)
			continue
		}
		go a.addLanding(s, l)
	}
}

func (a *app) addLanding(s *session, l transcript.Landing) {
	s.recordQuietly(kindLanded, l)
	s.changed(changeUpdate, true)
	if !turnActive(s.snapshot()) {
		go a.recordFacts(s, false)
	}
}

func (a *app) landedFor(args landGateArgs) []*session {
	var out []*session
	add := func(s *session) {
		if s != nil && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	lander := a.session(args.Session)
	add(lander)
	builder, _ := a.builderOf(args)
	if builder == nil {
		builder = lander
	}
	if builder == nil {
		return out
	}
	top := builder.snapshot()
	for r := range a.ancestry(top) {
		if !r.isAside() {
			top = r
		}
	}
	add(a.session(top.ID))
	for _, s := range []*session{lander, builder} {
		if s == nil || s.snapshot().Card == nil {
			continue
		}
		card := s.snapshot().Card.ID
		for _, o := range a.allSessions() {
			if rec := o.snapshot(); rec.Card != nil && rec.Card.ID == card && rec.HasResult {
				add(o)
			}
		}
	}
	return out
}
