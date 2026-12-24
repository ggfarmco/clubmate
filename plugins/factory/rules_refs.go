package main

import (
	"cmp"
	"time"
)

const (
	refInProgress = "In progress"
	refDraft      = "Draft"
	refDone       = "Done"
	refReverted   = "Reverted"
	refWontDo     = "Won't do"

	iconRefRuns  = "play.circle"
	iconRefDone  = "checkmark"
	iconRefDraft = "stop.circle"
	iconRefGone  = "square.grid.3x2"

	refNoBoard = "Board unavailable on this Mac"

	dayYearLayout = "Jan 2, 2006"
)

func refState(c Card, log []spell, now time.Time) (word, icon string) {
	switch {
	case c.State == stateWontDo:
		return cmp.Or(endStates[endedWhy(c)], refWontDo), iconClose
	case c.State == stateDone && c.Landing != nil && !c.Landing.RevertedAt.IsZero():
		return joinRow(refReverted, refDate(c.Landing.RevertedAt, now)), iconRevert
	case c.State == stateDone:
		return joinRow(refDone, refDate(doneAt(c, log), now)), iconRefDone
	case c.Draft:
		return refDraft, iconRefDraft
	}
	return refInProgress, iconRefRuns
}

func doneAt(c Card, log []spell) time.Time {
	if c.Landing != nil && !c.Landing.At.IsZero() {
		return c.Landing.At
	}
	if len(log) == 0 {
		return time.Time{}
	}
	return log[len(log)-1].At
}

func refDate(at, now time.Time) string {
	if at.IsZero() {
		return ""
	}
	at, now = at.In(time.Local), now.In(time.Local)
	if at.Year() != now.Year() {
		return at.Format(dayYearLayout)
	}
	return at.Format(dayLayout)
}

func refElsewhere(workspace string, deleted bool) string {
	switch {
	case deleted:
		return "Its workspace was deleted"
	case workspace == "":
		return "Opens only in another workspace"
	}
	return "Opens only in workspace \u201c" + workspace + "\u201d"
}
