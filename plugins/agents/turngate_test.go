package main_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const writesNote = "echo x > note.md"

func (f *fixture) doneGate(t *testing.T, workspace, repo string, args map[string]any) string {
	t.Helper()
	var g gateListed
	require.NoError(t, f.run(t, workspace, "agents.gate-add", map[string]any{"repo": repo, "point": "turn", "sessions": args["sessions"], "wrote": args["wrote"], "rounds": args["rounds"], "graph": args["graph"]}, &g))
	return g.ID
}
