package main

import (
	"slices"
	"time"

	"clubmate/plugins/agents/internal/limits"
	"clubmate/plugins/agents/internal/turntimes"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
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

// restsOnLimit reports whether the session still stands where its limit stopped it.
func (r record) restsOnLimit(busy bool) bool {
	return r.Status == statusError && !r.closed() && !busy
}

// limitMove is what a wait for a usage limit does now.
type limitMove int

const (
	limitNotDue limitMove = iota
	limitGoOn
	limitHeld
	limitAskAgain
)

// limitJobFacts is what cron said about the job of a wait. Known is false when cron gave no answer.
// Asked means that this job itself fired or that the user pressed Run now on it.
type limitJobFacts struct {
	Job   *cronJobRef
	Known bool
	Asked bool
}

// limitMoveOf looks only at the time of this wait. It came from the session's own quota, so the reset of another one moves nothing.
// It holds the sessions of a paused job. A pause is the open span of the job and not its enabled flag:
// a one-shot job that failed is not enabled either, and its sessions go on.
func limitMoveOf(w limitWait, f limitJobFacts, now time.Time) limitMove {
	switch {
	case w.Fired || w.At.After(now.Add(limitDueSlack)):
		return limitNotDue
	case f.Asked:
		return limitGoOn
	case !f.Known:
		return limitAskAgain
	case f.Job == nil && w.Paused, f.Job != nil && f.Job.paused():
		return limitHeld
	}
	return limitGoOn
}

func (c cronJobRef) paused() bool {
	_, open := automation.OpenSpan(c.Paused)
	return open
}

// limitJobOf finds the job of a wait. A wait that has no job id yet finds it by its time.
func limitJobOf(w limitWait, jobs []cronJobRef) *cronJobRef {
	i := slices.IndexFunc(jobs, func(c cronJobRef) bool {
		return c.ID == w.Job || w.Job == "" && limitJobAt(c) == limitJobTime(w.At)
	})
	if i < 0 {
		return nil
	}
	return &jobs[i]
}

func limitJobTime(at time.Time) string {
	return at.UTC().Format(time.RFC3339)
}

// limitAskDelay is the time to the next look at the waits, after this many failures in a row.
func limitAskDelay(failures int) time.Duration {
	switch failures {
	case 1:
		return 5 * time.Second
	case 2:
		return 10 * time.Second
	}
	return time.Minute
}
