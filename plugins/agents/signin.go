package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	goruntime "runtime"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/runtime"
)

const (
	signInTitle          = "Sign in to "
	signedOutStart       = "Failed to authenticate. API Error: 401"
	browserSignInNote    = "Finish signing in to %s in your browser; the session retries when you are done."
	browserSignInTimeout = 10 * time.Minute
	signInAskLimit       = 15 * time.Second
)

var (
	errSignIn   = errors.New("sign in to continue")
	errNoSignIn = errors.New("the agent did not ask to sign in")
)

type authCommand struct {
	argv   []string
	env    []string
	label  string
	method string
}

type ptyEvent struct {
	ID    string `json:"id"`
	Owner string `json:"owner"`
}

func (a *app) authRequired(sid string, p *agentProc, err error) error {
	if !needsSignIn(err) {
		return nil
	}
	return a.needsAuth(sid, p)
}

func isAuthRequired(err error) bool {
	rpcErr, ok := errors.AsType[*harness.Error](err)
	return ok && rpcErr.Code == harness.CodeAuthRequired
}

func agentMessage(err error) string {
	if rpcErr, ok := errors.AsType[*harness.Error](err); ok && rpcErr.Message != "" {
		return rpcErr.Message
	}
	return err.Error()
}

func needsSignIn(err error) bool {
	f, ok := classifyFailure(err)
	return isAuthRequired(err) || ok && f.kind == failureAuth
}

func signedOutText(kind string, payload json.RawMessage) string {
	var chunk harness.ContentChunk
	if kind != harness.UpdateAgentMessageChunk || json.Unmarshal(payload, &chunk) != nil || chunk.Content.Type != "text" {
		return ""
	}
	text := strings.TrimSpace(chunk.Content.Text)
	if !strings.HasPrefix(text, signedOutStart) || strings.Contains(text, "\n") {
		return ""
	}
	return text
}

func (a *app) cycleSignedOut(s *session) bool {
	s.mu.Lock()
	text, p, id := s.cycleAuth, s.proc, s.rec.ID
	stale := s.workingLocked() || s.rec.closed() || s.deleted
	if !stale {
		s.cycleAuth = ""
	}
	s.mu.Unlock()
	if text == "" || stale {
		return false
	}
	status := failurePolicies[failureAuth].title
	if p != nil {
		if err := a.needsAuth(id, p); err != nil {
			status = err.Error()
		}
	}
	s.mu.Lock()
	if s.workingLocked() || s.rec.closed() || s.deleted {
		s.mu.Unlock()
		return false
	}
	s.ending = nil
	s.recordLocked(actorClubmate, kindTurnEnd, turnEndPayload{Error: text})
	s.setStatusLocked(statusError, status)
	s.rec.waitSignIn(s.rec.Night)
	ended := s.turnLocked()
	s.mu.Unlock()
	s.turned(ended)
	s.changed(changeStatus, true)
	a.notifyEnd(s, ended)
	return true
}

// waitSignIn makes the session go on after the person signs in. A night session has nobody to do that.
func (r *startSection) waitSignIn(night string) { r.AuthWait = night == "" }

func (a *app) loginWorks(agentID string) {
	changed, resume := a.clearSignIn(agentID)
	for _, s := range changed {
		s.changed(changeStatus, true)
		if !slices.Contains(resume, s) {
			docPrompt{app: a, s: s, check: a.docThreads}.signedIn()
		}
	}
	for _, s := range resume {
		a.resume(s)
	}
	if len(changed) > 0 {
		a.kickAll()
	}
}

func (a *app) clearSignIn(agentID string) (changed, resume []*session) {
	ids := map[*session]string{}
	for _, s := range a.allSessions() {
		if id, facts := s.signInFacts(agentID); id != "" && !facts.Closed {
			ids[s] = id
		}
	}
	asked := map[*session]bool{}
	a.uiMu.Lock()
	for s, id := range ids {
		_, asked[s] = a.auth[id]
		delete(a.auth, id)
	}
	a.uiMu.Unlock()
	for s := range ids {
		s.mu.Lock()
		facts := s.signInLocked()
		facts.Asked = asked[s]
		if !facts.Asked && !facts.SignIn && !facts.AuthWait {
			s.mu.Unlock()
			continue
		}
		if facts.Failed && !facts.AuthWait {
			s.loadLocked()
			facts.TurnFailed = s.failedTurn != ""
		}
		s.rec.AuthWait, s.rec.SignIn = false, ""
		s.mu.Unlock()
		changed = append(changed, s)
		if runtime.Resumes(facts) {
			resume = append(resume, s)
		}
	}
	a.usage.SignedIn(agentID)
	a.setupChecks.signedIn(agentID)
	if len(changed) > 0 {
		a.agentsChanged()
	}
	return changed, resume
}

