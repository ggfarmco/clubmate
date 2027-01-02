package main

import (
	"time"

	"clubmate/plugins/factory/internal/dossier"
	"clubmate/plugins/internal/agentsapi"
)

// gateKeys are the keys that only an open gate has. The other keys of its page are the keys of the card.
var gateKeys = map[string]string{
	"a":         actionApprove,
	"q":         actionAskOpen,
	keySendBack: actionBackOpen,
	keyOpenDoc:  actionStepDoc,
}

// gateKeyOf says what a key does at a gate whose open form is form. With a form open a letter never answers the gate.
func gateKeyOf(combo, form string) string {
	if (pageForm{Kind: form}).fills() {
		return ""
	}
	return gateKeys[combo]
}

// subjectFacts are what a gate asks about. End is the question of a final gate. Docs are the documents of its step in the order of the page.
type subjectFacts struct {
	End  string
	Step string
	Docs []subjectDoc
	Code bool
}

type subjectDoc struct {
	Kind string
	At   time.Time
}

// gateSubject is the question of a gate and what Review opens there: the code, the document at Doc, or nothing when Doc is below zero.
type gateSubject struct {
	Question string
	Code     bool
	Doc      int
}

func subjectOf(f subjectFacts) gateSubject {
	if f.End != "" {
		return gateSubject{Question: f.End, Code: f.Code, Doc: -1}
	}
	out := gateSubject{Question: "Approve " + f.Step + "?", Doc: min(0, len(f.Docs)-1)}
	for _, kind := range []string{dossier.KindDesign, dossier.KindPlan} {
		newest := -1
		for i, d := range f.Docs {
			if d.Kind == kind && (newest < 0 || d.At.After(f.Docs[newest].At)) {
				newest = i
			}
		}
		if newest >= 0 {
			return gateSubject{Question: "Approve the " + kind + "?", Doc: newest}
		}
	}
	return out
}

// levelShown is how many earlier steps the list of Send back shows: the Mac can have opened more of them than the server knows.
func levelShown(level, asked int) int {
	if asked > level && asked <= agentsapi.ReturnAll {
		return asked
	}
	return level
}

// answersGate says that the action decides the gate or asks about it, so it must come from the page as it is now.
func answersGate(action string) bool {
	return action == actionApprove || action == actionSendBack || action == actionAsk || action == actionCloseEpic
}
