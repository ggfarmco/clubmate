package main

// rowEdge is the tone of the gradient at the right edge of a session row: what runs, what waits for the user, and the last
// result while nobody opened it (unread). Every other row has none, so that a colour means "live or new to you".
func rowEdge(row sessionRow) (tone string, unread bool) {
	rec := *row.Rec
	if rec.closed() || row.Group == groupPaused || rec.LimitWait.pausing() {
		return "", false
	}
	display := displayStatus(rec, row.Children)
	switch {
	case askHolding(rec) && rec.Status != statusError:
		return statusTones[statusRunning], false
	case display != statusError && display != statusDone && display != statusReview:
		return statusTones[display], false
	case !rec.EndWords.New():
		return "", false
	case display == statusError:
		return toneDanger, true
	}
	return toneSuccess, true
}
