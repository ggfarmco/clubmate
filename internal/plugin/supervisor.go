package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/buildinfo"
	"clubmate/internal/bus"
	"clubmate/internal/paths"
	"clubmate/internal/rpc"
	"clubmate/internal/sessionhost"
	"clubmate/pkg/contract"
	"clubmate/pkg/lists"
)

const (
	StateStarting = "starting"
	StateRunning  = "running"
	StateBackoff  = "backoff"
	StateFailed   = "failed"
	StateStopped  = "stopped"
	StateDisabled = "disabled"

	defaultBackoffBase = time.Second
	defaultCrashLimit  = 5
	defaultCrashWindow = time.Minute

	initializeTimeout      = 5 * time.Second
	shutdownRequestTimeout = 2 * time.Second
	termAfter              = 2 * time.Second
	killAfter              = 5 * time.Second
	crashKillGrace         = 500 * time.Millisecond
	groupKillFor           = time.Second
	groupKillPoll          = 10 * time.Millisecond
	defaultPingEvery       = 15 * time.Second
	defaultPingTimeout     = 5 * time.Second
	defaultPingMisses      = 3
	stuckStrikes           = 3
	defaultStuckSilence    = time.Minute

	pluginIDEnv   = "CLUBMATE_PLUGIN_ID"
	runtimeDirEnv = "CLUBMATE_PLUGIN_RUNTIME_DIR"
	stateDirEnv   = "CLUBMATE_PLUGIN_STATE_DIR"
	flavorEnv     = "CLUBMATE_FLAVOR"
	resourcesEnv  = "CLUBMATE_RESOURCES"

	ChangedTopic = contract.TopicPluginChanged
	eventSource  = "core"
)

var (
	errExited     = errors.New("plugin exited")
	errConnClosed = errors.New("plugin connection closed")
	errRestart    = errors.New("plugin restart requested")
	errNotStarted = errors.New("plugin supervisor not running")
	errNoPong     = errors.New("plugin stopped answering plugin.ping")
	errStuck      = errors.New("plugin stopped answering commands")

	ErrPluginDisabled = rpc.ErrPluginDisabled
)

type Status struct {
	ID        string   `json:"id"`
	State     string   `json:"state"`
	Enabled   bool     `json:"enabled"`
	PID       int      `json:"pid"`
	Restarts  int      `json:"restarts"`
	LastError string   `json:"lastError"`
	Page      bool     `json:"page"`
	Manifest  Manifest `json:"manifest"`
}

type SupervisorOption func(*Supervisor)

type Supervisor struct {
	srv         *rpc.Server
	dirs        paths.Dirs
	logger      *slog.Logger
	backoffBase time.Duration
	crashLimit  int
	crashWindow time.Duration
	pingEvery   time.Duration
	pingTimeout time.Duration
	pingMisses  int
	silence     time.Duration
	stopAsk     time.Duration
	stopExit    time.Duration
	onStop      func(id string)
	onRunning   func(id string)
	resourceDir string
	env         []string
	bus         *bus.Bus
	enabled     func(Manifest) bool

	hurryCtx context.Context
	hurry    context.CancelFunc
	wg       sync.WaitGroup

	toggleMu sync.Mutex

	mu      sync.Mutex
	ctx     context.Context
	cancel  context.CancelFunc
	plugins map[string]*instance
	order   []string
	gen     uint64
	moved   chan struct{}
}

type instance struct {
	status     Status
	manifest   Manifest
	conn       *jsonrpc2.Conn
	crashes    []time.Time
	restart    chan struct{}
	stop       context.CancelFunc
	done       chan struct{}
	stuck      chan struct{}
	strikes    int
	lastStrike time.Time
	struckSent time.Time
	struckBy   map[string]bool
	timeouts   int
	lastReply  time.Time
	runFrom    time.Time
}

type process struct {
	cmd        *exec.Cmd
	conn       *jsonrpc2.Conn
	cancelConn context.CancelFunc
	exited     chan struct{}
	waitErr    error
}

type pipeStream struct {
	r *os.File
	w *os.File
}

type initializeParams struct {
	Protocol    int    `json:"protocol"`
	PluginID    string `json:"pluginId"`
	CoreVersion string `json:"coreVersion"`
}

type initializeResult struct {
	Protocol int `json:"protocol"`
}

