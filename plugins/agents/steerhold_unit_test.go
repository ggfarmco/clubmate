package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestOpenToolCallsAreRebuiltAfterARestart(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	s := newSession(record{ID: "s"}, newEventLog(path), true, func(string, bool) {})
	s.mu.Lock()
	s.turn = 1
	s.mu.Unlock()
	for _, u := range [][2]string{{"tool_call", `"a","status":"pending"`}, {"tool_call", `"b","status":"pending"`}, {"tool_call", `"c","status":"in_progress"`}, {"tool_call_update", `"a","status":"completed"`}, {"tool_call_update", `"c","status":"failed"`}} {
		s.update([]byte(fmt.Sprintf(`{"sessionId":"x","update":{"sessionUpdate":%q,"toolCallId":%s}}`, u[0], u[1])))
	}
	s.mu.Lock()
	s.log.flush()
	s.mu.Unlock()

	restarted := newSession(record{ID: "s"}, newEventLog(path), false, func(string, bool) {})

	assert.Equal(t, [][]string{{"b"}, {"b"}}, [][]string{s.openCalls(), restarted.openCalls()})
}

func TestAwaitSteerTimeoutClearsAfterTool(t *testing.T) {
	t.Parallel()
	s := newSession(record{ID: "s"}, newEventLog(filepath.Join(t.TempDir(), "s.jsonl")), true, func(string, bool) {})
	s.mu.Lock()
	s.queue = []queuedPrompt{{AfterTool: true, Steering: true}, {AfterTool: true}}
	s.mu.Unlock()

	s.awaitSteer(time.Millisecond)

	s.mu.Lock()
	defer s.mu.Unlock()
	assert.False(t, slices.ContainsFunc(s.queue, func(q queuedPrompt) bool { return q.AfterTool }))
}
