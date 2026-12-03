package sdui_test

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

type vector struct {
	Name string          `json:"name"`
	Base json.RawMessage `json:"base"`
	Next json.RawMessage `json:"next"`
	Ops  json.RawMessage `json:"ops"`

	ApplyOnly bool `json:"applyOnly"`
}

func TestVectors(t *testing.T) {
	files, err := filepath.Glob("testdata/vectors/*.json")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, file := range files {
		raw, err := os.ReadFile(file)
		require.NoError(t, err)
		var v vector
		require.NoError(t, json.Unmarshal(raw, &v))
		t.Run(v.Name, func(t *testing.T) {
			base, next := keyed(t, string(v.Base)), keyed(t, string(v.Next))
			before := base.Hash()

			if !v.ApplyOnly {
				got, err := json.Marshal(sdui.Diff(base, next))
				require.NoError(t, err)
				assert.JSONEq(t, string(v.Ops), string(got))
			}

			var ops []sdui.Op
			require.NoError(t, json.Unmarshal(v.Ops, &ops))
			applied, err := sdui.Apply(base, ops)
			require.NoError(t, err)
			assert.Equal(t, string(next.JSON()), string(applied.JSON()))
			assert.Equal(t, before, base.Hash())
		})
	}
}

func TestStringGrowthIsAnAppend(t *testing.T) {
	base := keyed(t, `{"type":"text","id":"m","props":{"text":"Hello"}}`)
	next := keyed(t, `{"type":"text","id":"m","props":{"text":"Hello <b>\n\"é\""}}`)

	ops := sdui.Diff(base, next)

	assert.Equal(t, []sdui.Op{{Op: "append", ID: "m", Prop: "text", Tail: " <b>\n\"é\""}}, ops)
}

func TestApplyRefusesAnUnknownID(t *testing.T) {
	base := keyed(t, `{"type":"stack","id":"root","children":[{"type":"text","id":"a"}]}`)
	node := json.RawMessage(`{"type":"text","id":"n"}`)
	tests := []struct {
		name string
		op   sdui.Op
	}{
		{"set", sdui.Op{Op: "set", ID: "nope", Props: map[string]json.RawMessage{"x": json.RawMessage(`1`)}}},
		{"insert parent", sdui.Op{Op: "insert", Parent: "nope", Node: node}},
		{"insert before", sdui.Op{Op: "insert", Parent: "root", Before: "nope", Node: node}},
		{"move", sdui.Op{Op: "move", ID: "a", Parent: "nope"}},
		{"remove", sdui.Op{Op: "remove", ID: "nope"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := sdui.Apply(base, []sdui.Op{tt.op})
			assert.ErrorIs(t, err, sdui.ErrUnresolvedPatch)
		})
	}
}

func FuzzDiffApply(f *testing.F) {
	for seed := range uint64(40) {
		f.Add(seed, seed+1000)
	}
	f.Fuzz(func(t *testing.T, a, b uint64) {
		base, next := keyed(t, randomTree(a)), keyed(t, randomTree(b))

		ops := sdui.Diff(base, next)
		wire, err := json.Marshal(ops)
		require.NoError(t, err)
		var decoded []sdui.Op
		require.NoError(t, json.Unmarshal(wire, &decoded))
		got, err := sdui.Apply(base, decoded)

		require.NoError(t, err, "ops: %s", wire)
		assert.Equal(t, string(next.JSON()), string(got.JSON()), "ops: %s", wire)
	})
}

func BenchmarkDiffOneChangeIn5000Nodes(b *testing.B) {
	base, next := bigTrees(b)
	b.ReportAllocs()
	for b.Loop() {
		if len(sdui.Diff(base, next)) != 1 {
			b.Fatal("want one op")
		}
	}
}

func BenchmarkRenderPathOnAgentsMainShapedTree(b *testing.B) {
	before, after := agentsMainShaped(b, 0), agentsMainShaped(b, 1)
	b.Logf("tree: %d KB", len(after)/1024)
	base := keyed(b, string(before))
	b.Run("IndexKeyed", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := sdui.IndexKeyed(after); err != nil {
				b.Fatal(err)
			}
		}
	})
	next := keyed(b, string(after))
	b.Run("Diff", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if len(sdui.Diff(base, next)) != 1 {
				b.Fatal("want one op")
			}
		}
	})
	b.Run("JSON", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			k, err := sdui.IndexKeyed(after)
			if err != nil {
				b.Fatal(err)
			}
			_ = k.JSON()
		}
	})
	b.Run("IndexDiffJSON", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			k, err := sdui.IndexKeyed(after)
			if err != nil {
				b.Fatal(err)
			}
			_ = sdui.Diff(base, k)
			_ = k.JSON()
		}
	})
	b.Run("Hash", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			k, err := sdui.IndexKeyed(after)
			if err != nil {
				b.Fatal(err)
			}
			_ = k.Hash()
		}
	})
}