func WithShutdownTimeout(d time.Duration) SupervisorOption {
	return func(s *Supervisor) { s.stopAsk, s.stopExit = d, d }
}

func WithOnStop(fn func(id string)) SupervisorOption {
	return func(s *Supervisor) { s.onStop = fn }
}

func WithOnRunning(fn func(id string)) SupervisorOption {
	return func(s *Supervisor) { s.onRunning = fn }
}

func WithResourcesDir(dir string) SupervisorOption {
	return func(s *Supervisor) { s.resourceDir = dir }
}

func WithEnv(env ...string) SupervisorOption {
	return func(s *Supervisor) { s.env = append(s.env, env...) }
}

func WithBus(b *bus.Bus) SupervisorOption {
	return func(s *Supervisor) { s.bus = b }
}

func WithEnabled(fn func(Manifest) bool) SupervisorOption {
	return func(s *Supervisor) { s.enabled = fn }
}

func NewSupervisor(srv *rpc.Server, dirs paths.Dirs, logger *slog.Logger, opts ...SupervisorOption) *Supervisor {
	s := &Supervisor{
		srv:         srv,
		dirs:        dirs,
		logger:      logger,
		backoffBase: defaultBackoffBase,
		crashLimit:  defaultCrashLimit,
		crashWindow: defaultCrashWindow,
		pingEvery:   defaultPingEvery,
		pingTimeout: defaultPingTimeout,
		pingMisses:  defaultPingMisses,
		silence:     defaultStuckSilence,
		stopAsk:     shutdownRequestTimeout,
		stopExit:    termAfter,
		plugins:     map[string]*instance{},
		moved:       make(chan struct{}),
		enabled:     Manifest.DefaultEnabled,
	}
	s.hurryCtx, s.hurry = context.WithCancel(context.Background())
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *Supervisor) Start(ctx context.Context, manifests []Manifest) {
	s.mu.Lock()
	if s.cancel != nil {
		s.mu.Unlock()
		s.logger.Warn("plugin supervisor already started, ignoring Start")
		return
	}
	s.ctx, s.cancel = context.WithCancel(ctx)
	for _, m := range manifests {
		inst := &instance{status: Status{ID: m.ID, State: StateDisabled, Manifest: m}, manifest: m, restart: make(chan struct{}, 1)}
		s.plugins[m.ID] = inst
		s.order = append(s.order, m.ID)
		if s.enabled(m) {
			s.launch(inst)
		}
	}
	s.bumpLocked()
	s.mu.Unlock()
}

func (s *Supervisor) launch(inst *instance) {
	ctx, stop := context.WithCancel(s.ctx)
	done := make(chan struct{})
	inst.status.Enabled = true
	inst.status.State = StateStarting
	inst.stop, inst.done = stop, done
	m, restart := inst.manifest, inst.restart
	s.wg.Go(func() {
		defer close(done)
		s.supervise(ctx, m, restart)
	})
}

func (s *Supervisor) SetEnabled(ctx context.Context, id string, enabled bool) error {
	s.toggleMu.Lock()
	defer s.toggleMu.Unlock()
	s.mu.Lock()
	inst, ok := s.plugins[id]
	switch {
	case !ok:
		s.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrUnknownPlugin, id)
	case s.ctx == nil || s.ctx.Err() != nil:
		s.mu.Unlock()
		return errNotStarted
	case inst.status.Enabled == enabled:
		s.mu.Unlock()
		return nil
	case enabled:
		inst.crashes = nil
		inst.status.Restarts = 0
		inst.status.LastError = ""
		select {
		case <-inst.restart:
		default:
		}
		s.launch(inst)
		s.bumpLocked()
		s.mu.Unlock()
		s.changed(id, false)
		return nil
	}
	inst.status.Enabled = false
	stop, done := inst.stop, inst.done
	s.bumpLocked()
	s.mu.Unlock()
	stop()
	select {
	case <-done:
	case <-ctx.Done():
		return ctx.Err()
	}
	s.update(id, func(inst *instance) { inst.status.State = StateDisabled })
	s.changed(id, false)
	return nil
}

func (s *Supervisor) Restart(id string) error {
	s.mu.Lock()
	inst, ok := s.plugins[id]
	enabled := ok && inst.status.Enabled
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("%w: %s", ErrUnknownPlugin, id)
	}
	if !enabled {
		return fmt.Errorf("%w: %s", ErrPluginDisabled, id)
	}
	select {
	case inst.restart <- struct{}{}:
	default:
	}
	return nil
}

