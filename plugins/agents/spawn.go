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

// takesMain says that the session is a plain one of the user, which starts with the model of the main role.
func (a newArgs) takesMain() bool { return a.byUser && !a.restricted() }

// startMode keeps the voice assistant in the mode that its agent has for it.
func startMode(rec record, ag agent.Agent) string {
	if v, ok := ag.(agent.VoiceModer); ok && rec.StartMode == "" && purposeOf(rec) == agent.PurposeVoice {
		return v.VoiceMode()
	}
	return rec.StartMode
}

// sessionStart is one session on its way from the arguments of a caller to a record. Its steps run in the order of newSession,
// each learns a part, and record makes the record of what is known so far.
type sessionStart struct {
	app       *app
	args      newArgs
	from      string
	by        string
	sid       string
	agent     agent.Agent
	workspace pluginsdk.Workspace
	exp       *expTag
	model     string
	effort    string
	route     string

	parent   record // none when nobody of this workspace started it, or a card did
	under    string // the parent in the tree
	treeRoot string
	root     string // the folder it works in
	origin   string // the folder whose instructions hold until the worktree exists
	repo     string // the task repo of a repo child
	plan     worktreeNewArgs
	ready    *setup

	prompts   *promptVersion
	startedBy string
	arms      promptArms
	finish    string
	afk       bool
	afkBy     string
	handoff   string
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
	sid := cmp.Or(args.Session, id.New(agentsapi.IDPrefix))
	if !agentsapi.FullID(sid) {
		return newResult{}, errSessionID
	}
	if s := a.session(sid); s != nil {
		if !s.snapshot().startOf(workspaceID, args.Task) {
			return newResult{}, errSessionID
		}
		return a.saveStart(ctx, s)
	}
	st := sessionStart{app: a, args: args, from: from, by: by, sid: sid, agent: ag, workspace: p, root: cmp.Or(args.root, root)}
	for _, step := range []func(context.Context) error{st.describe, st.place, st.planTree, st.settle} {
		if err := step(ctx); err != nil {
			return newResult{}, err
		}
	}
	return st.begin(ctx)
}

// describe picks the model and the way to the agent, and refuses a session that the agent can't run.
func (st *sessionStart) describe(ctx context.Context) error {
	a := st.app
	exp, model, err := a.startExp(ctx, st.sid, st.args, st.agent)
	if err != nil {
		return err
	}
	st.exp = exp
	st.model, st.effort = rolesPart(a).starts(st.args.takesMain(), st.agent.ID(), model, st.args.Effort)
	st.route = a.routeOf(ctx, record{Agent: st.agent.ID()})
	return modeAllows(st.record())
}

// place finds the parent of the session and the folder it starts from.
func (st *sessionStart) place(ctx context.Context) error {
	a := st.app
	if parent, err := a.lookup(st.workspace.ID, st.from); err == nil && st.args.Card == nil {
		if st.parent = parent.snapshot(); !st.parent.restricted() {
			st.under, st.treeRoot, st.root = st.parent.ID, cmp.Or(st.parent.Root, st.parent.ID), st.parent.Worktree
		}
	}
	if st.args.Worktree != "" {
		if st.args.Repo != "" {
			return errWorktreeRepo
		}
		if err := a.workspaceWorktree(ctx, st.workspace, st.args.Worktree); err != nil {
			return err
		}
		st.root = st.args.Worktree
	}
	st.origin = st.root
	return nil
}

// planTree plans the worktree of a session that works in its own.
func (st *sessionStart) planTree(ctx context.Context) (err error) {
	switch {
	case st.args.Repo != "":
		if st.plan, st.root, err = planRepoWorktree(ctx, st.workspace, st.args); err != nil {
			return err
		}
		if st.under != "" && !st.app.taskHas(st.parent, st.plan.Repo) {
			return errRepoTask
		}
		st.repo, st.origin = st.plan.Repo, st.plan.Repo
	case st.args.Slug != "" || st.args.Base != "":
		return errRepoOnly
	case st.args.Branch != "":
		if st.plan, st.root, err = planWorktree(ctx, st.workspace, st.root, st.args.Branch); err != nil {
			return err
		}
		if st.record().durableStart() {
			if err := (starts.Tree{Path: st.root, Branch: st.plan.Branch}).Free(); err != nil {
				return err
			}
		}
	default:
		return nil
	}
	st.ready = newSetup(st.plan)
	return nil
}

