package main

import (
	"cmp"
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
	"clubmate/plugins/internal/agentsapi"
)

const (
	agentCodex = "codex"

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

type editorGuard struct {
	task   int
	prev   string
	head   string
	before string
	after  string
	merged bool
}

func (b *backlog) discussCmd(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs) (any, error) {
	if err := b.notUser(ctx, cmd); err != nil {
		return nil, err
	}
	opts := args.startOptions
	switch {
	case opts.Mode != "":
		return nil, errDiscussMode
	case opts.Agent != "" && opts.Agent != agentClaude && opts.Agent != agentCodex:
		return nil, errDiscussAgent
	}
	if err := opts.check(); err != nil {
		return nil, err
	}
	ws := cmd.WorkspaceID
	t, release, err := b.store.reserve(ctx, ws, args.ID, args.Seen, discussable)
	if err != nil {
		return nil, err
	}
	defer release()
	linked, err := b.linked(ctx, ws, t)
	if err != nil {
		return nil, err
	}
	if cmd.Caller == "" {
		if named := b.withAgent(ctx, ws, opts); talkAgent(named.Agent) {
			opts = named
		}
	}
	run := opts.agentsNewArgs(&t)
	run["prompt"] = discussPrompt(t, linked, opts.Prompt)
	run["discuss"] = map[string]any{"task": t.ID, "title": t.Title}
	if cmd.Via == remotePlugin {
		run["background"] = true
	}
	var res startResult
	if err := b.h.RunCommandFor(ctx, cmd.Caller, cmdid.AgentsNew, ws, run, &res); err != nil {
		return nil, err
	}
	if res.Session == "" {
		return nil, errNoSession
	}
	b.live.invalidate(ws)
	agent := b.catalog(ctx, ws).Agent(cmp.Or(opts.Agent, agentClaude)).Label
	t, cursor, err := b.change(ctx, ws, t.ID, "", kindUpdated, "", func(t *Task) error {
		if err := discussable(t); err != nil {
			return err
		}
		t.Discussion = &Discussion{Session: res.Session, Agent: agent, At: time.Now().UTC()}
		return nil
	})
	if err != nil {
		b.endTalk(ctx, ws, res.Session)
		return nil, err
	}
	b.followTask(ctx, ws, t)
	return startResult{Session: res.Session, Cursor: cursor}, nil
}

func (b *backlog) workHereCmd(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs) (any, error) {
	if err := b.notUser(ctx, cmd); err != nil {
		return nil, err
	}
	t, cursor, _, err := b.workHere(ctx, cmd.WorkspaceID, args.ID, args.Seen, "")
	if err != nil {
		return nil, err
	}
	return startResult{Session: t.ClaimedBy, Cursor: cursor}, nil
}

func (b *backlog) claimDiscussed(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs, session string) (any, error) {
	t, cursor, rules, err := b.workHere(ctx, cmd.WorkspaceID, args.ID, args.Seen, session)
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

func (b *backlog) workHere(ctx context.Context, ws string, id int, seen, self string) (Task, string, string, error) {
	t, release, err := b.store.reserve(ctx, ws, id, seen, func(t *Task) error {
		if t.Discussion == nil {
			return fmt.Errorf("task #%d: %w", t.ID, errNotDiscussed)
		}
		if self != "" && t.Discussion.Updated.IsZero() {
			return fmt.Errorf("task #%d: %w", t.ID, errNotAgreed)
		}
		return nil
	})
	if err != nil {
		return Task{}, "", "", err
	}
	defer release()
	session := t.Discussion.Session
	t, cursor, err := b.claim(ctx, ws, id, "", b.ownerMove(ctx, ws, session, whyStarted), func(t *Task) error {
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
		prompt = workPrompt(id)
	}
	rules, err := b.startTalk(ctx, ws, session, prompt)
	return t, cursor, rules, err
}

func (b *backlog) keepCmd(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs) (any, error) {
	if err := b.notUser(ctx, cmd); err != nil {
		return nil, err
	}
	t, cursor, err := b.change(ctx, cmd.WorkspaceID, args.ID, args.Seen, kindUpdated, "", func(t *Task) error {
		if t.Discussion == nil {
			return fmt.Errorf("task #%d: %w", t.ID, errNotDiscussed)
		}
		t.Discussion = nil
		return nil
	})
	if err != nil {
		return nil, err
	}
	return taskReply{Task: t, Cursor: cursor}, nil
}

func (b *backlog) leaveTalk(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs, session string) (any, bool, error) {
	ws := cmd.WorkspaceID
	t, cursor, err := b.store.mutate(ctx, ws, args.ID, args.Seen, func(t *Task) error {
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
	if err != nil {
		return nil, true, err
	}
	b.owe(ws, session, true)
	b.changed(ctx, ws, t.ID, kindUpdated)
	return b.reply(ctx, cmd, t, cursor), true, nil
}

func (b *backlog) dropTalk(ctx context.Context, ws string, id int, session string) {
	_, _, err := b.store.mutate(ctx, ws, id, "", func(t *Task) error {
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

func (t *Task) heldFrom(who actor) error {
	if !who.Agent {
		return nil
	}
	if err := boardHeld(t); err != nil {
		return err
	}
	if t.Discussion != nil && who.Session == t.Discussion.Session {
		return fmt.Errorf("task #%d is in a discussion: the user moves it; to start the work after their word call backlog_claim, to leave it backlog_release", t.ID)
	}
	return discussHeld(t)
}

func discussable(t *Task) error {
	if err := boardHeld(t); err != nil {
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

func (t *Task) checkTalkEdit(self string, isAgent bool, args commandArgs) error {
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
		return t.heldFrom(actor{Owner: self, Agent: true, Session: self})
	}
	return nil
}

func (b *backlog) writeAgreed(ws string, t *Task, agreed string) error {
	d := *t.Discussion
	now := time.Now()
	head := "**Agreed on " + now.Format(agreedDate) + "**\n\n" + strings.TrimSpace(agreed)
	prev := d.agreedHead(t.Description)
	next := withAgreed(t.Description, prev, head)
	if over := len(next) - maxDescBytes; over > 0 {
		return fmt.Errorf("the description holds at most %d KiB and nothing is cut: make agreed at least %d bytes shorter", maxDescBytes>>10, over)
	}
	b.guardEditor(ws, editorGuard{task: t.ID, prev: prev, head: head, before: t.Description, after: next})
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

func (b *backlog) guardEditor(ws string, g editorGuard) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if w, ok := b.ui[ws]; ok && (w.editing == g.task || g.before == "") {
		w.guard = &g
	}
}

func (b *backlog) mergeEditor(w *workspaceUI, id int, drawn bool, text string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	g := w.guard
	if g == nil || g.task != id {
		return text
	}
	seen := shared(text, g.before) <= shared(text, g.after)
	if text == g.before {
		seen = !g.merged
	}
	if drawn && seen {
		w.guard = nil
		return text
	}
	g.before, g.after, g.merged = text, withAgreed(text, g.prev, g.head), true
	return g.after
}

func shared(a, b string) int {
	n := min(len(a), len(b))
	head := 0
	for head < n && a[head] == b[head] {
		head++
	}
	tail := 0
	for tail < n-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	return head + tail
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
	_, _, err := b.store.mutate(ctx, ws, t.ID, "", func(t *Task) error {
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
	if b.store.busy(ws, id) {
		b.owe(ws, s.ID, true)
		return
	}
	t, err := b.store.get(ctx, ws, id)
	switch {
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
