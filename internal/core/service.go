package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"clubmate/internal/bus"
	"clubmate/internal/proc"
	"clubmate/internal/session"
	"clubmate/internal/shellenv"
	"clubmate/internal/workspace"
	"clubmate/pkg/contract"
)

const (
	DefaultKillGrace = 3 * time.Second
	startTimeSlack   = time.Second
	eventSource      = "core"
	stopPoll         = 20 * time.Millisecond
	stopSettle       = 2 * time.Second
)

var (
	ErrNotTracked         = errors.New("process is not tracked by any session")
	ErrEmptyKillRequest   = errors.New("kill request selects no processes")
	ErrOrphansNeedSession = errors.New("orphansOnly requires a session or workspace id")
	ErrNoFolders          = errors.New("no folders to open")
)

type TreeFilter struct {
	WorkspaceID string `json:"workspaceId"`
	SessionID   string `json:"sessionId"`
}

type KillRequest = contract.KillRequest

type Option func(*Service)

type Service struct {
	workspaces *workspace.Store
	sessions   *session.Manager
	tracker    *proc.Tracker
	snapshot   func() ([]proc.Process, error)
	killGrace  time.Duration
	bus        *bus.Bus
	logger     *slog.Logger
	exclude    func() []int

	workspaceMu sync.Mutex
	homeMu      sync.Mutex
	homeDir     string

	deletingMu sync.RWMutex
	deleting   map[string]bool

	transitionsMu sync.Mutex
	baselined     bool
	reported      map[string]bool

	startTime func(pid int) (time.Time, error)
	rootsMu   sync.Mutex
	roots     []*rootRecord
	dropped   map[RootOwner]bool

	cache procCache
}

func WithBus(b *bus.Bus) Option {
	return func(s *Service) { s.bus = b }
}

func WithLogger(l *slog.Logger) Option {
	return func(s *Service) { s.logger = l }
}

func WithExcludePIDs(fn func() []int) Option {
	return func(s *Service) { s.exclude = fn }
}

func WithStartTime(fn func(pid int) (time.Time, error)) Option {
	return func(s *Service) { s.startTime = fn }
}

func WithHomeDir(dir string) Option {
	return func(s *Service) { s.homeDir = dir }
}

func WithKillGrace(d time.Duration) Option {
	return func(s *Service) { s.killGrace = d }
}

