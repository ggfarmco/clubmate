package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	actionTalk      = "talk"
	actionAdd       = "add"
	actionCancel    = "cancel"
	actionIdeaBoard = "ideaBoard"
)

var errBoardNotOffered = errors.New("the board of this form changed or takes no cards here now: pick a board, then send again")

func (a *app) ideaView(ctx context.Context, ws, id string, mac bool) sdui.Node {
	form := a.ideaForm(ws, id, mac)
	if !mac {
		return pageKeys(id, ideaActions(), sdui.VStack(sdui.Header(nameNewCard, sdui.HeaderProps{Icon: "plus", Large: true}), form))
	}
	if form.Props == nil {
		form.Props = map[string]any{}
	}
	form.Props["sheet"] = true
	page, _ := a.back(ws, id)
	under := a.withPlaces(ws, page, a.pageTreeFor(ctx, ws, page, true))
	if under.Type == "keys" && len(under.Children) == 1 {
		under = under.Children[0]
	}
	if under.Type != "stack" || under.Props["direction"] == "horizontal" {
		under = sdui.VStack(under)
	}
	under.Children = append(slices.Clone(under.Children), form)
	page = id + "/" + keysNode
	return sdui.WithKeyEntries(sdui.WithHints(sdui.Keys(page, nil, under), actionHints(ideaActions())), keyEntries(ideaActions()), true)
}

func (a *app) ideaForm(ws, id string, mac bool) sdui.Node {
	var children []sdui.Node
	if mac {
		children = append(children, sdui.TitleText(nameNewCard))
	}
	b, f, ok := a.ideaPick(ws, a.form(ws, id))
	if !ok {
		return sdui.Form(id+"/form", append(children, sdui.Empty(a.noBoardText(ws)))...)
	}
	children = append(children, sdui.WithLines(sdui.TextField(id+"/form/text", "", "What should the team do?"), 6))
	if boards := a.offeredBoards(ws); len(boards) > 1 {
		options := make([]sdui.Option, 0, len(boards))
		for _, b := range boards {
			options = append(options, sdui.Option{Value: b.ID, Label: b.Title})
		}
		children = append(children, labeled("Board", sdui.WithAction(sdui.Select(id+"/form/board", options, b.ID), actionIdeaBoard)))
	}
	if field, show := a.cardField(ws, id, b); show || f.Branch != (branchPick{}) {
		field.typed = actionBranch
		children = append(children, field.row(f.Branch))
	}
	talk := sdui.WithForm(sdui.WithAction(sdui.Button(id+"/form/talk", "Talk to Analyst", "bubble.left"), actionTalk))
	add := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/add", "Add card", ""), actionAdd), sdui.VariantPrimary), keySend))
	return sdui.WithNeedsAny(sdui.Form(id+"/form", append(children, sdui.HStack(talk, add))...), []string{id + "/form/text"})
}

func (a *app) noBoardText(ws string) string {
	if len(a.store.boards(ws)) > 0 {
		return "No board takes cards here: every board is stopped on this Mac."
	}
	return "Make a board first: New board in the list of boards."
}

func (a *app) openIdea(ws, from string) {
	if from == pageIdea {
		return
	}
	open := liveBoard(a.pageBoard(ws, from))
	if f := a.form(ws, pageIdea); f.Kind == pageIdea && f.Open == open {
		return
	}
	a.setForm(ws, pageIdea, pageForm{Kind: pageIdea, Open: open})
}

func (a *app) pinIdea(ws, id string) (Board, bool) {
	was := a.form(ws, id)
	b, f, ok := a.ideaPick(ws, was)
	if !ok || was.Board == b.ID || a.seat == "" && !a.dialogOpen(ws) {
		return b, ok
	}
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	if forms := a.here(ws).forms; forms[id].Board == was.Board {
		forms[id] = f
	}
	return b, true
}

func (a *app) frontPage(ws string) string {
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	return a.here(ws).front
}

func (a *app) dialogOpen(ws string) bool {
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	return a.here(ws).hist.index(pageIdea) >= 0
}

func (a *app) ideaAct(ctx context.Context, ev pluginsdk.UIEvent, id string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	action := ev.Action
	if action == actionKey {
		combo, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if combo != "esc" {
			return nil, nil
		}
		action = actionCancel
	}
	f := a.form(ws, id)
	switch action {
	case actionCancel:
		if mac && !a.dialogOpen(ws) {
			return nil, nil
		}
		a.setForm(ws, id, pageForm{})
		if !mac {
			return a.show(ctx, ws, pageNeeds, false)
		}
		page, _ := a.back(ws, id)
		if _, err := a.goBack(ctx, ws, id); err != nil {
			return nil, err
		}
		return nil, a.focusKeys(ctx, ws, page)
	case actionIdeaBoard:
		board, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if boardIndex(a.offeredBoards(ws), board) < 0 {
			return nil, errBoardNotOffered
		}
		if _, f, _ = a.ideaPick(ws, f); f.Board != board {
			was, _ := a.store.board(ws, f.Board)
			b, _ := a.store.board(ws, board)
			f.Board, f.Branch = board, f.Branch.carried(was, b)
		}
		a.setForm(ws, id, f)
		return nil, a.store.noteBoard(ctx, ws, board, func() bool { return true })
	case actionBranch:
		value, err := choiceValue(ev.Value)
		if err != nil {
			return nil, err
		}
		b, f, ok := a.ideaPick(ws, f)
		if !ok {
			return nil, errNoBoard
		}
		field, _ := a.cardField(ws, id, b)
		return nil, a.pickBranch(ctx, ws, id, f, field, value, mac)
	case actionTalk, actionAdd:
		fields := fieldsValue(ev.Value)
		b, f, ok := a.ideaPick(ws, f)
		if !ok {
			return nil, errNoBoard
		}
		if sent := fields[id+"/form/board"]; sent != "" && sent != b.ID {
			boards := a.offeredBoards(ws)
			i := boardIndex(boards, sent)
			if i < 0 {
				return nil, errBoardNotOffered
			}
			f.Board, f.Branch, b = sent, f.Branch.carried(b, boards[i]), boards[i]
		}
		field, _ := a.cardField(ws, id, b)
		was := f.Branch.Typing
		f.Branch = field.read(f.Branch, fields)
		if f.Branch.Typing && !was {
			return nil, a.pickBranch(ctx, ws, id, f, field, anotherBranch, mac)
		}
		out, err := a.run(ctx, ev, cmdid.FactoryIdea, ideaArgs{Text: fields[id+"/form/text"], Board: b.ID, Talk: action == actionTalk, Base: f.Branch.Value})
		if err != nil {
			return nil, a.refuseBranch(ctx, ws, id, f, field, err, mac)
		}
		a.setForm(ws, id, pageForm{})
		c, ok := out.(Card)
		if !ok {
			return nil, nil
		}
		shown, err := a.show(ctx, ws, a.cardTarget(ws, c.ID), mac)
		if err != nil || action != actionTalk {
			return shown, err
		}
		cl, ok := a.store.claim(ws, c.ID)
		if !ok || cl.Run == "" {
			return shown, nil
		}
		opened, err := a.exec.OpenSession(ctx, cl.Run, !mac)
		if err != nil {
			fmt.Fprintf(os.Stderr, "factory: open the Analyst of card %s: %v\n", c.ID, err)
			return shown, nil
		}
		return opened, nil
	}
	return nil, fmt.Errorf("unknown action %q", ev.Action)
}
