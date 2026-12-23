package main

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	ofItself    = "each session has its own"
	ofTalk      = "of the conversation, and the next one starts empty"
	ofMoment    = "of what happens now: the old session closes"
	ofProcess   = "of the agent's process"
	ofBegin     = "read once, when a session starts"
	ofRefused   = "a session that has it is not handed off"
	ofWaiting   = "Clubmate waits until it is gone; a handoff by hand leaves it on the old session"
	ofMove      = "the handoff moves it by itself"
	ofBoardOnly = "a board does not follow a handoff yet"
)

var notInherited = map[string]string{
	"ID": ofItself, "HandoffTo": ofItself, "ImportedFrom": ofItself, "CreatedAt": ofItself, "UpdatedAt": ofItself, "ForkBranch": ofItself,
	"Turns": ofTalk, "Unprompted": ofTalk, "NeighboursTold": ofTalk, "MemoryBlockTurn": ofTalk, "QueueTold": ofTalk, "DocIndex": ofTalk,
	"Routed": ofTalk, "Refused": ofTalk, "HandoffLanded": ofTalk, "HandoffNotes": ofTalk, "LandOverlap": ofTalk, "GatedDocs": ofTalk,
	"OpenOnSelect": ofTalk, "DocsLater": ofTalk, "Review": ofTalk,
	"Status": ofMoment, "ClosedBranch": ofMoment, "ClosedStatus": ofMoment, "AutoClosed": ofMoment, "CleanupOnSeen": ofMoment, "Error": ofMoment,
	"Asks": ofMoment, "Question": ofMoment, "MayAsk": ofMoment, "AsksParent": ofMoment, "PermAskedAt": ofMoment, "Reminding": ofMoment,
	"BrowserUntil": ofMoment, "Offers": ofMoment, "Spare": ofMoment, "TurnsOwed": ofMoment, "QueueSpilled": ofMoment, "HereCards": ofMoment,
	"QueueAsks": ofMoment, "secretCards": ofMoment,
	"AgentSessionID": ofProcess, "Mode": ofProcess, "ModeLabel": ofProcess, "ModelID": ofProcess, "ModelName": ofProcess, "EffortName": ofProcess,
	"Hooked": ofProcess, "Suspended": ofProcess, "AuthWait": ofProcess, "SignIn": ofProcess, "StartNotice": ofProcess,
	"FirstMode": ofBegin,
	"Night":     ofRefused, "NightSealed": ofRefused, "Reads": ofRefused, "Allow": ofRefused, "GateFor": ofRefused, "DisallowedTools": ofRefused,
	"SystemPrompt": ofRefused, "StartMode": ofRefused, "Aside": ofRefused, "Discuss": ofRefused, "ForkedFrom": ofRefused,
	"Held": ofWaiting, "HeldGate": ofWaiting, "Calls": ofWaiting, "LimitWait": ofWaiting, "Elsewhere": ofWaiting, "LandReviews": ofWaiting, "ComposerDraft": ofWaiting,
	"DraftRev": ofWaiting, "Queue": ofWaiting, "OpenCount": ofWaiting, "OpenDecisions": ofWaiting, "OpenOffers": ofWaiting, "OpenSince": ofWaiting,
	"AskDocs": ofMove, "AskDocLine": ofMove, "AskHoldUntil": ofMove,
	"Card": ofBoardOnly, "CardLand": ofBoardOnly,
}

func TestTheNextSessionInheritsEachFieldThatNoRuleExcludes(t *testing.T) {
	t.Parallel()
	var old record
	n := 0
	fill(t, reflect.ValueOf(&old).Elem(), "record", &n)

	next := heirOf(old, "chain", "opus", "high")

	want := old
	want.HandoffFrom, want.Chain, want.StartModel, want.StartEffort = old.ID, "chain", "opus", "high"
	want.HubPrior = append(want.HubPrior[:1:1], old.ID)
	known := map[string]bool{}
	compareHeir(t, reflect.ValueOf(want), reflect.ValueOf(next), known)
	for name := range notInherited {
		assert.True(t, known[name], "%s is no field of record: drop its rule", name)
	}
}

func compareHeir(t *testing.T, want, next reflect.Value, known map[string]bool) {
	t.Helper()
	for i := range want.NumField() {
		f := want.Type().Field(i)
		if f.Anonymous {
			compareHeir(t, want.Field(i), next.Field(i), known)
			continue
		}
		known[f.Name] = true
		switch why := notInherited[f.Name]; {
		case why != "":
			assert.True(t, next.Field(i).IsZero(), "%s goes to the next session, but its rule says it does not: %s", f.Name, why)
		case !f.IsExported():
			assert.Fail(t, "no handoff rule", "%s: say in notInherited why the next session does not have it", f.Name)
		default:
			assert.Equal(t, want.Field(i).Interface(), next.Field(i).Interface(), "%s is lost at a handoff: copy it in heirOf, or say in notInherited why not", f.Name)
		}
	}
}

func TestASessionWithLimitsOfItsOwnIsNotHandedOff(t *testing.T) {
	t.Parallel()
	for name, rec := range map[string]record{
		"a gate reviewer":   {GateFor: &gateFor{}, DisallowedTools: gateReviewerDenied},
		"denied tools":      {DisallowedTools: []string{"Bash"}},
		"its own prompt":    {SystemPrompt: "Route the words."},
		"its own mode":      {StartMode: "bypassPermissions"},
		"a running session": {Status: statusRunning},
	} {
		assert.Error(t, handoffRefused(rec), name)
		menu := sessionItem(sessionRow{Rec: &rec}, 0, time.Now()).Menu
		assert.False(t, slices.ContainsFunc(menu, func(m sdui.MenuEntry) bool { return m.Action == actHandoff }), name)
	}
	assert.NoError(t, handoffRefused(record{Status: statusDone, lineage: lineage{ParentSession: "agt_1"}, Card: &agentsapi.Card{}}))
}
