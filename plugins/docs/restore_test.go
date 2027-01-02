package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/docsapi"
)

func TestOnlyATakenBackChangeWritesADocument(t *testing.T) {
	path := filepath.Join(realDir(t), "plan.md")
	require.NoError(t, os.WriteFile(path, []byte("after\n"), 0o640))
	ask := func(from string) docsapi.RestoreArgs {
		return docsapi.RestoreArgs{Path: path, From: sumOf([]byte(from)), Text: "before\n"}
	}
	args, err := json.Marshal(ask("after\n"))
	require.NoError(t, err)
	person, agent := contract.KindApp, contract.KindAgent
	for name, c := range map[string]struct{ kind, via string }{
		"an agent": {kind: agent}, "an agent through the plugin": {kind: agent, via: agentsPlugin},
		"another plugin": {kind: person, via: "factory"}, "a person past the thread": {kind: person},
	} {
		ctx := pluginsdk.WithSubject(t.Context(), pluginsdk.Subject{Person: contract.PersonOwner, Kind: c.kind})
		// Without a host, a call that gets past the check would panic.
		_, err := (&docs{}).command(ctx, nil, pluginsdk.CommandRun{ID: cmdid.DocsRestore, Args: args, Via: c.via})
		require.ErrorIs(t, err, errRestoreCaller, name)
	}
	write := func(from string) docsapi.RestoreReply {
		reply, err := overwrite(context.Background(), ask(from), within(filepath.Dir(path)))
		require.NoError(t, err)
		return reply
	}

	reply := write("an older text\n")

	assert.Equal(t, docsapi.RestoreReply{Sum: sumOf([]byte("after\n"))}, reply)
	text, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "after\n", string(text))

	assert.True(t, write("after\n").Restored)
	text, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "before\n", string(text))
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o640), info.Mode().Perm())
}
