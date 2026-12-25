package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/repocache"
	"clubmate/plugins/internal/gitrepo"
)

const (
	foldersSlot     = "agents.folders"
	foldersTree     = "folders"
	foldersTitle    = "foldersTitle"
	actFoldersCheck = "foldersCheck"
	addFolderItem   = "add"
	manageItem      = "manage"

	folderIcon        = "folder"
	missingFolderIcon = "questionmark.folder"
	newFolderWord     = "new"
	missingFolderWord = "missing"
	newFolderTone     = "neutral"
	missingFolderTone = "warning"
	folderAddedBy     = "added by %s"
	folderLabelJoin   = " · "
)

type spaceFolder struct {
	contract.Folder
	name    string
	real    string
	primary string
	rel     string
	repo    bool
	missing bool
}

type spaceFolders struct {
	list    []spaceFolder
	primary func(worktree string) string
	owners  *repocache.Owners
	checked map[string]repocache.Owner
}

type folderUse struct {
	sessions int
	row      string
}

func (a *app) spaceFolders(ctx context.Context, w pluginsdk.Workspace) spaceFolders {
	out := readSpaceFolders(w, func(worktree string) string { return a.folders.PrimaryOf(ctx, worktree) })
	out.owners, out.checked = a.folders.Owners(w.ID, out.key()), map[string]repocache.Owner{}
	return out
}

func (s spaceFolders) key() string {
	var b strings.Builder
	for _, f := range s.list {
		fmt.Fprintf(&b, "%q %q %q %q %t\n", f.Path, f.real, f.primary, f.rel, f.missing)
	}
	return b.String()
}

func readSpaceFolders(w pluginsdk.Workspace, primary func(worktree string) string) spaceFolders {
	out := spaceFolders{primary: primary}
	names := map[string]int{}
	for _, f := range w.Folders {
		names[filepath.Base(f.Path)]++
	}
	for _, f := range w.Folders {
		folder := spaceFolder{Folder: f, name: filepath.Base(f.Path), real: gitrepo.Canonical(f.Path)}
		if names[folder.name] > 1 {
			folder.name = filepath.Join(filepath.Base(filepath.Dir(f.Path)), folder.name)
		}
		if _, err := os.Stat(f.Path); errors.Is(err, fs.ErrNotExist) {
			folder.missing = true
		} else {
			folder.primary, folder.rel, folder.repo = out.place(folder.real)
		}
		out.list = append(out.list, folder)
	}
	return out
}

func (s spaceFolders) place(real string) (string, string, bool) {
	top, ok := gitrepo.RepoRoot(real)
	if !ok {
		return "", "", false
	}
	return s.primary(top), relTo(top, real), true
}

func (s spaceFolders) owner(worktree string) repocache.Owner {
	owner, ok := s.checked[worktree]
	if !ok {
		owner = s.owners.Of(worktree, func() (repocache.Owner, bool) { return s.findOwner(worktree) })
		s.checked[worktree] = owner
	}
	return owner
}

func (s spaceFolders) findOwner(worktree string) (repocache.Owner, bool) {
	real := gitrepo.Canonical(worktree)
	if i := slices.IndexFunc(s.list, func(f spaceFolder) bool { return f.real == real }); i >= 0 {
		return repocache.Owner{At: i, Same: true}, true
	}
	primary, rel, repo := s.place(real)
	sure := !repo || primary != ""
	best := -1
	if primary != "" {
		for i, f := range s.list {
			switch {
			case f.primary != primary:
			case f.rel == rel:
				return repocache.Owner{At: i}, sure
			case best < 0:
				best = i
			}
		}
	}
	if best < 0 {
		best = s.holder(real)
	}
	return repocache.Owner{At: best}, sure
}

func (s spaceFolders) holder(real string) int {
	best := -1
	for i, f := range s.list {
		if f.real != real && gitrepo.Within(real, f.real) && (best < 0 || len(f.real) > len(s.list[best].real)) {
			best = i
		}
	}
	return best
}