func NewService(workspaces *workspace.Store, sessions *session.Manager, tracker *proc.Tracker, snapshot func() ([]proc.Process, error), opts ...Option) *Service {
	s := &Service{
		workspaces: workspaces,
		sessions:   sessions,
		tracker:    tracker,
		snapshot:   snapshot,
		killGrace:  DefaultKillGrace,
		logger:     slog.New(slog.DiscardHandler),
		reported:   map[string]bool{},
		deleting:   map[string]bool{},
		startTime:  proc.StartTime,
		dropped:    map[RootOwner]bool{},
		cache:      procCache{readArgs: proc.ReadArgs, args: map[argsKey][]string{}},
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.cache.list == nil {
		s.cache.list = snapshot
	}
	return s
}

func (s *Service) CreateWorkspace(ctx context.Context, name string, repos []string) (workspace.Workspace, error) {
	p, err := s.workspaces.Create(ctx, name, repos)
	if err != nil {
		return workspace.Workspace{}, err
	}
	s.publishWorkspace(ctx, contract.TopicWorkspaceCreated, p)
	return p, nil
}

func (s *Service) OpenFolders(ctx context.Context, folders []string) (workspace.Workspace, bool, error) {
	cleaned := workspace.CanonicalPaths(folders)
	if len(cleaned) == 0 {
		return workspace.Workspace{}, false, ErrNoFolders
	}
	s.workspaceMu.Lock()
	defer s.workspaceMu.Unlock()
	p, found, err := s.workspaces.FindByRepos(ctx, cleaned)
	if err != nil || found {
		return p, false, err
	}
	if len(cleaned) == 1 {
		p, found, err = s.workspaces.FindByFirstFolder(ctx, cleaned[0])
		if err != nil || found {
			return p, false, err
		}
	}
	p, err = s.CreateWorkspace(ctx, filepath.Base(filepath.Clean(folders[0])), cleaned)
	return p, err == nil, err
}

func (s *Service) HomeWorkspace(ctx context.Context) (workspace.Workspace, error) {
	return s.EnsureHome(ctx)
}

func (s *Service) RenameWorkspace(ctx context.Context, id, name string) (workspace.Workspace, error) {
	if err := s.workspaces.Rename(ctx, id, name); err != nil {
		return workspace.Workspace{}, err
	}
	p, err := s.workspaces.Get(ctx, id)
	if err != nil {
		return workspace.Workspace{}, err
	}
	s.publishWorkspace(ctx, contract.TopicWorkspaceUpdated, p)
	return p, nil
}

func (s *Service) TouchWorkspace(ctx context.Context, id string) error {
	return s.workspaces.Touch(ctx, id, time.Now())
}

func (s *Service) ListWorkspaces(ctx context.Context) ([]workspace.Workspace, error) {
	return s.workspaces.List(ctx)
}

func (s *Service) GetWorkspace(ctx context.Context, id string) (workspace.Workspace, error) {
	return s.workspaces.Get(ctx, id)
}

func (s *Service) UIState(ctx context.Context, id string) (json.RawMessage, bool, error) {
	return s.workspaces.UIState(ctx, id)
}

func (s *Service) SetUIState(ctx context.Context, id string, value json.RawMessage) error {
	return s.workspaces.SetUIState(ctx, id, value)
}

func (s *Service) ImportUIState(ctx context.Context, id string, value json.RawMessage) error {
	return s.workspaces.ImportUIState(ctx, id, value)
}

func (s *Service) AddRepo(ctx context.Context, id, path string, meta contract.FolderMeta) (workspace.Workspace, error) {
	p, err := s.workspaces.AddRepo(ctx, id, path, meta)
	if err != nil {
		return workspace.Workspace{}, err
	}
	s.publishWorkspace(ctx, contract.TopicWorkspaceUpdated, p)
	s.publish(ctx, contract.TopicFolderAdded, contract.FolderAdded{Workspace: id, Path: path, AddedBy: meta.AddedBy})
	return p, nil
}

func (s *Service) RemoveFolder(ctx context.Context, id, path string) (workspace.Workspace, error) {
	p, err := s.workspaces.RemoveFolder(ctx, id, path)
	if err != nil {
		return workspace.Workspace{}, err
	}
	s.publishWorkspace(ctx, contract.TopicWorkspaceUpdated, p)
	return p, nil
}

func (s *Service) MarkFolderSeen(ctx context.Context, id, path string) (workspace.Workspace, error) {
	p, err := s.workspaces.MarkFolderSeen(ctx, id, path)
	if err != nil {
		return workspace.Workspace{}, err
	}
	s.publishWorkspace(ctx, contract.TopicWorkspaceUpdated, p)
	return p, nil
}

func (s *Service) SetWorktree(ctx context.Context, id, repo, path string) (workspace.Workspace, error) {
	p, err := s.workspaces.SetWorktree(ctx, id, repo, path)
	if err != nil {
		return workspace.Workspace{}, err
	}
	s.publishWorkspace(ctx, contract.TopicWorkspaceUpdated, p)
	return p, nil
}

func (s *Service) CheckWorktrees(ctx context.Context, id string) (workspace.Workspace, error) {
	p, err := s.workspaces.Get(ctx, id)
	if err != nil {
		return workspace.Workspace{}, err
	}
	if len(p.MissingWorktrees()) > 0 {
		s.publishWorkspace(ctx, contract.TopicWorkspaceUpdated, p)
	}
	return p, nil
}

func (s *Service) DeleteWorkspace(ctx context.Context, id string) error {
	p, err := s.workspaces.Get(ctx, id)
	if err != nil {
		return err
	}
	if p.Home {
		return ErrHomeDelete
	}
	s.setDeleting(id, true)
	defer s.setDeleting(id, false)
	nodes, err := s.processTree(ctx, TreeFilter{WorkspaceID: id}, s.freshSnapshot)
	if err != nil {
		return err
	}
	if _, err := proc.KillTree(ctx, nodeTargets(s.withoutLiveRoots(id, nodes)), s.killGrace); err != nil {
		return fmt.Errorf("kill workspace %s: %w", id, err)
	}
	sessions, err := s.sessions.List(ctx, session.ListFilter{WorkspaceID: id})
	if err != nil {
		return err
	}
	for _, sess := range sessions {
		if err := s.awaitStopped(ctx, sess.ID); err != nil {
			return err
		}
		if err := s.RemoveSession(ctx, sess.ID); err != nil {
			return err
		}
	}
	if err := s.workspaces.Delete(ctx, id); err != nil {
		return err
	}
	s.publishWorkspaceDeleted(ctx, id)
	return nil
}

func (s *Service) setDeleting(id string, on bool) {
	s.deletingMu.Lock()
	defer s.deletingMu.Unlock()
	if on {
		s.deleting[id] = true
		return
	}
	delete(s.deleting, id)
}

func (s *Service) CreateSession(ctx context.Context, req session.CreateRequest) (session.Session, error) {
	s.deletingMu.RLock()
	defer s.deletingMu.RUnlock()
	if s.deleting[req.WorkspaceID] {
		return session.Session{}, ErrWorkspaceDeleting
	}
	p, err := s.workspaces.Get(ctx, req.WorkspaceID)
	if err != nil {
		return session.Session{}, err
	}
	if req.Cwd == "" {
		if req.Cwd, err = defaultCwd(p); err != nil {
			return session.Session{}, err
		}
	}
	if len(req.Command) == 0 {
		req.Command = shellenv.LoginCommand()
	}
	sess, err := s.sessions.Create(ctx, req)
	if err != nil {
		return session.Session{}, err
	}
	s.publish(ctx, contract.TopicSessionCreated, contract.SessionCreated{Session: sess})
	return sess, nil
}

func (s *Service) ListSessions(ctx context.Context, f session.ListFilter) ([]session.Session, error) {
	return s.sessions.List(ctx, f)
}

func (s *Service) GetSession(ctx context.Context, id string) (session.Session, error) {
	return s.sessions.Get(ctx, id)
}

func (s *Service) SendSession(ctx context.Context, id, text string, enter bool) (session.SendResult, error) {
	return s.sessions.Send(ctx, id, text, enter)
}

func (s *Service) ReadSession(ctx context.Context, id string, n int, raw bool) (session.Snapshot, error) {
	return s.sessions.Read(ctx, id, n, raw)
}

func (s *Service) RemoveSession(ctx context.Context, id string) error {
	if err := s.sessions.Remove(ctx, id); err != nil {
		return err
	}
	s.publish(ctx, contract.TopicSessionRemoved, contract.SessionGone{ID: id})
	return nil
}

func (s *Service) KillSession(ctx context.Context, id string) error {
	if _, err := s.sessions.Get(ctx, id); err != nil {
		return err
	}
	nodes, err := s.processTree(ctx, TreeFilter{SessionID: id}, s.freshSnapshot)
	if err != nil {
		return err
	}
	if _, err := proc.KillTree(ctx, nodeTargets(nodes), s.killGrace); err != nil {
		return fmt.Errorf("kill session %s: %w", id, err)
	}
	if err := s.awaitStopped(ctx, id); err != nil {
		return err
	}
	s.publish(ctx, contract.TopicSessionKilled, contract.SessionGone{ID: id})
	return nil
}

func (s *Service) CheckTransitions(ctx context.Context) error {
	s.transitionsMu.Lock()
	defer s.transitionsMu.Unlock()
	sessions, err := s.sessions.List(ctx, session.ListFilter{})
	if err != nil {
		return err
	}
	present := make(map[string]bool, len(sessions))
	for _, sess := range sessions {
		present[sess.ID] = true
		if sess.State == session.StateRunning || s.reported[sess.ID] {
			continue
		}
		s.reported[sess.ID] = true
		if !s.baselined {
			continue
		}
		s.publish(ctx, contract.TopicSessionExited, contract.SessionExited{
			ID:        sess.ID,
			Workspace: sess.WorkspaceID,
			Owner:     sess.Owner,
			State:     sess.State,
			ExitCode:  sess.ExitCode,
		})
	}
	for id := range s.reported {
		if !present[id] {
			delete(s.reported, id)
		}
	}
	s.baselined = true
	return nil
}

func (s *Service) ProcessTree(ctx context.Context, f TreeFilter) ([]proc.Node, error) {
	return s.processTree(ctx, f, s.cachedSnapshot)
}

func (s *Service) processTree(ctx context.Context, f TreeFilter, snapshot func() (procTable, error)) ([]proc.Node, error) {
	sessions, err := s.sessions.List(ctx, session.ListFilter{})
	if err != nil {
		return nil, err
	}
	snapStart := time.Now()
	table, err := snapshot()
	if err != nil {
		return nil, err
	}
	procs, byPID := table.procs, table.byPID
	workspaceOf := make(map[string]string, len(sessions))
	excluded := make(map[int]bool, len(sessions))
	roots := make([]proc.SessionRoot, 0, len(sessions))
	for _, sess := range sessions {
		workspaceOf[sess.ID] = sess.WorkspaceID
		excluded[sess.HostPID] = true
		roots = append(roots, rootOf(sess, byPID))
	}
	roots = append(roots, s.registeredRoots(byPID, snapStart, workspaceOf)...)
	if s.exclude != nil {
		for _, pid := range s.exclude() {
			excluded[pid] = true
		}
	}
	nodes := s.tracker.Attribute(procs, roots)
	s.sweepRoots(ctx, nodes)
	var out []proc.Node
	for _, n := range nodes {
		if excluded[n.Process.PID] {
			continue
		}
		if f.SessionID != "" && n.SessionID != f.SessionID {
			continue
		}
		if f.WorkspaceID != "" && workspaceOf[n.SessionID] != f.WorkspaceID {
			continue
		}
		out = append(out, n)
	}
	return out, nil
}

func (s *Service) KillProcesses(ctx context.Context, r KillRequest) ([]int, error) {
	if r.OrphansOnly && r.SessionID == "" && r.WorkspaceID == "" {
		return nil, ErrOrphansNeedSession
	}
	if len(r.PIDs)+len(r.Processes) == 0 && !r.OrphansOnly {
		return nil, ErrEmptyKillRequest
	}
	nodes, err := s.processTree(ctx, TreeFilter{SessionID: r.SessionID, WorkspaceID: r.WorkspaceID}, s.freshSnapshot)
	if err != nil {
		return nil, err
	}
	candidates := make(map[int]proc.Node, len(nodes))
	for _, n := range nodes {
		if !r.OrphansOnly || n.Orphan {
			candidates[n.Process.PID] = n
		}
	}
	requested := slices.Clone(r.PIDs)
	for _, p := range r.Processes {
		if n, ok := candidates[p.PID]; !ok || !n.Process.StartTime.Equal(p.Start) {
			return nil, fmt.Errorf("pid %d is not the process you named: %w", p.PID, ErrNotTracked)
		}
		requested = append(requested, p.PID)
	}
	pids, err := selectPIDs(requested, candidates)
	if err != nil {
		return nil, err
	}
	targets := make([]proc.Target, 0, len(pids))
	for _, pid := range pids {
		targets = append(targets, targetOf(candidates[pid]))
	}
	killed, err := proc.KillTree(ctx, targets, s.killGrace)
	if err != nil {
		return nil, fmt.Errorf("kill processes: %w", err)
	}
	return killed, nil
}

func (s *Service) RefreshLoop(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if _, err := s.ProcessTree(ctx, TreeFilter{}); err != nil && ctx.Err() == nil {
				s.logger.Warn("refresh process tree", "err", err)
			}
			if err := s.CheckTransitions(ctx); err != nil && ctx.Err() == nil {
				s.logger.Error("check session transitions", "err", err)
			}
		}
	}
}

