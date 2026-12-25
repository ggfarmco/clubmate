package main

import (
	"cmp"
	"context"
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

func (a *app) ideaView(ctx context.Context, ws, id string, mac bool) sdui.Node {
	form := a.ideaForm(ws, id, mac)
	if !mac {
		return pageKeys(id, ideaActions(), sdui.VStack(sdui.Header(nameNewCard, sdui.HeaderProps{Icon: "plus", Large: true}), form))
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
	boards := a.store.boards(ws)
	if len(boards) == 0 {
		return sdui.Form(id+"/form", append(children, sdui.Empty("Make a board first: New board in the list of boards."))...)
	}
	f := a.form(ws, id)
	b, err := a.ideaBoard(ws, f.Board)
	if err != nil {
		b, f = boards[0], pageForm{}
	}
	children = append(children, sdui.WithLines(sdui.TextField(id+"/form/text", "", "What should the team do?"), 6))
	if len(boards) > 1 {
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

func (a *app) presetIdea(ws, from string) {
	board := a.pageBoard(ws, from)
	if _, ok := a.store.board(ws, board); !ok || a.stoppedHere(ws, board) || a.form(ws, pageIdea).Board == board {
		return
	}
	a.setForm(ws, pageIdea, pageForm{Kind: pageIdea, Board: board})
}

func (a *app) dialogOpen(ws string) bool {
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	return a.ui.pages(ws).hist.index(pageIdea) >= 0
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
	f.Kind = pageIdea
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
		a.setForm(ws, id, pageForm{Kind: pageIdea, Board: board})
		return nil, nil
	case actionBranch:
		value, err := choiceValue(ev.Value)
		if err != nil {
			return nil, err
		}
		b, err := a.ideaBoard(ws, f.Board)
		if err != nil {
			return nil, err
		}
		field, _ := a.cardField(ws, id, b)
		return nil, a.pickBranch(ctx, ws, id, f, field, value, mac)
	case actionTalk, actionAdd:
		fields := fieldsValue(ev.Value)
		b, err := a.ideaBoard(ws, cmp.Or(fields[id+"/form/board"], f.Board))
		if err != nil {
			return nil, err
		}
		if f.Board != "" && f.Board != b.ID {
			f.Branch = branchPick{}
		}
		f.Board = b.ID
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
