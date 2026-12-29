package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/backlogapi"
	"clubmate/plugins/internal/toolgate"
)

const (
	discussDirPrefix = "discuss-"
	discussRefused   = "Refused · discussion only"
	discussTools     = "mcp__" + mcpName + "__"

	discussPolicy = "[Clubmate discussion] This session only discusses backlog task #%d with the user: read, ask, propose. Clubmate refuses file edits, git_land and agents_new until the user starts the work, so don't try to change files another way. " + talkReadsPolicy + " Write the agreed result with backlog_update agreed."
	discussNote   = "[Clubmate] Clubmate refused this call, not the user: this session only discusses backlog task #%d. Go on with the talk without the change and say what you would change. This message is no permission to start the work."
)

var (
	discussBlocked = []string{"Edit", "Write", "MultiEdit", "NotebookEdit", discussTools + "git_land", discussTools + "agents_new"}
	discussOwnTask = []string{"backlog_update", "backlog_claim", "backlog_release"}
	discussReads   = []string{"backlog_get", "backlog_list", "wiki_search", "wiki_list", "wiki_read", "memory_search", "factory_boards", "factory_board", "factory_cards", "factory_card", "factory_thread", "agents_sessions", "agents_search", "agents_transcript", "git_worktrees"}
	discussAllowed = []string{"backlog_add", "memory_get", "docs_open", "docs_present", "agents_ask_doc", "agents_open_items"}

	errDiscussOrigin  = errors.New("invalid_params: only the backlog plugin may start, change or end a discussion")
	errDiscussTask    = errors.New("invalid_params: discuss needs task, a task number")
	errDiscussAgent   = errors.New("invalid_params: only Claude and Codex sessions can hold a discussion")
	errDiscussMode    = errors.New("the agent offers no mode in which it asks before it changes files, so it cannot hold a discussion")
	errDiscussHook    = errors.New("Clubmate could not write the discussion's edit block")
	errDiscussHandoff = errors.New("a discussion can't be handed off: start the work or end the discussion first")
	errNotDiscussing  = errors.New("the session does not discuss a task")
)

type discussInfo struct {
	Task    int                       `json:"task,omitempty"`
	Title   string                    `json:"title,omitempty"`
	Mode    string                    `json:"mode,omitempty"`
	Updated time.Time                 `json:"updated,omitzero"`
	Ways    []backlogapi.Way          `json:"ways,omitempty"`
	Lifted  bool                      `json:"lifted,omitempty"`
	Card    *agentsapi.CardDiscussion `json:"card,omitempty"`
}

type discussArgs struct {
	Task  int                       `json:"task"`
	Title string                    `json:"title"`
	Card  *agentsapi.CardDiscussion `json:"card"`
}

type discussSetArgs struct {
	Session string                    `json:"session"`
	Updated time.Time                 `json:"updated"`
	Ways    []backlogapi.Way          `json:"ways"`
	Card    *agentsapi.CardDiscussion `json:"card"`
}

type discussEndArgs struct {
	Session string `json:"session"`
	Start   bool   `json:"start"`
	Prompt  string `json:"prompt"`
}

type discussEndResult struct {
	Rules string `json:"rules,omitempty"`
}

type discussCall struct {
	id    string
	tool  string
	kind  string
	input json.RawMessage
}

func (r record) discusses() bool {
	return r.Discuss != nil && !r.Discuss.Lifted
}

func (r record) pinnedMode() string {
	if !r.discusses() && !r.quiet() {
		return ""
	}
	d, ok := agentOf(r).(agent.Discusser)
	if !ok {
		return ""
	}
	return d.DiscussMode()
}

func (r record) discussion() *agentsapi.Discussion {
	if !r.discusses() || r.closed() || r.cardTalk() != nil {
		return nil
	}
	d := r.Discuss
	return &agentsapi.Discussion{Task: d.Task, Title: d.Title, Updated: d.Updated, Ways: d.Ways}
}

func (r record) discussNote() string {
	return r.Discuss.note()
}

func (a *app) fromBacklog(cmd pluginsdk.CommandRun) bool {
	return cmd.Via == backlogPlugin && !cmd.Agent && a.session(cmd.Caller) == nil
}

func (a *app) discussAllowed(cmd pluginsdk.CommandRun, args newArgs) error {
	if s := a.session(cmd.Caller); s != nil {
		if err := s.snapshot().discussRefusal(); err != nil {
			return err
		}
	}
	switch {
	case args.Discuss == nil:
		return nil
	case args.Discuss.Card != nil:
		return checkCardTalk(args, byFactory(cmd))
	case !a.fromBacklog(cmd):
		return errDiscussOrigin
	case args.Discuss.Task <= 0:
		return errDiscussTask
	}
	return nil
}

