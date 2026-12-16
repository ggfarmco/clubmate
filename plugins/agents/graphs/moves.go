package graphs

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

type Move struct {
	Node      string    `json:"node"`
	Cause     int       `json:"cause"`
	Edge      int       `json:"edge"`
	User      bool      `json:"user,omitempty"`
	Fired     []int     `json:"fired,omitempty"`
	End       string    `json:"end,omitempty"`
	At        time.Time `json:"at"`
	Turn      int       `json:"turn,omitempty"`
	Open      bool      `json:"open,omitempty"`
	Failed    bool      `json:"failed,omitempty"`
	Continues bool      `json:"continues,omitempty"`
	Recheck   bool      `json:"recheck,omitempty"`
	Step      *StepMove `json:"step,omitempty"`
	Held      bool      `json:"held,omitempty"`
	Ended     time.Time `json:"ended,omitzero"`
	Reply     string    `json:"reply,omitempty"`
	Unsent    bool      `json:"unsent,omitempty"`
	Asks      bool      `json:"asks,omitempty"`
	Said      string    `json:"said,omitempty"`
	Summary   string    `json:"summary,omitempty"`
}

type FirstFail struct {
	ExitCode int    `json:"exitCode"`
	Tail     string `json:"tail,omitempty"`
}

type StepMove struct {
	Status     string     `json:"status"`
	Outcome    string     `json:"outcome,omitempty"`
	Reason     string     `json:"reason,omitempty"`
	ExitCode   *int       `json:"exitCode,omitempty"`
	AllowedBy  string     `json:"allowedBy,omitempty"`
	Dir        string     `json:"dir,omitempty"`
	Command    string     `json:"command,omitempty"`
	Tail       string     `json:"tail,omitempty"`
	Lines      int        `json:"lines,omitempty"`
	Output     string     `json:"output,omitempty"`
	WaitingAt  time.Time  `json:"waitingAt,omitzero"`
	StartedAt  time.Time  `json:"startedAt,omitzero"`
	EndedAt    time.Time  `json:"endedAt,omitzero"`
	Duration   int64      `json:"durationMs,omitempty"`
	CheckFiles []string   `json:"checkFilesChanged,omitempty"`
	PID        int        `json:"pid,omitempty"`
	ProcStart  time.Time  `json:"procStart,omitzero"`
	Note       string     `json:"note,omitempty"`
	Tree       string     `json:"tree,omitempty"`
	FirstFail  *FirstFail `json:"firstFail,omitempty"`
}

func (r *Run) startMove(node string, now time.Time) {
	r.Moves = append(r.Moves, Move{Node: node, Cause: -1, Edge: -1, At: now, Open: true})
}

func (r *Run) endTurn(p agentsapi.Turn, now time.Time) int {
	n := r.nodeBySession(p.Session)
	if n == nil || !turnOver(p) {
		return -1
	}
	i := r.closeMove(n.ID, p.Turn, now)
	if i < 0 {
		r.Moves = append(r.Moves, Move{Node: n.ID, Cause: -1, Edge: -1, User: true, At: now, Turn: p.Turn})
		i = len(r.Moves) - 1
	}
	r.Moves[i].Failed = p.Status == "error"
	r.Moves[i].Continues = r.Moves[i].Failed && p.Continues
	if r.Spec == nil {
		return i
	}
	for e, edge := range r.Spec.Edges {
		if edge.From == n.ID && edgeMatchesTurn(r.Spec, edge, p) {
			r.fire(i, e, now)
		}
	}
	return i
}

func (r *Run) outcome(node, outcome string, now time.Time, late time.Duration) {
	if r.Spec == nil {
		return
	}
	i := r.oldestOpen(node)
	if i < 0 {
		i = r.lateMove(node, now, late)
	}
	if i < 0 {
		r.startMove(node, now)
		i = len(r.Moves) - 1
		r.Moves[i].User = true
	}
	for e, edge := range r.Spec.Edges {
		if edge.From == node && edge.On == onOutcome && edge.Outcome == outcome {
			r.fire(i, e, now)
		}
	}
	if spec := r.Spec.node(node); spec != nil && slices.Contains(spec.End, outcome) {
		r.Moves[i].End = outcome
	}
}

func (r *Run) fire(cause, edge int, now time.Time) {
	r.Moves[cause].Fired = append(r.Moves[cause].Fired, edge)
	r.Moves = append(r.Moves, Move{Node: r.Edges[edge].To, Cause: cause, Edge: edge, At: now, Open: true})
}

