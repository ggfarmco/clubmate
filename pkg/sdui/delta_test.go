package sdui_test

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

func BenchmarkDelta(b *testing.B) {
	base := transcriptTree(40, "Running")
	tree := transcriptTree(40, "Running the whole suite")
	prev, err := sdui.IndexTree(base)
	require.NoError(b, err)
	b.SetBytes(int64(len(tree)))
	b.ReportAllocs()
	for b.Loop() {
		next, err := sdui.IndexTree(tree)
		if err != nil {
			b.Fatal(err)
		}
		if _, ok := next.DeltaFrom(prev, sdui.DeltaOptions{Appends: true}); !ok {
			b.Fatal("no delta")
		}
	}
}

func compact(t *testing.T, raw json.RawMessage) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, json.Compact(&buf, raw))
	return buf.Bytes()
}

func transcriptTree(cards int, last string) []byte {
	children := make([]string, 0, cards+1)
	body := strings.Repeat("output line of a long command\n", 400)
	for i := range cards {
		card := map[string]any{"type": "toolCard", "id": "s/tool/" + strconv.Itoa(i), "props": map[string]any{"kind": "execute", "title": "go test", "body": map[string]any{"format": "terminal", "text": body}}}
		b, _ := json.Marshal(card)
		children = append(children, string(b))
	}
	msg, _ := json.Marshal(map[string]any{"type": "message", "id": "s/msg/last", "props": map[string]any{"role": "agent", "text": last}})
	children = append(children, string(msg))
	return []byte(`{"type":"split","props":{"direction":"vertical"},"children":[{"type":"transcript","id":"s/transcript","children":[` + strings.Join(children, ",") + `]},{"type":"composer","id":"s/composer/1","props":{"placeholder":"Message"}}]}`)
}
