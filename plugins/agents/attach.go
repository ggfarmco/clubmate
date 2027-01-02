package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/harness"
)

var (
	errNoResume = errors.New("the agent cannot resume this session")
)

const (
	startMissing  = "%s %s is not available"
	startNoChoice = "The agent offers no %s choice; the session runs on its default %s."
	startChoices  = "The session runs on its current %s. %s offered: %s."
)

type startConfig struct {
	category string
	name     string
	noun     string
	offered  string
	value    string
}

func (a *app) attachInBackground(s *session) {
	if _, err := a.attach(a.host.Own("start the agent of a session"), s); err != nil {
		if errors.Is(err, errWorktreeRemoved) {
			s.noticeOnce(goneNotice, err.Error())
			return
		}
		a.fail(s, err.Error())
		return
	}
	a.rehookSession(s)
	s.mu.Lock()
	// The start before failed, so the first prompt never went out.
	unsent := !s.running && !s.prompted && len(s.queue) > 0
	s.mu.Unlock()
	if unsent {
		logError("start the first turn again", a.submitQueued(s))
	}
}

func (a *app) fail(s *session, text string) {
	s.mu.Lock()
	if s.rec.closed() {
		s.mu.Unlock()
		return
	}
	running := s.running
	s.running = false
	s.refuseCallsLocked()
	s.recordLocked(actorClubmate, kindError, turnEndPayload{Error: text})
	s.setStatusLocked(statusError, text)
	if w := s.rec.LimitWait; w != nil && w.Fired {
		s.rec.LimitWait = nil
	}
	if !s.rec.waitsToContinue() {
		s.rec.closeAllDocs(docFailed, text)
	}
	ended := s.turnLocked()
	s.mu.Unlock()
	a.logRefusals(s)
	if running {
		s.turned(ended)
	}
	s.changed(changeStatus, true)
	if running {
		a.notifyEnd(s, ended)
	}
}

func (a *app) resume(s *session) {
	s.mu.Lock()
	s.loadLocked()
	if s.rec.closed() {
		s.setStatusLocked(statusIdle, "")
	}
	id, reason := s.rec.ID, ""
	if s.rec.Status == statusError && !s.running {
		reason = s.failedTurn
	}
	s.mu.Unlock()
	if reason != "" {
		a.submitIdle(s, promptArgs{Text: fmt.Sprintf(netRetryText, reason), Auto: true})
		return
	}
	a.mu.Lock()
	if a.dropped[id] == dropClosed {
		delete(a.dropped, id)
	}
	a.mu.Unlock()
	s.changed(changeStatus, true)
	go a.attachInBackground(s)
}

// attach connects a session to its agent. The end of ctx gives up the wait for the process and for its answer. Once the agent
// has answered, the attach goes on to its end, so a session is never left with half of its settings.
func (a *app) attach(ctx context.Context, s *session) (*agentProc, error) {
	p, err := a.attachAgent(ctx, s)
	if err != nil {
		return nil, err
	}
	rec := s.snapshot()
	if rec.Night != "" && rec.Mode != nightMode {
		return nil, fmt.Errorf("%w: %q", errNightMode, rec.Mode)
	}
	if err := policyPart(a).admit(a.host.Own("write what a session may do"), s, p.conn); err != nil {
		// The next try starts a new process, so it sees what the user changed.
		a.detach(s, p, rec.AgentSessionID)
		return nil, err
	}
	return p, nil
}

