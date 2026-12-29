package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
)

const (
	talkTimeout      = 5 * time.Second
	talkStartTimeout = 30 * time.Second
	talkSweepTimeout = 2 * time.Minute

	agreedDate = "2 Jan 2006"
	agreedRule = "\n\n---\n\n"

	workHerePrompt = "The user starts the work on backlog task #%d here, in this session. The discussion is over: you may edit files now. Read the task again with backlog_get first, its description holds what you agreed."
	workHereNext   = "Edits are open now. You own task #%d: do the work here, then backlog_done with a note naming the commit."
	workHereLater  = "You own task #%d, but Clubmate did not open edits yet: %v. It tries again by itself; if an edit is still refused, tell the user."
)

var (
	errNotDiscussed = errors.New("it is not in a discussion")
	errNotAgreed    = errors.New("write the agreed result first with backlog_update agreed, then claim: the user sees it on the task before the work starts")
	errAgreedOwn    = errors.New("agreed is only for the agent session that discusses the task")
	errAgreedEmpty  = errors.New("agreed must not be empty")
	errAgreedBoth   = errors.New("pass agreed or description, not both")
	errUseAgreed    = errors.New("in a discussion pass agreed: Clubmate puts your text above the user's and keeps theirs")
	errDiscussMode  = errors.New("invalid_params: a discussion has no mode: the agent asks before each change and Clubmate refuses edits")
	errDiscussAgent = errors.New("invalid_params: only claude and codex can discuss a task")
)

type Discussion struct {
	Session     string    `json:"session"`
	Agent       string    `json:"agent"`
	At          time.Time `json:"at"`
	Updated     time.Time `json:"updated,omitzero"`
	NeedsYou    bool      `json:"needsYou,omitempty"`
	AgreedBytes int       `json:"agreedBytes,omitempty"`
	AgreedSum   string    `json:"agreedSum,omitempty"`
}

func (b *backlog) discussCmd(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs) (any, error) {
	if err := b.notUser(ctx, cmd); err != nil {
		return nil, err
	}
	opts := args.startOptions
	switch {
	case opts.Mode != "":
		return nil, errDiscussMode
	case opts.Agent != "" && !agentpick.Talks(opts.Agent):
		return nil, errDiscussAgent
	}
	if err := opts.check(); err != nil {
		return nil, err
	}
	return b.discuss(ctx, cmd.WorkspaceID, cmd.Caller, args)
}

func (b *backlog) workHereCmd(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs) (any, error) {
	if err := b.notUser(ctx, cmd); err != nil {
		return nil, err
	}
	t, cursor, _, err := b.workHere(ctx, cmd.WorkspaceID, args, "")
	if err != nil {
		return nil, err
	}
	return startResult{Session: t.ClaimedBy, Cursor: cursor}, nil
}

func (b *backlog) claimDiscussed(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs, session string) (any, error) {
	t, cursor, rules, err := b.workHere(ctx, cmd.WorkspaceID, args, session)
	if t.ID == 0 {
		return nil, err
	}
	next := fmt.Sprintf(workHereNext, t.ID)
	if err != nil {
		next = fmt.Sprintf(workHereLater, t.ID, err)
	}
	reply := agentReply{ID: t.ID, Title: t.Title, Status: t.Status, Priority: t.Priority, Tags: t.Tags, ClaimedBy: t.ClaimedBy, Cursor: cursor}
	reply.Next = strings.TrimSpace(next + "\n\n" + rules)
	return reply, nil
}

