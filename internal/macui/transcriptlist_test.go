package macui_test

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func longScript(t *testing.T) string {
	t.Helper()
	para := strings.Repeat("Lorem ipsum dolor sit amet, consectetur adipiscing elit, sed do eiusmod tempor. ", 10)
	var steps []map[string]any
	for n := range 30 {
		steps = append(steps,
			map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": fmt.Sprintf("Step %d. %s\n\n", n, para)}}},
			map[string]any{"update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": fmt.Sprintf("run%d", n), "title": fmt.Sprintf("go test ./... run %d", n), "kind": "execute", "status": "completed",
				"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": strings.Repeat("ok\n", 40)}}}}},
		)
	}
	out, err := json.Marshal(map[string]any{"resume": true, "prompt": steps})
	require.NoError(t, err)
	return string(out)
}

type listRows struct {
	rows, live int
	pinned     bool
}

var listLabel = regexp.MustCompile(`rows (\d+) live (\d+) .* pinned (true|false)`)

func (w *window) list(session string) *listRows {
	e := w.node(session + "/transcript.rows")
	if e == nil {
		return nil
	}
	m := listLabel.FindStringSubmatch(e.Label)
	if m == nil {
		return nil
	}
	rows, _ := strconv.Atoi(m[1])
	live, _ := strconv.Atoi(m[2])
	return &listRows{rows: rows, live: live, pinned: m[3] == "true"}
}

func (in *instance) spawnDone(prompt string) string {
	in.t.Helper()
	var spawned struct {
		Session string `json:"session"`
	}
	in.json(&spawned, "agent", "spawn", prompt)
	require.NotEmpty(in.t, spawned.Session)
	in.eventually(prompt+" is done", func() bool {
		for _, s := range in.sessions() {
			if s.ID == spawned.Session {
				return s.Status == "done"
			}
		}
		return false
	})
	return spawned.Session
}

func TestALongTranscriptBuildsOnlyItsRowsOnScreenAndComesBackWhereItWas(t *testing.T) {
	in := start(t, "macui-list", longScript(t))
	in.focusPlugin("agents", "agents.sidebar")
	first, second := in.spawnDone("Go"), in.spawnDone("Go again")
	in.pointer("click", "sessions#"+first)
	in.eventually("the first transcript shows its end with a screenful of rows", func() bool {
		l := in.snapshot().main().list(first)
		return l != nil && l.rows >= 50 && l.live > 0 && l.live <= 16 && l.pinned
	})

	in.pointer("scroll", first+"/transcript.rows", "--dy", "-60")

	line := func() *element {
		return in.snapshot().main().find(func(e element) bool {
			return e.Role == "toolLine" && strings.HasPrefix(e.ID, first+"/") && e.Visible == nil
		})
	}
	var before *element
	in.eventually("the first transcript left its end", func() bool {
		w := in.snapshot().main()
		before = line()
		l := w.list(first)
		return before != nil && l != nil && !l.pinned && l.live <= 16
	})

	in.pointer("click", "sessions#"+second)
	in.eventually("the second transcript shows", func() bool {
		l := in.snapshot().main().list(second)
		return l != nil && l.rows >= 50 && l.pinned
	})
	in.pointer("click", "sessions#"+first)

	in.eventually("the first transcript is back at the same row and offset", func() bool {
		w := in.snapshot().main()
		e := w.node(before.ID)
		l := w.list(first)
		return e != nil && l != nil && !l.pinned && math.Abs(e.Frame.Y-before.Frame.Y) <= 1
	})
}

func TestALateSessionViewShowsTheSpinnerAndAShownOneComesBackAtOnce(t *testing.T) {
	in := startWith(t, "macui-spinner", permissionScript, []string{"CLUBMATE_TEST_SLOT_HOLD=4"})
	in.focusPlugin("agents", "agents.sidebar")
	first, second := in.spawnDone("Hello"), in.spawnDone("Hello again")
	for _, id := range []string{first, second} {
		in.eventually("the row of "+id+" shows", func() bool { return in.snapshot().main().has("sessions#" + id) })
		in.pointer("click", "sessions#"+id)
		in.eventually("the spinner of "+id+" shows while its view is late", func() bool {
			return in.snapshot().main().has("agents.view/session/" + id + ".loading")
		})
		in.eventually("the view of "+id+" shows", func() bool {
			w := in.snapshot().main()
			return w.has(id+"/composer/0") && !w.has("agents.view/session/"+id+".loading")
		})
		in.pointer("hover", "statusbar")
	}

	in.pointer("click", "sessions#"+first)

	spinner := false
	in.eventually("the view shown before comes back", func() bool {
		w := in.snapshot().main()
		spinner = spinner || w.has("agents.view/session/"+first+".loading")
		return w.has(first + "/composer/0")
	})
	require.False(t, spinner, "a view shown before came back with a spinner")

	in.quit()
	times, _ := in.speedDays()
	content := times["session.switch.content"]
	require.NotZero(t, content.N(), "the late view has no time")
	require.Greater(t, content.Quantile(1), 3500.0)
}

func manyCallsScript(t *testing.T) string {
	t.Helper()
	var steps []map[string]any
	for n := range 60 {
		steps = append(steps, map[string]any{"update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": fmt.Sprintf("c%d", n), "title": fmt.Sprintf("Read `file%d.go`", n), "kind": "read", "status": "completed"}})
	}
	steps = append(steps, map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "Read them all."}}})
	out, err := json.Marshal(map[string]any{"resume": true, "prompt": steps})
	require.NoError(t, err)
	return string(out)
}

func TestAnUnfoldedGroupOfManyCallsBuildsOnlyTheCallsOnScreen(t *testing.T) {
	in := start(t, "macui-group-rows", manyCallsScript(t))
	in.focusPlugin("agents", "agents.sidebar")
	sid := in.idleSession("Go")
	in.pointer("click", sid+"/composer/0")
	in.focusIn(sid)
	in.stepOut("opt+cmd+up")
	in.mode("READ")
	in.key("g", "g", "j")
	in.eventually("the bar is on the actions", in.barOn(sid+"/tool/c0/actions"))
	lines := func(w *window) int {
		count := 0
		for _, e := range w.elements {
			if e.Role == "toolLine" && strings.HasPrefix(e.ID, sid+"/") {
				count++
			}
		}
		return count
	}

	in.key("l")

	in.eventually("each call is a row and only the rows on screen have lines", func() bool {
		w := in.snapshot().main()
		l := w.list(sid)
		return l != nil && l.rows >= 63 && l.live <= 40 && lines(w) > 0 && lines(w) <= l.live
	})
	in.key("h")
	in.eventually("the folded group is one row again", func() bool {
		w := in.snapshot().main()
		l := w.list(sid)
		return l != nil && l.rows <= 4 && lines(w) == 0
	})
}
