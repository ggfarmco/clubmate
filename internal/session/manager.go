package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"clubmate/internal/paths"
	"clubmate/internal/proc"
	"clubmate/internal/sessionhost"
	"clubmate/pkg/contract"
	"clubmate/pkg/id"
)

const (
	IDPrefix     = "ses"
	startTimeout = 3 * time.Second
	pollInterval = 20 * time.Millisecond
)

var (
	ErrHostStartTimeout = errors.New("session host did not start")
	ErrNotFound         = errors.New("session not found")
	ErrRunning          = errors.New("session is running")
)

// heirs are the plugins that took over the sessions of a plugin that is gone. The files of the sessions keep the old name.
var heirs = map[string]string{"editor-nvim": "terminals"}

type (
	State   = contract.SessionState
	Session = contract.TerminalSession
)

const (
	StateRunning = contract.SessionStateRunning
	StateExited  = contract.SessionStateExited
	StateLost    = contract.SessionStateLost
)

type CreateRequest struct {
	WorkspaceID string   `json:"workspaceId"`
	Title       string   `json:"title"`
	Owner       string   `json:"-"`
	Command     []string `json:"command"`
	Cwd         string   `json:"cwd"`
	Env         []string `json:"env"`
	UnsetEnv    []string `json:"unsetEnv"`
	PathAppend  []string `json:"pathAppend"`
}

type ListFilter struct {
	WorkspaceID string
	Owner       string
}

type Manager struct {
	dirs            paths.Dirs
	hostBin         string
	pathDir         string
	snapshotTimeout time.Duration
	sendTimeout     time.Duration
	drainTimeout    time.Duration

	metaMu sync.Mutex
	metas  map[string]cachedMeta
}

type metaStamp struct {
	ino     uint64
	modTime int64
	size    int64
}

type cachedMeta struct {
	stamp metaStamp
	meta  sessionhost.Meta
}

type Option func(*Manager)

func WithPathDir(dir string) Option {
	return func(m *Manager) {
		info, err := os.Stat(filepath.Join(dir, "clubmate"))
		if err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			m.pathDir = dir
		}
	}
}

func NewManager(dirs paths.Dirs, hostBin string, opts ...Option) *Manager {
	m := &Manager{dirs: dirs, hostBin: hostBin, snapshotTimeout: snapshotTimeout, sendTimeout: sendTimeout, drainTimeout: drainTimeout, metas: map[string]cachedMeta{}}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

func (m *Manager) Create(ctx context.Context, req CreateRequest) (Session, error) {
	sid := id.New(IDPrefix)
	cfg := sessionhost.Config{
		ID:          sid,
		WorkspaceID: req.WorkspaceID,
		Title:       req.Title,
		Owner:       req.Owner,
		Command:     req.Command,
		Cwd:         req.Cwd,
		Env:         req.Env,
		UnsetEnv:    req.UnsetEnv,
		PathAppend:  req.PathAppend,
		Socket:      m.dirs.SessionSocket(sid),
		MetaPath:    m.dirs.SessionMeta(sid),
	}
	payload, err := json.Marshal(cfg)
	if err != nil {
		return Session{}, fmt.Errorf("encode session config: %w", err)
	}
	pid, err := m.spawn(sid, payload)
	if err != nil {
		return Session{}, err
	}
	if err := m.awaitReady(ctx, sid, pid); err != nil {
		return Session{}, err
	}
	return m.Get(ctx, sid)
}

func (m *Manager) List(_ context.Context, f ListFilter) ([]Session, error) {
	entries, err := os.ReadDir(m.dirs.SessionsDir())
	if err != nil {
		return nil, fmt.Errorf("read sessions dir: %w", err)
	}
	var sessions []Session
	listed := make(map[string]struct{}, len(entries))
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		path := filepath.Join(m.dirs.SessionsDir(), e.Name())
		listed[path] = struct{}{}
		meta, err := m.cachedMeta(path, e)
		if err != nil {
			continue
		}
		s := sessionOf(path, meta)
		if f.WorkspaceID != "" && s.WorkspaceID != f.WorkspaceID {
			continue
		}
		if f.Owner != "" && s.Owner != f.Owner {
			continue
		}
		sessions = append(sessions, s)
	}
	m.pruneMetas(listed)
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].StartedAt.Before(sessions[j].StartedAt) })
	return sessions, nil
}

func (m *Manager) cachedMeta(path string, e fs.DirEntry) (sessionhost.Meta, error) {
	info, err := e.Info()
	if err != nil {
		return sessionhost.Meta{}, err
	}
	stamp := metaStamp{modTime: info.ModTime().UnixNano(), size: info.Size()}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		stamp.ino = st.Ino
	}
	m.metaMu.Lock()
	c, ok := m.metas[path]
	m.metaMu.Unlock()
	if ok && c.stamp == stamp {
		return c.meta, nil
	}
	meta, err := sessionhost.ReadMeta(path)
	if err != nil {
		return sessionhost.Meta{}, err
	}
	m.metaMu.Lock()
	m.metas[path] = cachedMeta{stamp: stamp, meta: meta}
	m.metaMu.Unlock()
	return meta, nil
}

