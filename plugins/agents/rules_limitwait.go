package main

import (
	"time"

	"clubmate/plugins/agents/internal/limits"
	"clubmate/plugins/agents/internal/turntimes"
	"clubmate/plugins/internal/agentsapi"
)

type limitPlan struct {
	prev   *limitWait
	wait   *limitWait
	stop   *turntimes.LimitStop
	giveUp bool
}

type limitFacts struct {
	failure turnFailure
	refused refusedTurn
	prev    *limitWait
	turn    int
	at      time.Time
	now     time.Time
	margin  time.Duration
}

// readLimit reads a refusal. The time comes from its text, else from the quota that refused, never from another one.
func readLimit(f turnFailure, t refusedTurn, now time.Time) (limits.Refusal, agentsapi.LimitOf, string, bool) {
	if f.kind != failureQuota {
		return limits.Refusal{}, agentsapi.LimitOf{}, "", false
	}
	r, ok := limits.ReadRefusal(f.title, now)
	if !ok {
		r.Reset = limits.RetryTime(f.title, now)
	}
	of, q := t.quotaBy(r.Name)
	if r.Reset.IsZero() && (ok || f.typed) {
		r.Reset = limits.ResetOf(q, now)
	}
	return r, of, spentWindow(q, now), ok || f.typed || !r.Reset.IsZero()
}

func planLimit(f limitFacts) limitPlan {
	plan := limitPlan{prev: f.prev}
	r, of, window, ok := readLimit(f.failure, f.refused, f.now)
	if !ok {
		return plan
	}
	if !r.Money {
		plan.stop = &turntimes.LimitStop{Turn: f.turn, At: f.at, Name: r.Name, Reset: r.Reset.UTC()}
	}
	if r.Reset.IsZero() {
		return plan
	}
	attempts := 1
	if f.prev != nil && f.prev.Fired {
		attempts = f.prev.Attempts + 1
	}
	if attempts > limitMaxAttempts {
		plan.giveUp = true
		return plan
	}
	plan.wait = &limitWait{At: r.Reset.Add(f.margin), Reset: r.Reset, Name: r.Name, Window: window, Since: f.at.UTC(), Attempts: attempts, LimitOf: of}
	if plan.stop != nil {
		plan.stop.Next = plan.wait.At.UTC()
	}
	return plan
}

type limitStep int

const (
	limitStays limitStep = iota
	limitDrops
	limitContinues
)

// dueStep looks only at the time of this wait. It came from the session's own quota, so the reset of another one moves nothing.
func (w *limitWait) dueStep(rests bool, now time.Time) limitStep {
	switch {
	case !w.pausing() || w.At.After(now.Add(limitDueSlack)):
		return limitStays
	case rests:
		return limitContinues
	}
	return limitDrops
}

// restsOnLimit reports whether the session still stands where its limit stopped it.
func (r record) restsOnLimit(busy bool) bool {
	return r.Status == statusError && !busy
}