func (s spaceFolders) label(worktree, branch string) string {
	place := cmp.Or(branch, filepath.Base(worktree))
	if len(s.list) < 2 {
		return place
	}
	owner := s.owner(worktree)
	if owner.At < 0 {
		return place
	}
	f := s.list[owner.At]
	if branch == "" && owner.Same {
		return f.name
	}
	return f.name + folderLabelJoin + place
}

func (s spaceFolders) uses(rows []sessionRow, order map[string]string) []folderUse {
	uses := make([]folderUse, len(s.list))
	first := make([]string, len(s.list))
	roots, _ := sidebarTree(rows)
	for _, row := range roots {
		if row.Rec.closed() || row.Rec.restricted() {
			continue
		}
		wt := row.Rec.Worktree
		i := s.owner(wt).At
		if i < 0 {
			continue
		}
		uses[i].sessions++
		switch {
		case row.Group == groupPaused:
			uses[i].row = cmp.Or(uses[i].row, row.Rec.ID)
		case first[i] == "" || cmp.Or(order[wt], wt) < first[i]:
			first[i], uses[i].row = cmp.Or(order[wt], wt), row.Rec.ID
		}
	}
	return uses
}

func foldersView(w pluginsdk.Workspace, folders spaceFolders, uses []folderUse, tools rowTools) sdui.Node {
	if w.Home || len(folders.list) == 0 {
		return sdui.Empty("")
	}
	tone := ""
	inside := map[int][]int{}
	var tops []int
	for i, f := range folders.list {
		switch {
		case f.missing:
			tone = missingFolderTone
		case !f.Seen:
			tone = cmp.Or(tone, newFolderTone)
		}
		if up := folders.holder(f.real); up >= 0 && !folders.list[up].repo {
			inside[up] = append(inside[up], i)
			continue
		}
		tops = append(tops, i)
	}
	var items func(of []int) ([]sdui.TreeItem, int)
	items = func(of []int) ([]sdui.TreeItem, int) {
		var out []sdui.TreeItem
		total := 0
		for _, i := range of {
			children, n := items(inside[i])
			n += uses[i].sessions
			total += n
			item := folderItem(folders.list[i], uses[i].row, tools)
			if n > 0 {
				item.Detail = strconv.Itoa(n)
			}
			item.Children, item.HasChildren, item.Expanded = children, len(children) > 0, len(children) > 0
			out = append(out, item)
		}
		return out, total
	}
	list, _ := items(tops)
	list = append(list,
		sdui.TreeItem{ID: addFolderItem, Label: addFolderWord, Icon: "plus", Action: true, Menu: []sdui.MenuEntry{{Action: folderAddFolder, Label: addFolderWord, ClientAction: clientAddFolder}}},
		sdui.TreeItem{ID: manageItem, Label: manageWord, Icon: "gearshape", Action: true, Menu: []sdui.MenuEntry{manageEntry}})
	title := sdui.WithID(sdui.Text(fmt.Sprintf("%s · %d %s", w.Name, len(folders.list), plural(len(folders.list), "folder", "folders"))), foldersTitle)
	if tone != "" {
		title = sdui.WithTone(title, tone)
	}
	return sdui.VStack(title, sdui.Tree(foldersTree, list, ""))
}

func folderItem(f spaceFolder, row string, tools rowTools) sdui.TreeItem {
	help := []string{f.Path}
	if f.AddedBy != "" {
		help = append(help, fmt.Sprintf(folderAddedBy, f.AddedBy))
	}
	item := sdui.TreeItem{ID: groupPrefix + f.Path, Label: f.name, Icon: folderIcon, Help: strings.Join(help, "\n"), MirrorOf: row}
	if !f.Seen {
		item.Badges = append(item.Badges, sdui.HeaderBadge{Text: newFolderWord})
	}
	if f.missing {
		item.Icon = missingFolderIcon
		item.Badges = append(item.Badges, sdui.HeaderBadge{Text: missingFolderWord, Tone: missingFolderTone})
		item.Menu = []sdui.MenuEntry{tools.removeEntry()}
		return item
	}
	item.Menu = tools.menu(f.Path)
	return item
}
