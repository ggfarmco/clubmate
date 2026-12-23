package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
)

func TestAgentCannotReadOtherRepoFact(t *testing.T) {
	a := newTestApp(t)
	a.enginePlugin()
	a.h.setWorktree("agt_1", "/repo")
	other := a.write("", writeArgsFor("secret", "repo:/other", "Other repo fact"))

	err := a.run(cmdid.MemoryGet, "agt_1", map[string]any{"id": other.Fact.ID}, nil)
	require.ErrorIs(t, err, errNotFound)
	assert.Empty(t, a.search("agt_1", "other repo fact"))
	require.Error(t, a.run(cmdid.MemorySearch, "agt_1", map[string]any{"query": "other", "scope": "repo:/other"}, nil))
}
