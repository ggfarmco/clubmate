package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/secretsapi"
)

const (
	callerKey     = "caller-key"
	testRunPrefix = "test-run/"
	tokenPrefix   = "cst_"
	keyBytes      = 32
	liveWait      = 3 * time.Second

	viaAgents    = "agents"
	viaTerminals = "terminals"
	viaGit       = "git"

	topicTerminals = cmdid.TerminalsInstances
	topicGitReady  = "git.ready"
)

var (
	errPluginOnly    = errors.New("only Clubmate's own plugins may run this command")
	errNoCaller      = errors.New("no Clubmate caller: run this inside a Clubmate agent session or terminal")
	errCallerGone    = errors.New("the session or terminal of this caller is closed")
	errCallerUnknown = errors.New("Clubmate could not check the caller, try again")
	errCallerID      = errors.New("kind and id are required")

	tokenVias = map[string][]string{
		secretsapi.CallerSession:  {viaAgents, viaTerminals},
		secretsapi.CallerTerminal: {viaTerminals},
		secretsapi.CallerTest:     {viaGit},
	}
)

type caller struct {
	Kind       string
	ID         string
	Session    string
	Workspace  string
	Unattended bool
}

type tokenBody struct {
	Kind      string `json:"k"`
	ID        string `json:"i"`
	Session   string `json:"s,omitempty"`
	Workspace string `json:"w"`

	Unattended bool `json:"u,omitempty"`
}

type testRun struct {
	Session   string    `json:"session,omitempty"`
	Workspace string    `json:"workspace"`
	At        time.Time `json:"at"`
}

type liveCallers struct {
	sessions  map[string]map[string]bool
	terminals map[string]map[string]bool
	tests     map[string]testRun
	closed    map[string]int
	closes    int
	screens   map[string]int
}

type terminalRow struct {
	Caller string `json:"caller"`
	Exited bool   `json:"exited"`
}

type terminalsEvent struct {
	Workspace string        `json:"workspace"`
	Instances []terminalRow `json:"instances"`
}

type testRunsReply struct {
	Runs []string `json:"runs"`
}

func newLiveCallers() liveCallers {
	return liveCallers{sessions: map[string]map[string]bool{}, terminals: map[string]map[string]bool{}, tests: map[string]testRun{}, closed: map[string]int{}, screens: map[string]int{}}
}

func (c caller) user() bool { return c.Session == "" && !c.Unattended }

func cliOnly(cmd pluginsdk.CommandRun) error {
	if cmd.Via != "" && cmd.Via != pluginsdk.ViaCore {
		return errPluginOnly
	}
	return nil
}

func pluginOnly(cmd pluginsdk.CommandRun, vias ...string) error {
	if cmd.Agent || cmd.Caller != "" || !slices.Contains(vias, cmd.Via) || cmd.Via == "" {
		return errPluginOnly
	}
	return nil
}

func (p *plugin) tokenCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var in secretsapi.TokenArgs
	if err := decode(cmd.Args, &in); err != nil {
		return nil, err
	}
	if err := pluginOnly(cmd, tokenVias[in.Kind]...); err != nil {
		return nil, err
	}
	if in.ID == "" || in.Kind == secretsapi.CallerSession && in.ID != in.Session {
		return nil, errCallerID
	}
	if in.Kind == secretsapi.CallerTest {
		run := testRun{Session: in.Session, Workspace: cmd.WorkspaceID, At: p.now()}
		if err := p.h.StorageSet(ctx, testRunPrefix+in.ID, run); err != nil {
			return nil, fmt.Errorf("store the test run: %w", err)
		}
		p.mu.Lock()
		p.live.tests[in.ID] = run
		p.mu.Unlock()
	}
	token, err := p.sign(caller{Kind: in.Kind, ID: in.ID, Session: in.Session, Workspace: cmd.WorkspaceID, Unattended: in.Unattended})
	if err != nil {
		return nil, err
	}
	return secretsapi.Token{Token: token, URL: p.proxy.url}, nil
}

func (p *plugin) endCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if err := pluginOnly(cmd, viaGit); err != nil {
		return nil, err
	}
	var in secretsapi.EndArgs
	if err := decode(cmd.Args, &in); err != nil {
		return nil, err
	}
	return nil, p.endTest(ctx, in.ID)
}

func (p *plugin) sign(c caller) (string, error) {
	raw, err := json.Marshal(tokenBody(c))
	if err != nil {
		return "", err
	}
	return tokenPrefix + base64.RawURLEncoding.EncodeToString(raw) + "." + base64.RawURLEncoding.EncodeToString(p.mac(raw)), nil
}

func (p *plugin) mac(raw []byte) []byte {
	h := hmac.New(sha256.New, p.key)
	h.Write(raw)
	return h.Sum(nil)
}

func (p *plugin) resolve(ctx context.Context, token string) (caller, error) {
	rest, ok := strings.CutPrefix(token, tokenPrefix)
	body, sum, dot := strings.Cut(rest, ".")
	if !ok || !dot {
		return caller{}, errNoCaller
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return caller{}, errNoCaller
	}
	mac, err := base64.RawURLEncoding.DecodeString(sum)
	if err != nil || !hmac.Equal(mac, p.mac(raw)) {
		return caller{}, errNoCaller
	}
	var b tokenBody
	if json.Unmarshal(raw, &b) != nil {
		return caller{}, errNoCaller
	}
	c := caller(b)
	return c, p.checkLive(ctx, c)
}