func (b *backlog) workHere(ctx context.Context, ws string, args commandArgs, self string) (Task, string, string, error) {
	e := args.edit(stateFields...)
	t, release, err := b.store.reserve(ctx, ws, args.ID, e, func(t *Task) error {
		if t.Discussion == nil {
			return fmt.Errorf("task #%d: %w", t.ID, errNotDiscussed)
		}
		if self != "" && t.Discussion.Updated.IsZero() {
			return fmt.Errorf("task #%d: %w", t.ID, errNotAgreed)
		}
		return nil
	})
	if errors.Is(err, errRepeated) {
		return t, "", "", nil
	}
	if err != nil {
		return Task{}, "", "", err
	}
	defer release()
	session := t.Discussion.Session
	t, cursor, err := b.claim(ctx, ws, args.ID, edit{request: e.request}, b.ownerMove(ctx, ws, session, whyStarted), func(t *Task) error {
		if t.Discussion == nil || t.Discussion.Session != session {
			return fmt.Errorf("task #%d: %w", t.ID, errNotDiscussed)
		}
		return nil
	})
	if err != nil {
		return Task{}, "", "", err
	}
	prompt := ""
	if self == "" {
		prompt = workPrompt(args.ID)
	}
	rules, err := b.startTalk(ctx, ws, session, prompt)
	return t, cursor, rules, err
}

func (b *backlog) keepCmd(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs) (any, error) {
	if err := b.notUser(ctx, cmd); err != nil {
		return nil, err
	}
	t, cursor, err := b.change(ctx, cmd.WorkspaceID, args.ID, args.edit(stateFields...), kindUpdated, "", func(t *Task) error {
		if t.Discussion == nil {
			return fmt.Errorf("task #%d: %w", t.ID, errNotDiscussed)
		}
		t.Discussion = nil
		return nil
	})
	if failed(err) {
		return nil, err
	}
	return b.taskReply(ctx, cmd.WorkspaceID, t, cursor), nil
}

func (b *backlog) leaveTalk(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs, session string) (any, bool, error) {
	ws := cmd.WorkspaceID
	t, cursor, err := b.store.mutate(ctx, ws, args.ID, args.edit(stateFields...), func(t *Task) error {
		if t.Discussion == nil || t.Discussion.Session != session {
			return errUnchanged
		}
		t.Discussion = nil
		if args.Note != nil {
			t.Note = *args.Note
		}
		return nil
	})
	if errors.Is(err, errUnchanged) {
		return nil, false, nil
	}
	if errors.Is(err, errRepeated) {
		return b.reply(ctx, cmd, t, cursor), true, nil
	}
	if err != nil {
		return nil, true, err
	}
	b.owe(ws, session, true)
	b.changed(ctx, ws, t.ID, kindUpdated)
	return b.reply(ctx, cmd, t, cursor), true, nil
}

func (b *backlog) dropTalk(ctx context.Context, ws string, id int, session string) {
	_, _, err := b.store.mutate(ctx, ws, id, edit{}, func(t *Task) error {
		if t.Discussion == nil || t.Discussion.Session != session {
			return errUnchanged
		}
		t.Discussion = nil
		return nil
	})
	if errors.Is(err, errUnchanged) {
		return
	}
	logError("stopped "+session, err)
	b.changed(ctx, ws, id, kindUpdated)
}

func (o startOptions) agentsNewArgs(t *Task) map[string]any {
	args := map[string]any{"title": t.Title}
	for key, value := range map[string]string{"agent": o.Agent, "model": o.Model, "effort": o.Effort, "firstMode": o.Mode} {
		if value != "" {
			args[key] = value
		}
	}
	if o.Where == whereNew {
		args["branch"] = branchFor(t)
	}
	return args
}

func discussPrompt(t Task, linked map[int]Task, first string) string {
	parts := []string{startBody(t, linked), fmt.Sprintf(`This is a discussion of backlog task #%[1]d, not work on it. Read what you need, ask the user, propose. Change no files and do not finish the task.
When the user agrees, write the result with backlog_update {id: %[1]d, agreed: "…"}: short, what to do and how to check it. Clubmate puts it above the user's text and offers the user what to do next.
If the user then tells you to do it here, call backlog_claim {id: %[1]d}; it is refused until the result is written. If they want to leave it, call backlog_release {id: %[1]d}. Only the user sends a task to a board.`, t.ID)}
	if first = strings.TrimSpace(first); first != "" {
		parts = append([]string{first}, parts...)
	}
	return strings.Join(parts, "\n\n")
}

func workPrompt(id int) string {
	return fmt.Sprintf(workHerePrompt, id) + "\n\n" + ownsLine(id)
}

func discussHeld(t *Task) error {
	if t.Discussion == nil {
		return nil
	}
	return fmt.Errorf("task #%d is in a discussion with %s: open it, or end it first", t.ID, t.Discussion.Agent)
}

