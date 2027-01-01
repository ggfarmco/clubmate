package graphs

import (
	"path/filepath"

	"clubmate/plugins/internal/gitrepo"
)

// stepPlace is where a step runs, as the page says it: nothing at the root of the run's folder, the path from the root below it, else whole, the full path. It is for display only: the rules and the test lock compare spec.Dir and spec.Main.
func stepPlace(root, dir, whole string) string {
	if root == "" || !gitrepo.Within(dir, root) {
		return whole
	}
	rel, err := filepath.Rel(root, dir)
	switch {
	case err != nil:
		return whole
	case rel == ".":
		return ""
	}
	return rel
}
