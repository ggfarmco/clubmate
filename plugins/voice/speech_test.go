package main

import (
	"encoding/json"
)

const turnSessionID = "agt_00000000000000a1"

func stubTurnSession(h *fakeHost, agent string, entries []map[string]any) {
	h.commands["agents.sessions"] = func(json.RawMessage) (any, error) {
		return []map[string]any{{"id": turnSessionID, "title": "Fix tests", "status": "waiting", "agent": agent}}, nil
	}
	h.commands["agents.transcript"] = func(json.RawMessage) (any, error) { return map[string]any{"entries": entries}, nil }
}
