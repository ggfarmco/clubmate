package macui_test

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func (in *instance) pickerRows() (top, cursor string) {
	in.t.Helper()
	var rows []element
	for _, e := range in.snapshot().main().elements {
		if strings.HasPrefix(e.ID, "chat/sessions#") {
			rows = append(rows, e)
		}
	}
	if len(rows) == 0 {
		return "", ""
	}
	slices.SortFunc(rows, func(a, b element) int { return cmp.Compare(a.Frame.Y, b.Frame.Y) })
	for _, e := range rows {
		if slices.Contains(strings.Fields(e.Role), "focused") {
			cursor = e.ID
		}
	}
	return rows[0].ID, cursor
}

func (in *instance) suggestionFocused() bool {
	in.t.Helper()
	top, cursor := in.pickerRows()
	return top != "" && cursor == top && in.selected(top)
}

func TestChatPickerTakesFocusOnOpen(t *testing.T) {
	in := start(t, "macui-chatpanel", "")
	in.cm("agent", "spawn", "First")
	in.cm("agent", "spawn", "Second")
	in.eventually("both sessions are open", func() bool { return len(in.sessions()) == 2 })
	args, err := json.Marshal(map[string]string{"page": "a.md", "content": "# A\n\nBody.\n", "summary": "seed"})
	require.NoError(t, err)
	in.cm("command", "run", "wiki.write", "--args", string(args))

	moves := func(in *instance) {
		in.key("j")
		in.eventually("j moves the cursor off the suggestion", func() bool {
			top, cursor := in.pickerRows()
			return cursor != "" && cursor != top
		})
	}

	t.Run("Got it on the Wiki hint gives focus back to the picker", func(t *testing.T) {
		in := in.at(t)
		in.showWikiPage("a.md")
		in.key("cmd+b")
		in.eventually("the hint shows over the focused picker", func() bool {
			return in.snapshot().main().has("barNote/dismiss") && in.suggestionFocused()
		})
		in.pointer("click", "barNote/dismiss")
		in.eventually("the hint goes and the picker keeps focus", func() bool {
			return !in.snapshot().main().has("barNote/dismiss") && in.suggestionFocused()
		})
		moves(in)
	})
}
