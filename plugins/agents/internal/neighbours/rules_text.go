package neighbours

import (
	"fmt"
	"slices"
	"strings"
)

const (
	sessionHead      = "[Clubmate neighbours] Open sessions change files that you change: "
	readFormat       = " Before you edit these files, read their version: %s. Do not edit their worktree. If your changes clash, %s."
	whoFormat        = "%q (session %s, branch %s): %s"
	diffFormat       = "git -C %s diff %s -- %s"
	newFileFormat    = "%s (new, not committed)"
	tellParentText   = "tell your parent session"
	tellUserText     = "tell the user in your report"
	childFormat      = "It changes files that open session %q (%s, branch %s) changes too: %s."
	childMoreFormat  = "%d more open sessions change the same files."
	landerFormat     = "Open session %q (%s, branch %s) changes %s too; its landing can conflict with yours."
	landerMoreFormat = "%d more open sessions change the same files; their landings can conflict with yours."
	moreFilesFormat  = "%s, and %d more"
	moreWhoFormat    = "and %d more"
)

// ForSession is the block of a prompt, with the keys of the pairs that it tells. It is empty when told holds all of them.
func ForSession(told []string, ns []Neighbour, hasParent bool) (text string, keys []string) {
	ns = newPairs(told, sessionPairKey, ns)
	if len(ns) == 0 {
		return "", nil
	}
	shown, more := shownPairs(ns)
	who := lines(ns, shown, whoFormat)
	if more > 0 {
		who = append(who, fmt.Sprintf(moreWhoFormat, more))
	}
	var reads []string
	for _, n := range shown {
		reads = append(reads, n.readCommand())
	}
	tell := tellUserText
	if hasParent {
		tell = tellParentText
	}
	text = sessionHead + strings.Join(who, "; ") + "." + fmt.Sprintf(readFormat, strings.Join(reads, "; "), tell)
	return text, toldKeys(shown, sessionPairKey)
}

// ForParent is what the parent of a child hears when the child's turn ends.
func ForParent(told []string, child string, ns []Neighbour) (text string, keys []string) {
	return note(told, childPairKey(child), ns, childFormat, childMoreFormat)
}

// ForLander is the note of a landing.
func ForLander(told []string, ns []Neighbour) (text string, keys []string) {
	return note(told, sessionPairKey, ns, landerFormat, landerMoreFormat)
}

func note(told []string, key pairKey, ns []Neighbour, format, moreFormat string) (text string, keys []string) {
	ns = newPairs(told, key, ns)
	if len(ns) == 0 {
		return "", nil
	}
	shown, more := shownPairs(ns)
	out := lines(ns, shown, format)
	if more > 0 {
		out = append(out, fmt.Sprintf(moreFormat, more))
	}
	return strings.Join(out, " "), toldKeys(shown, key)
}

// lines needs shown to be the start of all: the rest of a neighbour's files is only counted.
func lines(all, shown []Neighbour, format string) []string {
	var out []string
	for i, n := range shown {
		files := strings.Join(n.Files, ", ")
		if more := len(all[i].Files) - len(n.Files); more > 0 {
			files = fmt.Sprintf(moreFilesFormat, files, more)
		}
		out = append(out, fmt.Sprintf(format, n.Title, n.ID, n.Branch, files))
	}
	return out
}

func (n Neighbour) readCommand() string {
	tracked := slices.DeleteFunc(slices.Clone(n.Files), func(f string) bool { return slices.Contains(n.untracked, f) })
	var parts []string
	if len(tracked) > 0 {
		parts = append(parts, fmt.Sprintf(diffFormat, n.Worktree, n.mergeBase, strings.Join(tracked, " ")))
	}
	for _, f := range n.untracked {
		parts = append(parts, fmt.Sprintf(newFileFormat, n.Worktree+"/"+f))
	}
	return strings.Join(parts, ", ")
}