func (s *Supervisor) Stop(ctx context.Context) {
	defer s.hurry()
	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
	}
	s.mu.Unlock()
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		s.hurry()
		<-done
	}
}

func (s *Supervisor) Conn(id string) (*jsonrpc2.Conn, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inst, ok := s.plugins[id]
	if !ok || inst.status.State != StateRunning || inst.conn == nil {
		return nil, false
	}
	return inst.conn, true
}

func (s *Supervisor) available(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	inst, ok := s.plugins[id]
	return ok && (inst.status.State == StateRunning || inst.status.State == StateStarting)
}

func (s *Supervisor) awaitConn(ctx context.Context, id string) (conn *jsonrpc2.Conn, waited, ok bool) {
	for {
		s.mu.Lock()
		inst, ok := s.plugins[id]
		switch {
		case !ok:
			s.mu.Unlock()
			return nil, waited, false
		case inst.status.State == StateRunning && inst.conn != nil:
			conn := inst.conn
			s.mu.Unlock()
			return conn, waited, true
		case inst.status.State != StateStarting:
			s.mu.Unlock()
			return nil, waited, false
		}
		moved := s.moved
		s.mu.Unlock()
		waited = true
		select {
		case <-moved:
		case <-ctx.Done():
			return nil, waited, false
		}
	}
}

func (s *Supervisor) Statuses() []Status {
	s.mu.Lock()
	out := make([]Status, 0, len(s.plugins))
	for _, inst := range s.plugins {
		st := inst.status
		st.Page = len(st.Manifest.Contributes.Sections)+len(st.Manifest.Contributes.Screens) > 0
		st.Manifest.Contributes.Sections = lists.NonNil(st.Manifest.Contributes.Sections)
		st.Manifest.Contributes.Commands = lists.NonNil(st.Manifest.Contributes.Commands)
		st.Manifest.Contributes.Shortcuts = lists.NonNil(st.Manifest.Contributes.Shortcuts)
		out = append(out, st)
	}
	s.mu.Unlock()
	slices.SortFunc(out, func(a, b Status) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (s *Supervisor) loaded() []Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Status, 0, len(s.order))
	for _, id := range s.order {
		if st := s.plugins[id].status; st.Enabled {
			out = append(out, st)
		}
	}
	return out
}

func (s *Supervisor) States() []contract.PluginState {
	list := s.Statuses()
	out := make([]contract.PluginState, 0, len(list))
	for _, st := range list {
		out = append(out, contract.PluginState{
			ID: st.ID, Name: st.Manifest.Name, Page: st.Page,
			Version: st.Manifest.Version, State: st.State, LastError: st.LastError,
		})
	}
	return out
}

func (s *Supervisor) PIDs() []int {
	s.mu.Lock()
	var pids []int
	for _, inst := range s.plugins {
		if inst.status.PID > 0 {
			pids = append(pids, inst.status.PID)
		}
	}
	s.mu.Unlock()
	slices.Sort(pids)
	return pids
}

func (s *Supervisor) supervise(ctx context.Context, m Manifest, restart <-chan struct{}) {
	for {
		delay, retry := s.attempt(ctx, m, restart)
		if !retry && ctx.Err() != nil {
			return
		}
		requested, ok := pause(ctx, delay, retry, restart)
		if !ok {
			if retry {
				s.update(m.ID, func(inst *instance) { inst.status.State = inst.stoppedState() })
			}
			return
		}
		if requested {
			s.update(m.ID, func(inst *instance) {
				inst.crashes = nil
				inst.status.LastError = ""
			})
		}
	}
}

func (s *Supervisor) attempt(ctx context.Context, m Manifest, restart <-chan struct{}) (time.Duration, bool) {
	select {
	case <-restart:
	default:
	}
	defer s.changed(m.ID, false)
	s.update(m.ID, func(inst *instance) { inst.status.State = StateStarting })
	p, err := s.spawn(ctx, m)
	if err != nil {
		return s.settle(ctx, m.ID, err)
	}
	err = s.serve(ctx, m, p, restart)
	p.cancelConn()
	delay, retry := s.settle(ctx, m.ID, err)
	if s.onStop != nil {
		s.onStop(m.ID)
	}
	return delay, retry
}