func (a *app) attachAgent(turn context.Context, s *session) (*agentProc, error) {
	if err := a.worktreeReady(s).wait(); err != nil {
		return nil, err
	}
	if s.worktreeGone() {
		return nil, errWorktreeRemoved
	}
	s.attachMu.Lock()
	defer s.attachMu.Unlock()
	if err := turn.Err(); err != nil {
		return nil, err
	}
	p, rec, prompted := a.readyProc(s)
	if p != nil {
		return p, nil
	}
	if rec.closed() {
		return nil, errClosed
	}
	rec.Route = a.routeOf(a.host.Own("read the route to Codex"), rec)
	p, err := a.ensureProc(turn, rec)
	if turn.Err() == nil {
		a.setNodeProblem(err)
	}
	if err != nil {
		return nil, err
	}
	defer a.attachEnded(p)
	rec.Route = p.route
	ctx, cancel := context.WithTimeout(a.host.Own("start the agent of a session"), attachTimeout)
	defer cancel()
	dial, hangUp := context.WithTimeout(turn, attachTimeout)
	defer hangUp()
	extra := extraDirs(ctx, a.host, p, rec)
	if rec.AgentSessionID != "" && (prompted || rec.Aside != nil) {
		err := a.resumeOn(ctx, dial, s, p, rec, extra)
		if err == nil {
			a.setupChecks.signedIn(rec.Agent)
		}
		return p, err
	}
	sp, hookDir := a.sessionParams(ctx, rec)
	slots := a.resources.Enabled()
	in := p.openInput(rec, sp, extra)
	if rec.isAside() {
		from := a.forkSource(rec)
		if from == "" || !p.caps.Fork {
			a.release(p)
			return nil, errForkUnsupported
		}
		in.Fork = from
	}
	res, err := p.conn.Open(dial, in)
	if err != nil {
		a.release(p)
		if authErr := a.authRequired(rec.ID, p, err); authErr != nil {
			return nil, authErr
		}
		return nil, err
	}
	a.catalog.note(rec.Agent, res.Modes, res.ConfigOptions)
	a.setupChecks.signedIn(rec.Agent)
	a.setNoResume(rec.ID, false)
	registered := p.register(res.SessionID, s)
	a.agentsChanged()
	if !registered {
		a.dropAttached(p, res.SessionID)
		return nil, errClosed
	}
	s.mu.Lock()
	if s.rec.Status == statusError {
		s.setStatusLocked(statusIdle, "")
	}
	s.hookLocked(hookDir, slots)
	s.recordLocked(s.actor(), kindNew, res.Record)
	s.mu.Unlock()
	a.notes.persist(ctx, s)
	s.changed(changeStatus, true)
	mode, value := a.startSettings(ctx, rec)
	if rec.isAside() {
		if err := a.enterAsideMode(ctx, s, p, res.SessionID, res.Modes); err != nil {
			return nil, err
		}
	} else if rec.discusses() {
		s.noteDiscussMode(res.Modes)
		if err := a.enterDiscussMode(ctx, s, p, rec, res.SessionID, hookDir, res.Modes); err != nil {
			return nil, err
		}
	} else if only, missing := rec.onlyMode(res.Modes); only != "" {
		if err := a.enterMode(ctx, s, p, res.SessionID, res.Modes, only, missing); err != nil {
			return nil, err
		}
	} else {
		a.applyMode(ctx, s, res.Modes, cmp.Or(rec.StartMode, rec.FirstMode, mode))
	}
	starts := startConfigs(rec)
	configs, failed := a.applyConfigs(ctx, s, res.ConfigOptions, withStart(starts, value))
	reportStart(s, configs, starts, failed)
	return p, nil
}

func extraDirs(ctx context.Context, host *pluginsdk.Host, p *agentProc, rec record) []string {
	if rec.Night == "" && rec.RepoPath == "" && p.caps.ExtraDirs {
		if workspace, err := host.GetWorkspace(ctx, rec.Workspace); err == nil {
			_, extra, _ := workRoot(workspace)
			return extra
		}
	}
	return rec.Reads
}

func (a *app) readyProc(s *session) (*agentProc, record, bool) {
	for {
		s.mu.Lock()
		s.loadLocked()
		p, rec, prompted := s.proc, s.rec, s.prompted
		if p == nil || p.alive() {
			s.mu.Unlock()
			return p, rec, prompted
		}
		s.mu.Unlock()
		<-p.settled
		s.mu.Lock()
		if s.proc == p {
			s.dropProcLocked()
		}
		s.mu.Unlock()
	}
}

