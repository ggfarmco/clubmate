package main_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/internal/testutil/storecontract"
	"clubmate/plugins/internal/agentsapi"
)

const (
	fixtureDir       = "../../client/CompanionKit/Tests/CompanionKitTests/Fixtures"
	fixtureWorktree  = "/Users/me/src/shop"
	fixtureWorkspace = "prj_00000000000000f1"
	fixtureTime      = "2026-10-30T09:41:00Z"
	fixtureSha       = "0123456789abcdef0123456789abcdef01234567"
	driftFormat      = "%s drifted from the agents JSON; run: go test ./plugins/agents -run Companion -update"
	refactorPrompt   = "Refactor the cart total into its own function"
	explainPrompt    = "Explain the checkout flow"
	agentMarkdown    = "## Plan\n\nI'll move the total into `cartTotal` and keep **behaviour** the same:\n\n1. Extract the loop\n2. Add a test\n\n```go\nfunc cartTotal(items []Item) int {\n\treturn sum(items)\n}\n```\n"
	compactSummary   = "The user asked to move the cart total into cartTotal; cart.go is edited and a test is next."
	explainMarkdown  = "Checkout runs in three steps: *validate*, *reserve*, *charge*.\n\nShould I add retries to the charge step?"
)

var (
	update      = flag.Bool("update", false, "rewrite the companion fixtures")
	timeRe      = regexp.MustCompile(`"\d{4}-\d{2}-\d{2}T[0-9:.]+(Z|[+-]\d{2}:\d{2})"`)
	shaRe       = regexp.MustCompile(`\b[0-9a-f]{40}\b`)
	fakeIDRe    = regexp.MustCompile(`fake-\d+-(\d+)`)
	cursorRe    = regexp.MustCompile(`"cursor":"([0-9]+):([0-9]+):[0-9a-z]+:[0-9a-f.]*"`)
	headerRevRe = regexp.MustCompile(`"headerRev":"[0-9a-z]+"`)
	listKeyRe   = regexp.MustCompile(`"([01]?)\d{8}T\d{6}\.\d{9}Z `)
	sessionIDs  = regexp.MustCompile(`agt_[0-9a-f]{16}`)
)

func TestCompanionFixtures(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	write(t, filepath.Join(repo, "cart.go"), "func total(items []Item) int {\n\treturn sum(items)\n}\n")
	f := start(t, companionScript(repo))
	workspace := f.workspace(t, repo)

	waiting := f.newSession(t, workspace)
	f.prompt(t, workspace, waiting, refactorPrompt)
	f.waitStatus(t, workspace, waiting, "waiting")

	asking := f.newSession(t, workspace)
	f.prompt(t, workspace, asking, explainPrompt)
	f.waitStatus(t, workspace, asking, "done")

	closed := f.newSession(t, workspace)
	testutil.Eventually(t, func() bool { return f.session(t, workspace, closed).Mode != "" }, wait)
	require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": closed}, nil))
	f.waitStatus(t, workspace, closed, "closed")

	var sessions, transcript json.RawMessage
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &sessions))
	entry := map[string]any{"id": "fc_00000000000000c1", "title": "#12 Add a login", "label": "Product", "text": "Answer on the Mac · Waits for your approval", "since": fixtureTime, "kind": agentsapi.DecideGate, "factoryRequest": "fr_00000000000000c3", "page": "gate:fb_00000000000000c4:merge?card=fc_00000000000000c1", "question": "Merge into main?", "deadline": fixtureTime, "deadlineBy": "Fable"}
	join := map[string]any{"id": "fc_00000000000000d2", "title": "Petr wants to join", "label": "Product", "text": "Watches. Ask for the code and let them in", "since": fixtureTime, "page": "team:fb_00000000000000c4?join=fc_00000000000000d2", "question": "Let Petr in?"}
	talk := map[string]any{"id": "fc_00000000000000e5", "title": "#13 Guest checkout", "label": "Product", "text": "Note ready", "since": fixtureTime, "kind": agentsapi.DecideGate, "factoryRequest": "fr_00000000000000e6", "page": "gate:fb_00000000000000c4:design-review?card=fc_00000000000000e5", "question": "Note ready", "talk": map[string]any{"session": "agt_00000000000000e7", "state": "ready", "since": fixtureTime}}
	require.NoError(t, f.h.PluginCall(t, "factory", "command.run", map[string]any{"id": "agents.needs-set", "workspaceId": workspace, "args": map[string]any{"home": "factory", "entries": []map[string]any{entry, join, talk}}}))
	grant := map[string]any{"id": "sec_00000000000000c2", "title": "Nightly release could not use GH_TOKEN", "label": "Secrets", "text": "Answer on the Mac · It needs a grant for this job", "since": fixtureTime, "settings": "secrets"}
	require.NoError(t, f.h.PluginCall(t, "secrets", "command.run", map[string]any{"id": "agents.needs-set", "workspaceId": workspace, "args": map[string]any{"home": "secrets", "entries": []map[string]any{grant}}}))
	var withCard, activity json.RawMessage
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &withCard))
	require.NoError(t, f.run(t, workspace, "agents.activity", map[string]any{}, &activity))
	assertWaitingRowsRepeatTheList(t, withCard, activity)
	require.NoError(t, f.run(t, workspace, "agents.transcript", map[string]any{"session": waiting}, &transcript))
	require.NoError(t, f.run(t, workspace, "agents.cancel", map[string]any{"session": waiting}, nil))

	scrub := strings.NewReplacer(repo, fixtureWorktree, workspace, fixtureWorkspace)
	normalized := normalize(t, scrub, sessions)
	checkFixture(t, "agents-sessions.json", normalized)
	storecontract.Check(t, "./plugins/agents -run Companion", "agents-sessions.json", normalize(t, scrub, withCard))
	storecontract.Check(t, "./plugins/agents -run Companion", "agents-activity.json", normalize(t, scrub, activity))
	checkFixture(t, "agents-transcript.json", normalize(t, scrub, transcript))
}