func (s *Supervisor) spawn(parent context.Context, m Manifest) (*process, error) {
	logFile, err := paths.OpenLog(s.dirs.PluginLog(m.ID))
	if err != nil {
		return nil, fmt.Errorf("open plugin log: %w", err)
	}
	defer logFile.Close()
	runtimeDir := s.dirs.PluginRuntime(m.ID)
	if err := os.MkdirAll(runtimeDir, 0o700); err != nil {
		return nil, fmt.Errorf("create plugin runtime dir: %w", err)
	}
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("stdin pipe: %w", err)
	}
	defer stdinR.Close()
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		stdinW.Close()
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}
	defer stdoutW.Close()
	cmd := exec.Command(m.Executable(), m.Command[1:]...)
	cmd.Dir = m.Dir
	cmd.Env = append(append(contract.StripSecretsCaller(sessionhost.StripMarkers(os.Environ())), s.env...), pluginIDEnv+"="+m.ID, runtimeDirEnv+"="+runtimeDir, stateDirEnv+"="+s.dirs.PluginState(m.ID), flavorEnv+"="+buildinfo.Flavor)
	if s.resourceDir != "" {
		cmd.Env = append(cmd.Env, resourcesEnv+"="+s.resourceDir)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdinR, stdoutW, logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		stdinW.Close()
		stdoutR.Close()
		return nil, fmt.Errorf("start %s: %w", m.Executable(), err)
	}
	s.update(m.ID, func(inst *instance) { inst.status.PID = cmd.Process.Pid })
	p := &process{cmd: cmd, exited: make(chan struct{})}
	if m.ID != "remote" {
		parent = context.Background()
	}
	connCtx, cancel := context.WithCancel(parent)
	p.cancelConn = cancel
	go func() { p.wait(); cancel() }()
	if m.ID == "remote" {
		connCtx = rpc.WithRemoteInstance(connCtx, p)
	}
	p.conn = s.srv.ServeConn(connCtx, jsonrpc2.NewPlainObjectStream(pipeStream{r: stdoutR, w: stdinW}), rpc.Caller{PluginID: m.ID, PID: cmd.Process.Pid})
	if m.ID == "remote" {
		p.cancelConn = func() { cancel(); s.srv.StopRemote(p.conn) }
	}
	return p, nil
}

func (p *process) Current() bool {
	select {
	case <-p.exited:
		return false
	default:
		return true
	}
}

func (s *Supervisor) serve(ctx context.Context, m Manifest, p *process, restart <-chan struct{}) error {
	if err := initialize(ctx, m, p.conn); err != nil {
		if ctx.Err() != nil {
			s.shutdown(m.ID, p)
			return nil
		}
		return p.abort(err)
	}
	stuck := make(chan struct{})
	s.update(m.ID, func(inst *instance) {
		inst.status.State = StateRunning
		inst.conn = p.conn
		inst.stuck, inst.lastReply = stuck, time.Now()
		inst.clearStrikes()
	})
	s.logger.Info("plugin running", "id", m.ID, "pid", p.cmd.Process.Pid)
	s.changed(m.ID, true)
	if s.onRunning != nil {
		s.onRunning(m.ID)
	}
	pingCtx, stopPing := context.WithCancel(ctx)
	defer stopPing()
	silent := make(chan struct{})
	go s.ping(pingCtx, m.ID, p.conn, silent)
	select {
	case <-ctx.Done():
		s.shutdown(m.ID, p)
		return nil
	case <-restart:
		s.logger.Info("plugin restarting", "id", m.ID, "pid", p.cmd.Process.Pid)
		s.update(m.ID, func(inst *instance) {
			inst.status.State = StateStarting
			inst.conn = nil
		})
		s.shutdown(m.ID, p)
		return errRestart
	case <-p.exited:
		return p.abort(errExited)
	case <-p.conn.DisconnectNotify():
		return p.abort(errConnClosed)
	case <-silent:
		s.logger.Warn("plugin not answering, killing it", "id", m.ID, "pid", p.cmd.Process.Pid, "missed", s.pingMisses)
		p.abort(errNoPong)
		return errNoPong
	case <-stuck:
		s.logger.Warn("plugin not answering commands, killing it", "id", m.ID, "pid", p.cmd.Process.Pid, "timeouts", stuckStrikes)
		p.abort(errStuck)
		return errStuck
	}
}