func (a *app) worktreeReady(s *session) *setup {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.setup.failed() {
		s.setup = newSetup(s.setup.args)
		go a.createWorktree(a.host.Own("make the worktree of a session"), s, s.setup)
	}
	return s.setup
}

func (a *app) resumeOn(ctx, dial context.Context, s *session, p *agentProc, rec record, extra []string) error {
	if !p.caps.Resume {
		a.release(p)
		a.setNoResume(rec.ID, true)
		return errNoResume
	}
	mode, values := s.settings()
	sp, hookDir := a.sessionParams(ctx, rec)
	slots := a.resources.Enabled()
	in := p.openInput(rec, sp, extra)
	in.Resume = rec.AgentSessionID
	opened, err := p.conn.Open(dial, in)
	if err != nil {
		a.release(p)
		if errors.Is(dial.Err(), context.Canceled) {
			return err
		}
		if authErr := a.authRequired(rec.ID, p, err); authErr != nil {
			return authErr
		}
		a.setNoResume(rec.ID, true)
		return err
	}
	a.setNoResume(rec.ID, false)
	if !p.register(rec.AgentSessionID, s) {
		a.dropAttached(p, rec.AgentSessionID)
		return errClosed
	}
	s.mu.Lock()
	s.hookLocked(hookDir, slots)
	s.recordLocked(s.actor(), kindResume, opened.Record)
	if s.rec.Status == statusError {
		s.setStatusLocked(statusIdle, "")
	}
	s.mu.Unlock()
	s.changed(changeStatus, true)
	if rec.Night != "" {
		if err := a.sendMode(ctx, s, nightMode); err != nil {
			a.detach(s, p, rec.AgentSessionID)
			return err
		}
	}
	return a.resumeModes(ctx, s, p, rec, hookDir, opened.Record, mode, values)
}

// resumeModes gives the opened thread the mode, the model and the options of the session.
func (a *app) resumeModes(ctx context.Context, s *session, p *agentProc, rec record, hookDir string, opened json.RawMessage, mode string, values map[string]string) error {
	var res harness.Opened
	if json.Unmarshal(opened, &res) != nil {
		return nil
	}
	if rec.isAside() {
		if err := a.enterAsideMode(ctx, s, p, rec.AgentSessionID, res.Modes); err != nil {
			return err
		}
	} else if rec.discusses() {
		if err := a.enterDiscussMode(ctx, s, p, rec, rec.AgentSessionID, hookDir, res.Modes); err != nil {
			return err
		}
	} else if rec.quiet() {
		if err := a.enterMode(ctx, s, p, rec.AgentSessionID, res.Modes, rec.pinnedMode(), errQuietAgent); err != nil {
			return err
		}
	} else if rec.Night == "" {
		a.applyMode(ctx, s, res.Modes, cmp.Or(rec.StartMode, mode))
	}
	a.applyConfigs(ctx, s, res.ConfigOptions, withStart([]startConfig{{category: harness.CategoryModel, value: rec.pinnedModel()}}, func(id string) string { return values[id] }))
	return nil
}

func (p *agentProc) openInput(rec record, sp agent.SessionParams, dirs []string) harness.OpenInput {
	return harness.OpenInput{Cwd: rec.Worktree, Dirs: slices.Concat(dirs, sp.ExtraDirs), GitDirs: sp.GitDirs, MCP: withMcpEnv(p.mcpFor(rec), sp.McpEnv), Start: sp.Start}
}

func (a *app) dropAttached(p *agentProc, agentID string) {
	a.closeThread(p, agentID)
	a.release(p)
}

func (a *app) detach(s *session, p *agentProc, agentID string) {
	s.mu.Lock()
	s.dropProcLocked()
	s.mu.Unlock()
	p.unregister(agentID)
	a.release(p)
}

