package macui_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

const askScript = `{"prompt": [{"match": "Ask", "elicitation": {"mode": "form", "toolCallId": "ask1", "message": "Two decisions",
  "requestedSchema": {"type": "object", "properties": {
    "question_0": {"type": "string", "title": "Scope", "description": "Where should the rate limit apply?",
      "oneOf": [{"const": "Per workspace", "title": "Per workspace"}, {"const": "Global", "title": "Global"}]},
    "question_0_custom": {"type": "string", "title": "Other"},
    "question_1": {"type": "array", "title": "Exempt", "description": "Which notifications should skip the limit?",
      "items": {"anyOf": [{"const": "Questions", "title": "Questions"}, {"const": "Cron failures", "title": "Cron failures"}]}},
    "question_1_custom": {"type": "string", "title": "Other"}}}}}]}`

func TestQuestionCardPointerAndSendKey(t *testing.T) {
	in := start(t, "macui-question", askScript)
	in.focusPlugin("agents", "agents.sidebar")
	var spawned struct {
		Session string `json:"session"`
	}
	in.json(&spawned, "agent", "spawn", "Ask two things")
	in.show(spawned.Session)
	card := spawned.Session + "/elicitation/elicitation-1"
	in.eventually("the question card shows", func() bool { return in.snapshot().main().has(card + "/submit") })

	for _, row := range []string{card + "/f/0#Per workspace", card + "/f/2#Questions"} {
		in.pointer("click", row)
		in.eventually("a click picks "+row, func() bool {
			e := in.snapshot().main().node(row)
			return e != nil && slices.Contains(strings.Fields(e.Role), "selected")
		})
	}

	assert.Equal(t, []string{"monitor"}, in.key("--focus", spawned.Session+"/composer/0", "cmd+return"))
	in.eventually("the first cmd+return from the empty composer answers the card", func() bool {
		return !in.snapshot().main().has(card + "/submit")
	})
}

func TestQuestionCardLongOtherAnswerWraps(t *testing.T) {
	in := start(t, "macui-question-other", askScript)
	in.focusPlugin("agents", "agents.sidebar")
	var spawned struct {
		Session string `json:"session"`
	}
	in.json(&spawned, "agent", "spawn", "Ask two things")
	in.show(spawned.Session)
	card := spawned.Session + "/elicitation/elicitation-1"
	question := card + "/f/0"
	in.eventually("the question card shows", func() bool { return in.snapshot().main().has(card + "/submit") })

	in.pointer("click", question+"#other")
	in.eventually("the Other field has the caret", func() bool { return in.snapshot().key().Focus == question })
	in.key("h", "i")
	var short rect
	in.eventually("the short answer shows", func() bool {
		e := in.snapshot().main().node(question)
		if e != nil {
			short = e.Frame
		}
		return e != nil
	})

	words := strings.Repeat("limit only the noisy notifications per workspace ", 6)
	keys := []string{}
	for _, r := range words {
		keys = append(keys, strings.ReplaceAll(string(r), " ", "space"))
	}
	in.key(keys...)
	var long element
	in.eventually("the long answer wraps onto more lines", func() bool {
		e := in.snapshot().main().node(question)
		if e != nil {
			long = *e
		}
		return e != nil && long.Frame.Height > short.Height+20
	})
	assert.Equal(t, short.Width, long.Frame.Width)

	in.key("return")
	sent := "hi" + strings.TrimSpace(words) + " · Two decisions"
	in.eventually("return sends the answer", func() bool {
		return in.snapshot().main().find(func(e element) bool { return e.Role == "text" && e.Label == sent }) != nil
	})
}

func TestAskInADocKeyIsTakenOnlyWhileTheCardWaits(t *testing.T) {
	in := start(t, "macui-question-askdoc", strings.Replace(askScript, `"match": "Ask"`, `"match": "Ask two things"`, 1))
	in.focusPlugin("agents", "agents.sidebar")
	var spawned struct {
		Session string `json:"session"`
	}
	in.json(&spawned, "agent", "spawn", "Ask two things")
	in.show(spawned.Session)
	card := spawned.Session + "/elicitation/elicitation-1"
	composer := spawned.Session + "/composer/0"
	in.eventually("the question card shows Ask in a doc", func() bool {
		return in.snapshot().main().has(card + "/submit")
	})

	assert.Equal(t, []string{"monitor"}, in.key("--focus", composer, "opt+d"))
	in.eventually("with no answer the card turns into a record", func() bool { return !in.snapshot().main().has(card + "/submit") })

	routes := in.key("--focus", composer, "opt+d")
	assert.NotEqual(t, []string{"monitor"}, routes, "no card waits, so the card does not take it")
}

const askDocScript = `{"prompt": [{"match": "Post a doc", "run": "echo '<title>Pick</title><cm-ask id=pick header=Pick>Pick one?<cm-option label=A>a</cm-option><cm-option label=B>b</cm-option></cm-ask>' > ask.html && \"%s\" command run --agent agents.ask-doc path=ask.html"}]}`

func TestAskDocOpenShowsTheDocumentAndBackReturnsToTheSession(t *testing.T) {
	cli := filepath.Join(appPath(t), "Contents", "Resources", "bin", "clubmate")
	in := start(t, "macui-askdoc-open", fmt.Sprintf(askDocScript, cli))
	in.focusPlugin("agents", "agents.sidebar")
	var spawned struct {
		Session string `json:"session"`
	}
	in.json(&spawned, "agent", "spawn", "Post a doc")
	in.show(spawned.Session)
	page := "ask:" + spawned.Session + "/ask-1"
	in.eventually("the dock offers the ask doc", func() bool { return in.snapshot().main().has(page + "/bar") })

	in.pointer("click", page+"/bar")

	in.eventually("the ask page shows the document", func() bool { return in.snapshot().main().has(page) })

	in.pointer("click", "back")

	in.eventually("Back to the session shows the session again", func() bool {
		main := in.snapshot().main()
		return !main.has(page) && main.has(spawned.Session+"/composer/0")
	})
}

func TestAskDocSendOnThePageReturnsToTheSession(t *testing.T) {
	cli := filepath.Join(appPath(t), "Contents", "Resources", "bin", "clubmate")
	in := start(t, "macui-askdoc-send", fmt.Sprintf(askDocScript, cli))
	in.focusPlugin("agents", "agents.sidebar")
	var spawned struct {
		Session string `json:"session"`
	}
	in.json(&spawned, "agent", "spawn", "Post a doc")
	in.show(spawned.Session)
	page := "ask:" + spawned.Session + "/ask-1"
	in.eventually("the dock offers the ask doc", func() bool { return in.snapshot().main().has(page + "/bar") })
	in.pointer("click", page+"/bar")
	in.eventually("the ask page shows the document", func() bool { return in.snapshot().main().has(page) })
	in.cm("command", "run", "agents.ask-doc-event", "session="+spawned.Session, "request=ask-1", `event={"op":"pick","q":"pick","value":"1"}`)

	in.key("--focus", page, "cmd+return")

	in.eventually("Send shows the session again", func() bool {
		main := in.snapshot().main()
		return !main.has(page) && main.has(spawned.Session+"/composer/0")
	})
}
