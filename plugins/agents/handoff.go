package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/factoryapi"
)

const (
	handoffPieceLimit = 2000
	handoffHead       = "[Clubmate handoff] You continue agent session %q (%s) in %s; it is closed now. Read its full transcript with agents_transcript session=%s when this summary is not enough."
	handoffDefault    = "Pick up where it left off."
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
	by := pluginsdk.AskedBy(ctx)
	if err := pluginsdk.NeedsKey(by, doingHandoff); err != nil {
		return nil, err
	}
	if err := handoffRefused(s.snapshot()); err != nil {
		return nil, err
	}
	may := factoryapi.MayHandoffReply{OK: true}
	if args.brief == "" {
		var err error
		if may, err = mayHandoff(ctx, a.host, s.snapshot(), true, mayHandoffHand); err != nil {
			logError("ask if a card's session may be handed off", err)
			return nil, errFactorySilent
		}
	}
	if !may.OK {
		return nil, errors.New(may.Text)
	}
	model, effort := s.picked()
	a.spawnMu.Lock()
	defer a.spawnMu.Unlock()
	a.landMu.Lock()
	defer a.landMu.Unlock()
	a.connectMu.Lock()
	defer a.connectMu.Unlock()
	old, _, _, subagents := s.handoffState()
	if err := handoffRefused(old); err != nil {
		return nil, err
	}
	if subagents > 0 {
		return nil, errHandoffSubagents
	}
	if err := a.canSpawnLocked(old.ParentSession); err != nil {
		return nil, err
	}
	if a.leavingLocked(old.Worktree) {
		return nil, errFolderLeaving
	}
	first := promptArgs{Text: args.brief, From: from, By: by}
	if first.Text == "" {
		first.Text = handoffBrief(s.view(0), args.Note, a.chainTask(s), may.Prompt)
	}
	asked := s.askDocsWaiting()
	heir := heirOf(old, cmp.Or(a.chainOf(old), old.ID), model, effort)
	heir.ID = id.New(agentsapi.IDPrefix)
	ctx = context.WithoutCancel(ctx)
	s.mu.Lock()
	s.rec.Handing = heir.ID
	s.mu.Unlock()
	if err := a.notes.save(ctx, s); err != nil {
		a.endHandoff(ctx, s, nil)
		return nil, fmt.Errorf("save the handoff: %w", err)
	}
	closing, cancel := context.WithTimeout(ctx, callTimeout)
	a.closeSession(closing, s, false)
	cancel()
	moved := s.askDocsToMove(asked)
	if len(moved) > 0 {
		first.Text += "\n\n" + askMovedText(moved)
	}
	places := passedText(a.queues.all(), old.ID)
	if places != "" {
		first.Text += "\n\n" + places
	}
	next := a.createSession(heir, first, nil)
	next.takeAskDocs(moved)
	next.log.Flush()
	if err := a.notes.save(ctx, next); err != nil {
		logError("drop the next session", a.deleteSession(ctx, next, true))
		a.endHandoff(ctx, s, nil)
		return nil, fmt.Errorf("save the next session: %w", err)
	}
	a.linkHandoff(ctx, s, next)
	err := a.submit(next, nil)
	a.endHandoff(ctx, s, next)
	return next, err
}

func (a *app) linkHandoff(ctx context.Context, s, next *session) {
	to := next.snapshot()
	s.mu.Lock()
	if !s.rec.closed() {
		s.setStatusLocked(statusClosed, "")
	}
	s.rec.HandoffTo, s.rec.Chain = to.ID, to.Chain
	s.rec.ConnectRequests, s.rec.Task = nil, nil
	old := s.rec
	s.mu.Unlock()
	a.moveAsks(ctx, s, next)
	a.questions.Handed(old.ID, to.ID)
	a.moveChildren(ctx, old.ID, to.ID)
	a.saveNow(ctx, s)
	logError("move the test apps of "+old.ID, testApps.Moved(old.ID, to.ID))
	a.publishSuccessor(ctx, old.Workspace, old.ID, to.ID)
	a.giveWakes(to.ID, a.watchdog.endHandoff(old.ID, to.ID))
	a.kick(old.Workspace)
}

func (a *app) endHandoff(ctx context.Context, s, next *session) {
	if next != nil {
		a.leaveQueues(ctx, s.snapshot().ID, next.snapshot().ID)
		if err := a.notes.save(ctx, next); err != nil {
			logError("save the next session", err)
			return
		}
	}
	s.mu.Lock()
	s.rec.handed(next != nil)
	left := next == nil && s.rec.closed()
	s.mu.Unlock()
	a.saveNow(ctx, s)
	a.questions.Kick()
	if !left {
		return
	}
	logError("mark the test apps of "+s.snapshot().ID, testApps.Ended(s.snapshot().ID))
	if gone := s.endPluginAsks(); len(gone) > 0 {
		a.asksClosed(ctx, s, gone)
	}
	a.leaveQueues(ctx, s.snapshot().ID, "")
}

func (a *app) repairHandoffs(ctx context.Context, cut map[*session]string) {
	for _, s := range a.allSessions() {
		rec := s.snapshot()
		if rec.Handing == "" {
			continue
		}
		next := a.session(rec.Handing)
		if next == nil {
			a.endHandoff(ctx, s, nil)
			continue
		}
		a.linkHandoff(ctx, s, next)
		delete(cut, s)
		if _, ok := cut[next]; !ok {
			cut[next] = ""
		}
	}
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

func handoffBrief(v transcriptView, note, origin, step string) string {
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
	switch {
	case step != "":
		first = "Your step:\n" + step
	case origin != "":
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
	note = strings.TrimSpace(note)
	if step != "" {
		return strings.Join(append(append(parts, nonEmpty(note)...), cardGoOn), "\n\n")
	}
	return strings.Join(append(parts, cmp.Or(note, handoffDefault)), "\n\n")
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

func (a *app) publishSuccessor(ctx context.Context, workspace, old, next string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
	defer cancel()
	_, err := a.host.Publish(ctx, agentsapi.TopicSuccessor, agentsapi.Successor{Workspace: workspace, Old: old, New: next})
	logError("publish "+agentsapi.TopicSuccessor, err)
}
