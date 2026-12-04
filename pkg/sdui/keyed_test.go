package sdui_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

func TestAutoIDsStayWhenASiblingWithAnIDIsInserted(t *testing.T) {
	base := keyed(t, `{"type":"stack","children":[{"type":"text","props":{"text":"a"}},{"type":"text","props":{"text":"b"}}]}`)
	next := keyed(t, `{"type":"stack","children":[{"type":"text","props":{"text":"a"}},{"type":"text","id":"x","props":{"text":"new"}},{"type":"text","props":{"text":"b"}}]}`)

	for _, id := range []string{`"id":"$"`, `"id":"$/text#0"`, `"id":"$/text#1"`} {
		assert.Contains(t, string(base.JSON()), id)
		assert.Contains(t, string(next.JSON()), id)
	}
	ops := sdui.Diff(base, next)
	require.Len(t, ops, 1)
	assert.Equal(t, sdui.Op{Op: "insert", Parent: "$", Before: "$/text#1", Node: ops[0].Node}, ops[0])
}

func TestKeyedJSONIsCanonical(t *testing.T) {
	escaped := `\` + `u003c`
	loose := keyed(t, ` { "children" : [ {"props":{"b":[1, 2],"a":"x`+escaped+`"},"type":"text","id":"t"} ], "type":"stack", "props": null } `)
	tight := keyed(t, `{"type":"stack","children":[{"type":"text","id":"t","props":{"a":"x<","b":[1,2]}}]}`)

	assert.JSONEq(t, `{"type":"stack","id":"$","children":[{"type":"text","id":"t","props":{"a":"x<","b":[1,2]}}]}`, string(loose.JSON()))
	assert.Equal(t, string(tight.JSON()), string(loose.JSON()))
	assert.Equal(t, tight.Hash(), loose.Hash())
	assert.Equal(t, tight.Hash(), keyed(t, string(tight.JSON())).Hash())
}

func TestJSONWithoutAutoIDsKeepsOnlyAuthoredIDs(t *testing.T) {
	k := keyed(t, `{"type":"stack","children":[{"type":"text","props":{"text":"a"}},{"type":"text","id":"x","on":{"tap":1}}]}`)

	assert.JSONEq(t, `{"type":"stack","children":[{"type":"text","props":{"text":"a"}},{"type":"text","id":"x","on":{"tap":1}}]}`, string(k.JSONWithoutAutoIDs()))
	assert.True(t, k.IsAutoID("$/text#0"))
	assert.False(t, k.IsAutoID("x"))
}

func TestInsertingANodeWithoutAnIDShiftsTheAutoIDsOfItsSiblings(t *testing.T) {
	base := keyed(t, `{"type":"stack","children":[{"type":"text","props":{"text":"a"}},{"type":"text","props":{"text":"b"}}]}`)
	next := keyed(t, `{"type":"stack","children":[{"type":"text","props":{"text":"new"}},{"type":"text","props":{"text":"a"}},{"type":"text","props":{"text":"b"}}]}`)

	ops := sdui.Diff(base, next)

	require.Len(t, ops, 3)
	assert.Equal(t, "insert", ops[0].Op)
	assert.Equal(t, "$/text#0", ops[1].ID)
	assert.JSONEq(t, `"new"`, string(ops[1].Props["text"]))
	assert.Equal(t, "$/text#1", ops[2].ID)
}

func TestIndexKeyedRefusesAnExplicitIDThatLooksLikeAnAutoID(t *testing.T) {
	tests := []struct{ name, tree string }{
		{"hash", `{"type":"stack","children":[{"type":"text","id":"msg#1"}]}`},
		{"root mark", `{"type":"stack","children":[{"type":"text","id":"$"}]}`},
		{"auto id out of place", `{"type":"stack","children":[{"type":"text","id":"$/text#4"}]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := sdui.IndexKeyed([]byte(tt.tree))
			assert.ErrorIs(t, err, sdui.ErrReservedID)
		})
	}
}

func TestIndexKeyedRefusesARepeatedID(t *testing.T) {
	_, err := sdui.IndexKeyed([]byte(`{"type":"stack","children":[{"type":"text","id":"a"},{"type":"stack","children":[{"type":"text","id":"a"}]}]}`))
	assert.ErrorIs(t, err, sdui.ErrDuplicateID)
}

func keyed(t testing.TB, tree string) *sdui.Keyed {
	t.Helper()
	k, err := sdui.IndexKeyed([]byte(tree))
	require.NoError(t, err)
	return k
}

func TestKeyedJSONIsBuiltInABufferOfTheInputSize(t *testing.T) {
	text := strings.Repeat("x", 4096)
	input := `{"type":"vstack","children":[{"type":"text","props":{"text":"` + text + `"}},{"type":"text","id":"b","props":{"text":"` + text + `"}}]}`
	k := keyed(t, input)
	shorter, err := sdui.Apply(k, []sdui.Op{{Op: "set", ID: "b", Props: map[string]json.RawMessage{"text": json.RawMessage(`"y"`)}}})
	require.NoError(t, err)

	assert.Less(t, cap(k.JSON()), len(input)+128)
	assert.Less(t, cap(shorter.JSON()), len(input)+128)
	assert.Greater(t, cap(shorter.JSON()), len(input)-1)
}
