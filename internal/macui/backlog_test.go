package macui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestBacklogStartPopoverAndDrop(t *testing.T) {
	in := start(t, "macui-backlog", "")
	in.cm("command", "run", "backlog.add", "title=Fix the flaky test", "status=todo")
	in.focusPlugin("backlog", "backlog.sidebar")
	in.eventually("the task is listed", func() bool { return in.snapshot().main().has("tasks#1") })
	in.pointer("click", "tasks#1")
	in.eventually("the task opens", func() bool { return in.snapshot().main().has("start") })

	popover := func() bool { s := in.snapshot(); return s.kind("popover") != nil && s.kind("popover").Key }
	closed := func() bool { return in.snapshot().kind("popover") == nil }

	t.Run("a file dropped on Attachments is attached", func(t *testing.T) {
		in := in.at(t)
		file := filepath.Join(in.repo, "notes.txt")
		require.NoError(t, os.WriteFile(file, []byte("hello"), 0o600))
		in.pointer("drop", "attachText", file)
		var task struct {
			Attachments []struct {
				Path string `json:"path"`
			} `json:"attachments"`
		}
		in.eventually("the task lists the file", func() bool {
			in.json(&task, "command", "run", "backlog.get", "id=1")
			return len(task.Attachments) == 1 && task.Attachments[0].Path == file
		})
	})
	t.Run("cmd+return opens Start agent and esc closes it", func(t *testing.T) {
		in := in.at(t)
		in.key("cmd+return")
		in.eventually("the popover is the key window", popover)
		in.key("esc")
		in.eventually("esc closes the popover", closed)
		assert.Empty(t, in.sessions())
	})
	t.Run("return in a clicked-open popover starts the agent", func(t *testing.T) {
		in := in.at(t)
		in.pointer("click", "start")
		in.eventually("a click opens the popover as the key window", popover)
		in.key("return")
		in.eventually("the agent starts", func() bool { return len(in.sessions()) == 1 })
	})
}

func TestBacklogNewTaskFromPlusAndCmdN(t *testing.T) {
	in := start(t, "macui-bnew", "")
	in.cm("command", "run", "backlog.add", "title=First", "status=todo", "description=Body")
	in.focusPlugin("backlog", "backlog.sidebar")
	in.eventually("the task is listed", func() bool { return in.snapshot().main().has("tasks#1") })
	assert.False(t, in.snapshot().main().has("title"), "the New task field waits for + or cmd+n")
	keyFocus := func() string {
		if w := in.snapshot().key(); w != nil {
			return w.Focus
		}
		return ""
	}

	in.pointer("click", "newTask")
	in.eventually("+ opens the New task field with the cursor in it", func() bool { return keyFocus() == "title" })
	in.key("t", "w", "o", "return")
	in.eventually("return adds the task and keeps the field", func() bool {
		return in.snapshot().main().has("tasks#2") && keyFocus() == "title"
	})
	in.pointer("click", "newClose")
	in.eventually("× closes the field", func() bool { return !in.snapshot().main().has("title") })

	in.pointer("click", "tasks#1")
	in.eventually("task 1 opens as a page", func() bool { return in.snapshot().main().has("doc") })
	assert.Equal(t, []string{"monitor", "monitor"}, in.key("s", "p"), "s and p open the Status and Priority menus")
	in.key("e")
	in.eventually("e edits the description", func() bool { return in.snapshot().main().has("description") })
	in.eventually("the description takes the keys", func() bool { return keyFocus() == "description" })
	in.key("d")
	var task struct {
		Status      string `json:"status"`
		Description string `json:"description"`
	}
	in.eventually("a letter goes to the end of the text", func() bool {
		in.json(&task, "command", "run", "backlog.get", "id=1")
		return task.Description == "Bodyd"
	})
	assert.Equal(t, "todo", task.Status)
	in.key("esc")
	in.eventually("esc leaves the text", func() bool { return keyFocus() != "description" })
	in.key("e")
	in.eventually("e shows the description as a page", func() bool { return !in.snapshot().main().has("description") })
	in.focusPlugin("backlog", "backlog.sidebar")
	in.key("cmd+n")
	in.eventually("cmd+n in the list opens the field again", func() bool { return keyFocus() == "title" })
}

