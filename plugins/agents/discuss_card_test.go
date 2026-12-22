package main_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const discussManifest = `{"id":"backlog","name":"Backlog","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"backlog.list","title":"List","hidden":true},{"id":"backlog.reveal","title":"Reveal","hidden":true},{"id":"backlog.send","title":"Send","hidden":true},{"id":"backlog.keep","title":"Keep","hidden":true},{"id":"backlog.work-here","title":"Work","hidden":true}]},"echoResults":{"backlog.list":{"tasks":[],"removed":[],"cursor":"c1","delta":false},"backlog.reveal":{},"backlog.send":{},"backlog.keep":{},"backlog.work-here":{}}}`

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return string(raw)
}

func nextKeys(tree sdui.Node) map[string]any {
	keys := map[string]any{}
	for _, b := range cardsOf(tree, "button") {
		if action, _ := b.Props["action"].(string); strings.HasPrefix(action, "discussWay.") {
			keys[action] = b.Props["shortcut"]
		}
	}
	return keys
}

func TestTheChatOffersWhatIsNextAfterTheAgreement(t *testing.T) {
	t.Parallel()
	f := start(t, discussScript(callSteps("ask", "", "run1", "Bash", map[string]any{"command": "go test ./..."}, false)), testutil.EchoPluginDirAs(t, discussManifest))
	workspace := f.workspace(t, newRepo(t))
	session := f.discuss(t, workspace, nil)
	form := session + "/discuss"
	work := map[string]any{"id": "work-here", "label": "Start work here"}
	keep := map[string]any{"id": "keep", "label": "Keep in backlog"}
	open := map[string]any{"id": "open-discussion", "label": "Open discussion"}
	boards := []map[string]any{{"id": "fb_1", "title": "Борда", "firstStep": "Analyst"}, {"id": "fb_2", "title": "Triage", "firstStep": "Dev"}}
	send := map[string]any{"id": "send", "label": "Send to board…", "send": map[string]any{"boards": boards, "includes": "Description", "text": "The board takes over the task."}}
	agreed := func(ways ...map[string]any) {
		t.Helper()
		args := map[string]any{"session": session, "updated": time.Now().UTC(), "ways": ways}
		require.NoError(t, f.backlogRun(t, workspace, "agents.discussion-set", args, nil))
	}
	ran := func(command string, words ...string) {
		t.Helper()
		testutil.WaitEvents(t, f.h.Bus, "echo.command", func(events []bus.Event) bool {
			for _, e := range events {
				raw, all := string(e.Payload), true
				for _, w := range append(words, `"`+command+`"`) {
					all = all && strings.Contains(raw, w)
				}
				if all {
					return true
				}
			}
			return false
		})
	}
	shows := func(keys map[string]any) sdui.Node {
		t.Helper()
		return f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return assert.ObjectsAreEqual(keys, nextKeys(n)) })
	}

	tree := f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		return len(cardsOf(n, "composer")) > 0 && len(nextKeys(n)) == 0
	})
	chip := cardsOf(tree, "composer")[0].Props["chip"]
	assert.Contains(t, mustJSON(t, chip), `"Discussion only"`)
	assert.NotContains(t, mustJSON(t, chip), "Ask when done")

	agreed(open, work, keep)
	shows(map[string]any{"discussWay.work-here": "opt+1", "discussWay.keep": "opt+2"})
	agreed(open, work, send, keep)
	shows(map[string]any{"discussWay.work-here": "opt+1", "discussWay.send": "opt+2", "discussWay.keep": "opt+3"})

	for name, origin := range agentOrigins(session) {
		for _, action := range []string{"discussWay.work-here", "discussWay.keep", "discussWay.send.fb-1", "discussTask", "discussBoard"} {
			assert.ErrorContains(t, f.eventFrom(t, origin, workspace, form, action, "fb_1"), "only the user presses this", "%s %s", name, action)
		}
	}
	f.h.Event(t, workspace, "agents.main", form+"/form/board/fb_2", "discussBoard", "fb_2")
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return strings.Contains(mustJSON(t, n), `"discussWay.send.fb-2"`) })
	f.h.Event(t, workspace, "agents.main", form+"/form", "discussWay.send.fb-2", map[string]any{})
	ran("backlog.send", `"board":"fb_2"`, `"id":7`)
	f.h.Event(t, workspace, "agents.main", form+"/changes", "discussTask", nil)
	ran("backlog.reveal", `"id":7`)

	f.prompt(t, workspace, session, "ask")
	f.waitStatus(t, workspace, session, "waiting")
	tree = f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return strings.Contains(mustJSON(t, n), "after this request") })
	assert.Empty(t, nextKeys(tree))
	f.answerPermission(t, workspace, session, f.session(t, workspace, session).Pending[0])
	f.waitStatus(t, workspace, session, "done")
	shows(map[string]any{"discussWay.work-here": "opt+1", "discussWay.send": "opt+2", "discussWay.keep": "opt+3"})
	f.h.Event(t, workspace, "agents.main", form+"/work-here", "discussWay.work-here", nil)
	ran("backlog.work-here", `"id":7`)
}
