package main

import (
	"context"
	"errors"
	pathpkg "path"
	"strconv"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/factory/internal/dossier"
	"clubmate/plugins/internal/agentsapi"
)

const (
	screenChanges = "factory.changes"
	actionChanges = "changes"

	actionReviewFile = "reviewFile"
	paramFile        = "file"
)

var errChangesUnavailable = errors.New("card changes are unavailable")

// The core enforces board.watch for both entry points. Resolve the card on
// this workspace again.
func (a *app) changesCard(ws, id string) (Card, error) {
	if ws == "" || id == "" || a.appState == nil || a.store == nil {
		return Card{}, pluginsdk.ErrGone
	}
	c, ok := a.store.card(ws, id)
	if !ok || c.ID != id {
		return Card{}, pluginsdk.ErrGone
	}
	b, ok := a.store.board(ws, liveBoard(c.Board))
	if !ok || !onBoard(b, c) {
		return Card{}, pluginsdk.ErrGone
	}
	return c, nil
}

func (a *app) changesScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	if err := a.ensureScreens(ctx, r.WorkspaceID); err != nil {
		return sdui.Screen{}, err
	}
	if a = a.seenBy(ctx, r.WorkspaceID, r.Person); !a.seesWork() {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	c, err := a.changesCard(r.WorkspaceID, r.Params[paramCard])
	if err != nil {
		return sdui.Screen{}, err
	}
	b, ok := a.store.board(r.WorkspaceID, liveBoard(c.Board))
	if !ok || !a.hasWorktree(c.ID) {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	d, err := a.exec.Diff(ctx, c.ID, diffBase(b, c))
	title, path := labelChanges, ""
	if row, ok := d.List.Find(r.Params[paramFile]); ok && err == nil {
		title, path = pathpkg.Base(row.Path), row.Path
		d, err = a.exec.FileDiff(ctx, c.ID, d, row)
	}
	current, check := a.changesCard(r.WorkspaceID, c.ID)
	board, ok := a.store.board(r.WorkspaceID, liveBoard(current.Board))
	if check != nil || !ok || current.Board != c.Board || diffBase(board, current) != diffBase(b, c) {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	tree := changesTree(d, err)
	if path != "" {
		tree = sdui.VStack(sdui.MutedText(path), tree, allChanges(c.ID))
	}
	return sdui.Screen{Meta: sdui.ScreenMeta{Title: title}, Tree: sdui.Scroll(tree)}, nil
}

func allChanges(card string) sdui.Node {
	b := sdui.Button("allChanges", "All changes", "doc.text.magnifyingglass")
	b = onTap(b, goes(sdui.DoReplace, screenChanges, map[string]any{paramCard: card}))
	return sdui.WithWrap(sdui.HStack(sdui.WithVariant(b, sdui.VariantGhost)))
}

// changedFile finds a file in the list of changes that the card has now. Only such a path goes on to git or to a review tool.
func (a *app) changedFile(ctx context.Context, b Board, c Card, path string) (dossier.FileRow, bool) {
	if path == "" {
		return dossier.FileRow{}, false
	}
	d, err := a.exec.Diff(ctx, c.ID, diffBase(b, c))
	if err != nil {
		return dossier.FileRow{}, false
	}
	return d.List.Find(path)
}

func changesTree(d DiffStat, err error) sdui.Node {
	switch {
	case errors.Is(err, ErrNotReady):
		return sdui.MutedText(readsDiff)
	case err != nil || d.ResolvedBase == "" || d.Tip == "":
		return sdui.Text("Could not read the changes")
	case d.Files == 0 && d.Patch == "":
		return sdui.MutedText("No changes")
	}
	nodes := []sdui.Node{sdui.StrongText(diffWords(d))}
	if d.Truncated {
		nodes = append(nodes, sdui.Text("Only the beginning of the diff is shown"))
	}
	var lines []sdui.DiffLine
	hunk := false
	for raw := range strings.Lines(d.Patch) {
		line := strings.TrimSuffix(raw, "\n")
		sign := sdui.DiffSame
		switch {
		case strings.HasPrefix(line, "diff --git "):
			hunk = false
		case strings.HasPrefix(line, "@@ "):
			hunk = true
		case hunk && strings.HasPrefix(line, "+"):
			sign, line = sdui.DiffAdded, line[1:]
		case hunk && strings.HasPrefix(line, "-"):
			sign, line = sdui.DiffRemoved, line[1:]
		case hunk && strings.HasPrefix(line, " "):
			line = line[1:]
		}
		lines = append(lines, sdui.DiffLine{Sign: sign, Text: line})
	}
	if len(lines) > 0 {
		nodes = append(nodes, sdui.DiffLines("patch", lines, false))
	}
	return sdui.VStack(nodes...)
}

func canReadCard(ev pluginsdk.UIEvent) bool {
	return (ev.May(contract.RightBoardWatch) || ev.By.Boards.Somewhere(contract.RightBoardWatch)) && ev.By.Person != "" && !ev.Agent && ev.Caller == ""
}

func (a *app) changesPress(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	if !canReadCard(ev) {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	if a = a.seenBy(ctx, ev.WorkspaceID, ""); !a.seesWork() {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	c, err := a.changesCard(ev.WorkspaceID, ev.Params[paramCard])
	if err != nil {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	if ev.Route != screenCard && ev.Route != screenGate {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	file := ""
	if ev.Action == actionReviewFile {
		b, _ := a.store.board(ev.WorkspaceID, liveBoard(c.Board))
		path, err := stringValue(ev.Value)
		if err != nil {
			return sdui.Result{}, err
		}
		if _, ok := a.changedFile(ctx, b, c, path); ok {
			file = path
		}
	}
	if ev.By.Local && a.editors.State().Review != nil {
		if ev.Action == actionReviewFile {
			return sdui.Result{}, a.openReview(ctx, ev, c, reviewOpenArgs{File: file})
		}
		ev.Action = actionReview
		return a.origin().cardPress(ctx, ev)
	}
	// The review tool of the Mac also opens a landed part in the worktree of its parent; this page needs the card's own.
	if touch := strings.HasPrefix(ev.NodeID, touchPrefix); !a.hasWorktree(c.ID) || touch && !a.hasFolder(c.ID) {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	return sdui.Result{Nav: navTo(place{screenChanges, sdui.Params{paramCard: c.ID, paramFile: file}}.trim())}, nil
}

func decisionDocs(shown []shownDoc) (out []agentsapi.DecisionDoc) {
	for _, doc := range shown {
		out = append(out, agentsapi.DecisionDoc{Path: doc.Path, Title: doc.Title, Rel: doc.Rel})
	}
	return out
}

// docsRevision names the documents that a page of this request shows, each with its kind and its version.
func docsRevision(r Request, docs []shownDoc) string {
	rows := make([][3]string, 0, len(docs))
	for _, d := range docs {
		rows = append(rows, [3]string{d.Path, d.kind, d.version})
	}
	return revisionOf(r.ID, r.Step, rows)
}

func subjectDocs(docs []shownDoc) []subjectDoc {
	out := make([]subjectDoc, 0, len(docs))
	for _, d := range docs {
		out = append(out, subjectDoc{Kind: d.kind, At: d.at})
	}
	return out
}

// openStepDoc opens a document of the step that the gate asks about. A row, the button Review and the keys all name the documents as the page drew them.
func (a *app) openStepDoc(ctx context.Context, ev pluginsdk.UIEvent, c Card, r Request) error {
	if !canReadCard(ev) || a.visit == nil {
		return errNoDoc
	}
	docs := a.stepDocs(ctx, ev.WorkspaceID, c, r.Step)
	revision, row, ok := parseStepDocNode(ev.NodeID)
	if !ok || revision != docsRevision(r, docs) {
		return errNoDoc
	}
	if ev.Action == actionKey || row == "list" {
		value, err := stringValue(ev.Value)
		switch {
		case err != nil:
			return errNoDoc
		case row == "list":
			row = value
		case value == reviewKey:
			b, _ := a.store.board(ev.WorkspaceID, c.Board)
			row = strconv.Itoa(a.subject(ev.WorkspaceID, b, c, r, subjectDocs(docs)).Doc)
		default:
			row = "0"
		}
	}
	i, err := strconv.Atoi(row)
	if err != nil || i < 0 || i >= len(docs) || docs[i].Path == "" {
		return errNoDoc
	}
	a.visit.openStepDoc(c.ID, docs[i].Path)
	return nil
}

// stepDocNode is the end of a node id that names a row of the documents and the list it was drawn from.
func stepDocNode(revision, row string) string { return "/doc/" + revision + "/" + row }

func parseStepDocNode(node string) (revision, row string, ok bool) {
	_, tail, found := strings.Cut(node, "/doc/")
	revision, row, ok = strings.Cut(tail, "/")
	return revision, row, found && ok
}
