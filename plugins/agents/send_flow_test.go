package main_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func (f *fixture) sentTimes(t *testing.T, text string) (prompts, steers int) {
	t.Helper()
	for _, c := range f.calls(t, "session/prompt") {
		prompts += strings.Count(string(c.Params), text)
	}
	for _, c := range f.calls(t, "_session/steering") {
		steers += strings.Count(string(c.Params), text)
	}
	return prompts, steers
}

func (f *fixture) unsure(t *testing.T, ws, session string) int {
	t.Helper()
	var out struct {
		Session struct {
			Unsure []struct {
				Text string `json:"text"`
			} `json:"unsure"`
		} `json:"session"`
	}
	require.NoError(t, f.run(t, ws, "agents.transcript", map[string]any{"session": session}, &out))
	return len(out.Session.Unsure)
}

func TestAPromptWithAKeyIsSentOnce(t *testing.T) {
	t.Parallel()
	tool := map[string]any{"update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "title": "Run", "kind": "execute", "status": "in_progress"}}
	done := map[string]any{"update": map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "status": "completed"}}
	for _, c := range []struct {
		name            string
		first           string
		steer           []map[string]any
		prompts, steers int
		unsure          int
	}{
		{name: "idle", prompts: 1},
		{name: "running", first: "work", steers: 1},
		{name: "after a tool", first: "tool", steers: 1},
		{name: "no word from the agent", first: "work", steer: []map[string]any{{"wait": "/nonexistent"}}, steers: 1, unsure: 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			gate, end := filepath.Join(dir, "gate"), filepath.Join(dir, "end")
			withMatch := func(m map[string]any, text string) map[string]any {
				m2 := map[string]any{"match": text}
				for k, v := range m {
					m2[k] = v
				}
				return m2
			}
			f := start(t, map[string]any{"steering": true, "resume": true, "steer": c.steer, "prompt": []map[string]any{
				withMatch(tool, "tool"), {"match": "tool", "wait": gate}, withMatch(done, "tool"), {"match": "tool", "wait": end}, {"match": "work", "wait": end},
			}})
			ws := f.workspace(t, newRepo(t))
			session := f.newSession(t, ws)
			f.waitStarted(t, ws, session)
			if c.first != "" {
				f.prompt(t, ws, session, c.first)
				testutil.Eventually(t, func() bool { return len(f.calls(t, "session/prompt")) == 1 }, wait)
				f.waitStatus(t, ws, session, "running")
				testutil.Eventually(t, func() bool {
					return c.first != "tool" || len(ofKind(f.transcript(t, ws, session).Entries, "tool")) == 1
				}, wait)
			}
			send := func() {
				go f.asFactory(t, ws, "agents.prompt", map[string]any{"session": session, "text": "UNIQUE", "key": "k1"}, nil)
			}
			send()
			send()
			testutil.Never(t, func() bool { p, s := f.sentTimes(t, "UNIQUE"); return p+s > 1 }, 300*time.Millisecond)
			require.NoError(t, os.WriteFile(gate, nil, 0o600))
			testutil.Eventually(t, func() bool { p, s := f.sentTimes(t, "UNIQUE"); return p+s > 0 }, wait)
			if c.unsure == 0 {
				require.NoError(t, os.WriteFile(end, nil, 0o600))
				f.waitStatus(t, ws, session, "done")
			}
			f.restartPlugin(t, ws)
			require.NoError(t, os.WriteFile(end, nil, 0o600))
			require.NoError(t, f.asFactory(t, ws, "agents.prompt", map[string]any{"session": session, "text": "UNIQUE", "key": "k1"}, nil))
			if c.unsure > 0 {
				chat := f.openChat(t, ws, session)
				chat.Wait(t, shows("May have been sent"))
				f.refuseAgentPress(t, ws, session, session+"/queue/again/k1", "sendAgain", nil)
				f.refuseAgentPress(t, ws, session, session+"/queue/k1", "unqueue", nil)
			}
			f.prompt(t, ws, session, "NEXT")
			testutil.Eventually(t, func() bool { p, s := f.sentTimes(t, "NEXT"); return p+s > 0 }, wait)
			prompts, steers := f.sentTimes(t, "UNIQUE")
			assert.Equal(t, []int{c.prompts, c.steers, c.unsure}, []int{prompts, steers, f.unsure(t, ws, session)})
		})
	}
}
