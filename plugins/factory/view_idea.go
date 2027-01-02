package main

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"reflect"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	actionTalk   = "talk"
	actionAdd    = "add"
	actionCancel = "cancel"

	fieldText  = "text"
	fieldBoard = "board"
	fieldBase  = "base/"
	fieldTyped = "typed/"
)

var errBoardNotOffered = errors.New("the board of this form changed or takes no cards here now: pick a board, then send again")

func (a *app) ideaScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	if err := a.ensureScreens(ctx, r.WorkspaceID); err != nil {
		return sdui.Screen{}, err
	}
	a.warmIdea(r.WorkspaceID)
	a = a.seenBy(ctx, r.WorkspaceID, r.Person)
	return sdui.Screen{Tree: a.forReader(r.Route, pageIdea, a.ideaTree(r.WorkspaceID, r.Params[paramBoard])), Meta: sdui.ScreenMeta{Title: nameNewCard}}, nil
}

// ideaTree is the form of a new card. What the person picks and types stays in the client until it is sent.
func (a *app) ideaTree(ws, asked string) sdui.Node {
	boards := a.offeredBoards(ws)
	children := []sdui.Node{forInput(sdui.Header(nameNewCard, sdui.HeaderProps{Icon: "plus", Large: true}), "touch"), forInput(sdui.TitleText(nameNewCard), "pointer")}
	first, ok := formBoard(asked, boards)
	if !ok {
		return pageKeys(pageIdea, ideaActions(), sdui.Form(pageIdea+"/form", append(children, sdui.Empty(a.noBoardText(ws)), ideaCancel())...))
	}
	children = append(children, sdui.WithLines(sdui.TextField(fieldText, "", "What should the team do?"), 6))
	picks := len(boards) > 1 || asked != "" && first.ID != asked
	if picks {
		options := make([]sdui.Option, 0, len(boards))
		for _, b := range boards {
			options = append(options, sdui.Option{Value: b.ID, Label: b.Title})
		}
		children = append(children, labeled("Board", sdui.Select(fieldBoard, options, first.ID)))
	}
	for _, b := range boards {
		row, show := a.ideaBranch(ws, b)
		if !show || !picks && b.ID != first.ID {
			continue
		}
		if picks {
			row.ShowIf = fieldIs(fieldBoard, b.ID)
		}
		children = append(children, row)
	}
	talk := sdui.WithForm(sdui.WithAction(sdui.Button(pageIdea+"/talk", "Talk to Analyst", "bubble.left"), actionTalk))
	add := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(pageIdea+"/add", "Add card", ""), actionAdd), sdui.VariantPrimary), keySend))
	form := sdui.WithNeedsAny(sdui.Form(pageIdea+"/form", append(children, sdui.HStack(ideaCancel(), talk, add))...), []string{fieldText})
	return pageKeys(pageIdea, ideaActions(), form)
}

// ideaCancel closes the sheet on a phone. On the Mac Esc and the panel do it.
func ideaCancel() sdui.Node {
	return forInput(onTap(sdui.WithVariant(sdui.Button(pageIdea+"/cancel", "Cancel", ""), sdui.VariantSecondary), sdui.Action{Do: sdui.DoDismiss}), "touch")
}

func fieldIs(field, value string) sdui.Expr {
	return sdui.Expr("field('" + field + "') == '" + value + "'")
}

func (a *app) ideaBranch(ws string, b Board) (sdui.Node, bool) {
	rows, show := a.branchRows(ws, b)
	pick := branchField{id: fieldBase + b.ID, board: baseOf(b), quiet: true, rows: rows}
	return pick.localRow(branchPick{}, fieldTyped+b.ID), show
}

// warmIdea reads the branches of the boards beside the draw, and draws the form again when they changed.
func (a *app) warmIdea(ws string) {
	if a.exec == nil || a.ui == nil || a.uiHost == nil {
		return
	}
	a.ui.warms.Go(ws, func() {
		ctx, cancel := context.WithTimeout(ownContext("the branches of a repository are read for the form"), renderTimeout)
		defer cancel()
		was, read := a.branchLists(ws), map[string]bool{}
		for _, b := range a.offeredBoards(ws) {
			if !read[b.Repo] {
				read[b.Repo] = true
				a.warmBranches(ctx, ws, b.Repo)
			}
		}
		if !reflect.DeepEqual(was, a.branchLists(ws)) {
			logUI("draw "+screenIdea, a.uiHost.Invalidate(ctx, ws, screenIdea, nil))
		}
	})
}

func (a *app) branchLists(ws string) map[string]BranchList {
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	return maps.Clone(a.ui.pages(ws).branches)
}

func (a *app) noBoardText(ws string) string {
	if a.me != nil {
		return "No board takes a card from you."
	}
	if len(a.store.boards(ws)) > 0 {
		return "No board takes cards here: every board is stopped on this Mac."
	}
	return "Make a board first: New board in the list of boards."
}

// ideaTarget is the board that the form names. It never falls to another board than the person saw.
func (a *app) ideaTarget(ws, sent, asked string) (Board, error) {
	boards := a.offeredBoards(ws)
	if len(a.store.boards(ws)) == 0 {
		return Board{}, errNoBoard
	}
	want := cmp.Or(sent, asked)
	if want == "" && len(boards) == 1 {
		return boards[0], nil
	}
	if i := boardIndex(boards, want); i >= 0 {
		return boards[i], nil
	}
	return Board{}, errBoardNotOffered
}

func (a *app) ideaAct(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	ws := ev.WorkspaceID
	if err := a.ensureScreens(ctx, ws); err != nil {
		return sdui.Result{}, err
	}
	fields := fieldsValue(ev.Value)
	b, err := a.seenBy(ctx, ws, "").ideaTarget(ws, fields[fieldBoard], ev.Params[paramBoard])
	if err != nil {
		return sdui.Result{}, err
	}
	base := fields[fieldBase+b.ID]
	if base == anotherBranch {
		base = fields[fieldTyped+b.ID]
	}
	out, err := a.run(ctx, ev, cmdid.FactoryIdea, ideaArgs{Text: fields[fieldText], Board: b.ID, Talk: ev.Action == actionTalk, Base: strings.TrimSpace(base)})
	if bad, ok := errors.AsType[baseError](err); ok {
		return sdui.Result{}, errors.New(bad.words())
	}
	if err != nil {
		return sdui.Result{}, err
	}
	c, ok := out.(Card)
	if !ok {
		return sdui.Result{}, nil
	}
	if cl, ok := a.store.claim(ws, c.ID); ok && ev.Action == actionTalk && cl.Run != "" {
		nav, err := a.sessionOf(cl.Run)
		if err == nil {
			return sdui.Result{Nav: &sdui.Nav{Replace: nav.Push}}, nil
		}
		logUI("open the Analyst of card "+c.ID, err)
	}
	at, _ := a.routeOf(ws, a.cardTarget(ws, c.ID))
	return sdui.Result{Nav: navInstead(at)}, nil
}
