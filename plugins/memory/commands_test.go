package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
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

func TestGuestKnowsOnlyTheReposOfTheWorkspace(t *testing.T) {
	a := newTestApp(t)
	a.enginePlugin()
	a.workspaceWith("/repo", "/second")
	a.h.setWorktree("agt_1", "/repo")
	mine := a.write("", writeArgsFor("owner-habit", "user", "Shared word about the owner"))
	other := a.write("", writeArgsFor("other-repo", "repo:/other", "Shared word about another repo"))
	for _, scope := range []string{"repo:/repo", "path:/second:*.go"} {
		a.write("", writeArgsFor("fact", scope, "Shared word about "+scope))
	}

	for _, caller := range []string{"", "agt_1"} {
		guest := pluginsdk.CommandRun{WorkspaceID: testWS, Agent: caller != "", Caller: caller, By: contract.Subject{Person: "psn_guest", Kind: contract.KindApp}}
		run := func(id string, args, out any) error {
			guest.ID = id
			return a.runCmd(guest, args, out)
		}
		var found searchOut
		require.NoError(t, run(cmdid.MemorySearch, map[string]any{"query": "shared word"}, &found))
		var scopes []string
		for _, h := range found.Hits {
			scopes = append(scopes, h.Scope)
		}
		assert.ElementsMatch(t, []string{"repo:/repo", "path:/second:*.go"}, scopes)
		for _, f := range []*Fact{mine.Fact, other.Fact} {
			require.ErrorIs(t, run(cmdid.MemoryGet, map[string]any{"id": f.ID}, nil), errNotFound)
			require.ErrorIs(t, run(cmdid.MemoryForget, map[string]any{"id": f.ID, "reason": "no"}, nil), errNotFound)
			require.ErrorIs(t, run(cmdid.MemoryWrite, writeArgsFor("x", f.Scope, "New"), nil), errGuestScope)
		}
		require.NoError(t, run(cmdid.MemoryWrite, writeArgsFor("guest-fact", "repo:/repo", "A guest wrote this"), nil))
	}
}
