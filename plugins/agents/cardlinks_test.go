package main_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const (
	numberedBacklog = `{"id":"backlog","name":"Backlog","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"backlog.list","title":"List","hidden":true}]},"echoResults":{"backlog.list":{"tasks":[{"id":7,"title":"Old task"},{"id":9,"title":"Triggers"},{"id":601,"title":"Number search"}],"removed":[],"cursor":"c1","delta":false}}}`
	numberedFactory = `{"id":"factory","name":"Factory","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"factory.cards","title":"Cards","hidden":true},{"id":"factory.reveal","title":"Reveal","hidden":true}]},"echoResults":{"factory.cards":[{"id":"fc_7","number":7,"title":"Mic crash"},{"id":"fc_9","number":9,"title":"Settings"}],"factory.reveal":{}}}`
)

func numberReply(text string) map[string]any {
	return map[string]any{"prompt": []map[string]any{{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": text}}}}}
}

func TestACardLinkOpensTheCardOnItsBoard(t *testing.T) {
	t.Parallel()
	f := start(t, numberReply("Card #9 went on."), testutil.EchoPluginDirAs(t, numberedBacklog, numberedFactory))
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "go")
	var id string
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		for _, m := range cardsOf(n, "message") {
			if m.Props["cardLinks"] != nil {
				id = m.ID
			}
		}
		return id != ""
	})

	f.h.Event(t, workspace, "agents.main", id, "openDoc", "/card/fc_9")

	assert.JSONEq(t, `{"card":"fc_9"}`, string(echoed(t, f, "factory.reveal")))
}
