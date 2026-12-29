package macui_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGraphHoverAndTrustSheetKeys(t *testing.T) {
	in := start(t, "macui-graphs", "")
	in.focusPlugin("agents", "agents.sidebar")
	in.key("cmd+k")
	in.eventually("the palette opens", func() bool { return in.snapshot().main().has("palette") })
	for _, key := range []string{"r", "u", "n", "space", "g", "r", "a", "p", "h"} {
		in.key(key)
	}
	in.eventually("the palette has Run graph…", func() bool { return in.snapshot().main().has("palette#command:agents.graph-start") })
	in.key("return")
	settings := func() *window { return in.snapshot().kind("settings") }
	in.eventually("the built-in graphs are listed on the Graphs page of Settings", func() bool {
		w := settings()
		return w.has("runs#graph:pr-walkthrough") && w.has("runs#help")
	})
	hovered := func(id string) func() bool {
		return func() bool {
			e := settings().node(id)
			return e != nil && strings.Contains(e.Role, "hovered")
		}
	}
	in.pointer("hover", "runs#graph:pr-walkthrough")
	in.eventually("the hovered row tints", hovered("runs#graph:pr-walkthrough"))
	in.pointer("hover", "runs#help")
	in.eventually("the tint follows the pointer", hovered("runs#help"))
	assert.False(t, hovered("runs#graph:pr-walkthrough")())

	in.pointer("click", "runs#graph:review-gate")
	in.eventually("the graph is selected", func() bool { return settings().has("graph:review-gate/trust") })

	sheet := func() bool { s := in.snapshot(); return s.kind("sheet") != nil && s.kind("sheet").Key }
	gone := func() bool { return in.snapshot().kind("sheet") == nil }
	back := func() {
		in.pointer("click", "graph:review-gate/run/header#0")
		in.eventually("Settings has the keys again", func() bool { return settings().Key })
	}
	untrusted := func() { assert.True(t, settings().has("graph:review-gate/trust")) }

	in.key("cmd+return")
	in.eventually("the Trust sheet is the key window", sheet)
	in.key("esc")
	in.eventually("esc closes the sheet", gone)
	untrusted()
	back()

	in.key("cmd+return")
	in.eventually("the Trust sheet opens again", sheet)
	in.key("return")
	in.eventually("return presses the sheet's default Cancel", gone)
	untrusted()
	back()

	in.key("cmd+return")
	in.eventually("the Trust sheet opens a third time", sheet)
	in.key("cmd+return")
	in.eventually("cmd+return trusts the graph and Run shows", func() bool {
		w := settings()
		return !w.has("graph:review-gate/trust") && w.has("graph:review-gate/submit")
	})
}

const stepGraph = `{"title":"Step graph","nodes":[{"id":"coder","role":"Coder","start":true,"prompt":"go"},{"id":"tick","role":"Tick","run":"echo ticked","end":["done"]}],"edges":[{"from":"coder","to":"tick","on":"done"}]}`

func TestGraphRunPageInAgents(t *testing.T) {
	in := start(t, "macui-run-page", "")
	dir := filepath.Join(in.repo, ".clubmate", "graphs")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "step.json"), []byte(stepGraph), 0o600))
	in.cm("command", "run", "agents.graph-trust", "graph=step")
	var session struct {
		Session string `json:"session"`
	}
	in.json(&session, "command", "run", "agents.new", "title=Solo")
	var run struct {
		ID string `json:"id"`
	}
	in.json(&run, "command", "run", "agents.graph-run", "graph=step", "input=go")
	waiting := func() bool {
		var shown struct {
			Nodes []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"nodes"`
		}
		in.json(&shown, "command", "run", "agents.graph-show", "id="+run.ID)
		return slices.ContainsFunc(shown.Nodes, func(n struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}) bool {
			return n.ID == "tick" && n.Status == "waiting"
		})
	}
	in.eventually("the step waits for approval", waiting)
	in.focusPlugin("agents", "agents.sidebar")
	in.pointer("click", "sessions#"+session.Session)
	in.focusIn(session.Session)
	in.stepOut("opt+cmd+left")
	in.mode("TREE")
	row := "sessions#run:" + run.ID
	cursor := func() bool {
		e := in.snapshot().main().node(row)
		return e != nil && strings.Contains(e.Role, "focused")
	}
	for _, step := range []string{"k", "k", "k", "k", "j", "j", "j", "j", "j", "j", "j", "j"} {
		if cursor() {
			break
		}
		in.key(step)
	}
	require.True(t, cursor(), "the keyboard cursor reaches the run row")
	in.key("return")
	in.eventually("return opens the run page with the keys", func() bool {
		w := in.snapshot().main()
		return w.screen() == "agents:page/run:"+run.ID && w.mainHasKeys()
	})
	in.key("cmd+.")
	in.eventually("cmd+. asks to stop the graph run", func() bool { return in.alert() != nil })
	in.key("esc")
	in.eventually("cancel keeps the step waiting", func() bool { return in.alert() == nil && waiting() })
	in.key("opt+1")
	in.eventually("opt+1 answers the step card", func() bool { return !waiting() })
	in.eventually("the run leaves Needs you", func() bool { return !in.updatedSessions().has("sessions#wt:inbox:needs") })
	in.pointer("click", "sessions#"+session.Session)
	in.eventually("a click on the session row shows the session", func() bool { return in.shows("agents:session/" + session.Session) })
}
