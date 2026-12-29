package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"clubmate/internal/proc"
	"clubmate/internal/session"
	"clubmate/pkg/contract"
	"clubmate/pkg/id"
)

const (
	RootIDPrefix  = "prc"
	maxLabelRunes = 200
	exitedSuffix  = " (exited)"
	maxAncestry   = 64
)

var (
	ErrNotOwned     = errors.New("process is not a child of the caller")
	ErrInvalidLabel = errors.New("label must be 1..200 characters")
	ErrOwnerClosed  = errors.New("caller's connection is closed")
)

type RootOwner struct {
	Plugin string
	PID    int
}

type ProcessRoot = contract.ProcessRoot

type rootRecord struct {
	ProcessRoot
	ownerPID   int
	start      time.Time
	registered time.Time
	agent      bool
	scope      string
	sessions   []string
	dead       bool
	orphaned   bool
	reaped     bool
}

func (r *rootRecord) view() ProcessRoot {
	v := r.ProcessRoot
	if r.dead {
		v.Label += exitedSuffix
	}
	return v
}

func (s *Service) RegisterProcess(ctx context.Context, owner RootOwner, r contract.RegisterProcessParams) (ProcessRoot, error) {
	label := strings.TrimSpace(r.Label)
	if label == "" || utf8.RuneCountInString(label) > maxLabelRunes {
		return ProcessRoot{}, ErrInvalidLabel
	}
	if _, err := s.workspaces.Get(ctx, r.WorkspaceID); err != nil {
		return ProcessRoot{}, err
	}
	table, err := s.freshSnapshot()
	if err != nil {
		return ProcessRoot{}, err
	}
	p, ok := ownedBy(table.procs, owner.PID, r.PID)
	if !ok {
		return ProcessRoot{}, fmt.Errorf("pid %d: %w", r.PID, ErrNotOwned)
	}
	var scope string
	if runtime.GOOS == "linux" && r.Agent {
		var start time.Time
		scope, start, err = proc.AgentScope(r.PID)
		if err != nil || scope == "" || !start.Equal(p.StartTime) {
			return ProcessRoot{}, ErrNotOwned
		}
	}
	s.rootsMu.Lock()
	defer s.rootsMu.Unlock()
	if s.dropped[owner] {
		return ProcessRoot{}, ErrOwnerClosed
	}
	i := slices.IndexFunc(s.roots, func(x *rootRecord) bool { return x.PID == r.PID && x.start.Equal(p.StartTime) })
	if i >= 0 && s.roots[i].ownerPID != owner.PID {
		return ProcessRoot{}, fmt.Errorf("pid %d: %w", r.PID, ErrNotOwned)
	}
	if scope != "" && slices.ContainsFunc(s.roots, func(x *rootRecord) bool {
		return x.scope == scope && (x.PID != r.PID || !x.start.Equal(p.StartTime))
	}) {
		return ProcessRoot{}, ErrNotOwned
	}
	if i < 0 {
		s.roots = append(s.roots, &rootRecord{ProcessRoot: ProcessRoot{ID: id.New(RootIDPrefix), Owner: owner.Plugin, PID: r.PID}, ownerPID: owner.PID, start: p.StartTime})
		i = len(s.roots) - 1
	}
	rec := s.roots[i]
	if r.Agent {
		if rec.agent && rec.scope != scope {
			return ProcessRoot{}, ErrNotOwned
		}
		rec.scope = scope
	}
	rec.WorkspaceID, rec.Label, rec.Ended, rec.registered = r.WorkspaceID, label, false, time.Now()
	rec.agent = rec.agent || r.Agent
	return rec.view(), nil
}

// PeerUnknown is deliberately the zero value. An unregistered process in
// agents/<launch-id> must never inherit the rights of an outside CLI.
type PeerKind uint8

const (
	PeerUnknown PeerKind = iota
	PeerOutside
	PeerAgent
)

type Peer struct {
	Kind  PeerKind
	Roots []string
}

