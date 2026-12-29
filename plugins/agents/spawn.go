package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/internal/runtime"
	"clubmate/plugins/agents/internal/starts"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/secretsapi"
)

const (
	maxChildren   = 8
	worktreeLimit = 10 * time.Minute

	worktreeNewCmd = cmdid.GitWorktreeNew
	worktreeOpCmd  = cmdid.GitWorktreeOpStatus
	worktreesDir   = ".worktrees"
	baseDefault    = "default"
	baseNoteTitle  = "Started from the local default branch"
)

var (
	errNoFolder   = errors.New("the workspace has no folders")
	errNotGit     = errors.New("the worktree is not in a git folder of the workspace")
	errBadBranch  = errors.New("not a valid branch name")
	errChildLimit = fmt.Errorf("a session may run at most %d child sessions at once", maxChildren)
	errAwayLimit  = fmt.Errorf("an agent may keep at most %d sessions open outside its own tree", maxChildren)
	errRepoFolder = errors.New("this repo is not a folder of the workspace; connect it first")
	errRepoName   = errors.New("a repo child needs a slug or a branch")
	errRepoOnly   = errors.New("slug and base go with repo: pass repo, the workspace folder this child works in, after declaring it in your task with agents_task")
	errRepoBase   = errors.New("base is default or empty")
	errRepoTask   = errors.New("this repo is not in your task: declare it with agents_task first (slug, repos with path, order, landsBy and source), then start its child")
)

type worktreeNewArgs struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	From   string `json:"from"`
	Switch bool   `json:"switch"`
	Slug   string `json:"slug,omitempty"`
	Base   string `json:"base,omitempty"`
}

type worktreeOp struct {
	ID    string `json:"id"`
	Done  bool   `json:"done"`
	Error string `json:"error"`
	Path  string `json:"path"`
	Note  string `json:"note"`
}