func agentsMainShaped(tb testing.TB, streamed int) []byte {
	tb.Helper()
	prose := strings.Repeat("The agent reads the file, then explains what it found in a few sentences with `code` and a list. ", 14)
	body := strings.Repeat("line of tool output with a path /Users/me/project/file.go:123 and a message\n", 14)
	var nodes []sdui.Node
	for i := range 160 {
		nodes = append(nodes,
			sdui.Message("user", fmt.Sprintf("Please look at item %d and fix it", i), nil),
			sdui.Message("agent", prose, nil),
			sdui.ToolCard(fmt.Sprintf("s1/tool/%d-a", i), sdui.ToolCardProps{Kind: "execute", Title: "go test ./...", Status: "done", Body: &sdui.ToolBody{Format: "text", Text: body}}),
			sdui.ToolCard(fmt.Sprintf("s1/tool/%d-b", i), sdui.ToolCardProps{Kind: "edit", Title: "Edit file.go", Status: "done", Body: &sdui.ToolBody{Format: "text", Text: body}}),
		)
	}
	nodes = append(nodes, sdui.Message("agent", "streaming now"+strings.Repeat(" more", streamed), nil))
	raw, err := json.Marshal(sdui.Transcript("s1/transcript", nodes...))
	require.NoError(tb, err)
	return raw
}

func bigTrees(tb testing.TB) (*sdui.Keyed, *sdui.Keyed) {
	tb.Helper()
	build := func(changed string) *sdui.Keyed {
		var sb strings.Builder
		sb.WriteString(`{"type":"stack","id":"root","children":[`)
		for g := range 50 {
			if g > 0 {
				sb.WriteByte(',')
			}
			fmt.Fprintf(&sb, `{"type":"stack","id":"g%d","children":[`, g)
			for i := range 99 {
				if i > 0 {
					sb.WriteByte(',')
				}
				text := fmt.Sprintf("line %d of group %d", i, g)
				if g == 25 && i == 50 {
					text = changed
				}
				fmt.Fprintf(&sb, `{"type":"text","id":"g%d-%d","props":{"text":%q,"style":"muted"}}`, g, i, text)
			}
			sb.WriteString(`]}`)
		}
		sb.WriteString(`]}`)
		k, err := sdui.IndexKeyed([]byte(sb.String()))
		require.NoError(tb, err)
		return k
	}
	return build("same"), build("other")
}

func randomTree(seed uint64) string {
	rng := rand.New(rand.NewPCG(seed, 7))
	pool := rng.Perm(12)
	var sb strings.Builder
	var node func(depth int, root bool)
	node = func(depth int, root bool) {
		types := []string{"stack", "group", "text"}
		typ := types[rng.IntN(len(types))]
		if root {
			typ = "stack"
		}
		fmt.Fprintf(&sb, `{"type":%q`, typ)
		if len(pool) > 0 && (root || rng.IntN(3) > 0) {
			fmt.Fprintf(&sb, `,"id":"n%d"`, pool[0])
			pool = pool[1:]
		}
		props := []string{}
		if rng.IntN(2) == 0 {
			props = append(props, fmt.Sprintf(`"text":%q`, strings.Repeat("ab<", rng.IntN(3))+strings.Repeat("c", rng.IntN(3))))
		}
		if rng.IntN(4) == 0 {
			props = append(props, `"style":"muted"`)
		}
		if rng.IntN(3) == 0 {
			rows := []string{}
			for _, id := range rng.Perm(4)[:rng.IntN(5)] {
				rows = append(rows, fmt.Sprintf(`{"id":"r%d","label":"l%d"}`, id, rng.IntN(2)))
			}
			props = append(props, `"items":[`+strings.Join(rows, ",")+`]`)
		}
		if rng.IntN(4) == 0 {
			fmt.Fprintf(&sb, `,"on":{"tap":"a%d"}`, rng.IntN(2))
		}
		if rng.IntN(5) == 0 {
			sb.WriteString(`,"showIf":{"state":"s","is":1}`)
		}
		if len(props) > 0 {
			sb.WriteString(`,"props":{` + strings.Join(props, ",") + `}`)
		}
		if depth < 4 {
			if n := rng.IntN(5); n > 0 {
				sb.WriteString(`,"children":[`)
				for i := range n {
					if i > 0 {
						sb.WriteByte(',')
					}
					node(depth+1, false)
				}
				sb.WriteByte(']')
			}
		}
		sb.WriteByte('}')
	}
	node(0, true)
	return sb.String()
}

func TestApplyRefusesARowOpForAnUnknownRow(t *testing.T) {
	base := keyed(t, `{"type":"list","id":"l","props":{"items":[{"id":"a","label":"A"}]}}`)
	for _, ro := range []sdui.RowOp{
		{Op: "patch", ID: "x", Props: map[string]json.RawMessage{"label": json.RawMessage(`"X"`)}},
		{Op: "set", ID: "x", Row: json.RawMessage(`{"id":"x"}`)},
		{Op: "patch", ID: "a", Props: map[string]json.RawMessage{"id": json.RawMessage(`"b"`)}},
	} {
		_, err := sdui.Apply(base, []sdui.Op{{Op: "rows", ID: "l", Prop: "items", Rows: []sdui.RowOp{ro}}})
		assert.ErrorIs(t, err, sdui.ErrUnresolvedPatch)
	}
}
