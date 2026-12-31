package links

import (
	"cmp"
	"slices"

	"clubmate/pkg/contract"
	"clubmate/plugins/internal/editorapi"
)

func (l Link) inTerminal() bool {
	return l.Editor.Name == editorapi.NeovimName && l.Session != ""
}

func Old(l Link) bool {
	return l.inTerminal() && !l.Can(contract.EditorCanUnsaved)
}

type question struct {
	link Link
	root string
}

// questions says which editors to ask, without a root for all of their files, and whether one of them cannot be asked: it is an old one, or a terminal's Neovim without a link.
func questions(all []candidate, risk AtRisk, root dir) (asks []question, unknown bool) {
	slices.SortFunc(all, func(a, b candidate) int { return cmp.Compare(a.link.ID, b.link.ID) })
	ends := map[string]bool{}
	for _, t := range risk.Terminals {
		linked := false
		ends[t.Session] = true
		for _, c := range all {
			if c.link.Session != t.Session {
				continue
			}
			linked = true
			unknown = unknown || Old(c.link)
			if c.link.Can(contract.EditorCanUnsaved) {
				asks = append(asks, question{link: c.link})
			}
		}
		unknown = unknown || t.Nvim && !linked
	}
	if risk.Root == "" {
		return asks, unknown
	}
	for _, c := range all {
		near := closeness(c.dirs, root) > 0
		switch {
		case ends[c.link.Session]:
		case Old(c.link):
			unknown = unknown || near
		case c.link.Can(contract.EditorCanUnsaved) && (near || c.link.Workspace == risk.Workspace):
			asks = append(asks, question{link: c.link, root: risk.Root})
		}
	}
	return asks, unknown
}

func Serves(l Link, workspace string) bool {
	return !Old(l) && (l.Session == "" || l.Workspace == workspace)
}

func Own(l Link, workspace string) bool {
	return l.inTerminal() && Serves(l, workspace)
}

func Same(a, b string) bool {
	return closeness([]dir{dirAt(a)}, dirAt(b)) > 0
}

func only(all []candidate, workspace string, fits func(Link, string) bool) []candidate {
	return slices.DeleteFunc(all, func(c candidate) bool { return !fits(c.link, workspace) })
}