func TestBacklogNewTaskTextStaysInBacklogWhenTheSectionSwitches(t *testing.T) {
	in := start(t, "macui-bswitch", "")
	in.focusPlugin("backlog", "backlog.sidebar")
	in.pointer("click", "newTask")
	in.eventually("+ opens the New task field with the cursor in it", func() bool {
		w := in.snapshot().key()
		return w != nil && w.Focus == "title"
	})
	in.key("t", "w", "o")

	in.focusPlugin("wiki", "wiki.sidebar")

	testutil.Never(t, func() bool { return in.snapshot().main().node("banner") != nil }, testutil.Timeout(2*time.Second))
}

func TestBacklogWheelOverDescriptionScrollsTheTask(t *testing.T) {
	in := start(t, "macui-bdesc", "")
	in.cm("command", "run", "backlog.add", "title=Long", "status=todo", "description="+strings.Repeat("A line of the description.\n\n", 20))
	in.focusPlugin("backlog", "backlog.sidebar")
	in.eventually("the task is listed", func() bool { return in.snapshot().main().has("tasks#1") })
	in.pointer("click", "tasks#1")
	var doc *element
	in.eventually("the description shows", func() bool {
		doc = in.snapshot().main().node("doc")
		return doc != nil && doc.Frame.Height > 300
	})
	top := doc.Frame.Y
	in.eventually("a wheel over the description scrolls the task", func() bool {
		in.pointer("scroll", "doc", "--dy=10")
		d := in.snapshot().main().node("doc")
		return d != nil && d.Frame.Y < top
	})
}

func TestBacklogSearch(t *testing.T) {
	in := start(t, "macui-bsearch", "")
	in.cm("command", "run", "backlog.add", "title=Fix the mic", "status=todo")
	in.cm("command", "run", "backlog.add", "title=Other", "status=todo")
	in.cm("command", "run", "backlog.add", "title=Old mic", "status=todo")
	in.cm("command", "run", "backlog.done", "id=3")
	in.focusPlugin("backlog", "backlog.sidebar")
	in.eventually("the tasks are listed", func() bool { return in.snapshot().main().has("tasks#2") })
	keyFocus := func() string {
		if w := in.snapshot().key(); w != nil {
			return w.Focus
		}
		return ""
	}

	in.pointer("click", "search")
	in.key("m", "i", "c")
	in.eventually("only the matches show, done included", func() bool {
		w := in.snapshot().main()
		return w.has("tasks#1") && w.has("tasks#3") && !w.has("tasks#2")
	})
	in.pointer("click", "tasks#group:todo")
	in.key("cmd+n")
	in.eventually("cmd+n focuses New task, not the search", func() bool { return keyFocus() == "title" })

	in.pointer("click", "search")
	in.key("cmd+a", "delete")
	in.eventually("a cleared search lists every task", func() bool { return in.snapshot().main().has("tasks#2") })
	assert.True(t, in.snapshot().main().has("tasks#1"), "a header click during the search left Todo open")
	assert.False(t, in.snapshot().main().has("tasks#3"), "Done folds again")

	in.pointer("click", "tasks#2")
	in.focusPlugin("backlog", "backlog.sidebar")
	in.key("g", "c")
	in.eventually("gc in the tree focuses the search", func() bool { return keyFocus() == "search" })
}

func TestBacklogFocusedNoteTakesAnAgentNote(t *testing.T) {
	in := start(t, "macui-bnote", "")
	in.cm("command", "run", "backlog.add", "title=Task", "status=todo")
	in.cm("command", "run", "backlog.update", "id=1", "note=mine")
	in.focusPlugin("backlog", "backlog.sidebar")
	in.eventually("the task is listed", func() bool { return in.snapshot().main().has("tasks#1") })
	in.pointer("click", "tasks#1")
	in.eventually("the note shows", func() bool { return in.snapshot().main().has("note") })
	in.pointer("click", "note")
	in.eventually("the caret is in Note", func() bool { s := in.snapshot(); return s.key() != nil && s.key().Focus == "note" })

	in.cm("command", "run", "backlog.update", "--agent", "id=1", "note=from the agent")
	in.eventually("the agent's note reaches the form", func() bool {
		n := in.sdui("note")
		return n != nil && n.Props["value"] == "from the agent"
	})
	in.pointer("menu", "priority", "↓ Low")
	var task struct {
		Priority string `json:"priority"`
		Note     string `json:"note"`
	}
	in.eventually("the priority is saved", func() bool {
		in.json(&task, "command", "run", "backlog.get", "id=1")
		return task.Priority == "low"
	})
	assert.Equal(t, "from the agent", task.Note, "a focused Note the user didn't type in takes the agent's note, so the save keeps it")
}

