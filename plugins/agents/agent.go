package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/procgroups"
)

const (
	stdinGrace    = 3 * time.Second
	termGrace     = 2 * time.Second
	drainWait     = time.Second
	stderrCap     = 64 << 10
	stderrTailCap = 4 << 10
	maxOrphans    = 1000
	maxWithdrawn  = 256
)

var (
	errAgentExited = errors.New("agent exited")
)

type launch struct {
	connect    harness.Connect
	argv       []string
	env        []string
	mcp        []harness.McpServer
	registered bool
	onQuota    func([]harness.Quota)
}

type agentProc struct {
	agent      string
	route      string
	root       string
	cmd        *exec.Cmd
	pgid       int
	stdin      *os.File
	conn       harness.Conn
	stderr     ring
	caps       harness.Caps
	auth       []harness.AuthMethod
	launch     launch
	mcp        []harness.McpServer
	sessionEnv map[string]string
	onExit     func(p *agentProc, reason string)
	onUsage    func(agentSession, session string, update json.RawMessage)
	onHosts    func(p *agentProc)

	hostMu   sync.Mutex
	mu       sync.Mutex
	sessions map[string]*session
	children map[string]*session
	orphans  map[string][]json.RawMessage
	// oldAccount says that the user signed in after the process read its account. The next turn takes a new process.
	oldAccount bool

	attaching int

	quiet      atomic.Bool
	stopOnce   sync.Once
	settleOnce sync.Once
	gone       chan struct{}
	exited     chan struct{}
	settled    chan struct{}

	elicited  map[string]bool
	withdrawn []string
}

type ring struct {
	mu  sync.Mutex
	buf []byte
}

func startProc(l launch, agent, root string, onExit func(p *agentProc, reason string), onUsage func(agentSession, session string, update json.RawMessage), events harness.Events) (*agentProc, error) {
	if err := procgroups.Check(); err != nil {
		return nil, err
	}
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		closeAll(stdinR, stdinW)
		return nil, err
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		closeAll(stdinR, stdinW, stdoutR, stdoutW)
		return nil, err
	}
	cmd := exec.Command(l.argv[0], l.argv[1:]...)
	cmd.Dir = root
	cmd.Env = l.env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdinR, stdoutW, stderrW
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	release, err := procgroups.Start(cmd)
	if err != nil {
		closeAll(stdinR, stdinW, stdoutR, stdoutW, stderrR, stderrW)
		return nil, fmt.Errorf("start %s: %w", l.argv[0], err)
	}
	closeAll(stdinR, stdoutW, stderrW)
	p := &agentProc{agent: agent, root: root, cmd: cmd, pgid: cmd.Process.Pid, stdin: stdinW, launch: l, mcp: l.mcp, onExit: onExit, onUsage: onUsage, sessions: map[string]*session{}, children: map[string]*session{}, orphans: map[string][]json.RawMessage{}, gone: make(chan struct{}), exited: make(chan struct{}), settled: make(chan struct{})}
	stderrDone := make(chan struct{})
	go func() {
		defer close(stderrDone)
		buf := make([]byte, 32<<10)
		for {
			n, err := stderrR.Read(buf)
			_, _ = p.stderr.Write(buf[:n])
			if err != nil {
				return
			}
		}
	}()
	if events == nil {
		events = p
	}
	p.conn = l.connect(harness.Stream{In: stdinW, Out: stdoutR, BadLine: func(line []byte) {
		fmt.Fprintf(os.Stderr, "agents: %s: skipped non-JSON line: %.200s\n", agent, line)
	}}, events)
	go func() { defer release(); p.wait(stdoutR, stderrR, stderrDone) }()
	return p, nil
}

func (p *agentProc) wait(stdout, stderr *os.File, stderrDone chan struct{}) {
	err := p.cmd.Wait()
	close(p.gone)
	_ = syscall.Kill(-p.pgid, syscall.SIGKILL)
	select {
	case <-stderrDone:
	case <-time.After(drainWait):
	}
	select {
	case <-p.conn.Done():
	case <-time.After(drainWait):
	}
	closeAll(stdout, stderr, p.stdin)
	close(p.exited)
	reason := errAgentExited.Error()
	if err != nil {
		reason += ": " + err.Error()
	}
	if tail := p.stderr.tail(); tail != "" {
		reason += "\n" + tail
	}
	if p.onExit != nil {
		p.onExit(p, reason)
	}
	p.settle()
}

func (p *agentProc) settle() {
	p.settleOnce.Do(func() { close(p.settled) })
}

