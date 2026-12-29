package proc

import (
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/contract"
)

const sessionEnvPrefix = "CLUBMATE_SESSION_ID="

type SessionRoot struct {
	SessionID  string
	AgentScope string
	RootPID    int
	PGID       int
	Owned      bool
}

type Node = contract.ProcessNode

type procKey struct {
	pid   int
	start time.Time
}

type Tracker struct {
	readEnv func(pid int) ([]string, error)
	self    map[int]bool

	mu       sync.Mutex
	sessions map[procKey]string
	markers  map[procKey]string
}

func NewTracker(readEnv func(pid int) ([]string, error), self ...int) *Tracker {
	selfSet := make(map[int]bool, len(self))
	for _, pid := range self {
		selfSet[pid] = true
	}
	return &Tracker{
		readEnv:  readEnv,
		self:     selfSet,
		sessions: make(map[procKey]string),
		markers:  make(map[procKey]string),
	}
}

func (t *Tracker) Attribute(procs []Process, roots []SessionRoot) []Node {
	t.mu.Lock()
	defer t.mu.Unlock()

	rootByPGID := make(map[int]string, len(roots))
	rootByPID := make(map[int]string)
	rootIDs := make(map[string]bool, len(roots))
	owned := make(map[string]bool)
	byScope := make(map[string]string)
	for _, r := range roots {
		// Scoped roots cannot be claimed by an environment marker, cached
		// attribution or process ancestry. Keep tracking orphans for cleanup.
		if r.AgentScope != "" {
			byScope[r.AgentScope] = r.SessionID
			owned[r.SessionID] = r.Owned
			continue
		}
		rootIDs[r.SessionID] = true
		if r.PGID > 1 {
			rootByPGID[r.PGID] = r.SessionID
		}
		if r.Owned && r.RootPID > 1 {
			rootByPID[r.RootPID] = r.SessionID
			owned[r.SessionID] = true
		}
	}

	present := make(map[procKey]bool, len(procs))
	owner := make(map[int]string)
	noInherit := make(map[int]bool)
	for _, p := range procs {
		key := keyOf(p)
		present[key] = true
		if t.self[p.PID] {
			continue
		}
		if len(byScope) > 0 {
			scope, start, err := AgentScope(p.PID)
			if err != nil || !start.Equal(p.StartTime) {
				noInherit[p.PID] = true
				continue
			}
			if scope != "" {
				noInherit[p.PID] = true
				if id, ok := byScope[scope]; ok {
					owner[p.PID] = id
				}
				continue
			}
		}
		if id, ok := rootByPID[p.PID]; ok {
			owner[p.PID] = id
			continue
		}
		if id, ok := t.directSession(key, p, rootByPGID, rootIDs); ok {
			owner[p.PID] = id
		}
	}

	for changed := true; changed; {
		changed = false
		for _, p := range procs {
			if t.self[p.PID] || noInherit[p.PID] {
				continue
			}
			if _, ok := owner[p.PID]; ok {
				continue
			}
			if id, ok := owner[p.PPID]; ok && rootIDs[id] {
				owner[p.PID] = id
				changed = true
			}
		}
	}

	nodes := t.collect(procs, owner, owned, noInherit)
	t.prune(present)
	markDuplicates(nodes)
	sortNodes(nodes)
	return nodes
}

func (t *Tracker) directSession(key procKey, p Process, rootByPGID map[int]string, rootIDs map[string]bool) (string, bool) {
	if id, ok := t.sessions[key]; ok {
		return id, true
	}
	if id, ok := rootByPGID[p.PGID]; ok {
		return id, true
	}
	if id := t.marker(key, p.PID); rootIDs[id] {
		return id, true
	}
	return "", false
}

func (t *Tracker) marker(key procKey, pid int) string {
	if id, ok := t.markers[key]; ok {
		return id
	}
	id := ""
	if env, err := t.readEnv(pid); err == nil {
		id = markerFrom(env)
	}
	t.markers[key] = id
	return id
}

func (t *Tracker) collect(procs []Process, owner map[int]string, owned map[string]bool, noInherit map[int]bool) []Node {
	var nodes []Node
	for _, p := range procs {
		id, ok := owner[p.PID]
		if !ok {
			continue
		}
		if !noInherit[p.PID] {
			t.sessions[keyOf(p)] = id
		}
		// A Linux subreaper (for example systemd --user) can adopt a
		// detached process instead of PID 1. Only the top of each remaining
		// branch has a parent outside the ended launch scope.
		orphan := p.PPID == 1
		if !orphan && !owned[id] && noInherit[p.PID] && owner[p.PPID] != id {
			// An incomplete snapshot alone cannot authorize orphan cleanup.
			parentScope, _, err := AgentScope(p.PPID)
			orphan = err == nil && parentScope == ""
		}
		nodes = append(nodes, Node{Process: p, SessionID: id, Orphan: orphan && !owned[id]})
	}
	return nodes
}

func (t *Tracker) prune(present map[procKey]bool) {
	for key := range t.sessions {
		if !present[key] {
			delete(t.sessions, key)
		}
	}
	for key := range t.markers {
		if !present[key] {
			delete(t.markers, key)
		}
	}
}

func markDuplicates(nodes []Node) {
	type commKey struct{ session, comm string }
	members := make(map[commKey]map[int]bool, len(nodes))
	for _, n := range nodes {
		k := commKey{n.SessionID, n.Process.Comm}
		if members[k] == nil {
			members[k] = make(map[int]bool)
		}
		members[k][n.Process.PID] = true
	}
	instances := make(map[commKey]int, len(members))
	for _, n := range nodes {
		k := commKey{n.SessionID, n.Process.Comm}
		if !members[k][n.Process.PPID] {
			instances[k]++
		}
	}
	for i := range nodes {
		nodes[i].Duplicate = instances[commKey{nodes[i].SessionID, nodes[i].Process.Comm}] > 1
	}
}

func sortNodes(nodes []Node) {
	slices.SortFunc(nodes, func(a, b Node) int {
		if c := strings.Compare(a.SessionID, b.SessionID); c != 0 {
			return c
		}
		return a.Process.PID - b.Process.PID
	})
}

func markerFrom(env []string) string {
	for _, e := range env {
		if id, ok := strings.CutPrefix(e, sessionEnvPrefix); ok {
			return id
		}
	}
	return ""
}

func keyOf(p Process) procKey {
	return procKey{pid: p.PID, start: p.StartTime}
}
