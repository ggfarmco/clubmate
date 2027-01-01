package main

import (
	"errors"
	"slices"

	"clubmate/pkg/contract"
)

const (
	wakesAgent = "Starting an agent"
	asksAgent  = "Asking an agent"
)

var (
	errNeedsMerge     = errors.New("You need Merge changes to decide here.")
	errNotYours       = errors.New("only the person that this decision names, or the owner, can answer it")
	errNoWork         = errors.New("you need Read code and sessions to see this")
	errOwnerOpensHere = errors.New("only the owner opens an editor on this computer")
)

// decideFacts are what the right to answer one gate depends on. To is who the gate waits for now, after liveHuman.
type decideFacts struct {
	Who, To   Address
	Act, Land bool
	Final     bool
}

type decideRight int

const (
	decideAllowed decideRight = iota
	decideNoAct
	decideNoMerge
	decideNotTheirs
)

// mayDecide is the one rule of who answers a gate. The command and the page that draws the buttons both ask it.
func mayDecide(f decideFacts) decideRight {
	switch {
	case f.Who == userLocal:
		return decideAllowed
	case !f.Act:
		return decideNoAct
	case f.Final && !f.Land:
		return decideNoMerge
	case f.Who != f.To:
		return decideNotTheirs
	}
	return decideAllowed
}

func personAddress(id string) Address {
	if id == "" || id == contract.PersonOwner {
		return userLocal
	}
	return Address(addrPerson + ":" + id)
}

// guestOf says that a signed-in person other than the owner stands behind the call, themself or through their agent.
func guestOf(by contract.Subject) bool {
	return by.Person != "" && by.Person != contract.PersonOwner
}

// guestPressed says that such a person pressed or typed this, and no agent and no plugin did.
func guestPressed(by contract.Subject) bool {
	return guestOf(by) && (by.Kind == contract.KindApp || by.Kind == contract.KindCLI)
}

// startsAgent says that a card which comes to this step wakes an agent: no person does the step. On a board that is off the agent starts when the owner switches the board on.
func startsAgent(b Board, step string) bool {
	s, ok := stepOf(b, step)
	if !ok || endStep(b, s) {
		return false
	}
	r, ok := roleOf(b, s.Role)
	return !ok || !isHuman(r.Filler) || len(s.Experts) > 0
}

// freesUnstarted says that this edit of a board gives an agent a card that a person brought and the owner did not start yet.
func freesUnstarted(before, after Board, was, now []Card) bool {
	steps := make(map[string]string, len(was))
	for _, c := range was {
		steps[c.ID] = c.Step
	}
	return slices.ContainsFunc(now, func(c Card) bool {
		return c.Unstarted && !closed(c.State) && startsAgent(after, c.Step) && !startsAgent(before, steps[c.ID])
	})
}

// openedRight is the right behind an action that only opens a form or a page, so the manifest asks no more than board.watch for it: without the right the button leads nowhere.
var openedRight = map[string]string{
	actionEditOpen: contract.RightBoardBuild, actionPriorityOpen: contract.RightBoardBuild, actionChooseBranch: contract.RightBoardBuild,
	actionBranchesOpen: contract.RightBoardBuild, actionEachBoard: contract.RightBoardBuild, actionSwitchOn: contract.RightBoardBuild,
	actionChangeForm: contract.RightBoardBuild, actionMergeOpen: contract.RightBoardBuild,
	actionNoteOpen: contract.RightBoardBuild, actionNoteEdit: contract.RightBoardBuild,
	actionNewRole: contract.RightBoardBuild, actionNewAgent: contract.RightBoardBuild, actionAdd: contract.RightBoardBuild,
	actionMoveOpen: contract.RightBoardAct, actionWaitOpen: contract.RightBoardAct, actionAttachOpen: contract.RightBoardAct,
	actionBackOpen: contract.RightBoardAct, actionAskOpen: contract.RightBoardAct, actionDiscussOpen: contract.RightBoardAct,
	actionNewCard: contract.RightBoardAct, actionToGate: contract.RightBoardAct, actionDocOpen: contract.RightBoardAct, actionDocWhy: contract.RightBoardAct,
	actionReview: contract.RightWorkSee, actionReviewPick: contract.RightWorkSee, actionChanges: contract.RightWorkSee, actionReviewFile: contract.RightWorkSee, actionCardSession: contract.RightWorkSee, actionAgents: contract.RightWorkSee,
	actionOpenSession: contract.RightWorkSee, actionRevealSession: contract.RightWorkSee, actionTalkChat: contract.RightWorkSee,
	actionTalkOpen: contract.RightWorkSee, actionStepTimes: contract.RightWorkSee, actionNoteTranscript: contract.RightWorkSee,
}

// keyRight is the right behind a key of a card or a gate that is not a move of the cursor. A key that is not here changes the card.
var keyRight = map[string]string{
	"e": contract.RightBoardBuild, "p": contract.RightBoardBuild,
	reviewKey: contract.RightWorkSee, "o": contract.RightWorkSee, "cmd+b": contract.RightWorkSee,
}

// watchKeys and watchMoves only move the client, so everybody who sees the board has them.
var (
	watchKeys  = []string{"f", keyOpenDoc, "i", "esc", "cmd+[", "shift+b", "shift+t", "shift+w", "shift+j", "tab", "shift+tab", keyPR, keyCopyLink}
	watchMoves = map[string][]string{
		kindBoard:   {"j", "k", "h", "l", keyReturn},
		kindCard:    cardRowKeys,
		kindDetails: cardRowKeys,
		kindHowto:   {"j", "k", "down", "up", "shift+z", keyReturn},
		kindJournal: {"j", "k", "down", "up", keyReturn, "h", "left", "right"},
	}
)

func rightOfKey(kind, combo string) string {
	switch {
	case slices.Contains(watchKeys, combo), slices.Contains(watchMoves[kind], combo):
		return contract.RightBoardWatch
	case keyRight[combo] != "":
		return keyRight[combo]
	case kind == kindTeam, kind == kindHowto, kind == kindAgent:
		return contract.RightBoardBuild
	}
	return contract.RightBoardAct
}