func (a *app) newSession(ctx context.Context, h *pluginsdk.Host, workspaceID, from string, args newArgs) (newResult, error) {
	by := pluginsdk.AskedBy(ctx)
	if err := pluginsdk.NeedsKey(by, doingStart); err != nil {
		return newResult{}, err
	}
	ag, err := a.startAgent(workspaceID, from, args)
	if err != nil {
		return newResult{}, err
	}
	agentID := ag.ID()
	args.Title, _ = a.masks.Text(args.Title)
	args.RunTitle, _ = a.masks.Text(args.RunTitle)
	args.JobName, _ = a.masks.Text(args.JobName)
	p, root, err := workspaceRoot(ctx, h, workspaceID)
	if err != nil {
		return newResult{}, err
	}
	if args.Finish != "" && !validFinish(args.Finish) {
		return newResult{}, fmt.Errorf("%w: %s=%s", errUnknownValue, finishID, args.Finish)
	}
	sid := args.Session
	if sid == "" {
		sid = id.New(agentsapi.IDPrefix)
	} else if !agentsapi.FullID(sid) {
		return newResult{}, errSessionID
	} else if s := a.session(sid); s != nil {
		if !s.snapshot().startOf(workspaceID, args.Task) {
			return newResult{}, errSessionID
		}
		return a.saveStart(ctx, s)
	}
	exp, model, err := a.startExp(ctx, sid, args, ag)
	if err != nil {
		return newResult{}, err
	}
	rec := record{ID: sid, Workspace: workspaceID, Agent: agentID, Title: titleOf(args.Title), TitleSet: args.Title != "", Notify: storedNotify(args.Notify), DisallowedTools: args.DisallowedTools, SystemPrompt: args.SystemPrompt, StartMode: args.Mode, FirstMode: args.FirstMode, StartModel: model, StartEffort: args.Effort, Exp: exp, CronJob: args.CronJob, Trigger: args.Trigger, BacklogTask: args.Task, Job: args.job(), StartedByPerson: by}
	if args.clientStart != nil {
		rec.ClientStart = &args.clientStart.startIdentity
	}
	if args.gate != nil {
		rec.GateFor, rec.DisallowedTools = args.gate, gateReviewerDenied
	}
	if args.Run != "" {
		rec.Run = &agentsapi.Run{ID: args.Run, Title: args.RunTitle, After: args.RunAfter, Next: args.RunNext, CronJob: args.RunCron}
	}
	if args.Card != nil {
		card := *args.Card
		rec.Card = &card
		if rec.quiet() && rec.pinnedMode() == "" {
			return newResult{}, errQuietAgent
		}
	}
	if args.Discuss != nil {
		rec.Discuss = &discussInfo{Task: args.Discuss.Task, Title: args.Discuss.Title, Card: args.Discuss.Card}
		if rec.pinnedMode() == "" {
			return newResult{}, errDiscussAgent
		}
	}
	root = cmp.Or(args.root, root)
	var prec record
	if parent, err := a.lookup(workspaceID, from); err == nil && rec.Card == nil {
		if prec = parent.snapshot(); !prec.restricted() {
			rec.ParentSession, rec.Root, root = prec.ID, cmp.Or(prec.Root, prec.ID), prec.Worktree
		}
	}
	if args.Worktree != "" {
		if args.Repo != "" {
			return newResult{}, errWorktreeRepo
		}
		if err := a.workspaceWorktree(ctx, p, args.Worktree); err != nil {
			return newResult{}, err
		}
		root = args.Worktree
	}
	origin := root
	var plan worktreeNewArgs
	var ready *setup
	switch {
	case args.Repo != "":
		if plan, root, err = planRepoWorktree(ctx, p, args); err != nil {
			return newResult{}, err
		}
		if rec.ParentSession != "" && !a.taskHas(prec, plan.Repo) {
			return newResult{}, errRepoTask
		}
		rec.RepoPath = plan.Repo
		ready = newSetup(plan)
	case args.Slug != "" || args.Base != "":
		return newResult{}, errRepoOnly
	case args.Branch != "":
		if plan, root, err = planWorktree(ctx, p, root, args.Branch); err != nil {
			return newResult{}, err
		}
		ready = newSetup(plan)
		if rec.durableStart() {
			if err := (starts.Tree{Path: root, Branch: plan.Branch}).Free(); err != nil {
				return newResult{}, err
			}
			rec.Making = &plan
		}
	}
	rec.Worktree = root
	if args.Repo != "" {
		origin = plan.Repo
	}
	rec.Prompts = promptsAt(instructionsDir(root, origin))
	if prec.ID == "" {
		rec.StartedBy = cmp.Or(args.startedBy, a.agentStarter(from, args))
	}
	var wg sync.WaitGroup
	var gateErr error
	if rec.GateFor == nil && rec.Run == nil && !rec.restricted() {
		var kind string
		if exp != nil {
			kind = exp.Kind
		}
		wg.Go(func() {
			rec.PromptArms = a.newPromptArms(ctx, sid, kind, prec.PromptArms, rec.ParentSession != "")
		})
	}
	wg.Go(func() { gateErr = a.toolGatesAllow(ctx, ag, root) })
	wg.Go(func() { rec.Finish, rec.AFK = a.sessionDefaults(ctx, cmp.Or(rec.ParentSession, rec.StartedBy)) })
	wg.Wait()
	if gateErr != nil {
		return newResult{}, gateErr
	}
	rec.Finish = cmp.Or(args.Finish, rec.Finish)
	if a.contextLimit() > 0 && args.Handoff != handoffOff {
		rec.Handoff = defaultHandoff(rec)
	}
	if args.AFK != nil {
		rec.AFK = *args.AFK
	}
	if rec.AFK && args.AFK != nil && from != "" {
		rec.AFKBy = cmp.Or(rec.StartedBy, from)
	}
	if rec.discusses() {
		rec.AFK = false
	}
	first := promptArgs{Text: args.Prompt, From: from, Review: args.review, By: by}
	if start := args.clientStart; start != nil {
		first.User, first.ID, first.Lead, first.Attachments = true, start.Request, start.lead, start.attachments
		if err := a.saveUploads(sid, first.Attachments); err != nil {
			return newResult{}, err
		}
	}
	s, err := a.spawn(rec, first, ready)
	if ready != nil && s != nil && s.setup == ready && rec.Making == nil {
		go a.createWorktree(pluginsdk.After(ctx), s, ready)
	}
	if err != nil {
		return newResult{}, err
	}
	if rec.durableStart() {
		if _, err := a.saveStart(ctx, s); err != nil {
			return newResult{}, err
		}
	}
	if rec.RepoPath != "" {
		go a.landingChanged()
	}
	res := newResult{Session: s.rec.ID, Worktree: root, parent: rec.ParentSession}
	if text, names := a.masks.Text(args.Prompt); len(names) > 0 {
		res.Text = text
	}
	return res, nil
}

