package main

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"strings"

	"clubmate/pkg/docext"
	"clubmate/pkg/pluginsdk"
)

const (
	startLayout    = "20060102T150405.000000000Z"
	homeListGroup  = "0"
	otherListGroup = "1"
	boardGroupID   = "board:"
	boardIcon      = "square.grid.3x2"
	boardLabel     = "Board"
)

func boardGroup(rec *record) string {
	if rec.Card == nil || rec.Card.Board == "" {
		return ""
	}
	return boardGroupID + rec.Card.Board
}

func groupOf(rec *record) string {
	return cmp.Or(boardGroup(rec), rec.Worktree)
}

func boardTitle(rec *record) string {
	return cmp.Or(rec.Card.BoardTitle, boardLabel)
}

func startedFirst(x, y record) int {
	return cmp.Or(x.CreatedAt.Compare(y.CreatedAt), strings.Compare(x.ID, y.ID))
}

func listKey(rec record) string {
	return rec.CreatedAt.UTC().Format(startLayout) + " " + rec.ID
}

func groupKeys(recs []record, home string) map[string]string {
	return groupKeysOf(recordRefs(recs), home)
}

func groupKeysOf(recs []*record, home string) map[string]string {
	keys := map[string]string{}
	for _, rec := range recs {
		if g := boardGroup(rec); g != "" {
			key := otherListGroup + rec.CreatedAt.UTC().Format(startLayout) + " " + g
			if old, ok := keys[g]; !ok || key < old {
				keys[g] = key
			}
			continue
		}
		if _, ok := keys[rec.Worktree]; ok {
			continue
		}
		if rec.Worktree == home && home != "" {
			keys[rec.Worktree] = homeListGroup
			continue
		}
		keys[rec.Worktree] = otherListGroup + rec.CreatedAt.UTC().Format(startLayout) + " " + rec.Worktree
	}
	return keys
}

func setOrder(infos []sessionInfo, home string) {
	recs := sessionRecords(infos)
	groups := groupKeysOf(recs, home)
	firstNode := map[string]*record{}
	for _, rec := range recs {
		if run := runID(*rec); run != "" {
			if first, ok := firstNode[run]; !ok || startedFirst(*rec, *first) < 0 {
				firstNode[run] = rec
			}
		}
	}
	for i := range infos {
		infos[i].ListKey = listKey(*infos[i].record)
		switch first, ok := firstNode[infos[i].ID]; {
		case infos[i].Kind == "":
			infos[i].ListGroupKey = groups[groupOf(infos[i].record)]
		case infos[i].Kind == kindRun && ok:
			infos[i].ListKey, infos[i].ListGroupKey, infos[i].Worktree = listKey(*first), groups[first.Worktree], first.Worktree
		}
	}
}

func setGroupLabels(infos []sessionInfo, label func(worktree string) string) {
	labels := map[string]string{}
	for _, info := range infos {
		if info.Kind == "" && boardGroup(info.record) != "" {
			continue
		}
		if _, ok := labels[info.Worktree]; !ok && info.ListGroupKey != "" && info.Night == "" {
			labels[info.Worktree] = label(info.Worktree)
		}
	}
	for i, info := range infos {
		if info.Kind == "" && boardGroup(info.record) != "" {
			infos[i].ListGroupLabel, infos[i].ListGroupBoard = boardTitle(info.record), true
			continue
		}
		if info.ListGroupKey != "" {
			infos[i].ListGroupLabel = cmp.Or(labels[info.Worktree], filepath.Base(info.Worktree))
		}
	}
}

func waitingDoc(doc gatedDoc, root string) docWaiting {
	file, _, _ := strings.Cut(doc.Path, "#")
	return docWaiting{Path: doc.Path, Title: docName(doc), Kind: docext.Kind(file), Rel: relTo(root, file)}
}

func sessionRecords(infos []sessionInfo) []*record {
	out := make([]*record, 0, len(infos))
	for i := range infos {
		if infos[i].Kind == "" {
			out = append(out, infos[i].record)
		}
	}
	return out
}