// settle checks the gates of the folder and takes the settings that come from the parent and from the user.
func (st *sessionStart) settle(ctx context.Context) error {
	a, args := st.app, st.args
	st.prompts = promptsAt(instructionsDir(st.root, st.origin))
	if st.parent.ID == "" {
		st.startedBy = cmp.Or(args.startedBy, a.agentStarter(st.from, args))
	}
	var wg sync.WaitGroup
	var gateErr error
	if rec := st.record(); rec.GateFor == nil && rec.Run == nil && !rec.restricted() {
		var kind string
		if st.exp != nil {
			kind = st.exp.Kind
		}
		wg.Go(func() { st.arms = a.newPromptArms(ctx, st.sid, kind, st.parent.PromptArms, st.under != "") })
	}
	wg.Go(func() { gateErr = a.toolGatesAllow(ctx, st.agent, st.root) })
	wg.Go(func() { st.finish, st.afk = a.sessionDefaults(ctx, cmp.Or(st.under, st.startedBy)) })
	wg.Wait()
	if gateErr != nil {
		return gateErr
	}
	st.finish = cmp.Or(args.Finish, st.finish)
	if args.AFK != nil {
		if st.afk = *args.AFK; st.afk && st.from != "" {
			st.afkBy = cmp.Or(st.startedBy, st.from)
		}
	}
	rec := st.record()
	if !a.contextRule().Never && args.Handoff != handoffOff {
		st.handoff = defaultHandoff(rec)
	}
	st.afk = st.afk && !rec.discusses()
	return nil
}

// record makes the record of what the start knows so far.
func (st *sessionStart) record() record {
	args := st.args
	rec := record{ID: st.sid, Workspace: st.workspace.ID, Agent: st.agent.ID(), Title: titleOf(args.Title), TitleSet: args.Title != "", Notify: storedNotify(args.Notify), DisallowedTools: args.DisallowedTools, SystemPrompt: args.SystemPrompt, StartMode: args.Mode, FirstMode: args.FirstMode, StartModel: st.model, StartEffort: st.effort, StepModel: args.StepModel, Route: st.route, Exp: st.exp, CronJob: args.CronJob, Trigger: args.Trigger, BacklogTask: args.Task, Job: args.job(), StartedByPerson: st.by,
		ParentSession: st.under, Root: st.treeRoot, Worktree: st.root, RepoPath: st.repo,
		StartedBy: st.startedBy, Prompts: st.prompts, PromptArms: st.arms, Finish: st.finish, AFK: st.afk, AFKBy: st.afkBy, Handoff: st.handoff}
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
	}
	if args.Discuss != nil {
		rec.Discuss = &discussInfo{Task: args.Discuss.Task, Title: args.Discuss.Title, Card: args.Discuss.Card}
	}
	rec.StartMode = startMode(rec, st.agent)
	if st.ready != nil && st.repo == "" && rec.durableStart() {
		plan := st.plan
		rec.Making = &plan
	}
	return rec
}

// begin adds the session with its first prompt and makes its worktree.
func (st *sessionStart) begin(ctx context.Context) (newResult, error) {
	a, rec, args := st.app, st.record(), st.args
	first := promptArgs{Text: args.Prompt, From: st.from, Review: args.review, By: st.by}
	if start := args.clientStart; start != nil {
		first.User, first.ID, first.Lead, first.Attachments = true, start.Request, start.lead, start.attachments
		if err := a.saveUploads(st.sid, first.Attachments); err != nil {
			return newResult{}, err
		}
	}
	s, err := a.spawn(rec, first, st.ready)
	if st.ready != nil && s != nil && s.setup == st.ready && rec.Making == nil {
		go a.createWorktree(pluginsdk.After(ctx), s, st.ready)
	}
	if err != nil {
		return newResult{}, err
	}
	if rec.durableStart() {
		if _, err := a.saveStart(ctx, s); err != nil {
			return newResult{}, err
		}
	}
	if st.repo != "" {
		go a.landingChanged()
	}
	res := newResult{Session: s.rec.ID, Worktree: st.root, parent: st.under}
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
	a.announce(s, ready)
	return s
}

// announce shows a new session and starts its agent.
func (a *app) announce(s *session, ready *setup) {
	rec := s.snapshot()
	a.firstSteps.firstSessionCreated(rec)
	a.notes.mark(s, changeCreated, true)
	a.kick(rec.Workspace)
	go a.attachInBackground(s)
	if !rec.isAside() {
		go a.publishStarted(rec, ready)
	}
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