func (s *Service) publishWorkspace(ctx context.Context, topic string, w workspace.Workspace) {
	s.publish(ctx, topic, contract.WorkspaceChanged{Workspace: w.ID, Info: w})
}

func (s *Service) publishWorkspaceDeleted(ctx context.Context, id string) {
	s.publish(ctx, contract.TopicWorkspaceDeleted, contract.WorkspaceDeleted{Workspace: id})
}

func (s *Service) publish(ctx context.Context, topic string, payload any) {
	if s.bus == nil {
		return
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		s.logger.Error("marshal event", "topic", topic, "err", err)
		return
	}
	if _, err := s.bus.Publish(context.WithoutCancel(ctx), topic, eventSource, raw); err != nil {
		s.logger.Error("publish event", "topic", topic, "err", err)
	}
}

func (s *Service) awaitStopped(ctx context.Context, id string) error {
	deadline := time.NewTimer(s.killGrace + stopSettle)
	defer deadline.Stop()
	tick := time.NewTicker(stopPoll)
	defer tick.Stop()
	for {
		sess, err := s.sessions.Get(ctx, id)
		if err != nil {
			return err
		}
		if sess.State != session.StateRunning {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("kill session %s: %w", id, session.ErrRunning)
		case <-tick.C:
		}
	}
}