func (r record) discussRefusal() error {
	if !r.discusses() {
		return nil
	}
	return r.Discuss.refusal()
}

func (a *app) discussSetCommand(ctx context.Context, cmd pluginsdk.CommandRun, args discussSetArgs) (any, error) {
	switch {
	case args.Card != nil && !byFactory(cmd):
		return nil, errCardTalkOrigin
	case args.Card == nil && !a.fromBacklog(cmd):
		return nil, errDiscussOrigin
	}
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if !s.rec.discusses() || s.rec.closed() || (s.rec.cardTalk() == nil) != (args.Card == nil) {
		s.mu.Unlock()
		return nil, errNotDiscussing
	}
	next := *s.rec.Discuss
	next.Updated, next.Ways, next.Card = args.Updated, args.Ways, args.Card
	s.rec.Discuss = &next
	s.mu.Unlock()
	a.notes.persist(ctx, s)
	s.changed(changeTalk, true)
	return nil, nil
}

func (a *app) discussEndCommand(ctx context.Context, cmd pluginsdk.CommandRun, args discussEndArgs) (any, error) {
	if !a.fromBacklog(cmd) {
		return nil, errDiscussOrigin
	}
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	if s.snapshot().cardTalk() != nil {
		return nil, errNotDiscussing
	}
	if !args.Start {
		a.closeTree(ctx, s)
		return discussEndResult{}, nil
	}
	if s.snapshot().closed() {
		return nil, errClosed
	}
	return a.startDiscussed(ctx, s, strings.TrimSpace(args.Prompt))
}

func (a *app) startDiscussed(ctx context.Context, s *session, prompt string) (discussEndResult, error) {
	first := promptArgs{Text: prompt, User: true}
	if err := first.sign(ctx); err != nil {
		return discussEndResult{}, err
	}
	lifted, err := a.liftDiscussion(ctx, s, first)
	if err != nil {
		return discussEndResult{}, err
	}
	rec := s.snapshot()
	res := discussEndResult{Rules: a.finishText(ctx, rec)}
	if !lifted {
		return res, nil
	}
	a.saveNow(ctx, s)
	s.changed(changeStatus, true)
	mode, _ := a.startSettings(ctx, rec)
	if mode = cmp.Or(mode, rec.Discuss.Mode); mode != "" && mode != rec.Mode {
		logError("mode after a discussion", a.sendMode(ctx, s, mode))
	}
	return res, a.submit(s, nil)
}