func assertWaitingRowsRepeatTheList(t *testing.T, sessions, activity json.RawMessage) {
	t.Helper()
	var list []map[string]any
	var spaces map[string]struct {
		NeedsYou int              `json:"needsYou"`
		Waiting  []map[string]any `json:"waiting"`
	}
	require.NoError(t, json.Unmarshal(sessions, &list))
	require.NoError(t, json.Unmarshal(activity, &spaces))
	require.Len(t, spaces, 1)
	own := []string{"target", "needsKey", "needWords", "needTitleFirst", "needDeadline", "needSession"}
	for _, space := range spaces {
		require.NotEmpty(t, space.Waiting)
		assert.Len(t, space.Waiting, space.NeedsYou)
		for _, row := range space.Waiting {
			i := slices.IndexFunc(list, func(s map[string]any) bool { return s["id"] == row["id"] })
			require.GreaterOrEqual(t, i, 0)
			for field, got := range row {
				if !slices.Contains(own, field) {
					assert.Equal(t, list[i][field], got, "%v %s", row["id"], field)
				}
			}
		}
	}
}

func companionScript(repo string) map[string]any {
	path := filepath.Join(repo, "cart.go")
	doc := filepath.Join(repo, "docs", "checkout-retries.md")
	step := func(match string, update map[string]any) map[string]any {
		return map[string]any{"match": match, "update": update}
	}
	chunk := func(kind, text string) map[string]any {
		return map[string]any{"sessionUpdate": kind, "content": map[string]any{"type": "text", "text": text}}
	}
	permission := permissionScript()
	permission["toolCall"] = map[string]any{"toolCallId": "run1", "title": "go test ./...", "kind": "execute", "rawInput": map[string]any{"command": "go test ./...", "description": "Run the shop tests"}}
	permission["options"] = []map[string]string{
		{"optionId": "allow_always", "name": "Yes, and don't ask again for go test commands", "kind": "allow_always"},
		{"optionId": "allow", "name": "Allow", "kind": "allow_once"},
		{"optionId": "deny", "name": "Reject", "kind": "reject_once"},
		{"optionId": "deny_always", "name": "Reject Always", "kind": "reject_always"},
	}
	subagent := announce("sub-1", "Check the cart tests", "Explore", map[string]any{"state": "running"})
	subagent["capabilities"] = map[string]any{"cancel": map[string]any{}}
	return map[string]any{
		"configs": []map[string]any{
			{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": "default", "options": []map[string]string{{"value": "default", "name": "Default"}, {"value": "opus", "name": "Opus"}, {"value": "sonnet", "name": "Sonnet"}}},
			{"id": "effort", "name": "Effort", "category": "thought_level", "type": "select", "currentValue": "high", "options": []map[string]string{{"value": "low", "name": "Low"}, {"value": "high", "name": "High"}}},
			{"id": "fast", "name": "Fast mode", "category": "model_config", "type": "boolean", "currentValue": true},
		},
		"modes": map[string]any{
			"currentModeId": "default",
			"availableModes": []map[string]string{
				{"id": "default", "name": "Default"},
				{"id": "plan", "name": "Plan Mode"},
			},
		},
		"prompt": []map[string]any{
			step(refactorPrompt, chunk("agent_thought_chunk", "The total is computed inline in cart.go.")),
			step(refactorPrompt, chunk("agent_message_chunk", agentMarkdown)),
			step(refactorPrompt, map[string]any{"sessionUpdate": "plan", "entries": []map[string]string{
				{"content": "Extract cartTotal", "status": "completed", "priority": "high"},
				{"content": "Add a test", "status": "in_progress", "priority": "medium"},
				{"content": "Run the tests", "status": "pending", "priority": "low"},
			}}),
			step(refactorPrompt, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "read1", "title": "Read cart.go", "kind": "read", "status": "completed", "locations": []map[string]any{{"path": path}}}),
			step(refactorPrompt, map[string]any{
				"sessionUpdate": "tool_call", "toolCallId": "edit1", "title": "Edit `" + path + "`", "kind": "edit", "status": "pending",
				"content":   []map[string]any{{"type": "diff", "path": path, "oldText": "func total(items []Item) int {\n", "newText": "func cartTotal(items []Item) int {\n"}},
				"locations": []map[string]any{{"path": path, "line": 1}},
			}),
			step(refactorPrompt, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "edit1", "status": "completed"}),
			step(refactorPrompt, map[string]any{
				"sessionUpdate": "tool_call", "toolCallId": "write1", "title": "Write `" + doc + "`", "kind": "edit", "status": "completed",
				"content": []map[string]any{{"type": "diff", "path": doc, "newText": "# Checkout retries\n"}},
			}),
			step(refactorPrompt, subagent),
			{"match": refactorPrompt, "session": "sub-1", "update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "sub-read1", "title": "Read cart_test.go", "kind": "read", "status": "in_progress"}},
			step(refactorPrompt, map[string]any{"sessionUpdate": "compaction_update", "compactionId": "compact1", "status": "completed", "summary": []map[string]any{{"type": "text", "text": compactSummary}}}),
			step(refactorPrompt, map[string]any{"sessionUpdate": "usage_update", "used": 84000, "size": 200000, "cost": map[string]any{"amount": 0.84, "currency": "USD"}}),
			{"match": refactorPrompt, "permission": permission},
			step(explainPrompt, chunk("agent_message_chunk", explainMarkdown)),
		},
	}
}

