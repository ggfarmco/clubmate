package masking

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/secretmask"
	"clubmate/plugins/agents/internal/eventlog"
	"clubmate/plugins/internal/secretsapi"
)

const maskedValue = "dummy-value-0123456789"

func bookOf(pairs ...string) *Book {
	var reply secretsapi.MaskValues
	for i := 0; i < len(pairs); i += 2 {
		reply.Values = append(reply.Values, secretmask.Value{Name: pairs[i], Secret: []byte(pairs[i+1])})
	}
	b := &Book{}
	b.Keep(reply)
	return b
}

func TestIdsAndPathsAreNotMasked(t *testing.T) {
	t.Parallel()
	b := bookOf("MODE", "acceptEdits", "DIR", "/work/project")
	for kind, raw := range map[string]string{
		eventlog.KindUpdate:     `{"sessionUpdate":"tool_call","toolCallId":"acceptEdits","kind":"acceptEdits","status":"acceptEdits","locations":[{"path":"/work/project"}]}`,
		eventlog.KindPermission: `{"id":"acceptEdits","params":{"options":[{"optionId":"acceptEdits","kind":"acceptEdits"}]}}`,
		eventlog.KindSetConfig:  `{"configId":"mode","value":"acceptEdits","configOptions":[{"id":"mode","currentValue":"acceptEdits"}]}`,
		eventlog.KindSetMode:    `{"modeId":"acceptEdits"}`,
	} {
		got, names := b.Payload(kind, json.RawMessage(raw))
		assert.Equal(t, raw, string(got))
		assert.Empty(t, names)
	}
	got, names := b.Payload(eventlog.KindUpdate, json.RawMessage(`{"toolCallId":"acceptEdits", "rawInput":{"id":"acceptEdits","/work/project":[{"path":"a \"/work/project\""}]}}`))
	assert.JSONEq(t, `{"toolCallId":"acceptEdits","rawInput":{"id":"‹MODE›","‹DIR›":[{"path":"a \"‹DIR›\""}]}}`, string(got))
	assert.Equal(t, []string{"DIR", "MODE"}, names)
}

func TestACopiedLogIsMasked(t *testing.T) {
	t.Parallel()
	line := func(agent, update, text string) string {
		raw, err := json.Marshal(map[string]any{"seq": 1, "turn": 1, "kind": eventlog.KindUpdate, "agentSession": agent, "payload": map[string]any{"sessionUpdate": update, "messageId": "m1", "content": map[string]any{"type": "text", "text": text}}})
		require.NoError(t, err)
		return string(raw) + "\n"
	}
	plain := `{"seq":2,  "kind":"checkpoint","payload":{"sha":"abc"}}` + "\n"
	torn := `{"seq":3,"payload":"` + maskedValue + "\n"
	log := line("", "agent_message_chunk", "it is "+maskedValue[:9]) + line("sub", "agent_message_chunk", "other") + line("", "agent_message_chunk", maskedValue[9:]+", ok") + plain + torn
	var out bytes.Buffer

	require.NoError(t, bookOf("GH_TOKEN", maskedValue).Log(strings.NewReader(log), &out))

	lines := strings.SplitAfter(out.String(), "\n")
	require.Len(t, lines, 6)
	assert.JSONEq(t, line("", "agent_message_chunk", "it is ‹GH_TOKEN›, ok"), sortedKeys(t, lines[0]))
	assert.Equal(t, line("sub", "agent_message_chunk", "other"), lines[1])
	assert.JSONEq(t, line("", "agent_message_chunk", ""), sortedKeys(t, lines[2]))
	assert.Equal(t, plain, lines[3])
	assert.Equal(t, `{"seq":3,"payload":"‹GH_TOKEN›`+"\n", lines[4])

	out.Reset()
	require.NoError(t, bookOf("OTHER", "another-dummy-value").Log(strings.NewReader(log), &out))
	assert.Equal(t, log, out.String())
}

func sortedKeys(t *testing.T, line string) string {
	t.Helper()
	var fields map[string]any
	require.NoError(t, json.Unmarshal([]byte(line), &fields))
	raw, err := json.Marshal(fields)
	require.NoError(t, err)
	return string(raw)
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