func (r *Run) lastEdges() []int {
	var open []int
	last := -1
	for _, m := range r.Moves {
		if m.Edge < 0 {
			continue
		}
		last = m.Edge
		if m.Open && r.Status == statusRunning && !slices.Contains(open, m.Edge) {
			open = append(open, m.Edge)
		}
	}
	if len(open) == 0 && last >= 0 {
		return []int{last}
	}
	return open
}

func (r *Run) edgeCounts() []int {
	counts := make([]int, len(r.Edges))
	for _, m := range r.Moves {
		if m.Edge >= 0 && m.Edge < len(counts) {
			counts[m.Edge]++
		}
	}
	return counts
}

func (r *Run) lateMove(node string, now time.Time, late time.Duration) int {
	var began time.Time
	if n := r.node(node); n != nil {
		began = n.Began
	}
	for i := len(r.Moves) - 1; i >= 0; i-- {
		m := r.Moves[i]
		if m.Node != node {
			continue
		}
		if m.Open || m.User || m.Ended.IsZero() || now.Sub(m.Ended) > late || began.After(m.Ended) || r.moveOutcome(m) != "" {
			return -1
		}
		return i
	}
	return -1
}

func (r *Run) lastEnded(node string) time.Time {
	var last time.Time
	for _, m := range r.Moves {
		if m.Node == node && m.Ended.After(last) {
			last = m.Ended
		}
	}
	return last
}

func (r *Run) oldestOpen(node string) int {
	return slices.IndexFunc(r.Moves, func(m Move) bool { return m.Node == node && m.Open })
}

func (r *Run) closeMove(node string, turn int, now time.Time) int {
	i := r.oldestOpen(node)
	if i >= 0 {
		r.Moves[i].Open, r.Moves[i].Turn, r.Moves[i].Ended = false, turn, now
	}
	return i
}

func (r *Run) agentMoves(node string) (outcome string, spent time.Duration, open time.Time) {
	for _, m := range r.Moves {
		switch {
		case m.Node != node:
		case m.Open:
			open = m.At
		default:
			if !m.Ended.IsZero() {
				spent += m.Ended.Sub(m.At)
			}
			outcome = r.moveOutcome(m)
		}
	}
	return outcome, spent, open
}

func (r *Run) moveOutcome(m Move) string {
	if m.End != "" {
		return m.End
	}
	for _, e := range m.Fired {
		if e < len(r.Edges) && r.Edges[e].On == onOutcome {
			return r.Edges[e].Outcome
		}
	}
	return ""
}

func (r *Run) errorEnded(i int) bool {
	if r.Gate || r.Spec == nil || i < 0 || i >= len(r.Moves) || len(r.Held) > 0 {
		return false
	}
	m := r.Moves[i]
	if !m.Failed || m.Continues || len(m.Fired) > 0 || r.Spec.hasEdge(m.Node, onError) {
		return false
	}
	return !slices.ContainsFunc(r.Moves, func(m Move) bool { return m.Open })
}

func (r *Run) outcomeDue(now time.Time, late time.Duration) time.Duration {
	var due time.Duration
	for _, m := range r.Moves {
		n := r.Spec.node(m.Node)
		if n != nil && (r.Spec.hasEdge(m.Node, onOutcome) || len(n.End) > 0) && m.Step == nil && !m.User && !m.Ended.IsZero() && r.moveOutcome(m) == "" {
			due = max(due, late-now.Sub(m.Ended))
		}
	}
	return due
}

func failureReason(node, reply string) string {
	if reply = strings.TrimSpace(reply); reply == "" {
		return fmt.Sprintf(reasonNodeFail, node)
	}
	return fmt.Sprintf(reasonNodeError, node, clip(reply, errorKeep))
}

func turnOver(p agentsapi.Turn) bool {
	return p.Status == "done" || p.Status == "error" || p.Status == agentsapi.StatusClosed
}

func edgeMatchesTurn(g *Graph, e Edge, p agentsapi.Turn) bool {
	switch e.On {
	case onDone:
		return p.Status == "done" && (!p.Asks || !g.hasEdge(e.From, onAsks))
	case onAsks:
		return p.Status == "done" && p.Asks
	case onError:
		return p.Status == "error"
	}
	return false
}
