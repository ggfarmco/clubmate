package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

const (
	handoffPieceLimit = 2000
	handoffHead       = "[Clubmate handoff] You continue agent session %q (%s) in %s; it is closed now. Read its full transcript with agents_transcript session=%s when this summary is not enough."
	handoffDefault    = "Pick up where it left off."
)

var (
	errHandoffRunning = errors.New("stop the session's running turn before handing it off")
	errHandedOff      = errors.New("the session was already handed off")
)

type handoffArgs struct {
	Session string `json:"session"`
	Note    string `json:"note"`
	brief   string
}

type handoffResult struct {
	Session string `json:"session"`
}

func (a *app) handoff(ctx context.Context, s *session, args handoffArgs, from string) (*session, error) {
	if s.snapshot().Night != "" {
		return nil, errNightHandoff
	}
	if s.snapshot().isAside() {
		return nil, errAsideHandoff
	}
	if rec := s.snapshot(); gone(rec) {
		return nil, errors.New(goneText(rec))
	}
	if s.snapshot().discusses() {
		return nil, errDiscussHandoff
	}
	finish, _ := a.sessionDefaults(ctx, cmp.Or(s.snapshot().ParentSession, s.snapshot().StartedBy))
	a.spawnMu.Lock()
	defer a.spawnMu.Unlock()
	a.landMu.Lock()
	defer a.landMu.Unlock()
	old := s.snapshot()
	switch {
	case turnActive(old):
		return nil, errHandoffRunning
	case old.HandoffTo != "":
		return nil, errHandedOff
	}
	if err := a.canSpawnLocked(old.ParentSession); err != nil {
		return nil, err
	}
	if a.leavingLocked(old.Worktree) {
		return nil, errFolderLeaving
	}
	if old.Task != nil {
		finish = old.Finish
	}
	first := promptArgs{Text: args.brief, From: from}
	if first.Text == "" {
		first.Text = handoffBrief(s.view(0), args.Note, a.chainTask(s))
	}
	asked := s.askDocsWaiting()
	chain := cmp.Or(a.chainOf(old), old.ID)
	a.beginHandoff(old.ID)
	a.closeSession(ctx, s, false)
	moved := s.askDocsToMove(asked)
	if len(moved) > 0 {
		first.Text += "\n\n" + askMovedText(moved)
	}
	a.connectMu.Lock()
	defer a.connectMu.Unlock()
	next, err := a.launch(record{
		Workspace: old.Workspace,
		Worktree:  old.Worktree,
		Agent:     old.Agent,
		lineage: lineage{
			ParentSession: old.ParentSession,
			Root:          cmp.Or(old.Root, old.ID),
			Advisor:       old.Advisor,
			Fork:          old.Fork,
			HandoffFrom:   old.ID,
			Chain:         chain,
		},
		Run:       old.Run,
		CronJob:   old.CronJob,
		Trigger:   old.Trigger,
		Notify:    old.Notify,
		Title:     old.Title,
		TitleSet:  old.TitleSet,
		TitleAsks: old.TitleAsks,
		Finish:    finish,
		Handoff:   old.Handoff,
		AFK:       old.AFK,
		AFKBy:     old.AFKBy,
		RepoPath:  old.RepoPath,
		Task:      old.Task,

		Exp:        old.Exp,
		Prompts:    old.Prompts,
		PromptArms: old.PromptArms,

		AfkConnected: old.AfkConnected,
		StartedBy:    old.StartedBy,

		ConnectRequests: s.snapshot().ConnectRequests,
		HubSeen:         maps.Clone(old.HubSeen),
		HubPrior:        hubPriorOf(old),
		HubMissed:       slices.Clone(old.HubMissed),
	}, first, nil)
	s.mu.Lock()
	s.rec.HandoffTo = next.snapshot().ID
	s.rec.Chain = chain
	s.rec.ConnectRequests = nil
	s.rec.Task = nil
	s.mu.Unlock()
	s.changed(changeUpdate, true)
	next.takeAskDocs(moved)
	if old.Task != nil {
		a.saveNow(ctx, next)
		a.saveNow(ctx, s)
	}
	a.moveChildren(ctx, old.ID, next.snapshot().ID)
	a.publishSuccessor(ctx, old.Workspace, old.ID, next.snapshot().ID)
	a.endHandoff(old.ID, next.snapshot().ID)
	a.kick(old.Workspace)
	return next, err
}

func (a *app) moveChildren(ctx context.Context, from, to string) {
	for _, kid := range a.children(from) {
		kid.mu.Lock()
		kid.rec.ParentSession = to
		kid.mu.Unlock()
		kid.changed(changeUpdate, true)
		a.saveNow(ctx, kid)
	}
}

func firstTask(v transcriptView) string {
	for _, en := range v.Entries {
		if en.Kind == entryUser {
			return clip(en.Text)
		}
	}
	return ""
}

func (a *app) chainTask(s *session) string {
	root, seen := s, map[string]bool{}
	for prev := a.session(root.snapshot().HandoffFrom); prev != nil && !seen[prev.snapshot().ID]; prev = a.session(prev.snapshot().HandoffFrom) {
		seen[prev.snapshot().ID] = true
		root = prev
	}
	if root == s {
		return ""
	}
	return firstTask(root.view(0))
}

func handoffBrief(v transcriptView, note, origin string) string {
	var task, last, reply *entry
	for _, en := range v.Entries {
		switch en.Kind {
		case entryUser:
			if task == nil {
				task = en
			}
			last = en
		case entryAgent:
			reply = en
		}
	}
	if task == nil {
		return strings.TrimSpace(note)
	}
	rec := v.Session
	first := "Task (turn " + strconv.Itoa(task.Turn) + "):\n" + clip(task.Text)
	if origin != "" {
		first = "Task (from the first session before its handoffs):\n" + origin
	}
	parts := []string{fmt.Sprintf(handoffHead, cmp.Or(rec.Title, "New session"), rec.ID, rec.Worktree, rec.ID), first}
	if last != task {
		parts = append(parts, "Last prompt (turn "+strconv.Itoa(last.Turn)+"):\n"+clip(last.Text))
	}
	if reply != nil {
		parts = append(parts, "Last reply (turn "+strconv.Itoa(reply.Turn)+"):\n"+clip(reply.Text))
	}
	if n := len(v.Turns); n > 0 {
		t := v.Turns[n-1]
		state := cmp.Or(t.StopReason, "no stop reason")
		if t.CheckpointSha != "" {
			state += ", checkpoint " + t.CheckpointSha + " taken before it"
		}
		parts = append(parts, "Last turn "+strconv.Itoa(t.Turn)+": "+state+".")
	}
	return strings.Join(append(parts, cmp.Or(strings.TrimSpace(note), handoffDefault)), "\n\n")
}

func clip(text string) string {
	return clipRunes(strings.TrimSpace(text), handoffPieceLimit)
}

func clipRunes(text string, limit int) string {
	r := []rune(text)
	if len(r) <= limit {
		return text
	}
	return string(r[:limit]) + "…"
}

type successorEvent struct {
	Workspace string `json:"workspace"`
	Old       string `json:"old"`
	New       string `json:"new"`
}

func (a *app) publishSuccessor(ctx context.Context, workspace, old, next string) {
	_, err := a.host.Publish(context.WithoutCancel(ctx), successorTopic, successorEvent{Workspace: workspace, Old: old, New: next})
	logError("publish "+successorTopic, err)
}
