package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/acp"
)

const (
	signInTitle          = "Sign in to "
	signedOutStart       = "Failed to authenticate. API Error: 401"
	browserSignInNote    = "Finish signing in to %s in your browser; the session retries when you are done."
	browserSignInTimeout = 10 * time.Minute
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
	rpcErr, ok := errors.AsType[*acp.Error](err)
	return ok && rpcErr.Code == acp.CodeAuthRequired
}

func agentMessage(err error) string {
	if rpcErr, ok := errors.AsType[*acp.Error](err); ok && rpcErr.Message != "" {
		return rpcErr.Message
	}
	return err.Error()
}

func needsSignIn(err error) bool {
	f, ok := classifyFailure(err)
	return isAuthRequired(err) || ok && f.kind == failureAuth
}

func signedOutText(kind string, payload json.RawMessage) string {
	var chunk acp.ContentChunk
	if kind != acp.UpdateAgentMessageChunk || json.Unmarshal(payload, &chunk) != nil || chunk.Content.Type != "text" {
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
	s.rec.AuthWait = s.rec.Night == ""
	ended := s.turnLocked()
	s.mu.Unlock()
	s.turned(ended)
	s.changed(changeStatus, true)
	a.notifyEnd(s, ended)
	return true
}

func (a *app) continueSignedIn(agentID string) map[string]bool {
	resumed := map[string]bool{}
	for _, s := range a.allSessions() {
		s.mu.Lock()
		wait := s.rec.AuthWait && !s.running && (agentID == "" || s.rec.Agent == agentID)
		due := wait && s.rec.Status == statusError && !s.rec.closed() && !s.deleted
		if wait {
			s.rec.AuthWait = false
		}
		id := s.rec.ID
		s.mu.Unlock()
		if !wait {
			continue
		}
		s.changed(changeStatus, true)
		if !due {
			continue
		}
		a.uiMu.Lock()
		delete(a.auth, id)
		a.agentsChanged()
		a.uiMu.Unlock()
		a.resume(s)
		resumed[id] = true
	}
	return resumed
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
	if want.Terminal || want.MethodID == "" || !slices.ContainsFunc(p.auth, func(m acp.AuthMethod) bool { return m.ID == want.MethodID }) {
		return authCommand{}, false
	}
	return authCommand{method: want.MethodID, label: want.Label}, true
}

func (a *app) signInLabelLocked(rec record) string {
	if cmd, ok := a.auth[rec.ID]; ok && cmd.method != "" {
		return cmd.label
	}
	if rec.SignIn != "" {
		return agentOf(rec).Auth().Label
	}
	return ""
}

func (a *app) browserSignIn(workspaceID string, rec record, method string) error {
	a.uiMu.Lock()
	if a.browserAuth[rec.Agent] != nil {
		a.uiMu.Unlock()
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), browserSignInTimeout)
	a.browserAuth[rec.Agent] = cancel
	delete(a.signInFailed, rec.Agent)
	a.agentsChanged()
	a.uiMu.Unlock()
	a.kickAll()
	go a.runBrowserSignIn(ctx, cancel, rec, method)
	return nil
}

func (a *app) runBrowserSignIn(ctx context.Context, cancel context.CancelFunc, rec record, method string) {
	err := a.authenticate(ctx, rec, method)
	canceled := errors.Is(ctx.Err(), context.Canceled)
	cancel()
	a.uiMu.Lock()
	delete(a.browserAuth, rec.Agent)
	if err != nil && !canceled {
		a.signInFailed[rec.Agent] = agentMessage(err)
	}
	a.agentsChanged()
	a.uiMu.Unlock()
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: browser sign-in:", err)
		a.kickAll()
		return
	}
	resumed := a.continueSignedIn(rec.Agent)
	for _, s := range a.allSessions() {
		r := s.snapshot()
		if r.Agent != rec.Agent || resumed[r.ID] {
			continue
		}
		a.uiMu.Lock()
		_, waits := a.auth[r.ID]
		delete(a.auth, r.ID)
		a.agentsChanged()
		a.uiMu.Unlock()
		if waits || r.SignIn != "" {
			a.resume(s)
		}
	}
	a.kickAll()
}

func (a *app) authenticate(ctx context.Context, rec record, method string) error {
	p, err := a.ensureProc(ctx, rec)
	if err != nil {
		return err
	}
	defer a.attachEnded(p)
	return p.conn.Call(acp.WithCancelRequest(ctx), acp.MethodAuthenticate, acp.AuthenticateRequest{MethodID: method}, nil)
}

func (a *app) cancelBrowserSignIn(agentID string) {
	a.uiMu.Lock()
	cancel := a.browserAuth[agentID]
	a.uiMu.Unlock()
	if cancel != nil {
		cancel()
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
		return a.browserSignIn(workspaceID, rec, cmd.method)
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
	a.setupChecks.recheckSetup()
	resumed := a.continueSignedIn("")
	if s := a.session(sid); s != nil && !resumed[sid] {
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

func (a *app) signedIn(agentID string) {
	a.uiMu.Lock()
	_, failed := a.signInFailed[agentID]
	delete(a.signInFailed, agentID)
	a.uiMu.Unlock()
	if failed {
		a.agentsChanged()
		a.kickAll()
	}
}
