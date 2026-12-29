package main

import "clubmate/pkg/contract"

// The gerunds begin a refusal for the team key, as "doing" does in plugin.json.
const (
	doingMessage = "Sending a message"
	doingStart   = "Starting an agent"
	doingHandoff = "Handing off this session"
	doingAside   = "Asking aside"
	doingLand    = "Landing a branch"
	doingChange  = "Changing answers"
	doingAgain   = "Asking again"
)

// composerOwner reports whether the owner acts from an app or the command line: the unsent text of a composer belongs to them alone.
func composerOwner(by contract.Subject, owner bool) bool {
	return namedPerson(by, owner) && by.Person == contract.PersonOwner
}

// namedPerson reports whether a signed-in person acts from an app or the command line, and nothing stands between.
func namedPerson(by contract.Subject, person bool) bool {
	return person && by.Person != "" && (by.Kind == contract.KindApp || by.Kind == contract.KindCLI)
}

func personDevice(person bool, id, device string) bool {
	return person && id != "" && device != ""
}

// ownerAnswers reports whether this answer to a request for a secret, for a message to another workspace or of the Factory for a board is the owner's.
// It asks only for the person: each door refuses an agent session itself, and a voice answer passes through the session of the voice plugin.
func ownerAnswers(by contract.Subject, asked bool) bool {
	return !asked || by.Person == contract.PersonOwner
}