func (n newArgs) job() *jobMark {
	switch {
	case n.CronJob != "" && n.JobName != "":
		return &jobMark{Kind: jobCron, Name: n.JobName}
	case n.Trigger != "" && n.JobName != "":
		return &jobMark{Kind: jobTrigger, Name: n.JobName}
	case n.via == memoryPlugin && n.Title != "":
		return &jobMark{Kind: jobMemory, Name: n.Title}
	}
	return nil
}

func (a *app) agentStarter(from string, args newArgs) string {
	switch {
	case from == "":
		return ""
	case from != unknownCaller:
		if a.session(from) != nil {
			return from
		}
	case args.CronJob != "" || args.Trigger != "":
		if args.JobBy != "" && !strings.HasPrefix(args.JobBy, automation.PluginCreatorPrefix) {
			return args.JobBy
		}
	case args.via == "":
		return unknownCaller
	}
	return ""
}

func workspaceRoot(ctx context.Context, h *pluginsdk.Host, workspaceID string) (pluginsdk.Workspace, string, error) {
	p, err := h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return pluginsdk.Workspace{}, "", err
	}
	root, _, err := workRoot(p)
	return p, root, err
}

func (a *app) inFolders(ctx context.Context, p pluginsdk.Workspace, dir string) bool {
	if _, err := os.Stat(dir); err != nil {
		return false
	}
	if _, ok := folderIn(p, dir); ok {
		return true
	}
	top, ok := gitrepo.RepoRoot(dir)
	return ok && a.folders.Member(ctx, p.Paths(), top)
}

func workRoot(p pluginsdk.Workspace) (string, []string, error) {
	return gitRoot(p.Paths())
}

func gitRoot(roots []string) (string, []string, error) {
	if len(roots) == 0 {
		return "", nil, errNoFolder
	}
	i := slices.IndexFunc(roots, func(r string) bool {
		_, ok := gitrepo.RepoRoot(r)
		return ok
	})
	i = max(i, 0)
	root := roots[i]
	return root, slices.Delete(roots, i, i+1), nil
}

func (a *app) spawn(rec record, first promptArgs, ready *setup) (*session, error) {
	a.spawnMu.Lock()
	defer a.spawnMu.Unlock()
	if rec.durableStart() {
		if s := a.session(rec.ID); s != nil && s.snapshot().startOf(rec.Workspace, rec.BacklogTask) {
			return s, nil
		} else if s != nil {
			return nil, errSessionID
		}
		if a.starts.Facts(rec.ID).Closed {
			return nil, errStartClosed
		}
	}
	if err := a.canSpawnLocked(rec.ParentSession); err != nil {
		return nil, err
	}
	if rec.StartedBy != "" && a.openStartedBy(rec.StartedBy) >= maxChildren {
		return nil, errAwayLimit
	}
	if a.leavingLocked(rec.Worktree) {
		return nil, errFolderLeaving
	}
	s := a.createSession(rec, first, ready)
	if first.Text == "" && len(first.Attachments) == 0 || rec.durableStart() {
		return s, nil
	}
	return s, a.submit(s, nil)
}

func (a *app) saveStart(ctx context.Context, s *session) (newResult, error) {
	if err := a.notes.save(ctx, s); err != nil {
		return newResult{}, fmt.Errorf("the session is not saved yet, try again: %w", err)
	}
	rec := s.snapshot()
	res := newResult{Session: rec.ID, Worktree: rec.Worktree, parent: rec.ParentSession}
	if rec.closed() {
		return res, nil
	}
	return res, a.submit(s, nil)
}

func (a *app) settleStart(ctx context.Context, workspaceID string, args newArgs) (any, error) {
	now := time.Now()
	find := func() (startFound, error) {
		facts := a.starts.Facts(args.Session)
		if s := a.session(args.Session); s != nil {
			rec := s.snapshot()
			if !rec.startOf(workspaceID, args.Task) {
				return startFound{}, errSessionID
			}
			facts.Session, facts.Unsaved = true, rec.unsaved
		}
		return startFound{State: starts.Answer(facts)}, nil
	}
	switch args.Settle {
	case agentsapi.SettleFind:
		return find()
	case agentsapi.SettleClose:
	default:
		return nil, errStartOrigin
	}
	a.spawnMu.Lock()
	found, err := find()
	if err == nil && found.State == agentsapi.StartAbsent {
		a.starts.Close(args.Session, now)
		found.State = agentsapi.StartClosed
	}
	a.spawnMu.Unlock()
	if err != nil || found.State != agentsapi.StartClosed {
		return found, err
	}
	return found, a.starts.Keep(ctx, a.host, args.Session, now)
}

