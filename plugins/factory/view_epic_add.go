package main

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	fieldJoinTitle = "joinTitle"
	fieldJoinText  = "joinText"

	// stateAddMode is the tab of the form. It stays in the client.
	stateAddMode = "addMode"
	addNew       = "new"
	addExisting  = "existing"
)

// epicChoice is an open card in the form of an epic. Refused is why it can not join; it is empty for a card that can.
type epicChoice struct {
	Card           Card
	Where, Refused string
}

// joinChoices gives the open cards that this person sees, each with the answer of the same check that the command makes. Cards that can join stand first, the newest at the top.
// Whole is the store with the work of the agents, which the store of a reader can leave out. Where says how a card stands.
func joinChoices(reader, whole *store, ws string, p epicPage, where func(Board, Card) string) []epicChoice {
	e, ok := whole.card(ws, p.Facts.Epic.ID)
	if !ok {
		return nil
	}
	all := slices.DeleteFunc(whole.cardsAll(ws, ""), func(c Card) bool { return closed(c.State) })
	var out []epicChoice
	for _, c := range all {
		seen, ok := reader.card(ws, c.ID)
		if !ok || c.Epic != nil || c.Part != nil || c.InEpic != nil && c.InEpic.ID == e.ID {
			continue
		}
		b, _ := reader.board(ws, c.Board)
		one := epicChoice{Card: seen, Where: where(b, seen)}
		if c.Board != e.Board {
			one.Where = joinRow(b.Title, one.Where)
		}
		if err := checkJoin(e, c, whole.joinFacts(ws, all, e, c, joinAsk{})); err != nil {
			err = hideRing(err, func(c Card) bool { _, ok := reader.card(ws, c.ID); return ok })
			if !p.Names {
				err = withoutBranches(err)
			}
			one.Refused = capital(err.Error())
		}
		out = append(out, one)
	}
	slices.SortFunc(out, func(x, y epicChoice) int {
		return cmp.Or(cmp.Compare(min(len(x.Refused), 1), min(len(y.Refused), 1)), cmp.Compare(y.Card.Number, x.Card.Number))
	})
	return out
}

// addCardForm is the sheet that adds a new or an existing card to the epic.
func addCardForm(p epicPage) sdui.Node {
	id, e := p.ID+"/add", p.Facts.Epic
	head := []sdui.Node{
		forInput(sdui.Header(labelAddCard, sdui.HeaderProps{Icon: "plus", Large: true}), "touch"), forInput(sdui.TitleText(labelAddCard), "pointer"),
		sdui.WithLines(sdui.MutedText(joinRow("Epic #"+cardNo(e), e.Title, p.Board.Title)), wholeTitle),
	}
	// A phone has one Cancel in the bar of the sheet. On the Mac it stands beside Add card, and alone where nothing is sent.
	touch := forInput(sdui.HStack(sheetCancel(id+"/cancel", sdui.VariantSecondary)), "touch")
	alone := forInput(sdui.HStack(sheetCancel(id+"/close", sdui.VariantGhost)), "pointer")
	if err := p.Refused; err != nil {
		return section(append(head, sdui.Empty(capital(err.Error())), touch, alone)...)
	}
	tabs := sdui.WithSegmented(sdui.Tabs(id+"/mode", []sdui.Item{{ID: addNew, Label: "New card"}, {ID: addExisting, Label: "Existing card"}}, addNew))
	tabs.Bind = map[string]sdui.Expr{"selected": stateAddMode}
	tabs = sdui.WithOn(tabs, sdui.OnSelect, sdui.Action{Do: sdui.DoSet, State: stateAddMode, Value: sdui.X("item.id")})
	add := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/save", labelAddCard, ""), actionAddCard), sdui.VariantPrimary), keySend))
	form := sdui.WithNeedsAny(sdui.Form(id+"/form",
		labeled("Title", sdui.TextField(fieldJoinTitle, "", "What should the team do?")),
		labeled("Text", sdui.WithLines(sdui.TextField(fieldJoinText, "", "Details, if any"), 6)),
		spaced(forInput(sheetCancel(id+"/form/cancel", sdui.VariantGhost), "pointer"), add)), []string{fieldJoinTitle})
	form.ShowIf = stateAddMode + " == '" + addNew + "'"
	existing := joinList(id, p.Choices)
	existing.ShowIf = stateAddMode + " == '" + addExisting + "'"
	alone.ShowIf = existing.ShowIf
	return section(append(head, tabs, form, existing, alone, touch)...)
}

func sheetCancel(id, variant string) sdui.Node {
	return onTap(sdui.WithVariant(sdui.Button(id, "Cancel", ""), variant), sdui.Action{Do: sdui.DoDismiss})
}

// joinList shows the cards that can join, and below them the others with the reason. A press on a card adds it.
func joinList(id string, choices []epicChoice) sdui.Node {
	if len(choices) == 0 {
		return sdui.Empty("There is no other open card.")
	}
	var items []sdui.Item
	for _, c := range choices {
		if c.Refused != "" && (len(items) == 0 || !items[len(items)-1].Disabled) {
			items = append(items, sdui.Item{ID: "unavailable", Label: "Unavailable", Section: true, Disabled: true})
		}
		items = append(items, sdui.Item{ID: c.Card.ID, Lead: "#" + cardNo(c.Card), Label: c.Card.Title, Strong: true, Detail: c.Where, Excerpt: c.Refused, Disabled: c.Refused != ""})
	}
	return sdui.WithAction(sdui.List(id+"/cards", items, ""), actionJoinCard).WithFilter("Search cards", 0)
}

// addCardAct sends the form. The same press of an unsure client gives the same card.
func (a *app) addCardAct(ctx context.Context, p epicPage, ev pluginsdk.UIEvent) (sdui.Result, error) {
	args := cardAddArgs{Board: p.Board.ID, Epic: p.Facts.Epic.ID}
	if ev.Action == actionJoinCard {
		if args.Card, _ = stringValue(ev.Value); args.Card == "" {
			return sdui.Result{}, errors.New("pick a card")
		}
	} else {
		fields := fieldsValue(ev.Value)
		args.Title, args.Text = fields[fieldJoinTitle], fields[fieldJoinText]
	}
	if _, err := a.run(ctx, ev, cmdid.FactoryCardAdd, args); err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{Nav: &sdui.Nav{Pop: true}}, nil
}
