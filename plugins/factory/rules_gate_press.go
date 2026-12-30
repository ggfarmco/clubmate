package main

import (
	"slices"

	"clubmate/plugins/internal/agentsapi"
)

// gateMove is what only a key does at a gate: no button has it, so no press can name it.
type gateMove int

const (
	gateMoveNone gateMove = iota
	gateMoveNewCard
	gateMoveAskPost
	gateMoveShut
	gateMoveLeave
	gateMoveRow
)

type gateKeyAct struct {
	Action string
	Move   gateMove
}

var (
	gateFormKeys = []string{"cmd+[", "esc"}

	gateKeyActions = map[string]string{
		"a":                  actionApprove,
		"q":                  actionAskOpen,
		agentsapi.DiscussKey: actionDiscussOpen,
		keySendBack:          actionBackOpen,
		reviewKey:            actionReview,
		keyOpenDoc:           actionStepDoc,
	}
)

// gateKeyOf says what a key does at a gate whose open form is form. With a form open only the keys that leave it work, so a letter never answers the gate.
func gateKeyOf(combo, form string, mac bool) gateKeyAct {
	leaves := slices.Contains(gateFormKeys, combo)
	switch {
	case pageForm{Kind: form}.fills() && !leaves, leaves && !mac:
		return gateKeyAct{}
	case combo == "esc" && form != "":
		return gateKeyAct{Move: gateMoveShut}
	case leaves:
		return gateKeyAct{Move: gateMoveLeave}
	case gateKeyActions[combo] != "":
		return gateKeyAct{Action: gateKeyActions[combo]}
	case combo == "cmd+n":
		return gateKeyAct{Move: gateMoveNewCard}
	case combo == agentsapi.AskKey:
		return gateKeyAct{Move: gateMoveAskPost}
	}
	return gateKeyAct{Move: gateMoveRow}
}

// answersGate says that the action decides the gate or asks about it, so it must come from the page as it is now.
func answersGate(action string) bool {
	return action == actionApprove || action == actionSendBack || action == actionAsk
}

// levelShown is how many earlier steps the list of Send back shows: the Mac can have opened more of them than the server knows.
func levelShown(level, asked int) int {
	if asked > level && asked <= agentsapi.ReturnAll {
		return asked
	}
	return level
}
