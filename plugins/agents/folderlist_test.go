package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func repoAt(t *testing.T, elem ...string) string {
	t.Helper()
	repo := filepath.Join(elem...)
	require.NoError(t, os.MkdirAll(repo, 0o700))
	gitAt(t, repo, "init", "-q", "-b", "main")
	gitAt(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "i")
	return repo
}

func gitAt(t *testing.T, dir string, args ...string) {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	require.NoError(t, err, string(out))
}

func readFolders(ctx context.Context, paths ...string) spaceFolders {
	var cache folderCache
	w := pluginsdk.Workspace{Name: "storefront"}
	for _, path := range paths {
		w.Folders = append(w.Folders, contract.Folder{Path: path, Seen: true})
	}
	return readSpaceFolders(w, func(worktree string) string { return cache.primaryOf(ctx, worktree) })
}

func TestGroupLabelNamesTheFolderThatOwnsTheWorktree(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	shop, api := repoAt(t, base, "shop"), repoAt(t, base, "shop-api")
	otherAPI := repoAt(t, base, "old/shop-api")
	notes := filepath.Join(base, "notes")
	for _, dir := range []string{notes, filepath.Join(shop, "apps/web"), filepath.Join(shop, "apps/admin")} {
		require.NoError(t, os.MkdirAll(dir, 0o700))
	}
	cart := filepath.Join(base, "wt/cart")
	gitAt(t, shop, "worktree", "add", "-q", "-b", "cart", cart)

	for name, tc := range map[string]struct {
		folders          []string
		worktree, branch string
		want             string
	}{
		"one folder keeps the branch alone":      {[]string{shop}, shop, "main", "main"},
		"the folder's own checkout":              {[]string{shop, api}, api, "main", "shop-api · main"},
		"a worktree outside the folder":          {[]string{api, shop}, cart, "cart", "shop · cart"},
		"a worktree that is gone":                {[]string{api, shop}, filepath.Join(shop, ".worktrees/gone"), "", "shop · gone"},
		"a subfolder of a repo":                  {[]string{filepath.Join(shop, "apps/admin"), filepath.Join(shop, "apps/web")}, filepath.Join(cart, "apps/web"), "cart", "web · cart"},
		"a folder that is not a repo":            {[]string{shop, notes}, notes, "", "notes"},
		"a worktree no folder owns":              {[]string{api, notes}, cart, "cart", "cart"},
		"two folders with the same name":         {[]string{api, otherAPI}, otherAPI, "main", "old/shop-api · main"},
		"a worktree that is a folder of its own": {[]string{shop, cart}, cart, "cart", "cart · cart"},
	} {
		assert.Equal(t, tc.want, readFolders(t.Context(), tc.folders...).label(tc.worktree, tc.branch), name)
	}
}

func TestFolderListCountsSessionsAndMarksNewAndMissing(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	acme := filepath.Join(base, "acme")
	billing, web := repoAt(t, acme, "billing"), repoAt(t, acme, "web")
	infra, gone := repoAt(t, base, "infra"), filepath.Join(base, "gone")
	feat := filepath.Join(billing, ".worktrees/feat")
	w := pluginsdk.Workspace{Name: "acme", Folders: []contract.Folder{{Path: acme, Seen: true}, {Path: billing, Seen: true}, {Path: web, Seen: true}, {Path: infra, AddedBy: "Fix login"}, {Path: gone, Seen: true}}}
	rows := []sessionRow{
		{Rec: record{ID: "agt_root", Worktree: acme}},
		{Rec: record{ID: "agt_late", Worktree: feat}},
		{Rec: record{ID: "agt_main", Worktree: billing}},
		{Rec: record{ID: "agt_child", Worktree: billing, ParentSession: "agt_main"}},
		{Rec: record{ID: "agt_closed", Worktree: web, Status: statusClosed}},
		{Rec: record{ID: "agt_paused", Worktree: infra}, Group: groupPaused},
	}
	view := func(w pluginsdk.Workspace) sdui.Node {
		var cache folderCache
		folders := readSpaceFolders(w, func(worktree string) string { return cache.primaryOf(t.Context(), worktree) })
		return foldersView(w, folders, folders.uses(rows, map[string]string{acme: "0", billing: "1", feat: "2", infra: "3"}), rowTools{folders: w.Paths(), workspace: w.Name})
	}

	list := view(w)
	items := list.Children[1].Props["items"].([]sdui.TreeItem)
	type row struct{ Label, Count, Opens, Badge string }
	var got []row
	var visit func(items []sdui.TreeItem, indent string)
	visit = func(items []sdui.TreeItem, indent string) {
		for _, item := range items {
			r := row{Label: indent + item.Label, Count: item.Detail, Opens: item.MirrorOf}
			for _, b := range item.Badges {
				r.Badge += b.Text
			}
			got = append(got, r)
			visit(item.Children, indent+"  ")
		}
	}
	visit(items, "")
	assert.Equal(t, []row{
		{"acme", "3", groupPrefix + acme, ""},
		{"  billing", "2", groupPrefix + billing, ""},
		{"  web", "", "", ""},
		{"infra", "1", "agt_paused", newFolderWord},
		{"gone", "", "", missingFolderWord},
		{"Add a folder to acme…", "", "", ""},
	}, got)
	assert.Equal(t, infra+"\nadded by Fix login", items[1].Help)
	assert.Equal(t, []sdui.MenuEntry{{Action: folderRemove, Label: "Remove from acme…", Destructive: true}}, items[2].Menu)
	assert.Equal(t, []any{"acme · 5 folders", missingFolderTone}, []any{list.Children[0].Props["text"], list.Children[0].Props["tone"]})

	w.Folders = w.Folders[:4]
	assert.Equal(t, newFolderTone, view(w).Children[0].Props["tone"], "only a new folder is left")
	w.Home = true
	assert.Equal(t, "empty", view(w).Type)
}
