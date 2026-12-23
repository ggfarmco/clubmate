package masking

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/secretmask"
	"clubmate/plugins/agents/internal/eventlog"
	"clubmate/plugins/internal/secretsapi"
)

func bookOf(pairs ...string) *Book {
	var reply secretsapi.MaskValues
	for i := 0; i < len(pairs); i += 2 {
		reply.Values = append(reply.Values, secretmask.Value{Name: pairs[i], Secret: []byte(pairs[i+1])})
	}
	b := &Book{}
	b.Keep(reply)
	return b
}

func BenchmarkMaskPayload(b *testing.B) {
	var pairs []string
	for i := range 50 {
		name := "NAME_" + strings.Repeat("x", i)
		pairs = append(pairs, name, "dummy-"+name+"-0123456789")
	}
	book := bookOf(pairs...)
	raw, err := json.Marshal(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "rawOutput": strings.Repeat("a line of \"dummy\" output with\ttabs\n", 30000)})
	require.NoError(b, err)
	b.SetBytes(int64(len(raw)))
	for b.Loop() {
		book.Payload(eventlog.KindUpdate, raw)
	}
}