func (a *app) liftDiscussion(ctx context.Context, s *session, first promptArgs) (bool, error) {
	s.attachMu.Lock()
	defer s.attachMu.Unlock()
	repo := a.hookRepoOf(ctx, s.snapshot())
	gates, known := a.knownGates(ctx)
	a.hookMu.Lock()
	defer a.hookMu.Unlock()
	rec := s.snapshot()
	if !rec.discusses() {
		return false, nil
	}
	next := *rec.Discuss
	next.Lifted, next.Ways = true, nil
	rec.Discuss = &next
	if hookable(rec) {
		if err := a.writeDiscussHookLocked(rec, repo, gates, known); err != nil {
			return false, fmt.Errorf("%w: %w", errDiscussHook, err)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	s.rec.Discuss = &next
	if first.Text != "" {
		s.enqueueLocked(first)
	}
	return true, nil
}

func (s *session) noteDiscussMode(modes *acp.SessionModeState) {
	if modes == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.rec.Discuss; d != nil && d.Mode == "" {
		next := *d
		next.Mode = modes.CurrentModeID
		s.rec.Discuss = &next
	}
}

func (a *app) enterDiscussMode(ctx context.Context, s *session, p *agentProc, rec record, agentID, hookDir string, modes *acp.SessionModeState) error {
	if hookable(rec) && (hookDir == "" || !hookDirReady(hookDir)) {
		a.dropMode(s, p, agentID)
		return errDiscussHook
	}
	return a.enterMode(ctx, s, p, agentID, modes, rec.pinnedMode(), errDiscussMode)
}

func (a *app) discussHookDir(rec record) string {
	return filepath.Join(a.toolHooksRoot(), discussDirPrefix+rec.ID)
}

type hookRepo struct {
	primary string
	known   bool
}

func (a *app) hookRepoOf(ctx context.Context, rec record) hookRepo {
	primary, err := a.hookPrimary(ctx, rec.Worktree)
	return hookRepo{primary: primary, known: err == nil}
}

func (a *app) discussHookRepos(ctx context.Context) map[string]hookRepo {
	out := map[string]hookRepo{}
	for _, s := range a.allSessions() {
		if rec := s.snapshot(); rec.Discuss != nil && !rec.closed() && hookable(rec) {
			out[rec.ID] = a.hookRepoOf(ctx, rec)
		}
	}
	return out
}

func (a *app) writeDiscussHook(ctx context.Context, id string) error {
	s := a.session(id)
	if s == nil {
		return errNoSession
	}
	repo := a.hookRepoOf(ctx, s.snapshot())
	gates, known := a.knownGates(ctx)
	a.hookMu.Lock()
	defer a.hookMu.Unlock()
	return a.writeDiscussHookLocked(s.snapshot(), repo, gates, known)
}

func (a *app) writeDiscussHookLocked(rec record, repo hookRepo, gates []gateConfig, known bool) error {
	rules := []toolgate.Rule{}
	if rec.discusses() {
		for _, tool := range rec.Discuss.blocked() {
			rules = append(rules, toolgate.Rule{Tool: tool})
		}
	}
	if known && repo.known {
		rules = append(rules, toolRulesOf(gates, repo.primary)...)
	} else {
		rules = append(rules, askAllRules...)
	}
	return writeToolHook(a.discussHookDir(rec), toolHookBinary(), rules, a.slotHookEntry())
}

func (s *session) discussCallOf(req acp.RequestPermissionRequest) discussCall {
	call, tool, input := s.callOf(req)
	c := discussCall{id: call, tool: tool, input: input}
	var fields struct {
		Kind string `json:"kind"`
	}
	_ = json.Unmarshal(req.ToolCall, &fields)
	c.kind = fields.Kind
	var mcp struct {
		Server    string          `json:"server"`
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if tool == "" && json.Unmarshal(input, &mcp) == nil && mcp.Server == mcpName && mcp.Tool != "" {
		c.tool, c.input = discussTools+mcp.Tool, mcp.Arguments
	}
	return c
}

func (s *session) refuseDiscussed(req acp.RequestPermissionRequest) (acp.PermissionOutcome, bool) {
	rec := s.snapshot()
	if !rec.discusses() {
		return acp.PermissionOutcome{}, false
	}
	c := s.discussCallOf(req)
	if !slices.Contains(editKinds, c.kind) && !slices.Contains(rec.Discuss.blocked(), c.tool) {
		return acp.PermissionOutcome{}, false
	}
	note := rec.discussNote()
	s.mu.Lock()
	dir := s.hookDir
	s.markCallLocked(req.SessionID, c.id, &gateMark{State: callStateRefd, Word: discussRefused, Reason: note})
	if !agent.Can(agentOf(rec)).CallGates && !s.noted {
		s.refused = cmp.Or(c.tool, c.kind)
	}
	s.mu.Unlock()
	if hookable(rec) {
		putFindings(dir, c.id, note)
	}
	s.changed(changeUpdate, true)
	return nightOutcome(req.Options), true
}

func (s *session) allowDiscussed(request string, req acp.RequestPermissionRequest) (acp.PermissionOutcome, bool) {
	rec := s.snapshot()
	out, ok := allowOnce(req.Options)
	if !ok || !rec.discusses() || !s.discussCallOf(req).passes(*rec.Discuss) {
		return acp.PermissionOutcome{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.userOnly[request] {
		return acp.PermissionOutcome{}, false
	}
	return out, true
}

func allowOnce(options []acp.PermissionOption) (acp.PermissionOutcome, bool) {
	i := slices.IndexFunc(options, func(o acp.PermissionOption) bool { return o.Kind == optionAllow })
	if i < 0 {
		return acp.PermissionOutcome{}, false
	}
	return acp.PermissionOutcome{Outcome: acp.OutcomeSelected, OptionID: options[i].OptionID}, true
}

func (c discussCall) passes(d discussInfo) bool {
	name, ok := strings.CutPrefix(c.tool, discussTools)
	if !ok {
		return talkReads(c.tool, c.input)
	}
	if d.allows(name) {
		return true
	}
	var args struct {
		ID int `json:"id"`
	}
	return d.Card == nil && slices.Contains(discussOwnTask, name) && json.Unmarshal(c.input, &args) == nil && args.ID == d.Task
}
