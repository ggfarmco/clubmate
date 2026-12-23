package macui_test

import (
	"strings"
)

func (in *instance) showWikiPage(page string) {
	in.t.Helper()
	in.focusPlugin("wiki", "wiki.sidebar")
	row := func() *element {
		return in.snapshot().main().find(func(e element) bool { return strings.HasPrefix(e.ID, "pages#") && strings.HasSuffix(e.ID, "/"+page) })
	}
	in.eventually("the page is listed", func() bool { return row() != nil })
	in.pointer("click", row().ID)
	in.eventually("the page shows", func() bool { return strings.HasPrefix(in.snapshot().main().screen(), "wiki:") })
}