func (p *agentProc) initialize(ctx context.Context) error {
	info, err := p.conn.Init(ctx)
	p.caps, p.auth = info.Caps, info.Auth
	return err
}

func (p *agentProc) terminalAuth() (authCommand, bool) {
	for _, m := range p.auth {
		if m.Type != harness.AuthTerminal {
			continue
		}
		env := make([]string, 0, len(m.Env))
		unset := agentByID(p.agent).Auth().Unset
		for k, v := range m.Env {
			if !slices.Contains(unset, k) {
				env = append(env, k+"="+v)
			}
		}
		return authCommand{argv: append(slices.Clone(p.launch.argv), m.Args...), env: env, label: m.Name}, true
	}
	return authCommand{}, false
}

func (p *agentProc) Withdrawn(request string) {
	p.noteWithdrawn(request)
	for _, s := range p.attached() {
		if s.withdrawCall != nil && s.withdrawCall(request) || s.cancelRequest(request) {
			p.takeWithdrawn(request)
			return
		}
	}
}

func (p *agentProc) signedOver() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.oldAccount
}

func (p *agentProc) Quota(q []harness.Quota) {
	if p.launch.onQuota != nil && !p.signedOver() {
		p.launch.onQuota(q)
	}
}

func (p *agentProc) Update(thread string, u harness.Update) {
	p.mu.Lock()
	s := p.ownerLocked(thread)
	var deliver []json.RawMessage
	if s != nil {
		deliver = p.adoptLocked(s, u.Record)
	} else {
		queue := p.orphans[thread]
		if len(queue) >= maxOrphans {
			fmt.Fprintf(os.Stderr, "agents: %s: dropped an update for unknown session %.64s\n", p.agent, thread)
			queue = queue[1:]
		}
		p.orphans[thread] = append(queue, u.Record)
	}
	p.mu.Unlock()
	if p.onUsage != nil {
		owner := ""
		if s != nil && bytes.Contains(u.Body, []byte(`"cost"`)) {
			owner = s.snapshot().ID
		}
		p.onUsage(thread, owner, u.Body)
	}
	for _, params := range deliver {
		s.update(params)
	}
}

func (p *agentProc) noteWithdrawn(request string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.withdrawn = append(p.withdrawn, request)
	if over := len(p.withdrawn) - maxWithdrawn; over > 0 {
		p.withdrawn = slices.Delete(p.withdrawn, 0, over)
	}
}

func (p *agentProc) takeWithdrawn(request string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := slices.Index(p.withdrawn, request)
	if i < 0 {
		return false
	}
	p.withdrawn = slices.Delete(p.withdrawn, i, i+1)
	return true
}

func (p *agentProc) mcpFor(rec record) []harness.McpServer {
	if p.launch.registered && !rec.restricted() && !rec.lean() {
		return []harness.McpServer{}
	}
	return p.mcp
}

func withMcpEnv(servers []harness.McpServer, env map[string]string) []harness.McpServer {
	if len(env) == 0 {
		return servers
	}
	out := make([]harness.McpServer, 0, len(servers))
	for _, s := range servers {
		s.Env = slices.DeleteFunc(slices.Clone(s.Env), func(v harness.EnvVariable) bool { _, ok := env[v.Name]; return ok })
		for _, k := range slices.Sorted(maps.Keys(env)) {
			s.Env = append(s.Env, harness.EnvVariable{Name: k, Value: env[k]})
		}
		out = append(out, s)
	}
	return out
}

func (p *agentProc) Permission(ctx context.Context, thread string, req harness.PermissionRequest) harness.PermissionOutcome {
	p.mu.Lock()
	s := p.ownerLocked(thread)
	p.mu.Unlock()
	if s == nil {
		return harness.PermissionOutcome{Outcome: harness.OutcomeCancelled}
	}
	s.mu.RLock()
	stopping := s.stoppingLocked()
	s.mu.RUnlock()
	if stopping {
		return harness.PermissionOutcome{Outcome: harness.OutcomeCancelled}
	}
	params := s.maskRequest(req.Params())
	if err := json.Unmarshal(params, &req); err != nil {
		logError("read a masked permission request", err)
		return harness.PermissionOutcome{Outcome: harness.OutcomeCancelled}
	}
	if out, refused := s.refuseDiscussed(req); refused {
		return out
	}
	if s.holdCall != nil {
		if out, held := s.holdCall(ctx, p, req.ID, req); held {
			return out
		}
	}
	if s.snapshot().quiet() {
		return quietAnswer(s.discussCallOf(req), req.Options)
	}
	if rec := s.snapshot(); rec.Night != "" || purposeOf(rec) == agent.PurposeVoice {
		s.noteRefused()
		return nightOutcome(req.Options)
	}
	if out, allowed := s.allowDiscussed(req.ID, req); allowed {
		return out
	}
	return s.requestPermission(ctx, p, req.ID, params)
}