func (m *Manager) pruneMetas(listed map[string]struct{}) {
	m.metaMu.Lock()
	defer m.metaMu.Unlock()
	for path := range m.metas {
		if _, ok := listed[path]; !ok {
			delete(m.metas, path)
		}
	}
}

func (m *Manager) Get(_ context.Context, sid string) (Session, error) {
	if !id.Valid(IDPrefix, sid) {
		return Session{}, fmt.Errorf("session %q: %w", sid, ErrNotFound)
	}
	s, err := readSession(m.dirs.SessionMeta(sid))
	if errors.Is(err, os.ErrNotExist) {
		return Session{}, fmt.Errorf("session %s: %w", sid, ErrNotFound)
	}
	return s, err
}

func (m *Manager) Remove(ctx context.Context, sid string) error {
	s, err := m.Get(ctx, sid)
	if err != nil {
		return err
	}
	if s.State == StateRunning {
		return fmt.Errorf("session %s: %w", sid, ErrRunning)
	}
	for _, p := range []string{m.dirs.SessionMeta(sid), m.dirs.SessionLog(sid), m.dirs.SessionLog(sid) + ".1"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", p, err)
		}
	}
	return nil
}

func (m *Manager) spawn(sid string, payload []byte) (int, error) {
	logFile, err := os.OpenFile(m.dirs.SessionLog(sid), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return 0, fmt.Errorf("open session log: %w", err)
	}
	defer logFile.Close()
	cmd := exec.Command(m.hostBin)
	cmd.Env = prependPath(hostEnv(), m.pathDir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = bytes.NewReader(payload)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("start session host: %w", err)
	}
	go func() {
		_ = cmd.Wait()
	}()
	return cmd.Process.Pid, nil
}

func hostEnv() []string {
	return contract.StripSecretsCaller(paths.StripDefaults(sessionhost.StripMarkers(os.Environ())))
}

func prependPath(env []string, dir string) []string {
	if dir == "" {
		return env
	}
	i := slices.IndexFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "PATH=") })
	if i < 0 {
		return append(env, "PATH="+dir)
	}
	current := strings.TrimPrefix(env[i], "PATH=")
	if first, _, _ := strings.Cut(current, ":"); first == dir {
		return env
	}
	if current == "" {
		env[i] = "PATH=" + dir
	} else {
		env[i] = "PATH=" + dir + ":" + current
	}
	return env
}

func (m *Manager) awaitReady(ctx context.Context, sid string, pid int) error {
	deadline := time.NewTimer(startTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(pollInterval)
	defer tick.Stop()
	for {
		if exists(m.dirs.SessionMeta(sid)) && exists(m.dirs.SessionSocket(sid)) {
			return nil
		}
		if errors.Is(unix.Kill(pid, 0), unix.ESRCH) {
			return m.exitedEarly(sid)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return m.startError(sid)
		case <-tick.C:
		}
	}
}

func (m *Manager) exitedEarly(sid string) error {
	meta, err := sessionhost.ReadMeta(m.dirs.SessionMeta(sid))
	if err != nil || meta.ExitCode == nil {
		return m.startError(sid)
	}
	return nil
}

func (m *Manager) startError(sid string) error {
	return fmt.Errorf("%w: see %s", ErrHostStartTimeout, m.dirs.SessionLog(sid))
}

func readSession(path string) (Session, error) {
	meta, err := sessionhost.ReadMeta(path)
	if err != nil {
		return Session{}, err
	}
	return sessionOf(path, meta), nil
}

func sessionOf(path string, meta sessionhost.Meta) Session {
	if meta.ExitCode != nil {
		return fromMeta(meta, StateExited)
	}
	if hostAlive(meta) {
		return fromMeta(meta, StateRunning)
	}
	again, err := sessionhost.ReadMeta(path)
	if err != nil || again.ExitCode == nil {
		return fromMeta(meta, StateLost)
	}
	return fromMeta(again, StateExited)
}

func fromMeta(meta sessionhost.Meta, state State) Session {
	s := Session{SessionInfo: meta.SessionInfo, State: state}
	if heir, gone := heirs[s.Owner]; gone {
		s.Owner, s.FormerOwner = heir, s.Owner
	}
	return s
}

func hostAlive(meta sessionhost.Meta) bool {
	if meta.HostPID <= 1 || unix.Kill(meta.HostPID, 0) != nil {
		return false
	}
	if meta.HostStart.IsZero() {
		return runtime.GOOS != "linux"
	}
	start, err := proc.StartTime(meta.HostPID)
	return err == nil && start.Equal(meta.HostStart)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