func (s *Supervisor) replied(id string, conn *jsonrpc2.Conn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if inst, ok := s.plugins[id]; ok && inst.conn == conn {
		inst.clearStrikes()
	}
}

func (s *Supervisor) answered(id string, conn *jsonrpc2.Conn, sent time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inst, ok := s.plugins[id]
	if !ok || inst.conn != conn {
		return
	}
	inst.lastReply = time.Now()
	if !sent.Before(inst.struckSent) {
		inst.clearStrikes()
	}
}

func (inst *instance) clearStrikes() {
	inst.strikes, inst.timeouts, inst.lastStrike, inst.struckSent, inst.struckBy, inst.runFrom = 0, 0, time.Time{}, time.Time{}, nil, time.Time{}
}

func (s *Supervisor) timedOut(id string, conn *jsonrpc2.Conn, started time.Time, caller string, agent bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inst, ok := s.plugins[id]
	if !ok || inst.conn != conn || started.Before(inst.lastStrike) {
		return
	}
	if inst.timeouts == 0 {
		inst.runFrom = started
	}
	inst.timeouts++
	inst.lastStrike, inst.struckSent = time.Now(), started
	if !agent || !inst.struckBy[caller] {
		inst.strikes++
	}
	if agent {
		if inst.struckBy == nil {
			inst.struckBy = map[string]bool{}
		}
		inst.struckBy[caller] = true
	}
	silent := inst.timeouts >= stuckStrikes && time.Since(later(inst.lastReply, inst.runFrom)) >= s.silence
	if (inst.strikes >= stuckStrikes || silent) && inst.stuck != nil {
		close(inst.stuck)
		inst.stuck = nil
	}
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func (s *Supervisor) ping(ctx context.Context, id string, conn *jsonrpc2.Conn, silent chan<- struct{}) {
	t := time.NewTicker(s.pingEvery)
	defer t.Stop()
	missed := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		callCtx, cancel := context.WithTimeout(ctx, s.pingTimeout)
		callConn(callCtx, conn, id, "plugin.ping", json.RawMessage("{}"))
		timedOut := errors.Is(callCtx.Err(), context.DeadlineExceeded)
		cancel()
		if !timedOut {
			missed = 0
			continue
		}
		if missed++; missed >= s.pingMisses {
			close(silent)
			return
		}
	}
}

func (s *Supervisor) changed(id string, running bool) {
	if s.bus == nil {
		return
	}
	s.mu.Lock()
	st := s.plugins[id].status
	s.mu.Unlock()
	raw, err := json.Marshal(contract.PluginChanged{ID: id, Running: running, Enabled: st.Enabled, State: st.State, LastError: st.LastError})
	if err != nil {
		s.logger.Error("marshal plugin event", "id", id, "err", err)
		return
	}
	if _, err := s.bus.Publish(context.Background(), ChangedTopic, eventSource, raw); err != nil {
		s.logger.Debug("publish plugin event", "id", id, "err", err)
	}
}

func (s *Supervisor) shutdown(id string, p *process) {
	if id == "remote" {
		p.cancelConn()
	}
	ctx, cancel := context.WithTimeout(s.hurryCtx, s.stopAsk)
	_, err := callConn(ctx, p.conn, id, "plugin.shutdown", json.RawMessage("{}"))
	cancel()
	if err != nil {
		s.logger.Debug("plugin shutdown request", "pid", p.cmd.Process.Pid, "err", err)
	}
	p.conn.Close()
	if p.waitExit(s.stopExit, s.hurryCtx.Done()) {
		return
	}
	p.signal(syscall.SIGTERM)
	if p.waitExit(killAfter, s.hurryCtx.Done()) {
		return
	}
	p.signal(syscall.SIGKILL)
	<-p.exited
}

