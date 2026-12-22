package claudectx_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/internal/claudectx"
)

func TestRequestsCountEachMessageOnce(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	main := filepath.Join(dir, "sid-1.jsonl")
	sub := filepath.Join(dir, "sid-1", "subagents", "agent-a.jsonl")
	require.NoError(t, os.MkdirAll(filepath.Dir(sub), 0o755))
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	request := func(id string, usage map[string]any, extra map[string]any) map[string]any {
		out := map[string]any{"type": "assistant", "timestamp": at, "message": map[string]any{"id": id, "model": "claude-opus-5-6", "usage": usage}}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	plain := map[string]any{"input_tokens": 2, "cache_creation_input_tokens": 10, "cache_read_input_tokens": 100, "output_tokens": 7}
	advised := map[string]any{"input_tokens": 4, "cache_creation_input_tokens": 20, "cache_read_input_tokens": 200, "output_tokens": 9, "iterations": []map[string]any{
		{"type": "message", "input_tokens": 2, "output_tokens": 4}, {"type": "advisor_message", "input_tokens": 1000, "output_tokens": 50}, {"type": "message", "input_tokens": 2, "output_tokens": 5},
	}}
	write(t, main,
		request("copied", plain, map[string]any{"forkedFrom": map[string]any{"sessionId": "p"}}),
		request("m1", plain, nil), request("m1", plain, nil), request("m1", plain, nil),
		request("m2", advised, nil))
	write(t, sub, request("s1", plain, nil))
	info, err := os.Stat(main)
	require.NoError(t, err)
	f, err := os.OpenFile(main, os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = f.WriteString(`{"type":"assistant","message":{"id":"half"`)
	require.NoError(t, err)
	require.NoError(t, f.Close())

	got, next, err := claudectx.Requests(main, 0)
	require.NoError(t, err)
	inner, _, err := claudectx.Requests(sub, 0)
	require.NoError(t, err)

	assert.Equal(t, []claudectx.Request{
		{ID: "m1", At: at, Model: "claude-opus-5-6", Out: 7, Fresh: 12, Reread: 100},
		{ID: "m2", At: at, Model: "claude-opus-5-6", Out: 9, Fresh: 24, Reread: 200, Advisor: 1050},
	}, got)
	assert.Equal(t, info.Size(), next)
	assert.Equal(t, []claudectx.Request{{ID: "s1", At: at, Model: "claude-opus-5-6", Out: 7, Fresh: 12, Reread: 100, Sub: true}}, inner)
}
