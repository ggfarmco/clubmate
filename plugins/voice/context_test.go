package main

import (
	"encoding/json"
)

func stubAgents(h *fakeHost, sessions, slots []map[string]any) {
	h.methods["workspace.get"] = func(any) (any, error) { return map[string]any{"id": testWorkspace, "name": "clubmate"}, nil }
	h.methods["ui.get"] = func(any) (any, error) { return slots, nil }
	h.commands["git.worktrees"] = func(json.RawMessage) (any, error) { return []map[string]string{{"branch": "feat/voice"}}, nil }
	h.commands["agents.sessions"] = func(json.RawMessage) (any, error) { return sessions, nil }
}
