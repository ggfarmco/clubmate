package macui_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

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
		return s.kind("popover") == nil && s.kind("sheet") == nil && !s.main().has("wont-do")
	})

	in.pointer("menu", "tasks#2", "Won't do", "--context")
	in.eventually("the row menu opens the field on that task", func() bool { return keyFocus() == "reasonText" })
	in.pointer("click", "wont-do-form-cancel")
	in.eventually("cancel closes the popover", func() bool { return in.snapshot().kind("popover") == nil })
	assert.Equal(t, "todo ", status("2"))
}

func TestPinnedTodoCanReopen(t *testing.T) {
	in := start(t, "macui-todo", "")
	for i := 1; i <= 32; i++ {
		in.cm("command", "run", "backlog.add", fmt.Sprintf("title=Task %d", i), "status=todo")
	}
	in.focusPlugin("backlog", "backlog.sidebar")
	const group = "tasks#group:todo"
	in.eventually("task 15 is available", func() bool { return in.snapshot().main().has("tasks#15") })
	for _, id := range []string{"15", "16", "15"} {
		in.pointer("click", "tasks#"+id)
	}
	in.pointer("scroll", "tasks#15", "--dy=10")
	in.eventually("the header is pinned above the scrolled rows", func() bool {
		w := in.snapshot().main()
		tree, header := w.node("tasks"), w.node(group)
		return tree != nil && header != nil && tree.Frame.Y < header.Frame.Y && w.has("tasks#16")
	})
	in.pointer("click", group)
	in.eventually("only the collapsed heading remains", func() bool {
		w := in.snapshot().main()
		return w.has(group) && !w.has("tasks#16")
	})
	in.pointer("click", group)
	in.eventually("task 16 returns without leaving Backlog", func() bool {
		return in.snapshot().main().has("tasks#16")
	})
}

func TestBacklogOfflineButtons(t *testing.T) {
	in := start(t, "macui-task-off", "")
	in.cm("command", "run", "backlog.add", "title=Travel", "status=todo")
	in.focusPlugin("backlog", "backlog.sidebar")
	in.eventually("Travel appears", func() bool { return in.snapshot().main().has("tasks#1") })
	in.pointer("click", "tasks#1")
	in.eventually("the task opens", func() bool { return in.snapshot().main().has("start") })
	in.cm("ui", "present", "core.cut")
	in.eventually("the reason appears before any click", func() bool {
		w := in.snapshot().main()
		return w.has("screen.offline") && w.has("done") && w.has("start")
	})
	in.pointer("click", "description")
	in.key("z")
	in.eventually("the description is a draft", func() bool { return in.snapshot().main().has("form.save") })
	in.cm("ui", "present", "core.cut", "--hide")
	in.eventually("the draft still needs Save", func() bool {
		w := in.snapshot().main()
		return !w.has("screen.offline") && w.has("form.save")
	})
	task := func() string {
		var got struct{ Description string }
		in.json(&got, "command", "run", "backlog.get", "id=1")
		return got.Description
	}
	assert.Empty(t, task())
	in.pointer("click", "form.save")
	in.eventually("Save writes the draft", func() bool { return task() == "z" })
}

func TestDescriptionKeepsTypingAfterSave(t *testing.T) {
	in := start(t, "macui-desc", "")
	in.cm("command", "run", "backlog.add", "title=Violet", "status=todo")
	in.focusPlugin("backlog", "backlog.sidebar")
	in.eventually("Violet is listed", func() bool { return in.snapshot().main().has("tasks#1") })
	in.pointer("click", "tasks#1")
	in.eventually("the empty editor is visible", func() bool { return in.snapshot().main().has("description") })
	in.pointer("click", "description")
	// Wait for each server echo. A remounted editor lets the next d complete the task.
	want := ""
	for _, keys := range [][]string{{"s", "a", "n"}, {"d"}, {"a", "w", "x"}} {
		in.key(keys...)
		want += strings.Join(keys, "")
		in.eventually("the description is "+want, func() bool {
			var task struct{ Description, Status string }
			in.json(&task, "command", "run", "backlog.get", "id=1")
			if task.Status != "todo" {
				t.Fatalf("typing changed the task to %s at %q", task.Status, task.Description)
			}
			return task.Description == want && in.snapshot().main().has("described")
		})
	}
}