type startFound struct {
	State string `json:"state"`
}

func (a *app) canSpawnLocked(parent string) error {
	if parent == "" {
		return nil
	}
	if p := a.session(parent); p == nil || p.snapshot().closed() {
		return errClosed
	}
	if a.limitChildren(parent) >= maxChildren {
		return errChildLimit
	}
	return nil
}

func (a *app) createSession(rec record, first promptArgs, ready *setup) *session {
	now := time.Now().UTC()
	rec.ID, rec.Status, rec.CreatedAt, rec.UpdatedAt = cmp.Or(rec.ID, id.New(agentsapi.IDPrefix)), statusIdle, now, now
	if rec.durableStart() {
		rec.holdUnsaved()
	}
	s := a.addSession(rec, true, ready)
	if first.Text != "" || len(first.Attachments) > 0 {
		s.masks.Wait()
		surface := secretsapi.SurfaceTranscript
		if first.From == "" {
			surface = secretsapi.SurfaceMessage
		}
		s.maskPrompt(&first, surface)
		a.routeFirst(s, first.Text)
		s.mu.Lock()
		s.enqueueLocked(first)
		s.mu.Unlock()
	}
	a.firstSteps.firstSessionCreated(rec)
	a.notes.mark(s, changeCreated, true)
	a.kick(rec.Workspace)
	go a.attachInBackground(s)
	if !rec.isAside() {
		go a.publishStarted(rec, ready)
	}
	return s
}

func (a *app) publishStarted(rec record, ready *setup) {
	if a.host == nil || ready.wait() != nil {
		return
	}
	ctx, cancel := context.WithTimeout(a.host.Own("publish a new session"), callTimeout)
	defer cancel()
	ev := agentsapi.SessionStarted{Workspace: rec.Workspace, Session: rec.ID, Worktree: rec.Worktree, ParentSession: rec.ParentSession, ByUser: a.userStarted(rec)}
	if _, err := a.host.Publish(ctx, agentsapi.TopicSessionStarted, ev); err != nil {
		fmt.Fprintln(os.Stderr, "agents: publish session started:", err)
	}
}

func planWorktree(ctx context.Context, p pluginsdk.Workspace, base, branch string) (worktreeNewArgs, string, error) {
	if !gitrepo.ValidBranchName(branch) {
		return worktreeNewArgs{}, "", fmt.Errorf("%w: %s", errBadBranch, branch)
	}
	top, ok := gitrepo.RepoRoot(base)
	if !ok {
		return worktreeNewArgs{}, "", errNotGit
	}
	for _, repo := range p.Paths() {
		f, err := gitrepo.OpenFolder(ctx, repo)
		if err != nil {
			continue
		}
		if _, ok := f.Member(top); ok {
			dir := filepath.Join(f.Trees[0].Path, worktreesDir, branch, f.Rel)
			return worktreeNewArgs{Repo: repo, Branch: branch, From: top}, dir, nil
		}
	}
	return worktreeNewArgs{}, "", errNotGit
}

func planRepoWorktree(ctx context.Context, p pluginsdk.Workspace, args newArgs) (worktreeNewArgs, string, error) {
	repo, ok := folderIn(p, args.Repo)
	if !ok {
		return worktreeNewArgs{}, "", fmt.Errorf("%w: %s", errRepoFolder, args.Repo)
	}
	if args.Slug == "" && args.Branch == "" {
		return worktreeNewArgs{}, "", errRepoName
	}
	if args.Base != "" && args.Base != baseDefault {
		return worktreeNewArgs{}, "", fmt.Errorf("%w: %s", errRepoBase, args.Base)
	}
	branch := cmp.Or(args.Branch, taskBranchPrefix+args.Slug)
	if !gitrepo.ValidBranchName(branch) {
		return worktreeNewArgs{}, "", fmt.Errorf("%w: %s", errBadBranch, branch)
	}
	f, err := gitrepo.OpenFolder(ctx, repo)
	if err != nil {
		return worktreeNewArgs{}, "", errNotGit
	}
	dir := filepath.Join(f.Trees[0].Path, worktreesDir, cmp.Or(args.Slug, branch), f.Rel)
	return worktreeNewArgs{Repo: repo, Branch: branch, Slug: args.Slug, Base: baseDefault}, dir, nil
}

