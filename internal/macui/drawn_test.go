package macui_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDrawnGraphRun(t *testing.T) {
	report := make([]string, 60)
	for i := range report {
		report[i] = fmt.Sprintf("Line %d of the coder's report.", i+1)
	}
	say := func(text string) map[string]any {
		return map[string]any{"match": "Implement", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": text}}}
	}
	script, err := json.Marshal(map[string]any{"prompt": []any{
		say(strings.Join(report, "\n\n")),
		map[string]any{"match": "Implement", "update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "r1", "title": "Read `README.md`", "kind": "read", "status": "completed"}},
		say("The readme is in place."),
	}})
	require.NoError(t, err)
	app := start(t, "macui-drawn-graph", string(script))
	graph, err := os.ReadFile(filepath.Join(root, "plugins", "agents", "graphs", "testdata", ".clubmate", "graphs", "review-loop.json"))
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(app.repo, ".clubmate", "graphs"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(app.repo, ".clubmate", "graphs", "review-loop.json"), graph, 0o600))
	var run struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Moves  []struct {
			Ended string `json:"ended"`
		} `json:"moves"`
		Nodes []struct {
			ID      string `json:"id"`
			Session string `json:"session"`
		} `json:"nodes"`
	}
	app.json(&run, "command", "run", "agents.graph-run", "graph=review-loop", "input=add a readme")
	app.eventually("the coder and the reviewer end their turns", func() bool {
		app.json(&run, "command", "run", "agents.graph-show", "id="+run.ID)
		return len(run.Moves) == 2 && run.Moves[1].Ended != ""
	})
	require.Equal(t, "running", run.Status)

	diagram := run.ID + "/graph"
	coder := run.Nodes[slices.IndexFunc(run.Nodes, func(n struct {
		ID      string `json:"id"`
		Session string `json:"session"`
	}) bool {
		return n.ID == "coder"
	})].Session
	openRun := func(in *instance) {
		in.focusPlugin("agents", "agents.sidebar")
		if !in.snapshot().main().has("sessions#run:" + run.ID) {
			in.pointer("click", "sessions#wt:mac:background")
			in.eventually("Background unfolds", func() bool { return in.snapshot().main().has("sessions#wt:mac:runs") })
			in.pointer("click", "sessions#wt:mac:runs")
			in.eventually("the list of runs opens", func() bool { return in.snapshot().main().has("sessions#run:" + run.ID) })
		}
		in.pointer("click", "sessions#run:"+run.ID)
		in.eventually("the run's diagram shows", func() bool { return in.snapshot().main().has(diagram + "#card/coder") })
	}

	t.Run("cmd+scroll zooms the diagram, not over chrome", func(t *testing.T) {
		in := app.at(t)
		openRun(in)
		zoom := func() string { return in.snapshot().main().node(diagram + "/zoom").Label }
		before := zoom()
		in.pointer("scroll", diagram+"#card/coder", "--dy=1")
		in.pointer("scroll", diagram+"/zoom", "--dy=-1", "--keys", "cmd")
		assert.Equal(t, before, zoom(), "neither a plain wheel nor ⌘+wheel over the zoom bar zooms")
		in.pointer("scroll", diagram+"#card/coder", "--dy=-1", "--keys", "cmd")
		in.eventually("cmd+wheel up over the diagram zooms in", func() bool { return zoom() != before })
		in.pointer("scroll", diagram+"#card/coder", "--dy=1", "--keys", "ctrl")
		in.eventually("ctrl+wheel down zooms back", func() bool { return zoom() == before })
	})

	t.Run("card, then a History move, scrolls the transcript to that turn", func(t *testing.T) {
		in := app.at(t)
		openRun(in)
		in.pointer("click", diagram+"#card/coder")
		in.eventually("the coder's turn shows beside the diagram", func() bool { return in.snapshot().main().has(run.ID + "/openTurn") })
		in.look("coder", "")
		in.key("h")
		in.eventually("History opens", func() bool { return in.snapshot().main().has(diagram + "#0") })
		in.pointer("click", diagram+"#0")
		in.look("history", "")
		var msg, transcript *element
		in.eventually("Agents shows the coder's transcript", func() bool {
			w := in.snapshot().main()
			msg = w.find(func(e element) bool { return strings.HasPrefix(e.ID, coder+"/msg/user/") })
			transcript = w.find(func(e element) bool { return e.Role == "transcript" })
			return msg != nil && transcript != nil && msg.Frame.Y >= transcript.Frame.Y && msg.Frame.Y < transcript.Frame.Y+60
		})
		in.look("landed", "")
		below := in.snapshot().main().find(func(e element) bool {
			return strings.HasPrefix(e.ID, coder+"/msg/") && e.Frame.Y+e.Frame.Height > transcript.Frame.Y+transcript.Frame.Height
		})
		require.NotNil(t, below, "the turn is longer than the pane, so the transcript scrolled away from its bottom")
		top := msg.Frame.Y
		in.pointer("scroll", transcript.ID, "--dy=10")
		in.eventually("a plain wheel scrolls the transcript", func() bool {
			m := in.snapshot().main().node(msg.ID)
			return m == nil || m.Frame.Y < top
		})
	})
}
