package main

import (
	"errors"
	"regexp"
	"strings"

	"clubmate/pkg/texts"
	"clubmate/plugins/agents/harness"
)

// turnEnd is how a turn ended.
type turnEnd string

const (
	endNext       turnEnd = "next"       // the next prompt of the queue goes now
	endFailed     turnEnd = "failed"     // the agent or its process gave an error
	endCancelled  turnEnd = "cancelled"  // stopped, and something still works
	endHeld       turnEnd = "held"       // a Done gate keeps the work
	endBackground turnEnd = "background" // the reply is over, and something still works or waits
	endFinished   turnEnd = "finished"   // done, also by a stop
	endStale      turnEnd = "stale"      // the facts changed while Clubmate decided: decide again
	endClosed     turnEnd = "closed"     // the session was closed in the turn

	tailAll     = "all"
	tailStopped = "all, cancelled"
	tailGate    = "gate only"
)

// endFacts is what is known when the agent is done with a turn.
type endFacts struct {
	NotSent   bool // the prompt surely did not reach the agent
	Resent    bool // it came back once before
	Closed    bool
	Failed    bool
	Broke     bool // the process went away in the turn
	Cancelled bool
	Runs      bool // a prompt waits in the queue and may go
	Now       bool // the person sent that prompt to go at once, so a stop does not hold it
	Works     bool // a background command, a cycle of the agent or a request to the person goes on
	Planned   bool // the Done gates were asked
	Held      bool
	Stale     bool
}

// turnVerdict is what follows from the end of a turn. Every way to end a turn takes it from settle.
type turnVerdict struct {
	End    turnEnd
	Tell   bool   // publish the end
	Notify bool   // notify the person, unless Clubmate tries the network again
	Tail   string // which last actions follow, empty for none
}

func settle(f endFacts) turnVerdict {
	gate := ""
	if f.Cancelled {
		gate = tailGate
	}
	switch {
	case f.Closed && f.Failed:
		return turnVerdict{End: endClosed, Tail: tailGate}
	case f.Closed:
		return turnVerdict{End: endClosed, Tail: gate}
	case f.NotSent && !f.Resent && !f.Cancelled:
		return turnVerdict{End: endNext}
	case f.Failed:
		return turnVerdict{End: endFailed, Tell: true, Notify: f.Broke || !f.Cancelled, Tail: tailGate}
	case f.Runs && (!f.Cancelled || f.Now):
		return turnVerdict{End: endNext, Tell: true, Tail: gate}
	case f.Works && f.Cancelled:
		return turnVerdict{End: endCancelled, Tell: true, Tail: gate}
	case f.Works:
		return turnVerdict{End: endBackground, Tell: true}
	case !f.Planned || f.Stale:
		return turnVerdict{End: endStale}
	case f.Held:
		return turnVerdict{End: endHeld}
	case f.Cancelled:
		return turnVerdict{End: endFinished, Tell: true, Tail: tailStopped}
	}
	return turnVerdict{End: endFinished, Tell: true, Notify: true, Tail: tailAll}
}

// planHolds says if a plan keeps the work of a done turn, and if the plan is older than what the record says now.
func planHolds(p donePlan, heldGate string, prior *heldTurn, paused bool) (held, stale bool) {
	work := p.held != nil || p.carry != ""
	if work && (p.seen != heldGate || paused || prior != p.from) {
		return false, true
	}
	return p.held != nil || p.stop && prior != nil, false
}

// retryReason is the error that a turn may go on after at once, on the same process.
func retryReason(err error, night bool) (string, bool) {
	rpcErr, ok := errors.AsType[*harness.Error](err)
	if !ok || rpcErr.Code != harness.CodeInternal || night {
		return "", false
	}
	if f, typed := classifyFailure(err); typed && f.retry != retryInTurn {
		return "", false
	}
	return texts.FirstLine(rpcErr.Message), true
}

// supersededBy says if the error names only the calls that a prompt sent into the turn replaced.
func supersededBy(err error, stuck *regexp.Regexp, superseded map[string]bool) bool {
	rpcErr, ok := errors.AsType[*harness.Error](err)
	if !ok || rpcErr.Code != harness.CodeInternal {
		return false
	}
	m := stuck.FindStringSubmatch(texts.FirstLine(rpcErr.Message))
	if m == nil {
		return false
	}
	for id := range strings.SplitSeq(m[1], ", ") {
		if !superseded[id] {
			return false
		}
	}
	return true
}

// tailLeft is what a start of the plugin does for a marked end.
type tailLeft struct {
	Run    bool // the last actions run again
	Tell   bool
	Notify bool
}

// leftOf drops the mark of an end that a newer turn came after: that turn has its own last actions.
func leftOf(t turnTail, turn int, status string, end *turnMark, notified int) tailLeft {
	if t.Turn != turn {
		return tailLeft{}
	}
	told := end != nil && !end.At.Before(t.At)
	stopped := t.How == tailStopped || told && end.Stopped
	over := status == statusDone || status == statusError
	return tailLeft{Run: true, Tell: over && !told, Notify: over && !stopped && notified != t.Turn}
}