func setListRows(infos []sessionInfo, needs map[string]runNeed) listTree {
	recs := sessionRecords(infos)
	nest := nestsOf(recs)
	rows := make([]sessionRow, 0, len(recs))
	index := make(map[string]int, len(infos))
	for i := range infos {
		info := &infos[i]
		index[info.ID] = i
		if strings.HasPrefix(info.InboxKey, inboxNeeds) && info.Kind != kindGate && info.Kind != kindCard && askHeaderWord(*info.record) != askHeaderWhy {
			infos[i].RowWord, infos[i].RowLine = asksWord, asksWord
		}
		if info.underCard {
			infos[i].RowWord, infos[i].RowLine = asksWord, asksWord
		}
		if info.Kind != "" {
			continue
		}
		row := sessionRow{Rec: infos[i].record, Children: info.ChildStatus, Landing: info.Landing, Ungated: info.Ungated, Owner: info.QueueOwner, AgentWords: info.AgentWords}
		row.attachNeeds(needs, nest)
		rows = append(rows, row)
		for _, doc := range info.OpenOnSelect {
			if !slices.ContainsFunc(infos[i].DocsWaiting, func(w docWaiting) bool { return docFile(w.Path) == docFile(doc.Path) }) {
				infos[i].DocsWaiting = append(infos[i].DocsWaiting, waitingDoc(doc, info.Worktree))
			}
		}
		if infos[i].RowWord == "" {
			words := rowWordsOf(row)
			infos[i].RowWord, infos[i].RowLine, infos[i].RowTone, infos[i].RowGlyph = words.Word, words.Line, words.Tone, words.Glyph
		}
	}
	roots, kids := sidebarTree(rows)
	for _, row := range rows {
		info := &infos[index[row.Rec.ID]]
		if row.Rec.Task != nil {
			info.TaskSummary = repoSummary(*row.Rec, waitsBelow(row, kids))
		}
		if len(kids[row.Rec.ID]) > 0 || len(row.Rec.repoEntries()) > 0 {
			words, tone := foldedLine(row, kids)
			info.RowFolded, info.RowFoldedTone = &words, tone
		}
	}
	for id := range numberedSet(roots) {
		infos[index[id]].Numbered = true
	}
	for i := range infos {
		if infos[i].Kind == kindRun && infos[i].RowUnder == "" {
			infos[i].Numbered = true
		}
	}
	markRoots(roots, kids)
	for _, row := range roots {
		if !row.Rec.closed() && !row.Rec.restricted() && row.Open > 0 {
			infos[index[row.Rec.ID]].ListOpen = row.Open
		}
	}
	return listTree{roots: roots, kids: kids}
}

func (a *app) home(ctx context.Context, workspaceID string) (string, error) {
	_, home, err := a.workspaceHome(ctx, workspaceID)
	return home, err
}

func (a *app) workspaceHome(ctx context.Context, workspaceID string) (pluginsdk.Workspace, string, error) {
	workspace, err := a.host.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return pluginsdk.Workspace{}, "", err
	}
	home, _, err := workRoot(workspace)
	return workspace, home, err
}

func sidebarWindow(recs []record, exempt map[string]bool) []record {
	drop := -maxSidebarRows
	for i := range recs {
		if _, ok := exempt[recs[i].ID]; !ok {
			drop++
		}
	}
	if drop <= 0 {
		return recs
	}
	out := make([]record, 0, len(recs)-drop)
	for i := range recs {
		if _, ok := exempt[recs[i].ID]; !ok && drop > 0 {
			drop--
			continue
		}
		out = append(out, recs[i])
	}
	return out
}

func shownRecords(recs []record, hide map[string]bool) []record {
	n := 0
	for i := range recs {
		if !hide[recs[i].ID] {
			n++
		}
	}
	out := make([]record, 0, n)
	for i := range recs {
		if !hide[recs[i].ID] {
			out = append(out, recs[i])
		}
	}
	return out
}

func newestPick(recs []record) string {
	for _, rec := range slices.Backward(recs) {
		if !rec.restricted() && rec.GateFor == nil {
			return rec.ID
		}
	}
	return ""
}

func (row *sessionRow) attachNeeds(needs map[string]runNeed, nest map[string]reviewerNest) {
	if n, ok := needs[runID(*row.Rec)]; ok {
		row.RunNeed = &n
	}
	if l := row.Landing; l != nil && l.Run != "" {
		if n, ok := needs[l.Run]; ok {
			row.GateAsk = &n
		}
	}
	if n, ok := nest[row.Rec.ID]; ok {
		row.Nest = &n
	}
}
