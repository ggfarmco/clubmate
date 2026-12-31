package fswatch

import "strings"

const OverflowOver = 1000
const gitDir = "/.git/"

func Keep(path string) bool {
	_, rest, found := strings.Cut(path, gitDir)
	return !found || keepGit(rest)
}

func keepGit(rest string) bool {
	if rest == "HEAD" || rest == "index" || rest == "packed-refs" || reviewDB(rest) ||
		strings.HasPrefix(rest, "refs/heads/") || strings.HasPrefix(rest, "refs/remotes/") {
		return true
	}
	linked, ok := strings.CutPrefix(rest, "worktrees/")
	name, file, hasFile := strings.Cut(linked, "/")
	return ok && hasFile && name != "" && (file == "HEAD" || file == "index" || reviewDB(file))
}

func reviewDB(file string) bool {
	return file == "review.db" || file == "review.db-wal"
}

func keeper(gitRoots []string) func(string) bool {
	return func(path string) bool {
		for _, root := range gitRoots {
			if rest, ok := strings.CutPrefix(path, root+"/"); ok {
				return keepGit(rest)
			}
		}
		return Keep(path)
	}
}
