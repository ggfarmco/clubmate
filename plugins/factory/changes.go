package main

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	screenChanges = "factory.changes"
	actionChanges = "changes"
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
	current, check := a.changesCard(r.WorkspaceID, c.ID)
	board, ok := a.store.board(r.WorkspaceID, liveBoard(current.Board))
	if check != nil || !ok || current.Board != c.Board || diffBase(board, current) != diffBase(b, c) {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	return sdui.Screen{Meta: sdui.ScreenMeta{Title: labelChanges}, Tree: sdui.Scroll(changesTree(d, err))}, nil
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
	switch ev.Route {
	case screenGate:
		r, ok := a.openGateOf(ev.WorkspaceID, c)
		if !ok || r.ID != ev.Params["request"] || r.Step != c.Step {
			return sdui.Result{}, pluginsdk.ErrGone
		}
	case screenCard:
	default:
		return sdui.Result{}, pluginsdk.ErrGone
	}
	if ev.By.Local && a.editors.State().Review != nil {
		ev.Action = actionReview
		return a.origin().cardPress(ctx, ev)
	}
	// The review tool of the Mac also opens a landed part in the worktree of its parent; this page needs the card's own.
	if touch := strings.HasPrefix(ev.NodeID, touchPrefix); !a.hasWorktree(c.ID) || touch && !a.hasFolder(c.ID) {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	return sdui.Result{Nav: navTo(place{screenChanges, sdui.Params{paramCard: c.ID}})}, nil
}

type stepDocSelection struct {
	Card     string `json:"card"`
	Step     string `json:"step"`
	Revision string `json:"revision"`
	Row      string `json:"row"`
}

func decisionDocs(shown []shownDoc) (out []agentsapi.DecisionDoc) {
	for _, doc := range shown {
		out = append(out, agentsapi.DecisionDoc{Path: doc.Path, Title: doc.Title, Rel: doc.Rel})
	}
	return out
}

func (a *app) openStepDoc(ctx context.Context, ev pluginsdk.UIEvent, c Card, step string) error {
	if !canReadCard(ev) || a.visit == nil || c.Step != step {
		return errNoDoc
	}
	docs := a.stepDocs(ctx, ev.WorkspaceID, c, step)
	sel := selectedStepDoc(c.ID, step, ev.NodeID)
	if sel.Revision != revisionOf(c.ID, step, decisionDocs(docs)) {
		return errNoDoc
	}
	if ev.Action == actionKey {
		if sel.Row != "first" {
			return errNoDoc
		}
		sel.Row = "0"
	} else if sel.Row == "list" {
		row, err := stringValue(ev.Value)
		if err != nil {
			return errNoDoc
		}
		sel.Row = row
	}
	i, err := strconv.Atoi(sel.Row)
	if err != nil || i < 0 || i >= len(docs) || docs[i].Path == "" {
		return errNoDoc
	}
	a.visit.openStepDoc(c.ID, docs[i].Path)
	return nil
}

func selectedStepDoc(card, step, node string) stepDocSelection {
	revision, row, ok := parseStepDocNode(node)
	if !ok || row == "" {
		return stepDocSelection{Card: card, Step: step}
	}
	return stepDocSelection{Card: card, Step: step, Revision: revision, Row: row}
}

// stepDocNode is the end of a node id that names a row of the documents and the list it was drawn from.
func stepDocNode(revision, row string) string { return "/doc/" + revision + "/" + row }

func parseStepDocNode(node string) (revision, row string, ok bool) {
	_, tail, found := strings.Cut(node, "/doc/")
	revision, row, ok = strings.Cut(tail, "/")
	return revision, row, found && ok
}

func bindStepRows(nodes []sdui.Node, id, revision string) {
	for i := range nodes {
		n := &nodes[i]
		if n.ID == id {
			n.ID += stepDocNode(revision, "list")
			n.Props["action"] = actionStepDoc
			rows, _ := n.Props["items"].([]sdui.Item)
			for j := range rows {
				rows[j].ID = strconv.Itoa(j)
			}
		}
		bindStepRows(n.Children, id, revision)
	}
}
