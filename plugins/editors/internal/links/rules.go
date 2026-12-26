package links

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"clubmate/pkg/contract"
	"clubmate/plugins/internal/gitrepo"
)

const silentAfter = 30 * time.Second

type candidate struct {
	link Link
	dirs []dir
	used time.Time
}

func checkProtocol(version int) error {
	if version == contract.EditorProtocol {
		return nil
	}
	return fmt.Errorf("the editor speaks version %d of the editor protocol, Clubmate speaks version %d: update the older one", version, contract.EditorProtocol)
}

func gone(polled, now time.Time) bool {
	return now.Sub(polled) >= silentAfter
}

func pick(all []candidate, root dir, capability, name string) (Link, bool) {
	var best candidate
	rank := 0
	for _, c := range all {
		if !c.link.Can(capability) || (name != "" && c.link.Editor.Name != name) {
			continue
		}
		r := closeness(c.dirs, root)
		if r > rank || (r == rank && r > 0 && c.used.After(best.used)) {
			best, rank = c, r
		}
	}
	return best.link, rank > 0
}

func closeness(dirs []dir, root dir) int {
	if root == (dir{}) {
		return 1
	}
	near := 0
	for _, d := range dirs {
		switch {
		case d.path == root.path:
			return 2
		case d.tree != "" && d.tree == root.tree, d.tree == "" && gitrepo.Within(root.path, d.path):
			near = 1
		}
	}
	return near
}

func latest(all []candidate, workspace, capability string) (Link, bool) {
	all = slices.DeleteFunc(slices.Clone(all), func(c candidate) bool {
		return c.link.Workspace != workspace || !c.link.Can(capability)
	})
	if len(all) == 0 {
		return Link{}, false
	}
	return slices.MaxFunc(all, func(a, b candidate) int { return a.used.Compare(b.used) }).link, true
}

func selecting(all []candidate, workspace string, roots []dir) (Link, bool) {
	if len(roots) == 0 {
		return latest(all, workspace, contract.EditorCanSelection)
	}
	var found []candidate
	for _, root := range roots {
		link, ok := pick(all, root, contract.EditorCanSelection, "")
		if i := slices.IndexFunc(all, func(c candidate) bool { return c.link.ID == link.ID }); ok && i >= 0 {
			found = append(found, all[i])
		}
	}
	if len(found) == 0 {
		return Link{}, false
	}
	return slices.MaxFunc(found, func(a, b candidate) int { return a.used.Compare(b.used) }).link, true
}

func around(all []candidate, workspace string, root dir, capability string) []Link {
	var found []Link
	for _, c := range all {
		if c.link.Can(capability) && (c.link.Workspace == workspace || closeness(c.dirs, root) > 0) {
			found = append(found, c.link)
		}
	}
	slices.SortFunc(found, func(a, b Link) int { return cmp.Compare(a.ID, b.ID) })
	return found
}

func holds(root, file dir) bool {
	return gitrepo.Within(file.path, root.path) && (root.tree == "" || file.tree == root.tree)
}

func present(open []contract.EditorReview, r contract.EditorReview) []contract.EditorReview {
	i := slices.IndexFunc(open, func(o contract.EditorReview) bool { return o.ID == r.ID })
	switch {
	case r.State == contract.EditorReviewClosed && i >= 0:
		return slices.Delete(slices.Clone(open), i, i+1)
	case r.State == contract.EditorReviewClosed:
		return open
	case i < 0:
		return append(slices.Clone(open), r)
	}
	open = slices.Clone(open)
	open[i] = r
	return open
}

func rootOf(roots []string, dirs []dir, file string) string {
	best := 0
	for i, d := range dirs {
		if gitrepo.Within(file, d.path) && (!gitrepo.Within(file, dirs[best].path) || len(d.path) > len(dirs[best].path)) {
			best = i
		}
	}
	return roots[best]
}

func nameOf(l Link) string {
	return cmp.Or(l.Editor.Name, "The editor")
}
