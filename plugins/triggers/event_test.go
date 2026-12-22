package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/automation"
)

func TestMatches(t *testing.T) {
	tr := &Trigger{Item: automation.Item{Workspace: "ws1"}, On: "agents.turn", Match: json.RawMessage(`{"status":["done","error"],"session":"agt_1"}`)}
	prefix := &Trigger{Item: automation.Item{Workspace: "ws1"}, On: "event.*"}
	tests := []struct {
		name    string
		trigger *Trigger
		topic   string
		payload string
		want    bool
	}{
		{"all fields match", tr, "agents.turn", `{"workspace":"ws1","session":"agt_1","status":"error"}`, true},
		{"value outside options", tr, "agents.turn", `{"workspace":"ws1","session":"agt_1","status":"running"}`, false},
		{"missing field", tr, "agents.turn", `{"workspace":"ws1","status":"done"}`, false},
		{"other topic", tr, "agents.changed", `{"workspace":"ws1","session":"agt_1","status":"done"}`, false},
		{"prefix", prefix, "event.build.done", `{"workspace":"ws1"}`, true},
		{"other workspace", prefix, "event.x", `{"workspace":"ws2"}`, false},
		{"nested workspace", prefix, "event.x", `{"workspace":{"id":"ws2"}}`, false},
		{"no workspace", prefix, "event.x", `{}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, matches(tt.trigger, tt.topic, decodePayload(json.RawMessage(tt.payload))))
		})
	}
}

func TestFromOwner(t *testing.T) {
	tests := []struct {
		topic, source string
		want          bool
	}{
		{"agents.turn", "plugin:agents", true},
		{"agents.turn", "plugin:cron", false},
		{"agents.turn", "cli", false},
		{"workspace.deleted", "core", true},
		{"workspace.deleted", "plugin:git", false},
		{"event.tidy.done", "plugin:triggers", true},
		{"event.tidy.done", "plugin:graphs", false},
		{"event.tidy.done", "cli", false},
		{"event.graph.r.n", "plugin:agents", true},
		{"event.graph.r.n", "plugin:graphs", false},
		{"event.graph.r.n", "cli", false},
		{"notify.posted", "agent", true},
		{"notify.posted", "plugin:agents", true},
		{"notify.posted", "cli", true},
	}
	for _, tt := range tests {
		t.Run(tt.topic+" from "+tt.source, func(t *testing.T) {
			assert.Equal(t, tt.want, fromOwner(pluginsdk.Event{Topic: tt.topic, Source: tt.source}))
		})
	}
}