func (t *Task) heldFrom(ctx context.Context, who actor) error {
	if !who.Agent {
		return nil
	}
	if err := boardHeld(ctx, t); err != nil {
		return err
	}
	if t.Discussion != nil && who.Session == t.Discussion.Session {
		return fmt.Errorf("task #%d is in a discussion: the user moves it; to start the work after their word call backlog_claim, to leave it backlog_release", t.ID)
	}
	return discussHeld(t)
}

func discussable(ctx context.Context, t *Task) error {
	if err := boardHeld(ctx, t); err != nil {
		return err
	}
	if err := discussHeld(t); err != nil {
		return err
	}
	if t.Status == statusIdea || t.Status == statusTodo {
		return nil
	}
	return fmt.Errorf("task #%d is %s: only an idea or a todo task can be discussed", t.ID, t.Status)
}

func (t *Task) checkTalkEdit(ctx context.Context, self string, isAgent bool, args commandArgs) error {
	own := t.Discussion != nil && t.Discussion.Session == self
	switch {
	case args.Agreed != nil && !own:
		return errAgreedOwn
	case args.Agreed != nil && args.Description != nil:
		return errAgreedBoth
	case args.Agreed != nil && strings.TrimSpace(*args.Agreed) == "":
		return errAgreedEmpty
	case own && args.Description != nil:
		return errUseAgreed
	case isAgent && t.Discussion != nil && args.Status != nil && *args.Status != t.Status:
		return t.heldFrom(ctx, actor{Owner: self, Agent: true, Session: self})
	}
	return nil
}

func writeAgreed(t *Task, agreed string) error {
	d := *t.Discussion
	now := time.Now()
	head := "**Agreed on " + now.Format(agreedDate) + "**\n\n" + strings.TrimSpace(agreed)
	prev := d.agreedHead(t.Description)
	next := withAgreed(t.Description, prev, head)
	if over := len(next) - maxDescBytes; over > 0 {
		return fmt.Errorf("the description holds at most %d KiB and nothing is cut: make agreed at least %d bytes shorter", maxDescBytes>>10, over)
	}
	d.Updated, d.AgreedBytes, d.AgreedSum = now.UTC(), len(head), sumOf(head)
	t.Description, t.Discussion = next, &d
	return nil
}

func (d Discussion) agreedHead(description string) string {
	if d.AgreedBytes == 0 || len(description) < d.AgreedBytes || sumOf(description[:d.AgreedBytes]) != d.AgreedSum {
		return ""
	}
	return description[:d.AgreedBytes]
}

func withAgreed(description, prev, head string) string {
	if rest, ok := strings.CutPrefix(description, prev); ok && prev != "" && (rest == "" || rest[0] == '\n') {
		return head + rest
	}
	if description == "" {
		return head
	}
	return head + agreedRule + description
}

func sumOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:8])
}

func (b *backlog) startTalk(ctx context.Context, ws, session, prompt string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, talkStartTimeout)
	defer cancel()
	var res struct {
		Rules string `json:"rules"`
	}
	err := b.h.RunCommand(ctx, cmdid.AgentsDiscussionEnd, ws, map[string]any{"session": session, "start": true, "prompt": prompt}, &res)
	b.live.invalidate(ws)
	b.owe(ws, session, err != nil)
	logError("start the work of "+session, err)
	return res.Rules, err
}

func (b *backlog) endTalk(ctx context.Context, ws, session string) {
	ctx, cancel := context.WithTimeout(ctx, talkTimeout)
	defer cancel()
	err := b.h.RunCommand(ctx, cmdid.AgentsDiscussionEnd, ws, map[string]any{"session": session}, nil)
	b.live.invalidate(ws)
	b.owe(ws, session, err != nil)
	logError("end the discussion "+session, err)
}

func (b *backlog) setTalk(ctx context.Context, ws string, t Task) {
	ctx, cancel := context.WithTimeout(ctx, talkTimeout)
	defer cancel()
	err := b.h.RunCommand(ctx, cmdid.AgentsDiscussionSet, ws, map[string]any{"session": t.Discussion.Session, "updated": t.Discussion.Updated, "ways": b.discussWays(ctx, ws, t)}, nil)
	b.owe(ws, t.Discussion.Session, err != nil)
	logError("update the discussion "+t.Discussion.Session, err)
}

