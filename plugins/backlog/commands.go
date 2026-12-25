package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/backlogapi"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/wikiapi"
)

const (
	userOwner     = "user"
	agentOwner    = "agent"
	sessionPfx    = agentsapi.IDPrefix + "_"
	remotePlugin  = "remote"
	agentsPlugin  = "agents"
	maxStartValue = 32

	kindAdded    = "added"
	kindUpdated  = "updated"
	kindClaimed  = "claimed"
	kindReleased = "released"
	kindDone     = "done"
	kindClosed   = "closed"
	wontDoPrefix = "Won't do: "

	statusOpen = "open"
)

var (
	errUnknownCommand = errors.New("unknown command")
	errNoWorkspace    = errors.New("command needs a workspace")
	errShowUser       = errors.New("only the user shows a task or the New task field in Clubmate")
	errNeedOwner      = errors.New("pass owner: a name unique to you, e.g. your session id")
	errStartViaClaim  = errors.New("status in_progress is set by backlog.claim")
	errNotHolder      = errors.New("only the owner, an ancestor of the owner or the user can do this")
	errNotClaimed     = errors.New("task is not in progress")
	errForeignStatus  = errors.New("task is claimed by someone else; you may change only its title, description, priority, tags, links, attachments and note")
	errAddStatus      = errors.New("status must be idea, todo or not_now")
	errReservedOwner  = errors.New("owner user, agent and agt_… are reserved; pass a name unique to you")
	errNoSession      = errors.New("agents.new returned no session")
	errStartOption    = errors.New("invalid_params")
	errCloseViaClose  = errors.New("status wont_do is set by backlog.close with a reason")
	errNoReason       = errors.New("reason must not be empty")
	errCloseDone      = errors.New("move it back with backlog_update status first")
)

type actor struct {
	Owner   string
	Agent   bool
	Session string
}

func actorOf(cmd pluginsdk.CommandRun, ownerArg string) (actor, error) {
	switch {
	case cmd.Caller != "":
		a := actor{Owner: cmd.Caller, Agent: true}
		if strings.HasPrefix(cmd.Caller, sessionPfx) {
			a.Session = cmd.Caller
		}
		return a, nil
	case cmd.Agent:
		if ownerArg == "" {
			return actor{}, errNeedOwner
		}
		if ownerArg == userOwner || ownerArg == agentOwner || strings.HasPrefix(ownerArg, sessionPfx) {
			return actor{}, errReservedOwner
		}
		return actor{Owner: ownerArg, Agent: true}, nil
	}
	return actor{Owner: userOwner}, nil
}

func creatorOf(cmd pluginsdk.CommandRun) (string, bool) {
	switch {
	case cmd.Caller != "":
		return cmd.Caller, true
	case cmd.Agent:
		return agentOwner, true
	}
	return userOwner, false
}

type linkView struct {
	Link
	Title  string `json:"title,omitempty"`
	Status string `json:"status,omitempty"`
}

type taskView struct {
	Task
	Links           []linkView       `json:"links,omitempty"`
	Attachments     []attachmentView `json:"attachments,omitempty"`
	Cards           []cardView       `json:"cards,omitempty"`
	Primary         *primaryView     `json:"primary,omitempty"`
	Top             *topView         `json:"top,omitempty"`
	DescriptionHTML string           `json:"descriptionHtml,omitempty"`
	OwnerState      string           `json:"ownerState,omitempty"`
	LastOwner       *ownerLine       `json:"lastOwner,omitempty"`
	History         []ownerLine      `json:"history,omitempty"`
}

type startResult struct {
	Session string `json:"session"`
	Cursor  string `json:"cursor,omitempty"`
}

type taskReply struct {
	Task
	Cursor string `json:"cursor"`
}

type agentReply struct {
	ID        int      `json:"id"`
	Title     string   `json:"title"`
	Status    string   `json:"status"`
	Priority  string   `json:"priority"`
	Tags      []string `json:"tags,omitempty"`
	ClaimedBy string   `json:"claimedBy,omitempty"`
	Cursor    string   `json:"cursor"`
	Next      string   `json:"next,omitempty"`
}

