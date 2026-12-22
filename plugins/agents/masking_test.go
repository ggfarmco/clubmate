package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const dummySecret = "dummy-value-0123456789"

func secretsPlugin(t *testing.T) string {
	t.Helper()
	return testutil.BuildPluginDir(t, "clubmate/plugins/secrets", "plugins/secrets/plugin.json")
}

func (f *fixture) storeSecret(t *testing.T, workspace, session string) {
	t.Helper()
	require.NoError(t, f.run(t, workspace, "secrets.set", map[string]any{"name": "GH_TOKEN", "kind": "env", "value": dummySecret, "allWorkspaces": true}, nil))
	testutil.Eventually(t, func() bool {
		var out struct{ Title string }
		require.NoError(t, f.run(t, workspace, "agents.rename", map[string]any{"session": session, "title": "a " + dummySecret}, &out))
		return out.Title == "a ‹GH_TOKEN›"
	}, wait)
}

func (f *fixture) sessionLog(t *testing.T, session string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(f.h.Dirs.PluginState("agents"), "sessions", session+".jsonl"))
	require.NoError(t, err)
	return string(raw)
}

func (f *fixture) shownText(t *testing.T, workspace, session string) string {
	t.Helper()
	raw, err := json.Marshal(f.transcript(t, workspace, session))
	require.NoError(t, err)
	return string(raw)
}

func (f *fixture) leaks(t *testing.T, workspace string) []string {
	t.Helper()
	var out struct {
		Records []struct{ Session, Secret, Target, Mode string }
	}
	require.NoError(t, f.run(t, workspace, "secrets.audit", map[string]any{"limit": 100}, &out))
	var got []string
	for _, r := range out.Records {
		if r.Mode == "leak" {
			got = append(got, r.Secret+" "+r.Target)
		}
	}
	return got
}

func outputOf(text string) map[string]any {
	return map[string]any{"update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "env", "kind": "execute", "status": "completed", "rawOutput": text, "content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": text}}}}}
}

func TestToolOutputIsMaskedInLogAndMemory(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{outputOf("GH_TOKEN=" + dummySecret)}}, secretsPlugin(t))
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.storeSecret(t, workspace, session)
	testutil.Eventually(t, func() bool { return len(f.leaks(t, workspace)) == 1 }, wait)

	var reply struct{ Text string }
	require.NoError(t, f.run(t, workspace, "agents.prompt", map[string]any{"session": session, "text": "try " + dummySecret}, &reply))
	f.waitStatus(t, workspace, session, "done")

	assert.Equal(t, "try ‹GH_TOKEN›", reply.Text)
	sent := f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })
	assert.Contains(t, string(sent.Params), "try ‹GH_TOKEN›")
	assert.NotContains(t, string(sent.Params), dummySecret)
	for _, text := range []string{f.sessionLog(t, session), f.shownText(t, workspace, session)} {
		assert.NotContains(t, text, dummySecret)
		assert.Contains(t, text, "GH_TOKEN=‹GH_TOKEN›")
	}
	testutil.Eventually(t, func() bool { return len(f.leaks(t, workspace)) == 2 }, wait)
	assert.ElementsMatch(t, []string{"GH_TOKEN seen in the transcript, masked", "GH_TOKEN seen in a message, masked"}, f.leaks(t, workspace))
}

func TestASteeredPromptIsMasked(t *testing.T) {
	t.Parallel()
	gate := holdFile(t)
	f := start(t, map[string]any{"steering": true, "prompt": []map[string]any{{"wait": gate}}}, secretsPlugin(t))
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.storeSecret(t, workspace, session)
	f.prompt(t, workspace, session, "one")
	f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })

	f.prompt(t, workspace, session, "now "+dummySecret)

	steered := f.waitCall(t, "_session/steering", func(fakeCall) bool { return true })
	assert.Equal(t, "now ‹GH_TOKEN›", promptText(t, steered))
	write(t, gate, "")
	f.waitStatus(t, workspace, session, "done")
	assert.NotContains(t, f.sessionLog(t, session), dummySecret)
}

func TestAnAskDocAnswerIsMasked(t *testing.T) {
	t.Parallel()
	docs := testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json")
	f := start(t, asideScript(), docs, secretsPlugin(t))
	workspace := f.workspace(t, newRepo(t))
	session := f.doneSession(t, workspace)
	f.storeSecret(t, workspace, session)
	request := f.askAnswerAll(t, workspace, session)
	require.NoError(t, f.askEvent(t, workspace, session, request, map[string]any{"op": "text", "q": "release-note", "text": "Use " + dummySecret}))

	require.NoError(t, f.askEvent(t, workspace, session, request, map[string]any{"op": "send"}))

	sent := f.waitPromptWith(t, "Answers to")
	assert.Contains(t, sent, "Use ‹GH_TOKEN›")
	assert.NotContains(t, f.sessionLog(t, session), dummySecret)
}

func TestHubPostIsMasked(t *testing.T) {
	t.Parallel()
	f := start(t, nil, secretsPlugin(t))
	workspace := f.workspace(t, newRepo(t))
	from, to := f.newSession(t, workspace), f.newSession(t, workspace)
	f.storeSecret(t, workspace, from)

	require.NoError(t, f.runAs(t, workspace, from, "agents.hub-post", map[string]any{"channel": "workspace", "text": "it is " + dummySecret}, nil))

	var got json.RawMessage
	require.NoError(t, f.runAs(t, workspace, to, "agents.hub-read", map[string]any{"channel": "workspace"}, &got))
	assert.Contains(t, string(got), "it is ‹GH_TOKEN›")
	testutil.Eventually(t, func() bool {
		return strings.Contains(strings.Join(f.leaks(t, workspace), "\n"), "seen in the agent hub")
	}, wait)
}

func TestExportAndImportMaskOldEntries(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{outputOf(dummySecret)}}, secretsPlugin(t))
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "old "+dummySecret)
	f.waitStatus(t, workspace, session, "done")
	raw, masked := filepath.Join(t.TempDir(), "raw"), filepath.Join(t.TempDir(), "masked")
	export := func(dir string) string {
		require.NoError(t, f.run(t, workspace, "agents.export", map[string]any{"session": session, "dir": dir}, nil))
		var text strings.Builder
		for _, name := range []string{"session.json", "log.jsonl"} {
			data, err := os.ReadFile(filepath.Join(dir, name))
			require.NoError(t, err)
			text.Write(data)
		}
		return text.String()
	}
	require.Contains(t, export(raw), dummySecret)

	other := f.newSession(t, workspace)
	f.storeSecret(t, workspace, other)

	text := export(masked)
	assert.NotContains(t, text, dummySecret)
	assert.Contains(t, text, "old ‹GH_TOKEN›")
	var out struct{ Imported string }
	require.NoError(t, f.run(t, workspace, "agents.import", map[string]any{"dir": raw}, &out))
	assert.NotContains(t, f.sessionLog(t, out.Imported), dummySecret)
	assert.Equal(t, "old ‹GH_TOKEN›", f.session(t, workspace, out.Imported).Title)
}