func (s *Service) ClassifyPeer(pid int) Peer {
	if runtime.GOOS == "linux" {
		if pid <= 1 {
			return Peer{}
		}
		scope, start, err := proc.AgentScope(pid)
		if err != nil {
			return Peer{}
		}
		s.rootsMu.Lock()
		defer s.rootsMu.Unlock()
		var roots []string
		for _, r := range s.roots {
			if !r.agent {
				continue
			}
			if r.PID == pid && (!start.Equal(r.start) || scope != r.scope) {
				return Peer{}
			}
			if scope != "" && scope == r.scope && !r.dead && !r.Ended && r.liveScope() {
				roots = append(roots, r.ID)
			}
		}
		current, again, err := proc.AgentScope(pid)
		if err != nil || current != scope || !again.Equal(start) {
			return Peer{}
		}
		if scope == "" {
			return Peer{Kind: PeerOutside}
		}
		if len(roots) > 0 {
			return Peer{Kind: PeerAgent, Roots: roots}
		}
		return Peer{}
	}
	if pid > 0 {
		if roots, ok := s.FromAgentProcess(pid); ok {
			return Peer{Kind: PeerAgent, Roots: roots}
		}
	}
	return Peer{Kind: PeerOutside}
}

// InTerminal reports whether a process that is no agent, no plugin and not the app was started from a terminal of the owner.
func (s *Service) InTerminal(pid int) bool {
	if pid <= 1 {
		return false
	}
	home, _ := os.UserHomeDir()
	sessions, err := s.sessions.List(context.Background(), session.ListFilter{})
	if err != nil {
		s.logger.Warn("read the terminal sessions", "err", err)
	}
	return inTerminal(proc.Ancestry(pid), home, func(a proc.Ancestor) bool {
		return slices.ContainsFunc(sessions, func(t session.Session) bool {
			return t.State == session.StateRunning && t.ChildPID == a.PID && !a.Start.After(t.StartedAt.Add(startTimeSlack))
		})
	}, isMainProgram)
}

func isMainProgram(program string) bool {
	bundle := proc.BundleOf(program)
	if bundle == "" {
		return false
	}
	own, ok := proc.BundleProgram(bundle)
	return ok && own == program
}

func (r *rootRecord) liveScope() bool {
	if runtime.GOOS != "linux" {
		return true
	}
	scope, start, err := proc.AgentScope(r.PID)
	return err == nil && scope != "" && scope == r.scope && start.Equal(r.start)
}

func (s *Service) FromAgentProcess(pid int) ([]string, bool) {
	if runtime.GOOS == "linux" {
		peer := s.ClassifyPeer(pid)
		return peer.Roots, peer.Kind != PeerOutside
	}
	type agentRoot struct {
		id    string
		start time.Time
	}
	s.rootsMu.Lock()
	agents := make(map[int]agentRoot)
	for _, r := range s.roots {
		if r.agent && !r.dead {
			agents[r.PID] = agentRoot{id: r.ID, start: r.start}
		}
	}
	s.rootsMu.Unlock()
	if len(agents) == 0 {
		return nil, false
	}
	var found []string
	note := func(pid int) {
		root, ok := agents[pid]
		if !ok || slices.Contains(found, root.id) {
			return
		}
		if got, err := s.startTime(pid); err == nil && got.Equal(root.start) {
			found = append(found, root.id)
		}
	}
	if pgid, err := unix.Getpgid(pid); err == nil {
		note(pgid)
	}
	for hops := 0; pid > 1 && hops < maxAncestry; hops++ {
		note(pid)
		parent, err := proc.ParentPID(pid)
		if err != nil {
			return found, hops == 0 || len(found) > 0
		}
		pid = parent
	}
	return found, len(found) > 0
}

func (s *Service) SetRootSessions(owner RootOwner, pid int, sessions []string) error {
	s.rootsMu.Lock()
	defer s.rootsMu.Unlock()
	for _, r := range s.roots {
		if r.agent && !r.Ended && r.ownerPID == owner.PID && r.Owner == owner.Plugin && r.PID == pid {
			r.sessions = slices.Clone(sessions)
			return nil
		}
	}
	return fmt.Errorf("pid %d: %w", pid, ErrNotOwned)
}

func (s *Service) RootsHost(roots []string, session string) bool {
	s.rootsMu.Lock()
	defer s.rootsMu.Unlock()
	return slices.ContainsFunc(s.roots, func(r *rootRecord) bool {
		return !r.Ended && !r.dead && slices.Contains(roots, r.ID) && slices.Contains(r.sessions, session) && r.liveScope()
	})
}

