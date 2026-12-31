package main_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const judgeScript = `#!/bin/sh
in=$(cat)
say() { printf '{"type":"result","is_error":%s,"result":"%s"}\n' "$1" "$2"; }
case "$in" in
*"sign in"*) say false '{\"state\":\"wait\",\"ask\":\"Please sign in and tell me.\"}' ;;
*broken*) say true broken ;;
*) say false '{\"state\":\"none\"}' ;;
esac
`

func TestAnAgentOrTheModelDecidesThatASessionNeedsYou(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(bin, "claude"), []byte(judgeScript), 0o700))
	hold := filepath.Join(t.TempDir(), "hold")
	says := func(match, text string) map[string]any {
		return map[string]any{"match": match, "update": map[string]any{"sessionUpdate": "agent_message_chunk", "messageId": match, "content": map[string]any{"type": "text", "text": text}}}
	}
	f := startEnv(t, []string{"CLUBMATE_TEST_CLAUDE=1", "PATH=" + bin + ":" + os.Getenv("PATH")}, map[string]any{"resume": true, "prompt": []map[string]any{
		says("report", "All done. The card waits for you."),
		says("step", "Almost there. Please sign in and tell me."),
		says("talk", "I am fine. How are you?"),
		says("offline", "broken. Delete them?"),
		says("declares", "All done."), {"match": "declares", "wait": hold},
	}})
	ws := f.workspace(t, newRepo(t))
	ask := func(text string) string {
		s := f.newSession(t, ws)
		f.prompt(t, ws, s, text)
		return s
	}
	needs := func(want string) func(record) bool {
		return func(r record) bool {
			return r.Status == "done" && r.NeedsYou && r.PendingSummary != nil && r.PendingSummary.Text == want
		}
	}
	calm := func(r record) bool { return r.Status == "done" && !r.NeedsYou && !r.Asks }

	report, step, talk, offline := ask("report"), ask("step"), ask("talk"), ask("offline")
	f.waitRecord(t, ws, step, "the step", needs("Please sign in and tell me."))
	f.waitRecord(t, ws, talk, "small talk", calm)
	f.waitRecord(t, ws, report, "a report", calm)
	f.waitRecord(t, ws, offline, "the question mark", needs("Delete them?"))

	own := ask("declares")
	f.waitStatus(t, ws, own, "running")
	require.ErrorContains(t, f.runAs(t, ws, own, "agents.needs-you", map[string]any{"state": "on"}, nil), "on needs ask")
	var out struct {
		NeedsYou bool `json:"needsYou"`
	}
	require.NoError(t, f.runAs(t, ws, own, "agents.needs-you", map[string]any{"state": "on", "ask": "Press Install."}, &out))
	assert.True(t, out.NeedsYou)
	write(t, hold, "")
	f.waitRecord(t, ws, own, "its own word", needs("Press Install."))

	require.NoError(t, f.runAs(t, ws, step, "agents.needs-you", map[string]any{"state": "off"}, &out))
	assert.False(t, out.NeedsYou)
	f.waitRecord(t, ws, step, "taken out", calm)

	asleep := func(r record) bool { return calm(r) && r.NoReply == "back" }
	require.Error(t, f.runAs(t, ws, own, "agents.no-reply", map[string]any{"session": offline}, nil), "an agent never does it")
	require.Error(t, f.run(t, ws, "agents.no-reply", map[string]any{"session": report}, nil), "nothing to put aside")
	require.NoError(t, f.run(t, ws, "agents.no-reply", map[string]any{"session": offline}, nil))
	f.waitRecord(t, ws, offline, "put aside", asleep)

	f.waitSaved(t, ws)
	f.restartPlugin(t, ws)
	f.waitRecord(t, ws, own, "its own word after a restart", needs("Press Install."))
	f.waitRecord(t, ws, step, "taken out after a restart", calm)
	f.waitRecord(t, ws, talk, "small talk after a restart", func(r record) bool { return calm(r) && r.RowLine == "How are you?" })
	f.waitRecord(t, ws, offline, "put aside after a restart", asleep)
	require.NoError(t, f.run(t, ws, "agents.no-reply", map[string]any{"session": offline, "back": true}, nil))
	f.waitRecord(t, ws, offline, "put back", needs("Delete them?"))
}
