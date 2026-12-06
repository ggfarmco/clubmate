package macui_test

import (
	"testing"
)

func TestTwoTerminalsVisibleTogether(t *testing.T) {
	in := start(t, "macui-surfaces", "")
	in.cm("command", "run", "terminals.new")
	in.cm("command", "run", "terminals.new")
	var ids []string
	in.eventually("two terminal sessions run", func() bool {
		var list []struct {
			ID    string `json:"id"`
			Owner string `json:"owner"`
		}
		in.json(&list, "session", "list")
		ids = nil
		for _, s := range list {
			if s.Owner == "terminals" {
				ids = append(ids, s.ID)
			}
		}
		return len(ids) == 2
	})
	in.focusPlugin("terminals", "terminals.main")

	in.cm("ui", "present", "testapp.twoSurfaces:"+ids[0]+","+ids[1])

	in.eventually("both terminals show side by side", func() bool {
		w := in.snapshot().main()
		terminal := func(id string) *element {
			return w.find(func(e element) bool { return e.ID == "terminal-"+id })
		}
		first, second := terminal(ids[0]), terminal(ids[1])
		return first != nil && second != nil && first.Frame.Width > 0 && first.Frame.X+first.Frame.Width <= second.Frame.X
	})
}
