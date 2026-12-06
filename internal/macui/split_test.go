package macui_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func (in *instance) splitHolds(item string) bool {
	in.t.Helper()
	n := in.snapshot().main().node("split")
	return n != nil && n.Label == item
}

func (in *instance) treeCursorTo(row string) {
	in.t.Helper()
	cursor := func() bool {
		e := in.snapshot().main().node(row)
		return e != nil && strings.Contains(e.Role, "focused")
	}
	for _, step := range []string{"k", "k", "k", "k", "j", "j", "j", "j", "j", "j"} {
		if cursor() {
			break
		}
		in.key(step)
	}
	require.True(in.t, cursor(), "the keyboard cursor reaches "+row)
}

func TestOptionReturnPutsSessionInSplit(t *testing.T) {
	in := start(t, "macui-split-session", "")
	in.focusPlugin("agents", "agents.sidebar")
	before := in.sessions()
	in.cm("command", "run", "agents.new")
	other := in.added(before)
	before = in.sessions()
	in.cm("command", "run", "agents.new")
	shown := in.added(before)
	in.focusIn(shown.ID)
	in.focusPlugin("agents", "agents.sidebar")
	in.treeCursorTo("sessions#" + other.ID)

	in.key("opt+return")

	in.eventually("opt+return puts the session in the split beside the selected one", func() bool {
		w := in.snapshot().main()
		return in.splitHolds("session:"+other.ID) && w.has(other.ID+"/composer/0") && w.has(shown.ID+"/composer/0")
	})
	assert.True(t, in.selected("sessions#"+shown.ID))
	in.look("split-session-1280", "1280x800")
	in.look("split-session-800", "800x800")
	in.pointer("click", other.ID+"/composer/0")
	in.focusIn(other.ID)
	in.key("cmd+w")
	in.eventually("cmd+w in the split hides it", func() bool {
		w := in.snapshot().main()
		return !w.has("split") && w.has(shown.ID+"/composer/0")
	})
}

func TestOptionClickBacklogRowPutsPageInSplit(t *testing.T) {
	in := start(t, "macui-split-page", "")
	in.cm("command", "run", "backlog.add", "title=Fix the flaky test", "status=todo")
	in.focusPlugin("agents", "agents.sidebar")
	before := in.sessions()
	in.cm("command", "run", "agents.new")
	s := in.added(before)
	in.focusIn(s.ID)
	composer := s.ID + "/composer/0"
	in.key("cmd+2")
	in.eventually("Backlog's tree is in the sidebar", func() bool { return in.snapshot().main().has("tasks#1") })

	in.pointer("click", "tasks#1", "--keys", "opt")

	in.eventually("the task page shows in the split and the session stays in the main pane", func() bool {
		w := in.snapshot().main()
		return in.splitHolds("page:backlog") && w.has("start") && w.has(composer)
	})
	in.look("split-page-1280", "1280x800")
	in.pointer("click", composer)
	in.focusIn(s.ID)
	in.key("cmd+w")
	testutil.Never(t, func() bool { return !in.splitHolds("page:backlog") }, testutil.Timeout(time.Second))
	in.pointer("click", "split/hide")
	in.eventually("the split's × hides it", func() bool { return !in.snapshot().main().has("split") })
}

