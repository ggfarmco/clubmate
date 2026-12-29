package main

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/agents/acp"
	"clubmate/plugins/internal/agentsapi"
)

const (
	ofItself  = "each session has its own"
	ofTalk    = "of the conversation, and the next one starts empty"
	ofMoment  = "of what happens now: the old session closes"
	ofProcess = "of the agent's process"
	ofBegin   = "read once, when a session starts"
	ofRefused = "a session that has it is not handed off"
	ofWaiting = "Clubmate waits until it is gone; a handoff by hand leaves it on the old session"
	ofMove    = "the handoff moves it by itself"
)

var notInherited = map[string]string{
	"ID": ofItself, "HandoffTo": ofItself, "ImportedFrom": ofItself, "CreatedAt": ofItself, "UpdatedAt": ofItself, "ForkBranch": ofItself, "SlotSeconds": ofItself, "BacklogTask": ofItself, "Making": ofMoment,
	"Turns": ofTalk, "Unprompted": ofTalk, "NeighboursTold": ofTalk, "MemoryBlockTurn": ofTalk, "QueueTold": ofTalk, "PeopleTold": ofTalk, "DocIndex": ofTalk,
	"Routed": ofTalk, "Refused": ofTalk, "HandoffLanded": ofTalk, "HandoffNotes": ofTalk, "HandoffFails": ofItself, "HandoffFailedAt": ofItself, "Handing": ofItself, "LandOverlap": ofTalk, "GatedDocs": ofTalk,
	"UnreadDocs": ofTalk, "Review": ofTalk, "HasResult": ofTalk, "LastEnd": ofTalk,
	"Status": ofMoment, "Stopping": ofMoment, "ClosedBranch": ofMoment, "ClosedStatus": ofMoment, "AutoClosed": ofMoment, "CleanupOnSeen": ofMoment, "Error": ofMoment,
	"Asks": ofMoment, "Question": ofMoment, "QuestionID": ofMoment, "QuestionAt": ofMoment, "MayAsk": ofMoment, "AsksParent": ofMoment, "PermAskedAt": ofMoment, "Reminding": ofMoment,
	"BrowserUntil": ofMoment, "BrowserSince": ofMoment, "Offers": ofMoment, "Spare": ofMoment, "TurnsOwed": ofMoment, "QueueSpilled": ofMoment, "HereCards": ofMoment,
	"secretCards": ofMoment, "unsaved": ofMoment, "stop": ofMoment,
	"AgentSessionID": ofProcess, "Mode": ofProcess, "ModeLabel": ofProcess, "ModelID": ofProcess, "ModelName": ofProcess, "EffortName": ofProcess,
	"Hooked": ofProcess, "Suspended": ofProcess, "AuthWait": ofProcess, "SignIn": ofProcess, "StartNotice": ofProcess,
	"FirstMode": ofBegin,
	"Night":     ofRefused, "NightSealed": ofRefused, "Reads": ofRefused, "Allow": ofRefused, "GateFor": ofRefused, "DisallowedTools": ofRefused,
	"SystemPrompt": ofRefused, "StartMode": ofRefused, "Aside": ofRefused, "Discuss": ofRefused, "talk": ofRefused, "ForkedFrom": ofRefused,
	"Held": ofWaiting, "HeldGate": ofWaiting, "Calls": ofWaiting, "LimitWait": ofWaiting, "LandReviews": ofWaiting, "HubAsks": ofWaiting, "ComposerDraft": ofWaiting,
	"DraftRev": ofWaiting, "Returned": ofWaiting, "Unsure": ofWaiting, "Applied": ofItself, "Queue": ofWaiting, "OpenCount": ofWaiting, "OpenDecisions": ofWaiting, "OpenOffers": ofWaiting, "OpenSince": ofWaiting,
	"AskPress": ofWaiting, "AskDocs": ofMove, "PluginAsks": ofMove, "AskDocLine": ofMove, "AskHoldUntil": ofMove, "QueueAsks": ofMove,
}

func TestTheNextSessionInheritsEachFieldThatNoRuleExcludes(t *testing.T) {
	t.Parallel()
	var old record
	n := 0
	fill(t, reflect.ValueOf(&old).Elem(), "record", &n)

	next := heirOf(old, "chain", "opus", "high")

	want := old
	// The open heir keeps the report link. Only the original start owns the request.
	want.ClientStart = &startIdentity{From: old.ClientStart.From, Title: old.ClientStart.Title}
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

func TestASubagentAtWorkHoldsTheHandoff(t *testing.T) {
	t.Parallel()
	sub := &subagent{state: &acp.SubagentState{State: acp.SubagentRunning}}
	s := &session{proc: &agentProc{}, subagents: map[string]*subagent{"a": sub}}
	held := func() bool {
		rec, _, queued, subagents := s.handoffState()
		return handoffLoses(rec, queued, subagents)
	}
	assert.True(t, held())
	sub.state.State = acp.SubagentIdle
	assert.False(t, held())
}

func TestTheSpendOfAHandedOffCardSessionStandsUnderTheEarlierOne(t *testing.T) {
	t.Parallel()
	old := record{ID: "a"}
	old.Card = &agentsapi.Card{ID: "fc_1", Step: "dev"}
	next := heirOf(old, "a", "", "")
	next.ID = "x"
	last := heirOf(next, "a", "", "")
	last.ID = "y"

	var got []string
	for _, row := range cardTree([]record{last, next, old}) {
		got = append(got, row.Card+" "+row.Step+" "+row.Session+" under "+row.Parent+" "+row.Under)
	}
	assert.Equal(t, []string{"fc_1 dev a under  ", "fc_1 dev x under a handoff", "fc_1 dev y under x handoff"}, got)
}