func (p *agentProc) register(agentSessionID string, s *session) bool {
	ok := p.registerSession(agentSessionID, s)
	if ok {
		p.hostsChanged()
	}
	return ok
}

func (p *agentProc) unregister(agentSessionID string) int {
	n := p.unregisterSession(agentSessionID)
	p.hostsChanged()
	return n
}

func (p *agentProc) hostsChanged() {
	if p.onHosts != nil {
		p.onHosts(p)
	}
}

func (p *agentProc) hostedIDs() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, 0, len(p.sessions))
	for _, s := range p.sessions {
		s.mu.Lock()
		out = append(out, s.rec.ID)
		s.mu.Unlock()
	}
	slices.Sort(out)
	return out
}

func (p *agentProc) registerSession(agentSessionID string, s *session) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	pending := p.orphans[agentSessionID]
	delete(p.orphans, agentSessionID)
	s.mu.Lock()
	gone := s.deleted || s.rec.closed()
	if !gone {
		s.proc = p
		s.attached = time.Now()
		s.rec.AgentSessionID = agentSessionID
		s.rec.Route = p.route
		s.rec.Suspended = false
		s.rec.SignIn = ""
	}
	s.mu.Unlock()
	if gone {
		return false
	}
	p.sessions[agentSessionID] = s
	for _, params := range pending {
		for _, adopted := range p.adoptLocked(s, params) {
			s.update(adopted)
		}
	}
	return true
}

func (p *agentProc) unregisterSession(agentSessionID string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s := p.sessions[agentSessionID]; s != nil {
		maps.DeleteFunc(p.children, func(_ string, owner *session) bool { return owner == s })
	}
	delete(p.sessions, agentSessionID)
	return len(p.sessions)
}

func (p *agentProc) ownerLocked(agentSessionID string) *session {
	if s, ok := p.sessions[agentSessionID]; ok {
		return s
	}
	return p.children[agentSessionID]
}

func (p *agentProc) adoptLocked(s *session, params json.RawMessage) []json.RawMessage {
	out := []json.RawMessage{params}
	child := subagentOf(params)
	if child == "" || p.sessions[child] != nil {
		return out
	}
	p.children[child] = s
	pending := p.orphans[child]
	delete(p.orphans, child)
	for _, queued := range pending {
		out = append(out, p.adoptLocked(s, queued)...)
	}
	return out
}

func (p *agentProc) attached() []*session {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]*session, 0, len(p.sessions))
	for _, s := range p.sessions {
		out = append(out, s)
	}
	return out
}

func (p *agentProc) alive() bool {
	select {
	case <-p.gone:
		return false
	default:
		return true
	}
}

func (p *agentProc) shutdown() {
	p.quiet.Store(true)
	p.stop()
}

func (p *agentProc) stop() {
	p.stopOnce.Do(func() {
		p.stdin.Close()
		if p.waitExit(stdinGrace) {
			return
		}
		_ = syscall.Kill(-p.pgid, syscall.SIGTERM)
		if p.waitExit(termGrace) {
			return
		}
		_ = syscall.Kill(-p.pgid, syscall.SIGKILL)
	})
	<-p.exited
}

func (p *agentProc) waitExit(d time.Duration) bool {
	select {
	case <-p.exited:
		return true
	case <-time.After(d):
		return false
	}
}

func (r *ring) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf = append(r.buf, p...)
	if over := len(r.buf) - stderrCap; over > 0 {
		r.buf = append(r.buf[:0], r.buf[over:]...)
	}
	return len(p), nil
}

func (r *ring) tail() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	b := r.buf
	if len(b) > stderrTailCap {
		b = b[len(b)-stderrTailCap:]
	}
	return strings.TrimSpace(strings.ToValidUTF8(string(b), ""))
}

func subagentOf(params json.RawMessage) string {
	if !bytes.Contains(params, []byte(harness.UpdateSubagent)) {
		return ""
	}
	var n struct {
		Update struct {
			harness.UpdateHeader
			harness.SubagentUpdate
		} `json:"update"`
	}
	if json.Unmarshal(params, &n) != nil || n.Update.SessionUpdate != harness.UpdateSubagent {
		return ""
	}
	return n.Update.SessionID
}

func closeAll(files ...*os.File) {
	for _, f := range files {
		f.Close()
	}
}
