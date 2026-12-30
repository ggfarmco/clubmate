package main

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/internal/callpolicy"
	"clubmate/plugins/internal/toolgate"
)

// TestACallThatNobodyCanCheckDoesNotRun is the table of failures of the call hook: only a call that needs no check, or that just waits for a slot, runs with no answer.
func TestACallThatNobodyCanCheckDoesNotRun(t *testing.T) {
	silentFor = 20 * time.Millisecond
	root := t.TempDir()
	t.Setenv(sessionEnv, "agt_1")
	policy := callpolicy.Policy{Slots: true, Deny: []toolgate.Rule{{Tool: "Edit"}}, Repo: "/repo", Rules: map[string][]toolgate.Rule{"/repo": {{ID: "g", Tool: toolgate.Bash, How: toolgate.HowCommand, Text: "git push"}}}}
	bash := func(command string) string {
		return `{"tool_name":"Bash","tool_use_id":"c1","cwd":"/repo","tool_input":{"command":"` + command + `"}}`
	}
	silent := func(context.Context, map[string]string) (callpolicy.Answer, error) {
		return callpolicy.Answer{}, errors.New("no core")
	}
	says := func(state, text string) asker {
		return func(context.Context, map[string]string) (callpolicy.Answer, error) {
			return callpolicy.Answer{State: state, Text: text}, nil
		}
	}
	for name, c := range map[string]struct {
		input    string
		ask      asker
		noPolicy bool
		gone     bool
		agent    string
		want     string
	}{
		"no match, no core":         {input: `{"tool_name":"mcp__x__y","tool_use_id":"c1","tool_input":{}}`, ask: silent},
		"a slot, no core":           {input: bash("make test"), ask: silent},
		"a gate, no core":           {input: bash("git push"), ask: silent, want: goneText},
		"a gate that passes":        {input: bash("git push"), ask: says(callpolicy.Allow, "")},
		"a gate that refuses":       {input: bash("git push"), ask: says(callpolicy.Deny, "no"), want: "no"},
		"an answer that is no word": {input: bash("git push"), ask: says("", ""), want: noPolicyText},
		"no agent any more":         {input: bash("git push"), ask: says(callpolicy.Wait, ""), gone: true, want: leftText},
		"a refused tool in a patch": {input: `{"tool_name":"apply_patch","tool_use_id":"c1","cwd":"/repo","tool_input":{"command":"not a patch"}}`, ask: silent, want: deniedText + "Edit."},
		"no policy":                 {input: bash("ls"), ask: silent, noPolicy: true, want: noPolicyText},
		"an agent with no rules":    {input: bash("ls"), ask: silent, agent: "claude", want: noPolicyText},
		"an agent nobody knows":     {input: bash("ls"), ask: silent, agent: "other", want: noPolicyText},
		"input that is no call":     {input: `[]`, ask: silent, want: noPolicyText},
	} {
		t.Run(name, func(t *testing.T) {
			dir := callpolicy.DirOf(root, "agt_1")
			require.NoError(t, callpolicy.Write(dir, policy))
			if c.noPolicy {
				require.NoError(t, os.RemoveAll(filepath.Clean(dir)))
			}
			var out strings.Builder
			require.Zero(t, checkCall([]string{root, cmp.Or(c.agent, "codex")}, strings.NewReader(c.input), &out, c.ask, func() bool { return c.gone }))
			if c.want == "" {
				assert.Empty(t, out.String())
				return
			}
			assert.Contains(t, out.String(), `"permissionDecision":"deny"`)
			assert.Contains(t, out.String(), c.want)
		})
	}
}
