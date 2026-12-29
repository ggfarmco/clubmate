package macui_test

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func (in *instance) pickerRows() (top, keyCap string) {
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
		if slices.Contains(strings.Fields(e.Role), "keycap") {
			keyCap = e.ID
		}
	}
	return rows[0].ID, keyCap
}

func (in *instance) suggestionFocused() bool {
	in.t.Helper()
	top, keyCap := in.pickerRows()
	return top != "" && keyCap == top && in.selected(top)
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
			top, keyCap := in.pickerRows()
			return keyCap != "" && keyCap != top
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

func TestNvimWorktreeChat(t *testing.T) {
	in := start(t, "macui-nvim-chat", "")
	other := in.worktree(in.repo, "other", "2026-11-03T10:00:00")
	spawn := func(root, title string) string {
		var got struct{ Session string }
		in.json(&got, "command", "run", "agents.new", "worktree="+root, "title="+title, "prompt=hello")
		require.NotEmpty(t, got.Session)
		return got.Session
	}
	paper, oak, birch := spawn(in.repo, "Paper"), spawn(in.repo, "Oak"), spawn(other, "Birch")
	in.snapshotAt("1440x880")
	in.focusPlugin("editor-nvim", "editor-nvim.sidebar")
	in.pointer("click", "worktrees#"+in.repo)
	picker := func() bool {
		w := in.snapshot().main()
		return w.has("chat/sessions#"+paper) && w.has("chat/sessions#"+oak) && !w.has("chat/sessions#"+birch)
	}
	in.eventually("direct entry lists only sessions of main", picker)
	in.key("cmd+b")
	in.eventually("chat hides", func() bool { return !in.snapshot().main().has("chat/sessions") })
	in.key("cmd+b")
	in.eventually("chat returns", picker)
	pick := func(id string) {
		in.pointer("click", "chat/sessions#"+id)
		in.eventually("chat opens beside the same editor", func() bool {
			w := in.snapshot().main()
			return w.screen() == "editor-nvim:"+in.repo && w.has(id+"/composer") && w.has("header.menu")
		})
	}
	pick(paper)
	in.key("cmd+j")
	in.eventually("Paper opens in Agents", func() bool { return in.shows("agents:session/" + paper) })
	in.key("cmd+j")
	in.eventually("Paper returns with the picker button", func() bool { return in.snapshot().main().has("chat/back") })
	in.pointer("click", paper+"/composer")
	in.key("cmd+[")
	in.eventually("back from the composer keeps the worktree filter", picker)
	in.eventually("the picker has the keys after Back", in.suggestionFocused)
	in.key("j")
	var target string
	in.eventually("j moves to the next session", func() bool {
		top, cursor := in.pickerRows()
		target = strings.TrimPrefix(cursor, "chat/sessions#")
		return cursor != "" && cursor != top
	})
	in.key("return")
	in.eventually("Return opens the highlighted session", func() bool { return in.snapshot().main().has(target + "/composer") })
	in.pointer("click", "chat/back")
	in.eventually("All sessions also restores keyboard focus", in.suggestionFocused)
	pick(oak)
}
