package macui_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"clubmate/internal/testutil"
)

const replyScript = `{"prompt": [{"match": "Hello", "update": {"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": "Hi there, the build is green"}}}]}`

func TestClickOnAMessageShowsWhenItWasSentAndASecondClickHidesIt(t *testing.T) {
	in := start(t, "macui-msgtime", replyScript)
	in.focusPlugin("agents", "agents.sidebar")
	var spawned struct {
		Session string `json:"session"`
	}
	in.json(&spawned, "agent", "spawn", "Hello")
	in.show(spawned.Session)
	sid := spawned.Session

	message := func(role, text string) *element {
		var msg *element
		in.eventually("the "+role+" message shows", func() bool {
			msg = in.snapshot().main().find(func(e element) bool {
				return strings.HasPrefix(e.ID, sid+"/msg/"+role+"/") && !strings.HasSuffix(e.ID, "/time") && strings.HasPrefix(e.Label, text)
			})
			return msg != nil
		})
		return msg
	}
	agent := message("agent", "Hi there")
	stamp := agent.ID + "/time"

	in.pointer("click", agent.ID, "--at", "12,8")
	in.eventually("the time shows above the answer", func() bool {
		w := in.snapshot().main()
		e, msg := w.node(stamp), w.node(agent.ID)
		return e != nil && msg != nil && e.Frame.Y == msg.Frame.Y && e.Frame.Height < msg.Frame.Height
	})

	in.pointer("click", agent.ID, "--at", "12,30")
	in.eventually("a second click hides it", func() bool { return !in.snapshot().main().has(stamp) })

	user := message("user", "Hello")
	in.pointer("click", user.ID, "--at", fmt.Sprintf("%d,36", int(user.Frame.Width)-110))
	in.eventually("the prompt's time shows", func() bool { return in.snapshot().main().has(user.ID + "/time") })
	testutil.Never(t, func() bool { return in.snapshot().main().has(stamp) }, testutil.Timeout(time.Second))
}
