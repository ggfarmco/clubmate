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

	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/agent"
)

const (
	stdinGrace    = 3 * time.Second
	termGrace     = 2 * time.Second
	drainWait     = time.Second
	stderrCap     = 64 << 10
	stderrTailCap = 4 << 10
	clientName    = "clubmate"
	clientVersion = "0.1.0"
	maxOrphans    = 1000
	maxWithdrawn  = 256
)

var (
	errAgentExited = errors.New("agent exited")
)

type launch struct {
	argv       []string
	env        []string
	mcp        []acp.McpServer
	registered bool
	release    func()
}

type agentProc struct {
	agent      string
	root       string
	cmd        *exec.Cmd
	pgid       int
	stdin      *os.File
	conn       *acp.Conn
	stderr     ring
	caps       acp.AgentCapabilities
	steering   bool
	auth       []acp.AuthMethod
	launch     launch
	mcp        []acp.McpServer
	sessionEnv map[string]string
	onExit     func(p *agentProc, reason string)
	onUsage    func(agentSession, session string, update json.RawMessage)
	onHosts    func(p *agentProc)

	hostMu   sync.Mutex
	mu       sync.Mutex
	sessions map[string]*session
	children map[string]*session
	orphans  map[string][]json.RawMessage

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

func startProc(l launch, agent, root string, onExit func(p *agentProc, reason string), onUsage func(agentSession, session string, update json.RawMessage)) (*agentProc, error) {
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
	if err := cmd.Start(); err != nil {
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
	p.conn = acp.NewConn(stdoutR, stdinW, p, func(line []byte) {
		fmt.Fprintf(os.Stderr, "agents: %s: skipped non-JSON line: %.200s\n", agent, line)
	})
	p.conn.Start()
	go p.wait(stdoutR, stderrR, stderrDone)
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
	req := acp.InitializeRequest{
		ProtocolVersion:    acp.ProtocolVersion,
		ClientCapabilities: acp.ClientCapabilities{Session: acp.ClientSessionCapabilities{Notices: &acp.Capability{}, Compaction: &acp.Capability{}, ConfigOptions: &acp.ConfigOptionsCapabilities{Boolean: &acp.Capability{}}, Cursors: &acp.Capability{}, Rewind: &acp.Capability{}}, Auth: &acp.AuthCapabilities{Terminal: true}, Subagents: &acp.Capability{}},
		ClientInfo:         &acp.Implementation{Name: clientName, Version: clientVersion},
	}
	req.ClientCapabilities.Elicitation = &acp.ElicitationCapabilities{Form: &acp.Capability{}, URL: &acp.Capability{}}
	var res acp.InitializeResponse
	if err := p.conn.Call(ctx, acp.MethodInitialize, req, &res); err != nil {
		return fmt.Errorf("initialize: %w", err)
	}
	if res.ProtocolVersion != acp.ProtocolVersion {
		return fmt.Errorf("initialize: unsupported ACP protocol version %d", res.ProtocolVersion)
	}
	p.caps = res.AgentCapabilities
	p.steering = res.Meta != nil && res.Meta.Steering.Supported
	for _, raw := range res.AuthMethods {
		var m acp.AuthMethod
		if json.Unmarshal(raw, &m) == nil && m.ID != "" {
			p.auth = append(p.auth, m)
		}
	}
	return nil
}

func (p *agentProc) terminalAuth() (authCommand, bool) {
	for _, m := range p.auth {
		if m.Type != acp.AuthTerminal {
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

func (p *agentProc) Notify(method string, params json.RawMessage) {
	if method == acp.MethodCancelRequest {
		var n acp.CancelRequestNotification
		if json.Unmarshal(params, &n) == nil {
			request := acp.RequestKey(n.RequestID)
			p.noteWithdrawn(request)
			for _, s := range p.attached() {
				if s.withdrawCall != nil && s.withdrawCall(request) || s.cancelRequest(request) {
					p.takeWithdrawn(request)
					return
				}
			}
		}
		return
	}
	if method == acp.MethodElicitationComplete {
		p.completeElicitation(params)
		return
	}
	if handled, _ := p.ownTurn(method, params); handled || method != acp.MethodSessionUpdate {
		return
	}
	var n acp.SessionNotification
	if json.Unmarshal(params, &n) != nil {
		return
	}
	p.mu.Lock()
	s := p.ownerLocked(n.SessionID)
	var deliver []json.RawMessage
	if s != nil {
		deliver = p.adoptLocked(s, params)
	} else {
		queue := p.orphans[n.SessionID]
		if len(queue) >= maxOrphans {
			fmt.Fprintf(os.Stderr, "agents: %s: dropped an update for unknown session %.64s\n", p.agent, n.SessionID)
			queue = queue[1:]
		}
		p.orphans[n.SessionID] = append(queue, params)
	}
	p.mu.Unlock()
	if p.onUsage != nil {
		owner := ""
		if s != nil && bytes.Contains(n.Update, []byte(`"cost"`)) {
			owner = s.snapshot().ID
		}
		p.onUsage(n.SessionID, owner, n.Update)
	}
	for _, params := range deliver {
		s.update(params)
	}
}

func (p *agentProc) ownTurn(method string, params json.RawMessage) (handled, accepted bool) {
	ag, ok := agentByID(p.agent).(agent.OwnTurns)
	if !ok {
		return false, false
	}
	start, end := ag.OwnTurns()
	if method != start && method != end {
		return false, false
	}
	var req acp.SessionRequest
	if json.Unmarshal(params, &req) != nil {
		return true, false
	}
	p.mu.Lock()
	s := p.sessions[req.SessionID]
	p.mu.Unlock()
	if s == nil {
		return true, false
	}
	return true, s.ownTurn(method == start)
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

func (p *agentProc) mcpFor(rec record) []acp.McpServer {
	if p.launch.registered && !rec.restricted() && !rec.lean() {
		return []acp.McpServer{}
	}
	return p.mcp
}

func withMcpEnv(servers []acp.McpServer, env map[string]string) []acp.McpServer {
	if len(env) == 0 {
		return servers
	}
	out := make([]acp.McpServer, 0, len(servers))
	for _, s := range servers {
		s.Env = slices.DeleteFunc(slices.Clone(s.Env), func(v acp.EnvVariable) bool { _, ok := env[v.Name]; return ok })
		for _, k := range slices.Sorted(maps.Keys(env)) {
			s.Env = append(s.Env, acp.EnvVariable{Name: k, Value: env[k]})
		}
		out = append(out, s)
	}
	return out
}

func (p *agentProc) Request(ctx context.Context, id, method string, params json.RawMessage) (any, error) {
	if method == acp.MethodElicitationCreate {
		return p.elicit(ctx, id, params), nil
	}
	if handled, accepted := p.ownTurn(method, params); handled {
		return map[string]bool{"accepted": accepted}, nil
	}
	if method != acp.MethodRequestPermission {
		return nil, acp.MethodNotFound(method)
	}
	var req acp.RequestPermissionRequest
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, &acp.Error{Code: -32602, Message: err.Error()}
	}
	p.mu.Lock()
	s := p.ownerLocked(req.SessionID)
	p.mu.Unlock()
	if s == nil {
		return acp.RequestPermissionResponse{Outcome: acp.PermissionOutcome{Outcome: acp.OutcomeCancelled}}, nil
	}
	params = s.maskRequest(params)
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, &acp.Error{Code: -32602, Message: err.Error()}
	}
	if out, refused := s.refuseDiscussed(req); refused {
		return acp.RequestPermissionResponse{Outcome: out}, nil
	}
	if s.holdCall != nil {
		if out, held := s.holdCall(ctx, p, id, req); held {
			return acp.RequestPermissionResponse{Outcome: out}, nil
		}
	}
	if s.snapshot().Night != "" {
		s.noteRefused()
		return acp.RequestPermissionResponse{Outcome: nightOutcome(req.Options)}, nil
	}
	if out, allowed := s.allowDiscussed(id, req); allowed {
		return acp.RequestPermissionResponse{Outcome: out}, nil
	}
	return acp.RequestPermissionResponse{Outcome: s.requestPermission(ctx, p, id, params)}, nil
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
	if !bytes.Contains(params, []byte(acp.UpdateSubagent)) {
		return ""
	}
	var n struct {
		Update struct {
			acp.UpdateHeader
			acp.SubagentUpdate
		} `json:"update"`
	}
	if json.Unmarshal(params, &n) != nil || n.Update.SessionUpdate != acp.UpdateSubagent {
		return ""
	}
	return n.Update.SessionID
}

func closeAll(files ...*os.File) {
	for _, f := range files {
		f.Close()
	}
}

func (l launch) done() {
	if l.release != nil {
		l.release()
	}
}
