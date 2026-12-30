package main

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

// turnTail marks a turn whose last actions are not all done, so a start of the plugin does them again.
type turnTail struct {
	Turn int `json:"turn"`
	// How is what is left: "all", "all, cancelled" or "gate only".
	How string `json:"how"`
	// At tells two ends of one turn apart: a background command ends its turn a second time.
	At time.Time `json:"at"`
	// Freed is the held work that this end released. The line about it in the history of the gate is the first action.
	Freed *freedHold `json:"freed,omitempty"`
}

type freedHold struct {
	Held heldTurn `json:"held"`
	By   string   `json:"by"`
}

func freed(prior *heldTurn, by string) *freedHold {
	if prior == nil || by == "" {
		return nil
	}
	return &freedHold{Held: *prior, By: by}
}

// tailWaits is what the mark of an end still waits for. It is not stored: after a restart all the last actions run again.
type tailWaits struct {
	broke   string    // why the process of the running turn went away
	notice  bool      // the notification about the last end is not out yet
	over    *turnTail // the end whose last actions are done and whose notification is not out
	handoff *turnTail // the end whose handoff waits for the next try
}

// keepTail marks the end under the lock that ends the turn, so one write stores both.
func (r *record) keepTail(v turnVerdict, turn int, f *freedHold) turnTail {
	t := turnTail{Turn: turn, How: v.Tail, At: time.Now().UTC(), Freed: f}
	if v.Tail != "" {
		r.Tail, r.after.over = &t, nil
		r.notNotified()
	}
	return t
}

func (q *turnQueueSection) dropTail(t turnTail) bool {
	if q.Tail == nil || q.Tail.Turn != t.Turn || !q.Tail.At.Equal(t.At) {
		return false
	}
	q.Tail = nil
	return true
}

// leaveTail removes the mark of a session that another one continues: its last actions are not due any more.
func (q *turnQueueSection) leaveTail() {
	q.Tail, q.after = nil, tailWaits{}
}

// overTail removes the mark of this end and never of another one. A notification that is not out yet keeps the mark, and so does
// a handoff that waits for its next try.
func (q *turnQueueSection) overTail(t turnTail) bool {
	switch {
	case q.after.handoff != nil && q.after.handoff.At.Equal(t.At):
		return false
	case q.after.notice:
		q.after.over = &t
		return false
	}
	return q.dropTail(t)
}

// handoffLater keeps the mark of the last end until the next try of its handoff.
func (q *turnQueueSection) handoffLater() { q.after.handoff = q.Tail }

func (q *turnQueueSection) takeHandoff() *turnTail {
	t := q.after.handoff
	q.after.handoff = nil
	return t
}

func (q *turnQueueSection) processGone(reason string) { q.after.broke = reason }

func (q *turnQueueSection) noticeWaits() { q.after.notice = true }

func (q *turnQueueSection) noticeOver() bool {
	over := q.after.over
	q.after.notice, q.after.over = false, nil
	return over != nil && q.dropTail(*over)
}

func (s *session) tailDone(t turnTail) {
	s.mu.Lock()
	gone := s.rec.overTail(t)
	s.mu.Unlock()
	if gone {
		s.changed(changeUpdate, true)
	}
}

func (a *app) doneTail(s *session, v turnVerdict, t turnTail, ended agentsapi.Turn) {
	a.tellEnd(s, v, ended)
	s.changed(changeStatus, true)
	if v.Notify {
		a.notifyEnd(s, ended)
	}
	a.runTail(s, t, false)
}

// tellEnd stores the end with its mark before the first of the last actions. They run also when the write failed.
func (a *app) tellEnd(s *session, v turnVerdict, ended agentsapi.Turn) {
	if v.Tell {
		s.turned(ended)
	}
	if v.Tail != "" {
		a.notes.persist(a.host.Own("save the end of a turn"), s)
	}
	quotasPart(a).turnEnded(s.snapshot().Agent)
}

// runTail is the only place with the last actions of a turn. Each of them may start twice and has one result.
func (a *app) runTail(s *session, t turnTail, again bool) {
	if t.How == "" {
		return
	}
	if f := t.Freed; f != nil {
		a.logReleased(s, f.Held, f.By, t.key(s.snapshot().ID))
	}
	if t.How == tailGate {
		a.gateTurnEnded(s, false)
		s.tailDone(t)
		return
	}
	stopped := t.How == tailStopped
	a.markReview(s)
	if !again || !factsKept(s.log, t) {
		a.recordFacts(s, true)
	}
	a.gateTurnEnded(s, !stopped)
	a.cleanupChild(s)
	a.closeVanishedChildren(s)
	a.handoffTail(s, stopped, &t)
}

func (t turnTail) key(session string) string {
	return session + "/" + strconv.Itoa(t.Turn) + "/" + strconv.FormatInt(t.At.UnixNano(), 10)
}

type turnTails struct {
	app *app
}

func tailsPart(a *app) turnTails { return turnTails{app: a} }

// resumeTails finishes the last actions that a stop of the plugin cut short. It waits until the plugin is ready: they start turns.
func (t turnTails) resumeTails(context.Context) {
	var left []*session
	for _, s := range t.app.allSessions() {
		if s.snapshot().Tail != nil {
			left = append(left, s)
		}
	}
	if len(left) == 0 {
		return
	}
	go func() {
		select {
		case <-t.app.loaded:
		case <-t.app.quit:
			return
		}
		for _, s := range left {
			t.app.resumeTail(s)
		}
	}()
}

func (a *app) resumeTail(s *session) {
	s.mu.Lock()
	s.loadLocked()
	t := s.rec.Tail
	if t == nil {
		s.mu.Unlock()
		return
	}
	left, ended := leftOf(*t, s.turn, s.rec.Status, s.rec.LastEnd, s.rec.NotifiedTurn), s.turnLocked()
	s.mu.Unlock()
	if !left.Run {
		if f := t.Freed; f != nil {
			a.logReleased(s, f.Held, f.By, t.key(s.snapshot().ID))
		}
		s.tailDone(*t)
		return
	}
	ended.Stopped = t.How == tailStopped
	a.tellEnd(s, turnVerdict{Tell: left.Tell}, ended)
	if left.Notify {
		a.notifyEnd(s, ended)
	}
	a.runTail(s, *t, true)
}

type unsentPayload struct {
	Prompt string `json:"prompt"`
}

// applyUnsent takes back a prompt that the journal calls sent and that did not reach the agent.
func (s *transcriptState) applyUnsent(turn int, payload json.RawMessage) {
	var p unsentPayload
	if json.Unmarshal(payload, &p) != nil {
		return
	}
	i, ok := s.index[key(entryUser, promptEntryID(turn))]
	if !ok {
		return
	}
	s.entries = slices.Delete(s.entries, i, i+1)
	reindex(s.index, s.entries)
	// An agent that got no prompt has no thread that it could open again.
	s.prompted = slices.ContainsFunc(s.entries, func(en *entry) bool { return en.Kind == entryUser })
}
