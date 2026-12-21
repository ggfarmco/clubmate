package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	actionTalk   = "talk"
	actionAdd    = "add"
	actionCancel = "cancel"
)

const (
	ideaKeyLine = "⌘↩ add as it is · Esc cancel"
	mineKeyLine = "↩ open · ⌘N new card or idea"
)

var (
	ideaKeys = []string{"esc"}
	mineKeys = []string{"cmd+n"}
)

func (a *app) ideaView(ws, id string) sdui.Node {
	boards := a.store.boards(ws)
	header := sdui.Header("New card or idea", sdui.HeaderProps{Icon: "plus", Large: true})
	if len(boards) == 0 {
		return sdui.VStack(header, sdui.Empty("Make a board first: New board… (talk it through)"))
	}
	children := []sdui.Node{
		sdui.MutedText("Write the idea in your own words. The Analyst can talk it through with you first."),
		sdui.WithLines(sdui.TextField(id+"/form/text", "", "What is the idea?"), 6),
	}
	if len(boards) > 1 {
		options := make([]sdui.Option, 0, len(boards))
		for _, b := range boards {
			options = append(options, sdui.Option{Value: b.ID, Label: b.Title})
		}
		def, _ := a.ideaBoard(ws, "")
		children = append(children, sdui.Select(id+"/form/board", options, def.ID))
	}
	talk := sdui.WithForm(sdui.WithAction(sdui.Button(id+"/form/talk", "Talk it through with the Analyst", "bubble.left"), actionTalk))
	add := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/add", "Add as a card as it is", ""), actionAdd), sdui.VariantPrimary), "cmd+return"))
	cancel := sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCancel)
	children = append(children, sdui.HStack(talk, add, cancel))
	return pageKeys(id, ideaKeys, ideaKeyLine, sdui.VStack(header, sdui.Form(id+"/form", children...)))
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
	switch action {
	case actionCancel:
		return a.show(ctx, ws, pageNeeds, mac)
	case actionTalk, actionAdd:
		fields := fieldsValue(ev.Value)
		out, err := a.run(ctx, ev, cmdid.FactoryIdea, ideaArgs{Text: fields[id+"/form/text"], Board: fields[id+"/form/board"], Talk: action == actionTalk})
		if err != nil {
			return nil, err
		}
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

func (a *app) myIdeas(ws string) []Card {
	var mine []Card
	for _, c := range a.store.cards(ws, "") {
		if c.Requester == userLocal {
			mine = append(mine, c)
		}
	}
	slices.SortStableFunc(mine, func(x, y Card) int {
		return cmp.Or(y.Since.Compare(x.Since), cmp.Compare(y.Number, x.Number))
	})
	return mine
}

func (a *app) mineView(ws string) sdui.Node {
	mine := a.myIdeas(ws)
	header := sdui.Header("My ideas", sdui.HeaderProps{Icon: "lightbulb", Meta: countText(len(mine)), Large: true})
	if len(mine) == 0 {
		return pageKeys(pageMine, mineKeys, "⌘N new card or idea", sdui.VStack(header, sdui.Empty("You have not brought an idea yet")))
	}
	items := make([]sdui.Item, 0, len(mine))
	for _, c := range mine {
		b, ok := a.store.board(ws, c.Board)
		if !ok {
			continue
		}
		state, tone := a.stateLine(b, c)
		target := a.cardTarget(ws, c.ID)
		items = append(items, sdui.Item{ID: target, Label: "#" + strconv.Itoa(c.Number) + " " + c.Title, Detail: b.Title, Caption: state, Tone: tone, Icon: "lightbulb", Activity: pageActivity(target)})
	}
	list := sdui.WithPickLocal(sdui.WithAction(sdui.List(pageMine+"/cards", items, ""), actionOpen))
	return pageKeys(pageMine, mineKeys, mineKeyLine, sdui.VStack(header, list))
}

func (a *app) mineAct(ctx context.Context, ev pluginsdk.UIEvent, mac bool) (any, error) {
	if ev.Action == actionKey {
		if combo, _ := stringValue(ev.Value); combo == "cmd+n" {
			return a.show(ctx, ev.WorkspaceID, pageIdea, mac)
		}
		return nil, nil
	}
	return nil, fmt.Errorf("unknown action %q", ev.Action)
}