func selectPIDs(requested []int, candidates map[int]proc.Node) ([]int, error) {
	if len(requested) == 0 {
		var all []int
		for pid := range candidates {
			all = append(all, pid)
		}
		slices.Sort(all)
		return all, nil
	}
	for _, pid := range requested {
		if _, ok := candidates[pid]; !ok {
			return nil, fmt.Errorf("pid %d: %w", pid, ErrNotTracked)
		}
	}
	targets := slices.Clone(requested)
	slices.Sort(targets)
	return slices.Compact(targets), nil
}

func rootOf(sess session.Session, byPID map[int]proc.Process) proc.SessionRoot {
	root := proc.SessionRoot{SessionID: sess.ID}
	if sess.State != session.StateRunning {
		return root
	}
	host, hostOK := byPID[sess.HostPID]
	child, childOK := byPID[sess.ChildPID]
	if !hostOK || !childOK || child.PGID != sess.PGID {
		return root
	}
	if startedAfter(host, sess.StartedAt) || startedAfter(child, sess.StartedAt) {
		return root
	}
	root.RootPID, root.PGID = sess.ChildPID, sess.PGID
	return root
}

func startedAfter(p proc.Process, startedAt time.Time) bool {
	return p.StartTime.After(startedAt.Add(startTimeSlack))
}

func defaultCwd(p workspace.Workspace) (string, error) {
	if len(p.Folders) > 0 {
		return p.Folders[0].Path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return home, nil
}

func nodeTargets(nodes []proc.Node) []proc.Target {
	targets := make([]proc.Target, 0, len(nodes))
	for _, n := range nodes {
		targets = append(targets, targetOf(n))
	}
	return targets
}

func targetOf(n proc.Node) proc.Target {
	return proc.Target{PID: n.Process.PID, Start: n.Process.StartTime}
}
