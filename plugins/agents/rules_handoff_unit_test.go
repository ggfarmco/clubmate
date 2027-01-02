package main

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/agent/codex"
	"clubmate/plugins/agents/harness"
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
	"Routed": ofTalk, "Refused": ofTalk, "HandoffLanded": ofTalk, "HandoffNotes": ofTalk, "HandoffFails": ofItself, "HandoffFailedAt": ofItself, "Handing": ofItself, "HandoffRequest": ofItself, "HandingAsks": ofItself, "HandoffAsk": ofItself, "LandOverlap": ofTalk, "GatedDocs": ofTalk,
	"UnreadDocs": ofTalk, "Review": ofTalk, "HasResult": ofTalk, "LastEnd": ofTalk, "Tail": ofTalk, "replaced": ofTalk, "NotifiedTurn": ofTalk,
	"Status": ofMoment, "Stopping": ofMoment, "ClosedBranch": ofMoment, "ClosedStatus": ofMoment, "AutoClosed": ofMoment, "CleanupOnSeen": ofMoment, "Error": ofMoment,
	"Asks": ofMoment, "Question": ofMoment, "QuestionID": ofMoment, "QuestionAt": ofMoment, "MayAsk": ofMoment, "AskVerdict": ofMoment, "EndWords": ofMoment, "ParkedDocs": ofMoment, "AsksParent": ofMoment, "PermAskedAt": ofMoment, "Reminding": ofMoment,
	"BrowserUntil": ofMoment, "BrowserSince": ofMoment, "Offers": ofMoment, "Spare": ofMoment, "TurnsOwed": ofMoment, "QueueSpilled": ofMoment, "HereCards": ofMoment,
	"secretCards": ofMoment, "unsaved": ofMoment, "stop": ofMoment, "unanswered": ofItself, "checks": ofMoment, "after": ofMoment, "stuck": ofItself, "ownerAsked": ofItself, "docs": ofMoment, "DocSent": ofWaiting,
	"AgentSessionID": ofProcess, "Mode": ofProcess, "ModeLabel": ofProcess, "ModelID": ofProcess, "ModelName": ofProcess, "EffortName": ofProcess,
	"Hooked": ofProcess, "Route": ofProcess, "Suspended": ofProcess, "AuthWait": ofProcess, "SignIn": ofProcess, "StartNotice": ofProcess,
	"FirstMode": ofBegin, "StepModel": ofBegin,
	"Night": ofRefused, "NightSealed": ofRefused, "Reads": ofRefused, "Allow": ofRefused, "GateFor": ofRefused, "DisallowedTools": ofRefused,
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

	next := heirOf(old, "chain", heirAgent{ID: old.Agent, Model: "opus", Effort: "high"})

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
	sub := &subagent{state: &harness.SubagentState{State: harness.SubagentRunning}}
	s := &session{proc: &agentProc{}, subagents: map[string]*subagent{"a": sub}}
	held := func() bool {
		rec, _, queued, subagents := s.handoffState()
		return handoffLoses(rec, queued, subagents)
	}
	assert.True(t, held())
	sub.state.State = harness.SubagentIdle
	assert.False(t, held())
}

func TestTheSpendOfAHandedOffCardSessionStandsUnderTheEarlierOne(t *testing.T) {
	t.Parallel()
	old := record{ID: "a"}
	old.Card = &agentsapi.Card{ID: "fc_1", Step: "dev"}
	next := heirOf(old, "a", heirAgent{ID: old.Agent})
	next.ID = "x"
	last := heirOf(next, "a", heirAgent{ID: next.Agent})
	last.ID = "y"

	var got []string
	for _, row := range cardTree([]record{last, next, old}) {
		got = append(got, row.Card+" "+row.Step+" "+row.Session+" under "+row.Parent+" "+row.Under)
	}
	assert.Equal(t, []string{"fc_1 dev a under  ", "fc_1 dev x under a handoff", "fc_1 dev y under x handoff"}, got)
}

func TestEachKindOfWaitingPromptHasItsWayInAHandoff(t *testing.T) {
	t.Parallel()
	queue := []queuedPrompt{
		{ID: "text"}, {ID: "voice", Voice: true}, {ID: "image", Attachments: []attachment{{Kind: "image"}}},
		{ID: "review", Review: &reviewSent{}}, {ID: "answered", Answered: []string{"q"}}, {ID: "answers", Answers: true}, {ID: "notice", Notice: true, From: "agt_1"},
		{ID: "held", AskHold: "ask-1"},
		{ID: "gate", Gate: true, Text: "FINDINGS"},
		{ID: "message", Gate: true, Message: &gateMessage{}}, {ID: "place", QueueEntry: "e"}, {ID: "land", Land: true},
		{ID: "sending", Sending: true},
	}
	ids := func(list []queuedPrompt) (out []string) {
		for _, p := range list {
			assert.Empty(t, p.AskHold)
			assert.False(t, p.Sending)
			out = append(out, p.ID)
		}
		return out
	}
	got := passQueue(queue, []queuedPrompt{{ID: "unsure"}})
	assert.Equal(t, []string{"text", "voice", "image", "review", "answered", "answers", "notice", "held"}, ids(got.Queue))
	assert.Equal(t, []string{"unsure", "sending"}, ids(got.Unsure))
	assert.Equal(t, []string{"message", "place", "land"}, ids(got.Dropped))
	assert.Contains(t, got.Text, "FINDINGS")
}

func TestTheContextThresholdOfEachAgent(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		picked, agent string
		window, want  int
	}{
		{"", agentClaude, 1_000_000, 250_000},
		{"", agentClaude, 0, 250_000},
		{"", codex.ID, 200_000, 160_000},
		{"", codex.ID, 0, 0},
		{"300k", codex.ID, 200_000, 160_000},
		{"100k", codex.ID, 200_000, 100_000},
		{"300k", agentClaude, 1_000_000, 300_000},
		{"60%", agentClaude, 1_000_000, 600_000},
		{"60%", agentClaude, 0, 0},
		{handoffNever, codex.ID, 200_000, 0},
	} {
		rule, ok := parseHandoffLimit(c.picked)
		assert.Equal(t, c.picked != "", ok)
		assert.Equal(t, c.want, rule.of(agentByID(c.agent)).at(c.window), "%q for %s with %d", c.picked, c.agent, c.window)
	}
	_, ok := parseHandoffLimit("0%")
	assert.False(t, ok)
}

func TestAnotherAgentGetsNoWiderModeThanTheSessionHad(t *testing.T) {
	t.Parallel()
	cx, cl := agentByID(codex.ID), agentByID(agentClaude)
	for _, c := range []struct {
		to          agent.Agent
		own, source string
		from        agent.Agent
		want        string
	}{
		{cx, "agent-full-access", "default", cl, "read-only"},
		{cx, "agent-full-access", "acceptEdits", cl, "workspace-write"},
		{cx, "", "bypassPermissions", cl, "agent"},
		{cx, "read-only", "bypassPermissions", cl, "read-only"},
		{cl, "bypassPermissions", "agent", cx, "acceptEdits"},
		{cl, "auto", "agent-full-access", cx, "auto"},
		{cl, "acceptEdits", "a mode of tomorrow", cx, "default"},
		{cx, "agent", "plan", cl, "read-only"},
	} {
		assert.Equal(t, c.want, agent.ModeWithin(c.to, c.own, agent.BreadthOf(c.from, c.source)), "%s %q after %q", c.to.ID(), c.own, c.source)
	}
}
