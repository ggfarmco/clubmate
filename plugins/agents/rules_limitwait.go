package main

import (
	"slices"
	"time"

	"clubmate/plugins/internal/automation"
)

// limitMove is what a wait for a usage limit does now.
type limitMove int

const (
	limitNotDue limitMove = iota
	limitGoOn
	limitHeld
	limitAskAgain
)

// limitFacts is what cron said about the job of a wait. Known is false when cron gave no answer.
// Asked means that this job itself fired or that the user pressed Run now on it.
type limitFacts struct {
	Job   *cronJobRef
	Known bool
	Asked bool
}

// limitMoveOf holds the sessions of a paused job. A pause is the open span of the job and not its enabled flag:
// a one-shot job that failed is not enabled either, and its sessions go on.
func limitMoveOf(w limitWait, f limitFacts, now time.Time) limitMove {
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