func (b *backlog) owe(ws, session string, owes bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if owes {
		b.owed[ws+"/"+session] = true
		return
	}
	delete(b.owed, ws+"/"+session)
}

func (b *backlog) followTalk(ctx context.Context, ws, session string) {
	b.mu.Lock()
	owed := b.owed[ws+"/"+session]
	b.mu.Unlock()
	if !owed {
		tasks, err := b.store.list(ctx, ws)
		if err != nil || !slices.ContainsFunc(tasks, func(t Task) bool { return t.Discussion != nil && t.Discussion.Session == session }) {
			logError("follow "+session, err)
			return
		}
	}
	b.reconcileTalks(ctx, ws, session)
}

func (b *backlog) reconcileAllTalks(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), talkSweepTimeout)
	defer cancel()
	all, err := b.h.ListWorkspaces(ctx)
	if err != nil {
		logError("list workspaces", err)
		return
	}
	for _, ws := range all {
		b.reconcileTalks(ctx, ws.ID, "")
	}
}

func (b *backlog) sweepTalks(ctx context.Context, ws string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), talkSweepTimeout)
	defer cancel()
	b.reconcileTalks(ctx, ws, "")
}

func (b *backlog) reconcileTalks(ctx context.Context, ws, only string) {
	tasks, err := b.store.list(ctx, ws)
	if err != nil {
		logError("reconcile discussions", err)
		return
	}
	for _, t := range tasks {
		if t.Discussion != nil && (only == "" || t.Discussion.Session == only) {
			b.followTask(ctx, ws, t)
		}
	}
	sessions, ok := b.live.all(ctx, ws)
	if !ok {
		return
	}
	for id, s := range sessions {
		if s.Discussion != nil && !s.Closed() && (only == "" || id == only) {
			b.settleTalk(ctx, ws, s)
		}
	}
}

func (b *backlog) followTask(ctx context.Context, ws string, t Task) {
	session := t.Discussion.Session
	if b.live.stale(ctx, ws, session) {
		b.dropTalk(ctx, ws, t.ID, session)
		return
	}
	s, ok := b.live.session(ctx, ws, session)
	if !ok || s.NeedsYou == t.Discussion.NeedsYou {
		return
	}
	_, _, err := b.store.mutate(ctx, ws, t.ID, edit{}, func(t *Task) error {
		if t.Discussion == nil || t.Discussion.Session != session {
			return errUnchanged
		}
		t.Discussion.NeedsYou = s.NeedsYou
		return nil
	})
	if errors.Is(err, errUnchanged) {
		return
	}
	logError(fmt.Sprintf("follow the discussion of #%d", t.ID), err)
	b.changed(ctx, ws, t.ID, kindUpdated)
}

func (b *backlog) settleTalk(ctx context.Context, ws string, s agentsapi.Session) {
	id := s.Discussion.Task
	t, err := b.store.get(ctx, ws, id)
	switch {
	case err == nil && b.store.busy(ws, &t) || err == nil && t.starting != nil && t.starting.Session == s.ID:
		b.owe(ws, s.ID, true)
	case err != nil && !errors.Is(err, errTaskNotFound):
		logError("settle the discussion "+s.ID, err)
	case err == nil && t.Discussion != nil && t.Discussion.Session == s.ID:
		if !s.Discussion.Updated.Equal(t.Discussion.Updated) || !sameWays(s.Discussion.Ways, b.discussWays(ctx, ws, t)) {
			b.setTalk(ctx, ws, t)
			return
		}
		b.owe(ws, s.ID, false)
	case err == nil && t.Status == statusInProgress && t.ClaimedBy == s.ID:
		_, _ = b.startTalk(ctx, ws, s.ID, workPrompt(id))
	case s.Status == sessionRunning:
		b.owe(ws, s.ID, true)
	default:
		b.endTalk(ctx, ws, s.ID)
	}
}