func (p *plugin) checkLive(ctx context.Context, c caller) error {
	if p.isLive(c) {
		return nil
	}
	if c.Kind == secretsapi.CallerTest {
		return errCallerGone
	}
	ctx, cancel := context.WithTimeout(ctx, liveWait)
	defer cancel()
	read := p.readSessions
	if c.Kind == secretsapi.CallerTerminal {
		read = p.readTerminals
	}
	if err := read(ctx, c.Workspace); err != nil {
		logError("check a caller", err)
		return errCallerUnknown
	}
	if !p.isLive(c) {
		return errCallerGone
	}
	return nil
}

func (p *plugin) isLive(c caller) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch c.Kind {
	case secretsapi.CallerSession:
		return p.live.sessions[c.Workspace][c.ID]
	case secretsapi.CallerTerminal:
		return p.live.terminals[c.Workspace][c.ID]
	case secretsapi.CallerTest:
		_, ok := p.live.tests[c.ID]
		return ok
	}
	return false
}

func (p *plugin) loadCallers(ctx context.Context) error {
	found, err := p.h.StorageGet(ctx, callerKey, &p.key)
	if err != nil {
		return fmt.Errorf("read the caller key: %w", err)
	}
	if !found || len(p.key) != keyBytes {
		p.key = make([]byte, keyBytes)
		if _, err := rand.Read(p.key); err != nil {
			return err
		}
		if err := p.h.StorageSet(ctx, callerKey, p.key); err != nil {
			return fmt.Errorf("store the caller key: %w", err)
		}
	}
	keys, err := p.h.StorageList(ctx, testRunPrefix)
	if err != nil {
		return fmt.Errorf("list the test runs: %w", err)
	}
	for _, key := range keys {
		var run testRun
		if _, err := p.h.StorageGet(ctx, key, &run); err != nil {
			return fmt.Errorf("read %s: %w", key, err)
		}
		p.live.tests[strings.TrimPrefix(key, testRunPrefix)] = run
	}
	return nil
}

func (p *plugin) refreshCallers(ctx context.Context, reads ...func(context.Context, string) error) {
	list, err := p.h.ListWorkspaces(ctx)
	if err != nil {
		logError("list the workspaces", err)
		return
	}
	for _, w := range list {
		for _, read := range reads {
			rctx, cancel := context.WithTimeout(ctx, liveWait)
			logError("read the callers of "+w.ID, read(rctx, w.ID))
			cancel()
		}
	}
}

func (p *plugin) readSessions(ctx context.Context, workspace string) error {
	p.mu.Lock()
	before := p.live.closes
	p.mu.Unlock()
	var list []agentsapi.Session
	if err := p.h.RunCommand(ctx, cmdid.AgentsSessions, workspace, map[string]bool{"skipClosed": true}, &list); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	open := make(map[string]bool, len(list))
	for _, s := range list {
		if !s.Closed() && p.live.closed[s.ID] <= before {
			open[s.ID] = true
		}
	}
	p.live.sessions[workspace] = open
	return nil
}

func (p *plugin) readTerminals(ctx context.Context, workspace string) error {
	for {
		p.mu.Lock()
		before := p.live.screens[workspace]
		p.mu.Unlock()
		var list []terminalRow
		if err := p.h.RunCommand(ctx, cmdid.TerminalsInstances, workspace, struct{}{}, &list); err != nil {
			return err
		}
		if p.setTerminals(workspace, list, before) {
			return nil
		}
	}
}

func (p *plugin) terminalsChanged(ev terminalsEvent) {
	p.mu.Lock()
	p.live.screens[ev.Workspace]++
	seen := p.live.screens[ev.Workspace]
	p.mu.Unlock()
	p.setTerminals(ev.Workspace, ev.Instances, seen)
}

func (p *plugin) setTerminals(workspace string, list []terminalRow, seen int) bool {
	open := make(map[string]bool, len(list))
	for _, t := range list {
		if t.Caller != "" && !t.Exited {
			open[t.Caller] = true
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.live.screens[workspace] != seen {
		return false
	}
	p.live.terminals[workspace] = open
	return true
}

func (p *plugin) sessionChanged(ch agentsapi.Changed) (ended bool) {
	if ch.Session == "" {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case ch.Kind == agentsapi.ChangeDeleted, ch.Kind == agentsapi.ChangeStatus && ch.Status == agentsapi.StatusClosed:
		delete(p.live.sessions[ch.Workspace], ch.Session)
		p.live.closes++
		p.live.closed[ch.Session] = p.live.closes
		return true
	case ch.Kind == agentsapi.ChangeCreated, ch.Kind == agentsapi.ChangeStatus && ch.Status != "":
		if p.live.sessions[ch.Workspace] == nil {
			p.live.sessions[ch.Workspace] = map[string]bool{}
		}
		p.live.sessions[ch.Workspace][ch.Session] = true
		delete(p.live.closed, ch.Session)
	}
	return false
}

func (p *plugin) endTest(ctx context.Context, id string) error {
	p.mu.Lock()
	delete(p.live.tests, id)
	p.mu.Unlock()
	return p.h.StorageDelete(ctx, testRunPrefix+id)
}

func (p *plugin) dropEndedTests(ctx context.Context) {
	p.mu.Lock()
	known := make([]string, 0, len(p.live.tests))
	for id := range p.live.tests {
		known = append(known, id)
	}
	p.mu.Unlock()
	if len(known) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, liveWait)
	defer cancel()
	var reply testRunsReply
	if err := p.h.RunCommand(ctx, cmdid.GitTestRuns, "", struct{}{}, &reply); err != nil {
		logError("read the open test runs", err)
		return
	}
	for _, id := range known {
		if !slices.Contains(reply.Runs, id) {
			logError("end test run "+id, p.endTest(ctx, id))
		}
	}
}
