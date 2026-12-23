package main_test

func announce(id, title, role string, state map[string]any) map[string]any {
	return map[string]any{"sessionUpdate": "subagent_update", "sessionId": id, "title": title, "description": role, "state": state}
}