type listRow struct {
	ID         int       `json:"id"`
	Title      string    `json:"title"`
	Status     string    `json:"status"`
	Priority   string    `json:"priority"`
	Tags       []string  `json:"tags,omitempty"`
	ClaimedBy  string    `json:"claimedBy,omitempty"`
	Discussion bool      `json:"discussion,omitempty"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

type commandArgs struct {
	ID          int           `json:"id"`
	Status      *string       `json:"status"`
	Limit       int           `json:"limit"`
	Title       *string       `json:"title"`
	Description *string       `json:"description"`
	Priority    *string       `json:"priority"`
	Tags        *[]string     `json:"tags"`
	Links       *[]Link       `json:"links"`
	Attachments *[]Attachment `json:"attachments"`
	Tag         string        `json:"tag"`
	Query       string        `json:"query"`
	Note        *string       `json:"note"`
	Owner       string        `json:"owner"`
	Slim        bool          `json:"slim"`
	Full        bool          `json:"full"`
	Since       *string       `json:"since"`
	Seen        string        `json:"seen"`
	Reason      string        `json:"reason"`
	Board       string        `json:"board"`
	Agreed      *string       `json:"agreed"`
	merge       func(string) string
	keepClaim   bool
	startOptions
}

type startOptions struct {
	Agent  string `json:"agent"`
	Model  string `json:"model"`
	Effort string `json:"effort"`
	Mode   string `json:"mode"`
	Where  string `json:"where"`
	Prompt string `json:"prompt"`
	phone  bool
}

func (o startOptions) check() error {
	switch {
	case o.Agent != "" && !slices.Contains(agentsapi.AgentIDs(), o.Agent):
		return fmt.Errorf("%w: unknown agent %q", errStartOption, o.Agent)
	case len(o.Model) > maxStartValue || len(o.Effort) > maxStartValue:
		return fmt.Errorf("%w: model and effort are at most %d characters", errStartOption, maxStartValue)
	case len(o.Mode) > maxStartValue:
		return fmt.Errorf("%w: mode is at most %d characters", errStartOption, maxStartValue)
	case o.Mode != "" && cmp.Or(o.Agent, agentClaude) == agentClaude && !slices.ContainsFunc(agentsapi.ClaudeModes, func(m agentsapi.Mode) bool { return m.ID == o.Mode }):
		return fmt.Errorf("%w: unknown mode %q", errStartOption, o.Mode)
	case o.Where != "" && o.Where != whereNew:
		return fmt.Errorf("%w: where must be empty or %q", errStartOption, whereNew)
	}
	return nil
}

func (b *backlog) command(ctx context.Context, _ *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	if cmd.WorkspaceID == "" {
		return nil, errNoWorkspace
	}
	if cmd.ID == cmdid.BacklogBoardSync {
		var args backlogapi.SyncArgs
		if err := json.Unmarshal(cmd.Args, &args); err != nil {
			return nil, err
		}
		return b.boardSyncCmd(ctx, cmd, args)
	}
	var args commandArgs
	if len(cmd.Args) > 0 && string(cmd.Args) != "null" {
		if err := json.Unmarshal(cmd.Args, &args); err != nil {
			return nil, err
		}
	}
	switch cmd.ID {
	case "backlog.list":
		return b.listCmd(ctx, cmd, args)
	case cmdid.BacklogNames:
		return b.namesCmd(ctx, cmd.WorkspaceID)
	case "backlog.get":
		return b.getCmd(ctx, cmd, args)
	case "backlog.add":
		return b.addCmd(ctx, cmd, args)
	case "backlog.update":
		return b.updateCmd(ctx, cmd, args)
	case "backlog.claim":
		return b.claimCmd(ctx, cmd, args)
	case "backlog.release":
		return b.releaseCmd(ctx, cmd, args)
	case "backlog.done":
		return b.doneCmd(ctx, cmd, args)
	case "backlog.close":
		return b.closeCmd(ctx, cmd, args)
	case "backlog.start":
		if err := b.notUser(ctx, cmd); err != nil {
			return nil, err
		}
		opts := args.startOptions
		opts.phone = cmd.Via == remotePlugin
		return b.startAgent(ctx, cmd.WorkspaceID, cmd.Caller, args.ID, args.Seen, opts)
	case "backlog.takeback":
		if err := b.notUser(ctx, cmd); err != nil {
			return nil, err
		}
		return b.takeBack(ctx, cmd.WorkspaceID, args.ID, args.Seen)
	case "backlog.send":
		return b.sendCmd(ctx, cmd, args)
	case "backlog.return":
		return b.returnCmd(ctx, cmd, args)
	case "backlog.discuss":
		return b.discussCmd(ctx, cmd, args)
	case "backlog.work-here":
		return b.workHereCmd(ctx, cmd, args)
	case "backlog.keep":
		return b.keepCmd(ctx, cmd, args)
	case "backlog.reveal", "backlog.new":
		return nil, b.showCmd(ctx, cmd, args.ID)
	}
	return nil, fmt.Errorf("%w: %q", errUnknownCommand, cmd.ID)
}

func (b *backlog) showCmd(ctx context.Context, cmd pluginsdk.CommandRun, id int) error {
	switch {
	case !cmd.ByUser(factoryapi.PluginID, agentsPlugin, wikiapi.PluginID):
		return errShowUser
	case cmd.ID == cmdid.BacklogReveal:
		return b.reveal(ctx, cmd.WorkspaceID, id)
	}
	w := b.workspace(cmd.WorkspaceID)
	b.mu.Lock()
	w.adding = true
	b.mu.Unlock()
	return b.focusNew(ctx, cmd.WorkspaceID)
}

func (b *backlog) agentCaller(ctx context.Context, cmd pluginsdk.CommandRun) bool {
	return cmd.Agent || b.fromSession(ctx, cmd.WorkspaceID, cmd.Caller)
}

func (b *backlog) reply(ctx context.Context, cmd pluginsdk.CommandRun, t Task, cursor string) any {
	if b.agentCaller(ctx, cmd) {
		return agentReply{ID: t.ID, Title: t.Title, Status: t.Status, Priority: t.Priority, Tags: t.Tags, ClaimedBy: t.ClaimedBy, Cursor: cursor}
	}
	return taskReply{Task: t, Cursor: cursor}
}

func (b *backlog) notUser(ctx context.Context, cmd pluginsdk.CommandRun) error {
	if b.agentCaller(ctx, cmd) {
		return fmt.Errorf("%w: %q", errUnknownCommand, cmd.ID)
	}
	return nil
}

func (b *backlog) getCmd(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs) (any, error) {
	t, err := b.store.get(ctx, cmd.WorkspaceID, args.ID)
	if err != nil {
		return nil, err
	}
	linked, err := b.linked(ctx, cmd.WorkspaceID, t)
	if err != nil {
		return nil, err
	}
	t.Owners = ownerHistory(t)
	out := taskView{Task: t, Links: make([]linkView, 0, len(t.Links)), Attachments: make([]attachmentView, 0, len(t.Attachments))}
	for _, l := range t.Links {
		out.Links = append(out.Links, linkView{Link: l, Title: linked[l.Task].Title, Status: linked[l.Task].Status})
	}
	root := b.root(ctx, cmd.WorkspaceID)
	for _, a := range t.Attachments {
		out.Attachments = append(out.Attachments, attachmentOf(a, root))
	}
	refs := b.cards.Read(ctx, cmd.WorkspaceID)
	for _, c := range refs.OnTask(t.ID) {
		out.Cards = append(out.Cards, cardView{CardRef: c, Detail: c.Under()})
	}
	if _, agent := creatorOf(cmd); agent {
		return out, nil
	}
	owners := b.ownerLabels(&t, b.roster(ctx, cmd.WorkspaceID))
	out.Primary = storePrimary(&t, owners[t.ClaimedBy])
	top := topOf(&t, owners, b.boardsOf(cmd.WorkspaceID), linked)
	if out.Primary != nil && out.Primary.Action == actStart {
		cat := b.catalog(ctx, cmd.WorkspaceID)
		out.Primary.Start = startChoicesFor(&t, linked, cat)
		if hasWay(top.Actions, backlogapi.WayDiscuss) {
			top.Discuss = discussChoicesFor(&t, cat)
		}
	}
	out.Top = &top
	out.History, out.LastOwner, out.OwnerState = ownerLines(t, owners)
	all, err := b.store.list(ctx, cmd.WorkspaceID)
	if err != nil {
		return nil, err
	}
	byID := make(map[int]Task, len(all))
	for _, o := range all {
		byID[o.ID] = o
	}
	out.DescriptionHTML = describe(t.Description, byID, refs)
	return out, nil
}

func (b *backlog) linked(ctx context.Context, workspaceID string, t Task) (map[int]Task, error) {
	out := make(map[int]Task, len(t.Links))
	for _, l := range t.Links {
		other, err := b.store.get(ctx, workspaceID, l.Task)
		if errors.Is(err, errTaskNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[l.Task] = other
	}
	return out, nil
}

func (b *backlog) listCmd(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs) (any, error) {
	workspaceID := cmd.WorkspaceID
	if args.Since != nil {
		p, err := b.store.since(ctx, workspaceID, *args.Since)
		for i := range p.Tasks {
			p.Tasks[i].Owners = nil
			p.Tasks[i].Place = p.Tasks[i].place()
			if args.Slim {
				p.Tasks[i].Description = ""
			}
		}
		p.Boards = len(b.boardsOf(workspaceID)) > 0
		return p, err
	}
	filter := statusOpen
	if strings.TrimSpace(args.Query) != "" {
		filter = ""
	}
	if args.Status != nil && *args.Status != "" {
		filter = *args.Status
	}
	if filter != "" && filter != statusOpen && !validStatus(filter) {
		return nil, errBadStatus
	}
	all, err := b.store.list(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	tag := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(args.Tag), "#"))
	tasks := make([]Task, 0, len(all))
	for _, t := range all {
		if tag != "" && !slices.Contains(t.Tags, tag) || !matches(t, args.Query) {
			continue
		}
		if filter == "" || filter == t.Status || filter == statusOpen && (t.Status == statusIdea || t.Status == statusTodo || t.Status == statusInProgress) {
			t.Owners, t.Place = nil, t.place()
			if args.Slim {
				t.Description = ""
			}
			tasks = append(tasks, t)
		}
	}
	if id, ok := exactID(args.Query); ok {
		if i := slices.IndexFunc(tasks, func(t Task) bool { return t.ID == id }); i > 0 {
			exact := tasks[i]
			copy(tasks[1:i+1], tasks[:i])
			tasks[0] = exact
		}
	}
	if args.Limit > 0 && len(tasks) > args.Limit {
		tasks = tasks[:args.Limit]
	}
	if !args.Full && b.agentCaller(ctx, cmd) {
		rows := make([]listRow, 0, len(tasks))
		for _, t := range tasks {
			rows = append(rows, listRow{ID: t.ID, Title: t.Title, Status: t.Status, Priority: t.Priority, Tags: t.Tags, ClaimedBy: t.ClaimedBy, Discussion: t.Discussion != nil, UpdatedAt: t.UpdatedAt})
		}
		return map[string]any{"tasks": rows}, nil
	}
	return map[string]any{"tasks": tasks}, nil
}

func (b *backlog) addCmd(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs) (any, error) {
	createdBy, isAgent := creatorOf(cmd)
	title, err := cleanTitle(deref(args.Title))
	if err != nil {
		return nil, err
	}
	if err := checkDescription(deref(args.Description)); err != nil {
		return nil, err
	}
	status := statusTodo
	if isAgent {
		status = statusIdea
	}
	if args.Status != nil && *args.Status != "" {
		status = *args.Status
	}
	if status != statusIdea && status != statusTodo && status != statusNotNow {
		return nil, errAddStatus
	}
	priority := priorityNormal
	if args.Priority != nil && *args.Priority != "" {
		priority = *args.Priority
	}
	if !validPriority(priority) {
		return nil, errBadPriority
	}
	t := Task{Title: title, Description: deref(args.Description), Status: status, Priority: priority, CreatedBy: createdBy}
	if err := applyLists(&t, args); err != nil {
		return nil, err
	}
	t, cursor, err := b.store.add(ctx, cmd.WorkspaceID, t)
	if err != nil {
		return nil, err
	}
	b.changed(ctx, cmd.WorkspaceID, t.ID, kindAdded)
	return b.reply(ctx, cmd, t, cursor), nil
}

func (b *backlog) updateCmd(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs) (any, error) {
	self, isAgent := creatorOf(cmd)
	t, cursor, err := b.change(ctx, cmd.WorkspaceID, args.ID, args.Seen, kindUpdated, "", func(t *Task) error {
		if err := t.checkTalkEdit(self, isAgent, args); err != nil {
			return err
		}
		if args.Title != nil {
			title, err := cleanTitle(*args.Title)
			if err != nil {
				return err
			}
			t.Title = title
		}
		if args.Description != nil {
			description := *args.Description
			if args.merge != nil {
				description = args.merge(description)
			}
			if err := checkDescription(description); err != nil {
				return err
			}
			t.Description = description
		}
		if args.Priority != nil {
			if !validPriority(*args.Priority) {
				return errBadPriority
			}
			t.Priority = *args.Priority
		}
		if err := applyLists(t, args); err != nil {
			return err
		}
		if args.Note != nil {
			t.Note = *args.Note
		}
		if args.Agreed != nil {
			return b.writeAgreed(cmd.WorkspaceID, t, *args.Agreed)
		}
		if args.Status == nil || *args.Status == t.Status || args.keepClaim && t.Status == statusInProgress {
			return nil
		}
		status := *args.Status
		switch {
		case !validStatus(status):
			return errBadStatus
		case status == statusInProgress:
			return errStartViaClaim
		case status == statusWontDo:
			return errCloseViaClose
		case isAgent && t.Board != nil:
			return boardHeld(t)
		case isAgent && t.Status == statusInProgress && t.ClaimedBy != self:
			return errForeignStatus
		}
		if t.Status == statusInProgress {
			releaseClaim(t, whyReleased)
		}
		t.Status = status
		return nil
	})
	if err != nil {
		return nil, err
	}
	if t.Discussion != nil && !t.Discussion.Updated.IsZero() {
		b.setTalk(ctx, cmd.WorkspaceID, t)
	}
	return b.reply(ctx, cmd, t, cursor), nil
}

func (b *backlog) claimCmd(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs) (any, error) {
	who, err := actorOf(cmd, args.Owner)
	if err != nil {
		return nil, err
	}
	if who.Session != "" {
		t, err := b.store.get(ctx, cmd.WorkspaceID, args.ID)
		if err != nil {
			return nil, err
		}
		if t.Discussion != nil && t.Discussion.Session == who.Session {
			return b.claimDiscussed(ctx, cmd, args, who.Session)
		}
	}
	t, cursor, err := b.claim(ctx, cmd.WorkspaceID, args.ID, args.Seen, b.ownerMove(ctx, cmd.WorkspaceID, who.Owner, whyClaimed), func(t *Task) error {
		if b.store.busy(cmd.WorkspaceID, t.ID) {
			return errBusy(t.ID)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return b.reply(ctx, cmd, t, cursor), nil
}

func (b *backlog) goneOwner(ctx context.Context, workspaceID string, id int) func(string) bool {
	known, err := b.store.get(ctx, workspaceID, id)
	gone := err == nil && known.Status == statusInProgress && b.live.stale(ctx, workspaceID, known.ClaimedBy)
	return func(owner string) bool { return gone && owner == known.ClaimedBy }
}

func (b *backlog) claim(ctx context.Context, workspaceID string, id int, seen string, mv OwnerMove, check func(*Task) error) (Task, string, error) {
	gone := b.goneOwner(ctx, workspaceID, id)
	t, cursor, err := b.store.mutate(ctx, workspaceID, id, seen, func(t *Task) error {
		if err := cmp.Or(boardHeld(t), check(t)); err != nil {
			return err
		}
		if t.Discussion != nil && t.Discussion.Session != mv.Owner {
			return discussHeld(t)
		}
		switch t.Status {
		case statusIdea, statusTodo:
			t.ClaimedFrom = t.Status
		case statusInProgress:
			if t.ClaimedBy == mv.Owner {
				return nil
			}
			if !(mv.Why == whyStarted && t.ClaimedBy == userOwner) && !gone(t.ClaimedBy) {
				return fmt.Errorf("task #%d is in progress by %s; pick another task", t.ID, t.ClaimedBy)
			}
			t.LastClaimedBy = t.ClaimedBy
		default:
			return fmt.Errorf("task #%d is %s and cannot be claimed; pick another task", t.ID, t.Status)
		}
		t.Status = statusInProgress
		t.Discussion = nil
		t.ClaimedBy = mv.Owner
		t.ClaimedAt = time.Now().UTC()
		t.move(mv)
		return nil
	})
	if err != nil {
		return Task{}, "", err
	}
	b.changed(ctx, workspaceID, t.ID, kindClaimed)
	return t, cursor, nil
}

func (b *backlog) ownerMove(ctx context.Context, workspaceID, owner, why string) OwnerMove {
	mv := OwnerMove{Owner: owner, Why: why}
	if !strings.HasPrefix(owner, sessionPfx) {
		return mv
	}
	if s, ok := b.live.session(ctx, workspaceID, owner); ok {
		mv.Title = s.Title
		if s.Run != nil {
			mv.Run, mv.RunTitle = s.Run.ID, s.Run.Title
		}
	}
	return mv
}

func (b *backlog) takeBack(ctx context.Context, workspaceID string, id int, seen string) (taskReply, error) {
	t, cursor, err := b.change(ctx, workspaceID, id, seen, kindClaimed, "", func(t *Task) error {
		if t.Board != nil {
			t.leaveBoard(t.home(), whyReturned)
			return nil
		}
		if t.Discussion != nil {
			t.Discussion = nil
			return nil
		}
		if t.Status != statusInProgress || t.ClaimedBy == userOwner {
			return fmt.Errorf("task #%d is not owned by someone else", t.ID)
		}
		t.LastClaimedBy = t.ClaimedBy
		t.ClaimedBy = userOwner
		t.ClaimedAt = time.Now().UTC()
		t.move(OwnerMove{Owner: userOwner, Why: whyTakenBack})
		return nil
	})
	if err != nil {
		return taskReply{}, err
	}
	return taskReply{Task: t, Cursor: cursor}, nil
}

func (b *backlog) startAgent(ctx context.Context, workspaceID, caller string, id int, seen string, opts startOptions) (startResult, error) {
	if caller == "" {
		opts = b.withAgent(ctx, workspaceID, opts)
	}
	if err := opts.check(); err != nil {
		return startResult{}, err
	}
	if err := b.checkMode(ctx, workspaceID, opts); err != nil {
		return startResult{}, err
	}
	gone := b.goneOwner(ctx, workspaceID, id)
	t, release, err := b.store.reserve(ctx, workspaceID, id, seen, func(t *Task) error {
		return startable(t, gone)
	})
	if err != nil {
		return startResult{}, err
	}
	defer release()
	linked, err := b.linked(ctx, workspaceID, t)
	if err != nil {
		return startResult{}, err
	}
	body := startBody(t, linked)
	if p := strings.TrimSpace(opts.Prompt); p != "" {
		body = p
	}
	args := opts.agentsNewArgs(&t)
	args["prompt"] = body + "\n\n" + ownsLine(t.ID)
	if opts.phone {
		args["background"] = true
	}
	var res startResult
	if err := b.h.RunCommandFor(ctx, caller, cmdid.AgentsNew, workspaceID, args, &res); err != nil {
		return startResult{}, err
	}
	if res.Session == "" {
		return startResult{}, errNoSession
	}
	b.live.invalidate(workspaceID)
	gone = b.goneOwner(ctx, workspaceID, id)
	_, cursor, err := b.claim(ctx, workspaceID, id, "", OwnerMove{Owner: res.Session, Title: t.Title, Why: whyStarted}, func(t *Task) error {
		return startable(t, gone)
	})
	return startResult{Session: res.Session, Cursor: cursor}, err
}

func startable(t *Task, gone func(string) bool) error {
	if err := boardHeld(t); err != nil {
		return err
	}
	if err := discussHeld(t); err != nil {
		return err
	}
	switch {
	case t.Status == statusIdea || t.Status == statusTodo:
		return nil
	case t.Status == statusInProgress && (t.ClaimedBy == userOwner || gone(t.ClaimedBy)):
		return nil
	}
	return fmt.Errorf("task #%d is %s and cannot get an agent", t.ID, t.Status)
}

func (b *backlog) sessionStopped(ctx context.Context, workspaceID, session string) {
	tasks, err := b.store.list(ctx, workspaceID)
	if err != nil {
		logError("stopped "+session, err)
		return
	}
	for _, t := range tasks {
		if t.Discussion != nil && t.Discussion.Session == session {
			b.dropTalk(ctx, workspaceID, t.ID, session)
			continue
		}
		if t.Status != statusInProgress || t.ClaimedBy != session {
			continue
		}
		_, _, err := b.store.mutate(ctx, workspaceID, t.ID, "", func(t *Task) error {
			if t.Status != statusInProgress || t.ClaimedBy != session {
				return nil
			}
			status, failure := cmp.Or(t.ClaimedFrom, statusIdea), claimFailure(*t)
			releaseClaim(t, whyStopped)
			if last := &t.Owners[len(t.Owners)-1]; last.Why == whyStopped {
				last.Failure = failure
			}
			t.Status = status
			return nil
		})
		logError("stopped "+session, err)
		b.changed(ctx, workspaceID, t.ID, kindReleased)
	}
}

func (b *backlog) sessionStatus(ctx context.Context, workspaceID, session, status string) {
	tasks, err := b.store.list(ctx, workspaceID)
	if err != nil {
		logError("status "+session, err)
		return
	}
	owned := slices.DeleteFunc(tasks, func(t Task) bool { return t.Status != statusInProgress || t.ClaimedBy != session })
	if len(owned) == 0 {
		return
	}
	failure := ""
	if status == sessionError {
		s, _ := b.live.session(ctx, workspaceID, session)
		failure = cmp.Or(failureOf(s), sessionError)
	}
	for _, t := range owned {
		if claimFailure(t) == failure {
			continue
		}
		_, _, err := b.store.mutate(ctx, workspaceID, t.ID, "", func(t *Task) error {
			if t.Status != statusInProgress || t.ClaimedBy != session {
				return nil
			}
			for i := len(t.Owners) - 1; i >= 0; i-- {
				if t.Owners[i].Owner == session {
					t.Owners[i].Failure = failure
					break
				}
			}
			return nil
		})
		logError("status "+session, err)
	}
}

func (b *backlog) mayFinish(ctx context.Context, workspaceID string, who actor, t *Task) bool {
	return !who.Agent || who.Owner == t.ClaimedBy || who.Session != "" && b.live.ancestor(ctx, workspaceID, who.Session, t.ClaimedBy)
}

func (b *backlog) releaseCmd(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs) (any, error) {
	who, err := actorOf(cmd, args.Owner)
	if err != nil {
		return nil, err
	}
	if who.Session != "" {
		reply, handled, err := b.leaveTalk(ctx, cmd, args, who.Session)
		if handled || err != nil {
			return reply, err
		}
	}
	t, cursor, err := b.change(ctx, cmd.WorkspaceID, args.ID, args.Seen, kindReleased, "", func(t *Task) error {
		if err := t.heldFrom(who); err != nil {
			return err
		}
		if t.Discussion != nil {
			t.Discussion = nil
			if args.Note != nil {
				t.Note = *args.Note
			}
			return nil
		}
		if t.Status != statusInProgress {
			return fmt.Errorf("task #%d is %s: %w", t.ID, t.Status, errNotClaimed)
		}
		if !b.mayFinish(ctx, cmd.WorkspaceID, who, t) {
			return fmt.Errorf("task #%d is in progress by %s: %w", t.ID, t.ClaimedBy, errNotHolder)
		}
		status := t.home()
		releaseClaim(t, whyReleased)
		t.Status = status
		if args.Note != nil {
			t.Note = *args.Note
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return b.reply(ctx, cmd, t, cursor), nil
}

func (b *backlog) doneCmd(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs) (any, error) {
	who, err := actorOf(cmd, args.Owner)
	if err != nil {
		return nil, err
	}
	t, cursor, err := b.change(ctx, cmd.WorkspaceID, args.ID, args.Seen, kindDone, "", func(t *Task) error {
		if err := t.heldFrom(who); err != nil {
			return err
		}
		if t.Status == statusInProgress && !b.mayFinish(ctx, cmd.WorkspaceID, who, t) && !b.live.stale(ctx, cmd.WorkspaceID, t.ClaimedBy) {
			return fmt.Errorf("task #%d is in progress by %s: %w", t.ID, t.ClaimedBy, errNotHolder)
		}
		if t.Status == statusInProgress {
			releaseClaim(t, whyDone)
		}
		t.Status = statusDone
		if args.Note != nil {
			t.Note = *args.Note
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return b.reply(ctx, cmd, t, cursor), nil
}

func (b *backlog) closeCmd(ctx context.Context, cmd pluginsdk.CommandRun, args commandArgs) (any, error) {
	who, err := actorOf(cmd, args.Owner)
	if err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(args.Reason)
	if reason == "" {
		return nil, errNoReason
	}
	t, cursor, err := b.change(ctx, cmd.WorkspaceID, args.ID, args.Seen, kindClosed, reason, func(t *Task) error {
		if err := t.heldFrom(who); err != nil {
			return err
		}
		if t.Status == statusWontDo {
			return errUnchanged
		}
		if t.Status == statusDone {
			return fmt.Errorf("task #%d is done: %w", t.ID, errCloseDone)
		}
		if t.Status == statusInProgress && !b.mayFinish(ctx, cmd.WorkspaceID, who, t) && !b.live.stale(ctx, cmd.WorkspaceID, t.ClaimedBy) {
			return fmt.Errorf("task #%d is in progress by %s: %w", t.ID, t.ClaimedBy, errNotHolder)
		}
		if t.Status == statusInProgress {
			releaseClaim(t, whyWontDo)
		}
		t.Status = statusWontDo
		t.Note = withReason(t.Note, reason)
		return nil
	})
	if errors.Is(err, errUnchanged) {
		return b.reply(ctx, cmd, t, cursor), nil
	}
	if err != nil {
		return nil, err
	}
	return b.reply(ctx, cmd, t, cursor), nil
}

func withReason(note, reason string) string {
	return withLine(note, wontDoPrefix+reason)
}

func releaseClaim(t *Task, why string) {
	t.LastClaimedBy = t.ClaimedBy
	t.ClaimedBy = ""
	t.ClaimedAt = time.Time{}
	t.ClaimedFrom = ""
	t.Board = nil
	t.move(OwnerMove{Owner: userOwner, Why: why})
}

func applyLists(t *Task, args commandArgs) error {
	if args.Tags != nil {
		tags, err := cleanTags(*args.Tags)
		if err != nil {
			return err
		}
		t.Tags = tags
	}
	if args.Links != nil {
		links, err := cleanLinks(t.ID, *args.Links)
		if err != nil {
			return err
		}
		t.Links = links
	}
	if args.Attachments != nil {
		attachments, err := cleanAttachments(*args.Attachments)
		if err != nil {
			return err
		}
		t.Attachments = attachments
	}
	return nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func startBody(t Task, linked map[int]Task) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Backlog task #%d: %s\n", t.ID, t.Title)
	if desc := strings.TrimSpace(t.Description); desc != "" {
		b.WriteString("\n" + desc + "\n")
	}
	if len(t.Links) > 0 {
		b.WriteString("\nLinks:\n")
		for _, l := range t.Links {
			fmt.Fprintf(&b, "- %s #%d", linkWords[l.Kind], l.Task)
			if o, ok := linked[l.Task]; ok {
				fmt.Fprintf(&b, " %s (%s)", o.Title, strings.ToLower(statusLabels[o.Status]))
			}
			b.WriteString("\n")
		}
	}
	if len(t.Attachments) > 0 {
		b.WriteString("\nAttachments (paths are relative to the worktree):\n")
		for _, a := range t.Attachments {
			fmt.Fprintf(&b, "- %s %s", a.Kind, a.Ref)
			if a.Title != "" {
				fmt.Fprintf(&b, " (%s)", a.Title)
			}
			b.WriteString("\n")
		}
	}
	return strings.TrimSpace(b.String())
}

func ownsLine(id int) string {
	return fmt.Sprintf("You own backlog task #%d. Finish it with backlog_done and a note naming the commit, or backlog_release with a note if you stop.", id)
}

func (b *backlog) catalog(ctx context.Context, workspaceID string) agentpick.Catalog {
	cat, err := b.fetchCatalog(ctx, workspaceID)
	logError("read the agent catalog", err)
	return cat
}

func (b *backlog) fetchCatalog(ctx context.Context, workspaceID string) (agentpick.Catalog, error) {
	return agentpick.Fetch(ctx, func(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
		var raw json.RawMessage
		err := b.h.RunCommand(ctx, agentpick.Command, workspaceID, args, &raw)
		return raw, err
	}, b.root(ctx, workspaceID), "")
}

func (b *backlog) withAgent(ctx context.Context, workspaceID string, o startOptions) startOptions {
	if o.Agent != "" {
		return o
	}
	if first := b.catalog(ctx, workspaceID).Agent(""); first.Default {
		o.Agent = first.Agent
	}
	return o
}

func (b *backlog) checkMode(ctx context.Context, workspaceID string, o startOptions) error {
	if o.Mode == "" || cmp.Or(o.Agent, agentClaude) == agentClaude {
		return nil
	}
	cat, err := b.fetchCatalog(ctx, workspaceID)
	if err != nil {
		return fmt.Errorf("%w: can't check mode %q: the agent catalog is unavailable: %w", errStartOption, o.Mode, err)
	}
	a := cat.Agent(o.Agent)
	if slices.ContainsFunc(a.Modes, func(m agentpick.Option) bool { return m.Value == o.Mode }) {
		return nil
	}
	return fmt.Errorf("%w: unknown mode %q for %s", errStartOption, o.Mode, a.Label)
}
