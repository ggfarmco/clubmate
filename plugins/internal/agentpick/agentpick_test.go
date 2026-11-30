package agentpick

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

var codex = Catalog{Agents: []Agent{
	{Agent: "claude", Label: "Claude", Default: true, Models: []Option{{Value: "default", Label: "Default (recommended)"}, {Value: "opus", Label: "Opus 5.5"}}},
	{Agent: "codex", Label: "Codex", Models: []Option{{Value: "6-astra", Label: "6 Astra"}}, Efforts: []Option{{Value: "high", Label: "High"}}},
}}

func TestTargetFindsTheOwnerOfEveryControlNode(t *testing.T) {
	for id, owner := range map[string]string{
		"cj_a/agent":                           "cj_a",
		"cj_a/agent/panel":                     "cj_a",
		"cj_a/agent/a/0":                       "cj_a",
		"graph:g/node/agent/agent":             "graph:g/node/agent",
		"graph:g/node/agent/agent/m/12":        "graph:g/node/agent",
		"graph:g/node/agent/agent/reset/codex": "graph:g/node/agent",
		"graph:g/node/agent/agent/panel":       "graph:g/node/agent",
	} {
		got, ok := Target(id)
		assert.True(t, ok, id)
		assert.Equal(t, owner, got, id)
	}
	for _, id := range []string{"cj_a/agents", "cj_a/agent/x/0", "cj_a/agent/a/b", "cj_a/run"} {
		_, ok := Target(id)
		assert.False(t, ok, id)
	}
}

func TestWordsUseTheCatalogLabelsAndDefault(t *testing.T) {
	for p, words := range map[Pick]string{
		{}:                                  "Claude · Default",
		{Agent: "claude", Model: "default"}: "Claude · Default",
		{Agent: "claude", Model: "OPUS"}:    "Claude · Opus 5.5",
		{Agent: "codex", Effort: "high"}:    "Codex · Default · High",
		{Agent: "codex", Model: "6-astra", Effort: "high"}: "Codex · 6 Astra · High",
		{Agent: "gemini", Model: "flash"}:                  "Gemini · Flash",
	} {
		assert.Equal(t, words, codex.Words(p), p)
	}
	assert.Empty(t, codex.ModelWords(Pick{Agent: "codex"}))
	assert.Equal(t, "6 Astra", codex.ModelWords(Pick{Agent: "codex", Model: "6-astra"}))
}

func TestPanelResetsToTheAgentDefaults(t *testing.T) {
	panel := Panel{Owner: "cj_a", Action: Action}
	assert.Empty(t, nodes(Control(codex, Pick{Agent: "codex"}, panel), "cj_a/agent/reset/codex"))
	reset := nodes(Control(codex, Pick{Agent: "codex", Model: "6-astra"}, panel), "cj_a/agent/reset/codex")
	require.Len(t, reset, 1)
	assert.Equal(t, "Use Codex's defaults", reset[0].Props["label"])

	p, err := Picked("cj_a/agent/reset/codex", json.RawMessage("null"))

	require.NoError(t, err)
	assert.Equal(t, Pick{Agent: "codex"}, p)
	_, err = Picked("cj_a/agent", json.RawMessage("null"))
	assert.Error(t, err)
}

func TestModelColumnHasOneDefaultRow(t *testing.T) {
	assert.Len(t, withDefault(codex.Agents[0].Models), 2)
	assert.Equal(t, []Option{{Label: "Default"}, {Value: "6-astra", Label: "6 Astra"}}, withDefault(codex.Agents[1].Models))
}

func nodes(n sdui.Node, id string) []sdui.Node {
	var out []sdui.Node
	if n.ID == id {
		out = append(out, n)
	}
	for _, c := range n.Children {
		out = append(out, nodes(c, id)...)
	}
	return out
}
