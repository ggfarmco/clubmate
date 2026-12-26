package macui_test

import (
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
