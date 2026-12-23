package main_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

func (f *fixture) listItem(t *testing.T, workspace string, match func(sdui.TreeItem) bool) sdui.TreeItem {
	t.Helper()
	var found sdui.TreeItem
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool {
		for _, tree := range cardsOf(n, "tree") {
			raw, _ := json.Marshal(tree.Props["items"])
			var items []sdui.TreeItem
			_ = json.Unmarshal(raw, &items)
			for _, item := range flatItems(items) {
				if match(item) {
					found = item
					return true
				}
			}
		}
		return false
	})
	return found
}

func flatItems(items []sdui.TreeItem) []sdui.TreeItem {
	var out []sdui.TreeItem
	for _, item := range items {
		out = append(append(out, item), flatItems(item.Children)...)
	}
	return out
}

func holds(id string) func(sdui.TreeItem) bool {
	return func(item sdui.TreeItem) bool {
		return strings.HasPrefix(item.ID, "wt:") && item.Block == nil && slices.ContainsFunc(item.Children, func(c sdui.TreeItem) bool { return c.ID == id })
	}
}

func TestAFoldedGroupStaysFoldedForANewQuestionAndOpensWhenTheUserGoesToARowInIt(t *testing.T) {
	t.Parallel()
	f := start(t, waitingScript())
	workspace := f.workspace(t, newRepo(t))
	quiet := f.newSession(t, workspace)
	home := f.listItem(t, workspace, holds(f.asks(t, workspace, "run tests", "waiting"))).ID
	f.h.Event(t, workspace, "agents.sidebar", "sessions", "collapse", home)
	f.asks(t, workspace, "run tests", "waiting")
	f.listItem(t, workspace, func(item sdui.TreeItem) bool {
		return item.ID == home && !item.Expanded && item.Waits != nil && item.Waits.Text == "2 need you"
	})
	require.NoError(t, f.run(t, workspace, "agents.select", map[string]any{"session": quiet}, nil))
	f.listItem(t, workspace, holds(quiet))
}