func (s *session) signInFacts(agentID string) (string, runtime.Session) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if agentByID(s.rec.Agent).ID() != agentID {
		return "", runtime.Session{}
	}
	return s.rec.ID, s.signInLocked()
}

func (s *session) signInLocked() runtime.Session {
	return runtime.Session{
		SignIn:   s.rec.SignIn != "",
		AuthWait: s.rec.AuthWait,
		Failed:   s.rec.Status == statusError && !s.running,
		Running:  s.rec.Status == statusRunning,
		Night:    s.rec.Night != "",
		Closed:   s.rec.Status == statusClosed || s.deleted,
	}
}

func (a *app) needsAuth(sid string, p *agentProc) error {
	cmd, ok := p.terminalAuth()
	if !ok {
		cmd, ok = p.browserAuth()
	}
	if !ok {
		return nil
	}
	a.uiMu.Lock()
	a.auth[sid] = cmd
	a.agentsChanged()
	a.uiMu.Unlock()
	if s := a.session(sid); s != nil && cmd.method != "" {
		s.mu.Lock()
		s.rec.SignIn = cmd.method
		s.mu.Unlock()
	}
	return fmt.Errorf("%w: %s", errSignIn, cmp.Or(cmd.label, agentLabel(p.agent)))
}

func (p *agentProc) browserAuth() (authCommand, bool) {
	want := agentByID(p.agent).Auth()
	if want.Terminal || want.MethodID == "" || !slices.ContainsFunc(p.auth, func(m harness.AuthMethod) bool { return m.ID == want.MethodID }) {
		return authCommand{}, false
	}
	return authCommand{method: want.MethodID, label: want.Label}, true
}

func (u *uiState) signInLabelLocked(rec record) string {
	if cmd, ok := u.auth[rec.ID]; ok && cmd.method != "" {
		return cmd.label
	}
	if rec.SignIn != "" {
		return agentOf(rec).Auth().Label
	}
	return ""
}

func (a *app) browserSignIn(rec record, method string) error {
	if ctx, cancel, ok := a.setupChecks.openSignIn(agentOf(rec).ID()); ok {
		go a.runBrowserSignIn(ctx, cancel, rec, method)
	}
	return nil
}

func (a *app) runBrowserSignIn(ctx context.Context, cancel context.CancelFunc, rec record, method string) {
	err := a.authenticate(ctx, rec, method)
	end := runtime.EndSignIn(ctx.Err(), err)
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: browser sign-in:", err)
		end.Output = agentMessage(err)
	}
	a.setupChecks.work.SignInEnded(agentOf(rec).ID(), end.Failure())
	if err == nil {
		a.mu.Lock()
		for p := range a.live {
			if p.route == routeDirect {
				p.mu.Lock()
				p.oldAccount = true
				p.mu.Unlock()
			}
		}
		a.mu.Unlock()
		a.loginWorks(agentOf(rec).ID())
	}
	a.setupChecks.changed()
}

func (a *app) authenticate(ctx context.Context, rec record, method string) error {
	if a.routeOf(ctx, rec) == routeDirect {
		// The process of the session can be gone, so the sign-in belongs to none.
		show := signInShow(a.session(rec.ID), openInBrowser)
		err := a.codexService.Use(ctx, func(ctx context.Context, c harness.Conn) error {
			return signInOn(ctx, c, rec.Agent, signInMethod(goruntime.GOOS, agentOf(rec).Auth(), method), show)
		})
		if err == nil {
			go codexModelsPart(a).fill(a.host.Own("list the models of Codex"))
		}
		return err
	}
	p, err := a.ensureProc(ctx, rec)
	if err != nil {
		return err
	}
	defer a.attachEnded(p)
	return signInOn(ctx, p.conn, rec.Agent, method, func(step harness.SignInStep) error { return openInBrowser(step.URL) })
}

func signInOn(ctx context.Context, c harness.Conn, agentID, method string, show func(harness.SignInStep) error) error {
	in, ok := c.(harness.SignIner)
	if !ok {
		return fmt.Errorf("%s has no sign-in in the browser", agentLabel(agentID))
	}
	return in.SignIn(ctx, method, show)
}