func (s *Supervisor) settle(ctx context.Context, id string, cause error) (time.Duration, bool) {
	s.mu.Lock()
	s.bumpLocked()
	inst := s.plugins[id]
	inst.conn = nil
	inst.status.PID = 0
	if ctx.Err() != nil {
		inst.status.State = inst.stoppedState()
		s.mu.Unlock()
		return 0, false
	}
	if errors.Is(cause, errRestart) {
		inst.crashes = nil
		inst.status.LastError = ""
		inst.status.State = StateStarting
		s.mu.Unlock()
		return 0, true
	}
	now := time.Now()
	inst.crashes = slices.DeleteFunc(inst.crashes, func(t time.Time) bool { return now.Sub(t) >= s.crashWindow })
	stuck := errors.Is(cause, errStuck)
	if !stuck {
		inst.crashes = append(inst.crashes, now)
	}
	inst.status.Restarts++
	inst.status.LastError = cause.Error()
	recent, restarts := max(len(inst.crashes), 1), inst.status.Restarts
	if !stuck && recent >= s.crashLimit {
		inst.status.State = StateFailed
		s.mu.Unlock()
		s.logger.Error("plugin failed, giving up", "id", id, "err", cause, "restarts", restarts)
		return 0, false
	}
	inst.status.State = StateBackoff
	s.mu.Unlock()
	delay := s.backoff(recent)
	s.logger.Warn("plugin crashed", "id", id, "err", cause, "restarts", restarts, "retryIn", delay)
	return delay, true
}

func (inst *instance) stoppedState() string {
	if inst.status.Enabled {
		return StateStopped
	}
	return StateDisabled
}

func (s *Supervisor) backoff(crashes int) time.Duration {
	return s.backoffBase << (crashes - 1)
}

func (s *Supervisor) update(id string, fn func(inst *instance)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bumpLocked()
	fn(s.plugins[id])
}

func (s *Supervisor) bumpLocked() {
	s.gen++
	close(s.moved)
	s.moved = make(chan struct{})
}

func (s *Supervisor) generation() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gen
}

func initialize(ctx context.Context, m Manifest, conn *jsonrpc2.Conn) error {
	ctx, cancel := context.WithTimeout(ctx, initializeTimeout)
	defer cancel()
	var res initializeResult
	params := initializeParams{Protocol: ProtocolVersion, PluginID: m.ID, CoreVersion: buildinfo.String()}
	if err := conn.Call(ctx, "plugin.initialize", params, &res); err != nil {
		return fmt.Errorf("initialize: %w", err)
	}
	if res.Protocol != ProtocolVersion {
		return fmt.Errorf("initialize: plugin speaks protocol %d, want %d", res.Protocol, ProtocolVersion)
	}
	return nil
}

var killpg = syscall.Kill

func (p *process) wait() {
	p.waitErr = p.cmd.Wait()
	killGroup(p.cmd.Process.Pid)
	close(p.exited)
}

func killGroup(pgid int) {
	if pgid <= 1 {
		return
	}
	deadline := time.Now().Add(groupKillFor)
	for killpg(-pgid, syscall.SIGKILL) == nil && time.Now().Before(deadline) {
		time.Sleep(groupKillPoll)
	}
}

func (p *process) abort(cause error) error {
	p.cancelConn()
	p.conn.Close()
	if !p.waitExit(crashKillGrace, nil) {
		p.signal(syscall.SIGKILL)
		<-p.exited
		return cause
	}
	if p.waitErr != nil {
		return fmt.Errorf("%w: %v", errExited, p.waitErr)
	}
	return errExited
}

func (p *process) waitExit(d time.Duration, hurry <-chan struct{}) bool {
	select {
	case <-p.exited:
		return true
	default:
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-p.exited:
		return true
	case <-t.C:
		return false
	case <-hurry:
		return false
	}
}

func (p *process) signal(sig syscall.Signal) {
	pid := p.cmd.Process.Pid
	if pid <= 1 {
		return
	}
	_ = syscall.Kill(-pid, sig)
}

func (ps pipeStream) Read(b []byte) (int, error) {
	return ps.r.Read(b)
}

func (ps pipeStream) Write(b []byte) (int, error) {
	return ps.w.Write(b)
}

func (ps pipeStream) Close() error {
	return errors.Join(ps.w.Close(), ps.r.Close())
}

func pause(ctx context.Context, d time.Duration, timed bool, restart <-chan struct{}) (bool, bool) {
	var expired <-chan time.Time
	if timed {
		t := time.NewTimer(d)
		defer t.Stop()
		expired = t.C
	}
	select {
	case <-expired:
		return false, true
	case <-restart:
		return true, true
	case <-ctx.Done():
		return false, false
	}
}