func normalize(t *testing.T, scrub *strings.Replacer, raw json.RawMessage) []byte {
	t.Helper()
	text := scrub.Replace(string(raw))
	ids := map[string]string{}
	text = sessionIDs.ReplaceAllStringFunc(text, func(id string) string {
		if _, ok := ids[id]; !ok {
			ids[id] = fmt.Sprintf("agt_%016x", len(ids)+1)
		}
		return ids[id]
	})
	text = timeRe.ReplaceAllString(text, `"`+fixtureTime+`"`)
	text = listKeyRe.ReplaceAllString(text, `"${1}20261030T094100.000000000Z `)
	text = shaRe.ReplaceAllString(text, fixtureSha)
	text = fakeIDRe.ReplaceAllString(text, "claude-session-$1")
	text = cursorRe.ReplaceAllString(text, `"cursor":"$1:$2:epoch:key"`)
	text = headerRevRe.ReplaceAllString(text, `"headerRev":"rev"`)
	var out bytes.Buffer
	require.NoError(t, json.Indent(&out, []byte(text), "", "  "))
	out.WriteByte('\n')
	return out.Bytes()
}

func checkFixture(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join(fixtureDir, name)
	if *update {
		require.NoError(t, os.MkdirAll(fixtureDir, 0o755))
		require.NoError(t, os.WriteFile(path, got, 0o600))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, string(want), string(got), driftFormat, name)
}