func (a *app) startSettings(ctx context.Context, rec record) (string, func(id string) string) {
	if old := a.session(rec.HandoffFrom); old != nil {
		// The next session goes on as the one before, and not as its parent or the folder are now.
		if was := old.snapshot(); was.HandoffTo == rec.ID && was.Agent == rec.Agent {
			mode, values := old.settings()
			return mode, func(id string) string { return values[id] }
		}
	}
	if rec.ParentSession == "" {
		return a.stored(ctx, modeStorageKey(rec.Agent, rec.Worktree)), func(id string) string { return a.stored(ctx, configStorageKey(rec.Agent, id, rec.Worktree)) }
	}
	parent := a.session(rec.ParentSession)
	if parent == nil || parent.snapshot().Agent != rec.Agent {
		return "", func(string) string { return "" }
	}
	mode, values := parent.settings()
	if parent.snapshot().StartMode != "" {
		mode = a.stored(ctx, modeStorageKey(rec.Agent, rec.Worktree))
	}
	return mode, func(id string) string { return values[id] }
}

func (a *app) stored(ctx context.Context, key string) string {
	var value string
	if found, err := a.host.StorageGet(ctx, key, &value); err != nil || !found {
		return ""
	}
	return value
}

func (a *app) applyMode(ctx context.Context, s *session, modes *harness.ModeState, mode string) {
	if modes == nil || mode == "" || mode == modes.CurrentModeID {
		return
	}
	if !slices.ContainsFunc(modes.AvailableModes, func(m harness.Mode) bool { return m.ID == mode }) {
		return
	}
	if err := a.sendMode(ctx, s, mode); err != nil {
		fmt.Fprintln(os.Stderr, "agents: restore mode:", err)
	}
}

func (a *app) applyConfigs(ctx context.Context, s *session, configs []harness.ConfigOption, valueOf func(o harness.ConfigOption) string) ([]harness.ConfigOption, []string) {
	var failed []string
	for i := 0; i < len(configs); i++ {
		o := configs[i]
		if !pickable(o) {
			continue
		}
		value := valueOf(o)
		if _, live := s.settings(); value == "" || value == live[o.ID] {
			continue
		}
		if !o.Valid(value) {
			failed = append(failed, o.ID)
			continue
		}
		next, err := a.sendConfig(ctx, s, o, value)
		if err != nil {
			fmt.Fprintln(os.Stderr, "agents: restore config:", err)
			failed = append(failed, o.ID)
			continue
		}
		if next != nil {
			configs = next
		}
	}
	return configs, failed
}

func startConfigs(rec record) []startConfig {
	return []startConfig{
		{category: harness.CategoryModel, name: "Model", noun: "model", offered: "Models", value: rec.StartModel},
		{category: harness.CategoryThoughtLevel, name: "Effort", noun: "effort", offered: "Effort levels", value: rec.StartEffort},
	}
}

func (c startConfig) of(o harness.ConfigOption) bool {
	return o.Category == c.category
}

func reportStart(s *session, configs []harness.ConfigOption, starts []startConfig, failed []string) {
	if title, why := stepModelNotice(s.snapshot()); title != "" {
		s.notice(title, why)
	}
	var notes []string
	for _, c := range starts {
		if c.value == "" {
			continue
		}
		var why string
		switch i := slices.IndexFunc(configs, c.of); {
		case i < 0:
			why = fmt.Sprintf(startNoChoice, c.noun, c.noun)
		case slices.Contains(failed, configs[i].ID):
			var offered []string
			for _, choice := range configs[i].Choices() {
				offered = append(offered, choice.Value)
			}
			why = fmt.Sprintf(startChoices, c.noun, c.offered, strings.Join(offered, ", "))
		default:
			continue
		}
		title := fmt.Sprintf(startMissing, c.name, c.value)
		s.notice(title, why)
		notes = append(notes, title+". "+why)
	}
	if len(notes) > 0 {
		s.setStartNotice(strings.Join(notes, " "))
	}
}

func withStart(starts []startConfig, valueOf func(id string) string) func(o harness.ConfigOption) string {
	return func(o harness.ConfigOption) string {
		for _, c := range starts {
			if c.value != "" && c.of(o) {
				return c.value
			}
		}
		return valueOf(o.ID)
	}
}
