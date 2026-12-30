package main

// probeArg is agent/probe.Arg: the fake then plays that agent with a script of its own.
const probeArg = "--probe"

// probeScript has two models and answers the prompts of harnesstest. It echoes every other prompt.
const probeScript = `{
	"modes": {"currentModeId": "ask", "availableModes": [{"id": "ask", "name": "Ask"}, {"id": "auto", "name": "Auto"}]},
	"configs": [{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": "probe-1",
		"options": [{"value": "probe-1", "name": "Probe 1"}, {"value": "probe-2", "name": "Probe 2"}]}],
	"prompt": [
		{"echo": true},
		{"match": "HOLD", "wait": "never"},
		{"match": "ASK", "elicitation": {"mode": "form", "message": "Which one?", "requestedSchema": {"type": "object", "properties": {"q": {"type": "string"}}}}},
		{"match": "TOOL", "permission": {"toolCall": {"toolCallId": "t1", "title": "ls"}, "options": [{"optionId": "yes", "name": "Yes", "kind": "allow_once"}, {"optionId": "no", "name": "No", "kind": "reject_once"}]}},
		{"match": "DIE", "exit": 1},
		{"match": "USED", "update": {"sessionUpdate": "usage_update", "size": 200000, "used": 1000}}]}`
