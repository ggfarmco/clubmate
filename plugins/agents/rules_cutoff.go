package main

import (
	"clubmate/plugins/agents/agent"
)

// threadKnows is what a thread of the agent tells about a prompt.
type threadKnows int

const (
	threadUnknown threadKnows = iota
	threadHasPrompt
	threadLacksPrompt
)

// knowsOf reads the answer of the agent. A thread that is not there proves nothing yet: only its opening does.
func knowsOf(has bool, err error) threadKnows {
	switch {
	case err != nil:
		return threadUnknown
	case has:
		return threadHasPrompt
	}
	return threadLacksPrompt
}

// keepsUnanswered says that a prompt stays in the stored queue until the agent answers: this agent can say later if it has the prompt.
func keepsUnanswered(agentID string) bool {
	_, ok := agentByID(agentID).(agent.PromptKeeper)
	return ok
}

// threadGone says that the agent has no such thread. Then no prompt of it is anywhere.
func threadGone(agentID string, err error) bool {
	k, ok := agentByID(agentID).(agent.PromptKeeper)
	return ok && k.PromptLost(err)
}

// cutPrompt is the stored prompt that the journal calls sent and that the agent did not answer yet.
func cutPrompt(agentID string, queue []queuedPrompt, sent map[string]bool) *queuedPrompt {
	if len(queue) == 0 || !keepsUnanswered(agentID) {
		return nil
	}
	if first := queue[0]; first.Sending && !first.Steering && sent[first.ID] {
		return &first
	}
	return nil
}

// mayStartOver says that a session whose thread is gone may open a new one. A thread that knew more is an error: its history must not go without a word.
func mayStartOver(rec record, prompts int) bool {
	return prompts == 1 && rec.Aside == nil && rec.ForkedFrom == "" && rec.ImportedFrom == ""
}
