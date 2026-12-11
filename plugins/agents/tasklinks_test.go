package main_test

import (
	"slices"
	"strings"
	"testing"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const backlogManifest = `{"id":"backlog","name":"Backlog","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"backlog.list","title":"List","hidden":true},{"id":"backlog.reveal","title":"Reveal","hidden":true}]},"echoResults":{"backlog.list":{"tasks":[{"id":601,"title":"Number search"}],"removed":[],"cursor":"c1","delta":false},"backlog.reveal":{}}}`

var taskReply = map[string]any{"prompt": []map[string]any{{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "Filed #601, see PR #3 and `#601`."}}}}}

func taskLinked(n sdui.Node) []sdui.Node {
	return slices.DeleteFunc(cardsOf(n, "message"), func(m sdui.Node) bool { return m.Props["taskLinks"] == nil })
}

func TestTaskLinksComeBackAfterRestartAndADeletedTaskIsQuiet(t *testing.T) {
	t.Parallel()
	gone := strings.Replace(backlogManifest, `"echoResults"`, `"echoErrors":{"backlog.reveal":"task not found: #601"},"echoResults"`, 1)
	f := start(t, taskReply, testutil.EchoPluginDirAs(t, gone))
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "file it")
	f.waitStatus(t, workspace, session, "done")
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(taskLinked(n)) == 1 })
	before := f.rev(t, workspace, "agents.main")

	f.restartPlugin(t, workspace)

	main := f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		return len(taskLinked(n)) == 1 && f.rev(t, workspace, "agents.main") > before
	})
	f.h.Event(t, workspace, "agents.main", taskLinked(main)[0].ID, "openDoc", "/task/601")
	echoed(t, f, "backlog.reveal")
}
