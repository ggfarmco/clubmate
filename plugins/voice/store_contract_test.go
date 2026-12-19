package main

import (
	"encoding/json"
	"flag"
	"testing"

	"clubmate/internal/testutil/storecontract"
)

var _ = flag.Bool("update", false, "rewrite the store contract fixtures")

func TestStoreContractFixtures(t *testing.T) {
	const session = "agt_00000000000000f0"
	states := []State{
		{Utterance: "utt_1", Mode: "assistant", Phase: phaseLoading, Rev: 1},
		{Utterance: "utt_1", Mode: "assistant", Phase: phaseListening, Partial: "open the back", Rev: 2},
		{Utterance: "utt_1", Mode: "assistant", Phase: phaseSending, Heard: "open the backlog", SendAt: "2026-10-30T09:41:02.500Z", Rev: 3},
		{Utterance: "utt_1", Mode: "assistant", Phase: phaseThinking, Heard: "open the backlog", Plan: "Open the backlog", Rev: 4},
		{Utterance: "utt_1", Mode: "assistant", Phase: phaseConfirm, Heard: "close the session", Confirm: &Confirm{ID: 7, Title: "Close the session", Command: "agents.close", Args: json.RawMessage(`{"session":"` + session + `"}`)}, Rev: 5},
		{Utterance: "utt_1", Mode: "assistant", Phase: phaseDone, Heard: "open the backlog", Result: "Opened the backlog", Session: session, Rev: 6},
		{Utterance: "utt_2", Mode: "dictation", Phase: phaseDone, Heard: "fix the typo", Text: "Fix the typo.", Session: session, Send: true, Rev: 3},
		{Utterance: "utt_3", Mode: "assistant", Phase: phaseError, Error: "the recognizer stopped", Rev: 2},
		{Utterance: "utt_4", Mode: "assistant", Phase: phaseCancelled, Rev: 2},
	}
	storecontract.Check(t, "./plugins/voice", "voice-states.json", storecontract.Marshal(t, states))
	conversations := []ConversationState{
		{Phase: convOff, Rev: 1},
		{Session: session, Workspace: "ws_1", Title: "Fix tests", Phase: convListening, Mic: true, Barge: true, Owner: ownerPhone, OwnerDevice: "dev_phone", Turn: 2, Rev: 9},
		{Session: session, Workspace: "ws_1", Phase: convWaiting, Working: true, Muted: true, Owner: ownerPhone, OwnerDevice: "dev_phone", Rev: 10},
		{Session: session, Workspace: "ws_1", Phase: convAsleep, AsleepWhy: asleepCall, Owner: ownerMac, Rev: 11},
	}
	storecontract.Check(t, "./plugins/voice", "voice-conversations.json", storecontract.Marshal(t, conversations))
	storecontract.Check(t, "./plugins/voice", "enums-voice-phase.json", storecontract.Marshal(t, phases))
}

func TestStoreContractPhasesListEveryPhaseSet(t *testing.T) {
	storecontract.SetSites(t, ".", "State", "Phase", phases)
}