func TestOptionClickNvimMarkPutsNvimInSplit(t *testing.T) {
	in := start(t, "macui-split-nvim", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	in.focusPlugin("agents", "agents.sidebar")
	var spawned struct {
		Session string `json:"session"`
	}
	in.json(&spawned, "command", "run", "agents.new", "worktree="+side)
	in.focusIn(spawned.Session)
	row := "sessions#wt:" + side
	in.eventually("the side worktree has a row", func() bool { return in.snapshot().main().has(row) })
	in.pointer("hover", row)

	in.pointer("click", "wt:"+side+"/mark/nvim", "--keys", "opt")

	in.eventually("nvim of the worktree runs in the split beside the session", func() bool {
		w := in.snapshot().main()
		split := w.node("split")
		surface := w.find(func(e element) bool { return strings.HasPrefix(e.ID, "terminal-") && e.Frame.Width > 0 })
		return in.splitHolds("nvim:"+side) && surface != nil && split != nil && surface.Frame.X >= split.Frame.X && w.has(spawned.Session+"/composer/0")
	})
	in.look("split-nvim-1280", "1280x800")
}

func TestSplitCloseHidesAside(t *testing.T) {
	in := start(t, "macui-split-aside", asideScript)
	in.focusPlugin("agents", "agents.sidebar")
	var spawned struct {
		Session string `json:"session"`
	}
	in.json(&spawned, "agent", "spawn", "Ask about lists")
	card := spawned.Session + "/elicitation/elicitation-2"
	in.eventually("the question card shows", func() bool { return in.snapshot().main().has(card + "/submit") })
	before := in.sessions()
	in.cm("ui", "menu", card+"/f/0#Add an SDUI prop", "Ask aside", "--context")
	aside := in.added(before).ID
	in.eventually("the aside opens in the split", func() bool {
		return in.splitHolds("aside:"+spawned.Session) && in.snapshot().main().has(aside+"/asideFull")
	})

	in.look("split-aside-1280", "1280x800")
	in.eventually("at 800 pt the aside's split fills the window", func() bool {
		w := in.snapshotAt("800x800").main()
		split, band := w.node("split"), w.node("statusbar")
		return split != nil && band != nil && split.Frame.Width == band.Frame.Width && band.Frame.Width == 800
	})
	in.look("split-aside-800", "800x800")
	in.pointer("click", aside+"/composer/0")
	in.focusIn(aside)
	in.key("cmd+w")

	in.eventually("cmd+w hides the aside and the parent stays", func() bool {
		w := in.snapshot().main()
		return !w.has(aside+"/asideFull") && w.has(card+"/submit")
	})
	listed := false
	for _, s := range in.sessions() {
		listed = listed || s.ID == aside && s.Status != "closed"
	}
	assert.True(t, listed, "the hidden aside is still an open session")
}

func TestNarrowSplitFullWidth(t *testing.T) {
	in := start(t, "macui-split-narrow", "")
	in.focusPlugin("agents", "agents.sidebar")
	spawn := func() session {
		before := in.sessions()
		in.cm("command", "run", "agents.new")
		s := in.added(before)
		in.focusIn(s.ID)
		return s
	}
	first, other, _ := spawn(), spawn(), spawn()
	in.focusPlugin("agents", "agents.sidebar")
	in.treeCursorTo("sessions#" + other.ID)
	in.key("opt+return")
	in.focusIn(other.ID)
	covers := func(size, id string) {
		in.eventually("the split fills the window with the keys in "+id, func() bool {
			w := in.snapshotAt(size).main()
			split := w.node("split")
			band := w.node("statusbar")
			return in.splitHolds("session:"+other.ID) && split != nil && band != nil && split.Frame.Width == band.Frame.Width
		})
		in.focusIn(id)
	}
	front := func(id string) {
		in.eventually("the main pane is in front with "+id, func() bool {
			w := in.snapshot().main()
			return !w.has("split") && w.has(id+"/composer/0")
		})
		in.focusIn(id)
	}

	covers("900x800", other.ID)
	in.look("narrow-split-900", "900x800")
	in.look("narrow-split-800", "800x800")
	in.key("ctrl+cmd+s")
	in.eventually("the drawer opens", func() bool { return in.snapshot().main().has("sidebar.drawer") })
	in.look("narrow-drawer-800", "800x800")
	in.pointer("click", "sessions#"+first.ID)

	front(first.ID)
	in.look("narrow-main-800", "800x800")
	in.key("opt+cmd+right")
	covers("", other.ID)
	in.key("opt+cmd+left")
	front(first.ID)
	in.key("ctrl+cmd+down")
	covers("", other.ID)
	in.pointer("click", other.ID+"/splitHide")
	front(first.ID)
}