func (s *Service) UnregisterProcess(owner RootOwner, pid int) {
	s.rootsMu.Lock()
	defer s.rootsMu.Unlock()
	for _, r := range s.roots {
		if r.ownerPID == owner.PID && r.Owner == owner.Plugin && r.PID == pid {
			r.Ended = true
		}
	}
}

func (s *Service) DropProcesses(owner RootOwner) {
	s.rootsMu.Lock()
	defer s.rootsMu.Unlock()
	s.dropped[owner] = true
	for _, r := range s.roots {
		if r.ownerPID == owner.PID && r.Owner == owner.Plugin {
			r.Ended = true
		}
	}
}

func (s *Service) ProcessRoots(workspaceID string) []ProcessRoot {
	s.rootsMu.Lock()
	defer s.rootsMu.Unlock()
	var out []ProcessRoot
	for _, r := range s.roots {
		if !r.dead && !s.alive(r) {
			r.Ended, r.dead = true, true
		}
		if workspaceID == "" || r.WorkspaceID == workspaceID {
			out = append(out, r.view())
		}
	}
	return out
}

func (s *Service) registeredRoots(byPID map[int]proc.Process, snapStart time.Time, workspaceOf map[string]string) []proc.SessionRoot {
	s.rootsMu.Lock()
	defer s.rootsMu.Unlock()
	out := make([]proc.SessionRoot, 0, len(s.roots))
	for _, r := range s.roots {
		p, ok := byPID[r.PID]
		if !(ok && p.StartTime.Equal(r.start)) && r.registered.Before(snapStart) && !s.alive(r) {
			r.Ended, r.dead = true, true
		}
		workspaceOf[r.ID] = r.WorkspaceID
		root := proc.SessionRoot{SessionID: r.ID, AgentScope: r.scope}
		if !r.Ended || (r.scope != "" && !r.dead && s.alive(r)) {
			root.RootPID, root.Owned = r.PID, true
		}
		out = append(out, root)
	}
	return out
}

func (s *Service) sweepRoots(ctx context.Context, nodes []proc.Node) {
	carried := make(map[string]bool)
	for _, n := range nodes {
		carried[n.SessionID] = true
	}
	s.rootsMu.Lock()
	reap := make(map[string]bool)
	for _, r := range s.roots {
		if r.Ended && r.orphaned && !r.reaped && carried[r.ID] {
			r.reaped, reap[r.ID] = true, true
		}
	}
	s.roots = slices.DeleteFunc(s.roots, func(r *rootRecord) bool {
		// A cached snapshot can predate the last fork of an exited agent.
		return r.Ended && !carried[r.ID] && (r.scope == "" || proc.ScopeEmpty(r.scope))
	})
	s.rootsMu.Unlock()
	if len(reap) == 0 {
		return
	}
	leftovers := slices.DeleteFunc(slices.Clone(nodes), func(n proc.Node) bool { return !reap[n.SessionID] })
	go func() {
		if _, err := proc.KillTree(context.WithoutCancel(ctx), nodeTargets(leftovers), s.killGrace); err != nil {
			s.logger.Error("kill leftovers of a deleted workspace", "err", err)
		}
	}()
}

func (s *Service) alive(r *rootRecord) bool {
	start, err := s.startTime(r.PID)
	return err == nil && start.Equal(r.start)
}

func (s *Service) withoutLiveRoots(workspaceID string, nodes []proc.Node) []proc.Node {
	s.rootsMu.Lock()
	live := make(map[string]bool, len(s.roots))
	for _, r := range s.roots {
		if r.WorkspaceID == workspaceID {
			r.orphaned = true
		}
		if !r.Ended {
			live[r.ID] = true
		}
	}
	s.rootsMu.Unlock()
	return slices.DeleteFunc(nodes, func(n proc.Node) bool { return live[n.SessionID] })
}

func ownedBy(procs []proc.Process, ownerPID, pid int) (proc.Process, bool) {
	if pid <= 1 || ownerPID <= 1 || pid == ownerPID {
		return proc.Process{}, false
	}
	byPID := make(map[int]proc.Process, len(procs))
	for _, p := range procs {
		byPID[p.PID] = p
	}
	target, ok := byPID[pid]
	for p, hops := target, 0; ok && p.PPID > 1 && hops < len(procs); hops++ {
		if p.PPID == ownerPID {
			return target, true
		}
		p, ok = byPID[p.PPID]
	}
	return proc.Process{}, false
}