// signInMethod picks the way that works on a computer with no screen.
func signInMethod(system string, auth agent.Auth, method string) string {
	if system == "linux" && auth.NoBrowser != "" {
		return auth.NoBrowser
	}
	return method
}

// signInShow gives the user the page of a sign-in: in the browser, or in the session with the code to type there.
func signInShow(s *session, open func(link string) error) func(harness.SignInStep) error {
	return func(step harness.SignInStep) error {
		if step.Code == "" {
			return open(step.URL)
		}
		if s == nil {
			return errNoSignIn
		}
		s.notice("Sign in with the code "+step.Code, "Open "+step.URL+" on any device and type the code there. The session goes on when you are done.")
		return nil
	}
}

func (a *app) kickAll() {
	a.uiMu.Lock()
	workspaces := slices.Collect(maps.Keys(a.ui))
	a.uiMu.Unlock()
	for _, id := range workspaces {
		a.kick(id)
	}
}

func (a *app) signIn(ctx context.Context, workspaceID string, s *session, st *sessionUI) error {
	rec := s.snapshot()
	a.uiMu.Lock()
	cmd, ok := a.auth[rec.ID]
	running := st.signIn
	a.uiMu.Unlock()
	if !ok && rec.SignIn != "" {
		cmd, ok = authCommand{method: rec.SignIn}, true
	}
	if !ok {
		return errNoSignIn
	}
	if cmd.method != "" {
		return a.browserSignIn(rec, cmd.method)
	}
	if running != "" {
		return nil
	}
	pty, err := a.host.CreateSession(ctx, pluginsdk.SessionRequest{
		WorkspaceID: workspaceID,
		Title:       signInTitle + agentLabel(rec.Agent),
		Command:     cmd.argv,
		Cwd:         rec.Worktree,
		Env:         cmd.env,
		UnsetEnv:    agentOf(rec).Auth().Unset,
	})
	if err != nil {
		return err
	}
	a.uiMu.Lock()
	st.signIn = pty.ID
	a.signIns[pty.ID] = rec.ID
	a.uiMu.Unlock()
	return nil
}

func (a *app) signInExited(ctx context.Context, ev pluginsdk.Event) {
	var p ptyEvent
	if json.Unmarshal(ev.Payload, &p) != nil || p.Owner != a.host.PluginID() {
		return
	}
	a.uiMu.Lock()
	sid, ok := a.signIns[p.ID]
	delete(a.signIns, p.ID)
	if ok {
		delete(a.auth, sid)
		a.agentsChanged()
		for _, ws := range a.ui {
			if st := ws.sessions[sid]; st != nil && st.signIn == p.ID {
				st.signIn = ""
			}
		}
	}
	a.uiMu.Unlock()
	if !ok {
		return
	}
	a.removeTerminal(ctx, p.ID, false)
	a.setupChecks.login.Reset()
	a.setupChecks.recheckSetup()
	if s := a.session(sid); s != nil {
		a.resume(s)
	}
}

func (a *app) cancelSignIn(ctx context.Context, workspaceID, sid string) {
	a.uiMu.Lock()
	if p := a.ui[workspaceID]; p != nil {
		if st := p.sessions[sid]; st != nil {
			st.signIn = ""
		}
	}
	delete(a.auth, sid)
	a.agentsChanged()
	var ptys []string
	for pty, owner := range a.signIns {
		if owner == sid {
			ptys = append(ptys, pty)
			delete(a.signIns, pty)
		}
	}
	a.uiMu.Unlock()
	for _, pty := range ptys {
		a.removeTerminal(ctx, pty, true)
	}
}

func (a *app) removeLeftoverTerminals(ctx context.Context, workspaces []pluginsdk.Workspace) {
	for _, p := range workspaces {
		sessions, err := a.host.ListSessions(ctx, p.ID, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, "agents: list sign-in terminals:", err)
			continue
		}
		for _, s := range sessions {
			a.removeTerminal(ctx, s.ID, s.State == "running")
		}
	}
}

func (a *app) removeTerminal(ctx context.Context, id string, running bool) {
	if running {
		if err := a.host.KillSession(ctx, id); err != nil {
			fmt.Fprintln(os.Stderr, "agents: kill sign-in terminal:", err)
		}
	}
	if err := a.host.RemoveSession(ctx, id); err != nil {
		fmt.Fprintln(os.Stderr, "agents: remove sign-in terminal:", err)
	}
}