func TestBacklogWontDo(t *testing.T) {
	in := start(t, "macui-bwont", "")
	in.cm("command", "run", "backlog.add", "title=First", "status=todo")
	in.cm("command", "run", "backlog.add", "title=Second", "status=todo")
	in.focusPlugin("backlog", "backlog.sidebar")
	in.eventually("the tasks are listed", func() bool { return in.snapshot().main().has("tasks#2") })
	keyFocus := func() string {
		if w := in.snapshot().key(); w != nil {
			return w.Focus
		}
		return ""
	}
	status := func(id string) string {
		var tk struct {
			Status string `json:"status"`
			Note   string `json:"note"`
		}
		in.json(&tk, "command", "run", "backlog.get", "id="+id)
		return tk.Status + " " + tk.Note
	}

	in.pointer("click", "tasks#1")
	in.eventually("task 1 shows Won't do", func() bool { return in.snapshot().main().has("wont-do") })
	in.key("w")
	in.eventually("w opens the reason field with the cursor in it", func() bool { return keyFocus() == "reasonText" })
	in.key("o", "l", "d", "return")
	in.eventually("return closes the task with the reason", func() bool { return status("1") == "wont_do Won't do: old" })
	in.eventually("the popover and the button go", func() bool {
		s := in.snapshot()
		return s.kind("popover") == nil && !s.main().has("wont-do")
	})

	in.pointer("menu", "tasks#2", "Won't Do…", "--context")
	in.eventually("the row menu opens the field on that task", func() bool { return keyFocus() == "reasonText" })
	in.pointer("click", "wont-do-2-cancel")
	in.eventually("cancel closes the popover", func() bool { return in.snapshot().kind("popover") == nil })
	assert.Equal(t, "todo ", status("2"))
}

func TestBacklogDiscussFromTheKeys(t *testing.T) {
	in := start(t, "macui-bdisc", "")
	in.cm("command", "run", "backlog.add", "title=First", "status=todo")
	in.focusPlugin("backlog", "backlog.sidebar")
	in.eventually("the task is listed", func() bool { return in.snapshot().main().has("tasks#1") })
	in.pointer("click", "tasks#1")
	in.eventually("the task opens", func() bool { return in.snapshot().main().has("discuss") })
	discussed := func() string {
		var tk struct {
			Status     string `json:"status"`
			Discussion *struct {
				Session string `json:"session"`
			} `json:"discussion"`
		}
		in.json(&tk, "command", "run", "backlog.get", "id=1")
		if tk.Discussion == nil {
			return tk.Status
		}
		return tk.Status + " " + tk.Discussion.Session
	}

	in.key("t")
	in.eventually("t opens the form with the cursor in it", func() bool {
		w := in.snapshot().key()
		return w != nil && w.Focus == "talkPrompt"
	})
	in.key("h", "i", "return")
	in.eventually("return starts the discussion", func() bool { return strings.HasPrefix(discussed(), "todo agt_") })
	in.focusPlugin("backlog", "backlog.sidebar")
	in.eventually("the page offers the discussion", func() bool {
		w := in.snapshot().main()
		return w.has("open-discussion") && !w.has("start")
	})
	in.key("x")
	in.eventually("x asks first", func() bool { return in.snapshot().kind("popover") != nil })
	in.key("return")
	in.eventually("return ends the discussion", func() bool { return discussed() == "todo" })
	in.eventually("the page offers an agent again", func() bool { return in.snapshot().main().has("start") })
}
