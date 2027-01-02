package main

import "clubmate/plugins/agents/internal/docthreads"

// Why a request about a document stands still. The page draws the words as they are.
const (
	docWaitsQuestion = "question"
	docWaitsSignIn   = "signIn"
	docWaitsLimit    = "limit"
	docWaitsError    = "error"
	docWaitsStopped  = "stopped"
	docWaitsHeld     = "held"
)

// docFacts is what a session knows about one request and about itself. It is read under one lock.
type docFacts struct {
	Queued    bool
	AfterTool bool
	Unsure    bool
	MayRun    bool
	// Sent is the record of the request at the agent, and Known says that the queue took its id once.
	Sent  *docSent
	Known bool

	Runs      bool // a turn runs
	Active    bool // the session works or waits for somebody
	AsksOwner bool // what it waits for is a person
	Prepares  bool // the request is on its way out of the queue
	SignIn    bool
	Limit     bool
	Until     string // when the limit ends, empty when nobody knows
	Failed    bool   // the last turn ended with an error
	Stopped   bool   // a person stopped the last turn
}

// docPlace says where a request is.
func docPlace(f docFacts) string {
	switch {
	case f.Queued && f.AfterTool:
		return docthreads.PlaceAfterTool
	case f.Queued:
		return docthreads.PlaceQueued
	case f.Unsure && f.MayRun:
		return docthreads.PlaceUnsure
	case f.Unsure:
		return docthreads.PlaceNoRight
	case f.Sent != nil && f.Sent.End == "":
		return docthreads.PlaceGoing
	case f.Sent != nil:
		return docthreads.PlaceOver
	case f.Known:
		return docthreads.PlaceRemoved
	}
	return docthreads.PlaceNew
}

// docWaits says why the author does not go on with a request, in the order of what a person has to do about it.
func docWaits(f docFacts) (code, words string) {
	switch {
	case f.Active && f.AsksOwner:
		return docWaitsQuestion, "Claude waits for your answer in its session"
	case f.SignIn:
		return docWaitsSignIn, "Waits until you sign in"
	case f.Limit && f.Until != "":
		return docWaitsLimit, "Waits for the usage limit until " + f.Until
	case f.Limit:
		return docWaitsLimit, "Waits for the usage limit"
	case f.Runs || f.Prepares || !f.Queued:
		return "", ""
	case f.Failed:
		return docWaitsError, "Not sent. The last turn of the session failed"
	case f.Stopped:
		return docWaitsStopped, "Not sent. The session was stopped"
	case f.Active:
		// A background command of the last turn still runs, and the request goes at its own time.
		return "", ""
	}
	return docWaitsHeld, heldNote
}

// docWayOf keeps a request out of the running turn until its check: it waits as for the end of a call, also when none runs.
// A queued one does not start the queue.
func docWayOf(way sendWay, queued bool) sendWay {
	switch {
	case way == sendSteer:
		return sendAfterCall
	case queued:
		return sendWait
	}
	return way
}

// docStands says that a session does not take a request that nobody pressed: a person, a sign-in or a limit has to come first.
func docStands(waits string) bool {
	switch waits {
	case docWaitsError, docWaitsStopped, docWaitsSignIn, docWaitsLimit:
		return true
	}
	return false
}

// docStep is what follows a check of a request when the facts of the session are read again.
type docStep int

const (
	docGoes   docStep = iota // the request goes now
	docAgain                 // the facts changed since the check, so it is checked again
	docStays                 // the request waits for another moment
	docRefuse                // the module took the request back
)

// docMoment is a session at the moment when a request could go to the agent.
type docMoment struct {
	Turn  int
	Epoch int
	Calls int  // the tool calls that began so far
	Open  bool // a tool call runs
	Free  bool // the request still stands first, and the session takes it
}

// docStepOf compares the moment before a check with the one after it. A call that began meanwhile can have changed the file.
func docStepOf(before, now docMoment, fresh bool) docStep {
	switch {
	case !now.Free || now.Open || now.Turn != before.Turn || now.Epoch != before.Epoch:
		return docStays
	case now.Calls != before.Calls || !fresh:
		return docAgain
	}
	return docGoes
}
