package main_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

func TestFoldersSlotAndGroupLabelsAgree(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	shop, api := repoIn(t, base, "shop"), repoIn(t, base, "shop-api")
	workspace := f.workspace(t, shop)
	var made struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.h.Client(t).Call(t.Context(), "workspace.folder.add", map[string]any{"id": workspace, "path": api}, nil))
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"worktree": api}, &made))

	hasItem := func(id, key, want string) func(sdui.Node) bool {
		return func(n sdui.Node) bool {
			for _, tree := range sheetNodes(n, "tree") {
				items, _ := tree.Props["items"].([]any)
				for _, raw := range items {
					if item, _ := raw.(map[string]any); item["id"] == id && item[key] == want {
						return true
					}
				}
			}
			return false
		}
	}
	f.h.WaitSlot(t, workspace, "agents.sidebar", hasItem("wt:"+api, "label", "shop-api · main"))
	f.h.WaitSlot(t, workspace, "agents.folders", hasItem("wt:"+api, "detail", "1"))
	var list []struct {
		ID    string `json:"id"`
		Label string `json:"listGroupLabel"`
	}
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{"session": made.Session}, &list))
	require.Len(t, list, 1)
	assert.Equal(t, "shop-api · main", list[0].Label)

	require.NoError(t, os.Rename(shop, shop+"-moved"))
	f.h.Event(t, workspace, "agents.folders", "folders", "foldersCheck", nil)
	f.h.WaitSlot(t, workspace, "agents.folders", hasItem("wt:"+shop, "icon", "questionmark.folder"))
}