func (a *app) workspaceWorktree(ctx context.Context, p pluginsdk.Workspace, dir string) error {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || !a.inFolders(ctx, p, dir) {
		return errNotGit
	}
	return nil
}

func (a *app) createWorktree(ctx context.Context, s *session, ready *setup) {
	a.worktreeMu.Lock()
	defer a.worktreeMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, worktreeLimit)
	defer cancel()
	rec := s.snapshot()
	create := func(ctx context.Context) (string, error) { return a.newWorktree(ctx, rec.Workspace, ready.args) }
	var note string
	var err error
	if rec.Making == nil {
		note, err = create(ctx)
	} else {
		note, err = starts.Tree{Path: rec.Worktree, Branch: ready.args.Branch, MadeBy: a.host.PluginID()}.Make(ctx, create, func(ctx context.Context) ([]starts.Tree, error) {
			var index []starts.Tree
			err := a.host.RunCommand(ctx, worktreeIndexCmd, rec.Workspace, struct{}{}, &index)
			return index, err
		})
	}
	if err == nil {
		a.setFork(ctx, s)
	}
	if rec.Making != nil && err == nil {
		s.mu.Lock()
		s.rec.Making = nil
		s.mu.Unlock()
		s.changed(changeUpdate, true)
	}
	if note != "" && ready.args.Base != "" {
		s.notice(baseNoteTitle, note)
	}
	ready.finish(err)
}

func (a *app) makeStartWorktree(s *session) {
	s.mu.RLock()
	ready, making := s.setup, s.rec.Making != nil
	s.mu.RUnlock()
	if making && ready.pending() {
		go a.createWorktree(a.host.Own("make the worktree of a session"), s, ready)
	}
}

func (a *app) newWorktree(ctx context.Context, workspaceID string, args worktreeNewArgs) (string, error) {
	var op worktreeOp
	if err := a.host.RunCommand(ctx, worktreeNewCmd, workspaceID, args, &op); err != nil {
		return "", fmt.Errorf("create worktree %s: %w", args.Branch, err)
	}
	note, err := a.awaitOp(ctx, workspaceID, op.ID)
	if err != nil {
		return "", fmt.Errorf("create worktree %s: %w", args.Branch, err)
	}
	return note, nil
}

func (a *app) startAgent(workspaceID, from string, args newArgs) (agent.Agent, error) {
	start := runtime.Start{Agent: args.Agent, Pick: a.pick(), ByUser: args.byUser && !args.tuned()}
	if caller, err := a.lookup(workspaceID, from); err == nil {
		start.Caller = caller.snapshot().Agent
	}
	id := start.ID(agentClaude, agent.IDs())
	ag, ok := agent.Get(id)
	if !ok {
		return nil, agent.Unknown(id)
	}
	if _, ok := ag.(agent.Service); ok {
		return ag, nil
	}
	for _, arg := range []struct {
		name string
		set  bool
	}{{"disallowedTools", len(args.DisallowedTools) > 0}, {"mode", args.Mode != ""}} {
		if arg.set {
			return nil, fmt.Errorf("invalid_params: %s is only for %s", arg.name, strings.Join(serviceAgents(), ", "))
		}
	}
	return ag, nil
}

func serviceAgents() []string {
	var out []string
	for _, id := range agent.IDs() {
		if ag, _ := agent.Get(id); ag != nil {
			if _, ok := ag.(agent.Service); ok {
				out = append(out, id)
			}
		}
	}
	return out
}

type toolGatedError struct {
	agent string
	label string
	root  string
}

func (e toolGatedError) Error() string {
	return e.label + " can't run here: this repo has Tool call gates"
}

func (a *app) toolGatesAllow(ctx context.Context, ag agent.Agent, root string) error {
	if agent.Can(ag).CallGates {
		return nil
	}
	gates, err := a.gates(ctx)
	if err != nil {
		return err
	}
	return a.toolGated(ctx, ag, root, gates)
}

func (a *app) toolGated(ctx context.Context, ag agent.Agent, root string, gates []gateConfig) error {
	repos := toolGatedRepos(gates)
	if agent.Can(ag).CallGates || len(repos) == 0 {
		return nil
	}
	if primary := a.folders.PrimaryOf(ctx, root); primary != "" && slices.Contains(repos, primary) {
		return toolGatedError{agent: ag.ID(), label: ag.Label(), root: root}
	}
	return nil
}
