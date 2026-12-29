package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func waitFormPage(card, kind string) string {
	return cardPage(card + "?" + url.Values{queryForm: {kind}}.Encode())
}

func (a *app) mayWait(c Card) bool {
	return !a.watches() && c.Part == nil && waitRefusal(c) == nil
}

func (a *app) waitForm(ws, page string, c Card, q url.Values) pageForm {
	f := a.form(ws, page)
	if f.Kind == "" && (isWaitForm(q.Get(queryForm)) || q.Get(queryForm) == formAttach) {
		f = pageForm{Kind: q.Get(queryForm)}
	}
	if f.Kind == formWaits && len(c.openWaits()) == 0 {
		f.Kind = formWait
	}
	return f
}

func stepsLeft(b Board, c Card) int {
	route := mainRoute(b)
	return len(route) - max(slices.Index(route, c.Step), 0)
}

func (a *app) waitChoices(ws string, c Card) []Card {
	boards := map[string]Board{}
	for _, b := range a.store.boards(ws) {
		boards[b.ID] = b
	}
	var out []Card
	for _, on := range a.store.cards(ws, "") {
		w, had := c.waitOn(on.ID)
		if _, ok := boards[on.Board]; !ok || on.ID == c.ID || closed(on.State) || had && w.open() {
			continue
		}
		out = append(out, on)
	}
	stuck := func(on Card) int {
		if a.stuckCard(ws, boards[on.Board], on) {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(out, func(x, y Card) int {
		return cmp.Or(cmp.Compare(stuck(x), stuck(y)), cmp.Compare(stepsLeft(boards[x.Board], x), stepsLeft(boards[y.Board], y)), cmp.Compare(y.Number, x.Number))
	})
	return out[:min(len(out), maxWaitChoice)]
}

func (a *app) choiceItem(ws string, b Board, on Card) sdui.Item {
	at, _ := a.store.board(ws, on.Board)
	s := a.spotOf(ws, b, at, on)
	row := a.spotRow(ws, s, false)
	text := row.Caption
	switch {
	case s.loud() == spotNeedsYou:
		text = joinRow(s.On, s.Step, spotNeedsYou)
	case s.loud() != "":
		text = joinRow(s.On, spotStuck)
	}
	return sdui.Item{ID: on.ID, Label: cardTitle(on), Caption: text}
}

func waitSteps(b Board, c Card) []sdui.Option {
	names := stepNames(b, routeOrder(b))
	var out []sdui.Option
	for _, id := range routeOrder(b) {
		if reaches(b, c.Step, id) && mayHold(b, id) {
			out = append(out, sdui.Option{Value: id, Label: names[id]})
		}
	}
	return out
}

func (a *app) waitFormNode(ws, id string, b Board, c Card, f pageForm, mac bool) sdui.Node {
	cancel := sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCloseForm)
	send := func(node, label string) sdui.Node {
		return sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/"+node, label, ""), actionWaitSave), sdui.VariantPrimary), sendKey))
	}
	foot := func(main sdui.Node) sdui.Node {
		if !mac {
			return sdui.WithFill(main)
		}
		return sdui.WithGap(sdui.HStack(main, sdui.WithVariant(cancel, sdui.VariantGhost)), buttonGap)
	}
	title := func(text string) []sdui.Node {
		if !mac {
			return nil
		}
		return []sdui.Node{sdui.StrongText(text)}
	}
	if f.Kind == formWaits {
		p := sdui.ChoiceProps{Style: "check"}
		names := stepNames(b, routeOrder(b))
		for _, w := range c.openWaits() {
			label := waitNames([]CardWait{w})
			if on, ok := a.store.card(ws, w.Card); ok {
				label = cardTitle(on)
			}
			p.Options = append(p.Options, sdui.ChoiceOption{Value: w.Card, Label: label, Description: "from " + cmp.Or(names[w.Step], w.Step), On: true})
		}
		add := sdui.WithAction(sdui.Button(id+"/form/add", labelAdd, "plus"), actionWaitAdd)
		if mac {
			add = sdui.HStack(sdui.WithVariant(add, sdui.VariantGhost))
		} else {
			add = sdui.WithFill(sdui.WithVariant(add, sdui.VariantSecondary))
		}
		rows := append(title(labelWaits), sdui.Choice(id+waitsSuffix, p), add)
		seen := waitsRevision(c)
		save := withSeen(send("save", "Save"), actionWaitSave, seen)
		form := sdui.WithAction(sdui.Form(id+"/form", append(rows, foot(save))...), actionWaitSave)
		return withSeen(form, actionWaitSave, seen)
	}
	on, picked := a.store.card(ws, f.At)
	if !picked {
		var items []sdui.Item
		for _, one := range a.waitChoices(ws, c) {
			items = append(items, a.choiceItem(ws, b, one))
		}
		if len(items) == 0 {
			return section(append(title(labelWait), sdui.MutedText("There is no other open card."), sdui.HStack(cancel))...)
		}
		list := sdui.WithAction(sdui.List(id+"/"+waitListNode, items, ""), actionWaitPick).WithFilter("Filter cards", 0)
		if mac {
			list = list.WithFocus(items[0].ID)
		}
		return section(append(title(labelWait), list)...)
	}
	step := cmp.Or(f.Step, waitStep(b, c, ""))
	card := sdui.WithAction(sdui.List(id+"/form/card", []sdui.Item{{ID: on.ID, Label: cardTitle(on)}}, ""), actionWaitBack)
	rows := append(title(labelWait), labeled("Card", card))
	if f.Error != "" {
		rows = append(rows, sdui.WithTone(sdui.Text(f.Error), toneDanger))
	}
	rows = append(rows, labeled("From", sdui.WithAction(sdui.Select(id+"/form/from", waitSteps(b, c), step), actionWaitFrom)))
	if f.Error == "" {
		rows = append(rows, sdui.MutedText(fromText(b, c, step, waitNames([]CardWait{{No: on.Number}}))))
	}
	return sdui.WithAction(sdui.Form(id+"/form", append(rows, foot(send("wait", "Wait")))...), actionWaitSave)
}

func fromText(b Board, c Card, step, name string) string {
	switch {
	case !reaches(b, step, c.Step):
		return "The steps before it go on. This step starts by itself when " + name + " is done."
	case c.State == stateWorking || c.State == stateCouncil:
		return "The agent that works now goes on. The next start waits until " + name + " is done."
	case needsYou(c.State):
		return "Your answer still counts. The card goes on when " + name + " is done."
	}
	return "The card stands still and goes on by itself when " + name + " is done."
}

func (a *app) waitFormView(ws, id string, b Board, c Card, f pageForm) sdui.Node {
	title := labelWait
	if f.Kind == formWaits {
		title = labelWaits
	}
	header := sdui.WithInline(sdui.Header(title, sdui.HeaderProps{Meta: "#" + cardNo(c), Large: true}))
	return sdui.VStack(header, sdui.Scroll(sdui.WithInset(sdui.VStack(a.waitFormNode(ws, id, b, c, f, false)), sdui.InsetPage)))
}

func (a *app) openWaitForm(ctx context.Context, ws, id string, c Card, mac bool) (any, error) {
	if !a.mayWait(c) {
		return nil, nil
	}
	f := pageForm{Kind: formWait}
	if len(c.openWaits()) > 0 {
		f.Kind = formWaits
	}
	if !mac {
		page := waitFormPage(c.ID, f.Kind)
		a.setForm(ws, page, pageForm{})
		return openPage(page), nil
	}
	a.setForm(ws, id, f)
	return nil, a.focusWaitForm(ctx, ws, id, mac)
}

func (a *app) focusWaitForm(ctx context.Context, ws, id string, mac bool) error {
	if !mac {
		return nil
	}
	if f := a.form(ws, id); f.Kind == formWait && f.At == "" {
		return a.focusNode(ctx, ws, id, waitListNode)
	}
	return a.focusKeys(ctx, ws, id)
}

func (a *app) closeWaitForm(ctx context.Context, ws, id string, c Card, mac bool) (any, error) {
	a.setForm(ws, id, pageForm{})
	if !mac {
		return replacePage(cardPage(c.ID)), nil
	}
	return nil, a.focusKeys(ctx, ws, id)
}

func (a *app) waitAct(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, q url.Values, mac bool) (out any, handled bool, err error) {
	ws := ev.WorkspaceID
	switch ev.Action {
	case actionStartNow:
		return nil, true, discard(a.run(ctx, ev, cmdid.FactoryCardWait, cardWaitArgs{Card: c.ID, Start: true}))
	case actionWaitOpen:
		out, err = a.openWaitForm(ctx, ws, id, c, mac)
		return out, true, err
	}
	f := a.waitForm(ws, id, c, q)
	if !isWaitForm(f.Kind) {
		return nil, false, nil
	}
	switch ev.Action {
	case actionCloseForm:
		out, err = a.closeWaitForm(ctx, ws, id, c, mac)
	case actionWaitAdd:
		a.setForm(ws, id, pageForm{Kind: formWait})
		err = a.focusWaitForm(ctx, ws, id, mac)
	case actionWaitPick:
		if f.At, err = stringValue(ev.Value); err != nil {
			return nil, true, err
		}
		f.Error = ""
		a.setForm(ws, id, f)
		err = a.focusWaitForm(ctx, ws, id, mac)
	case actionWaitBack:
		a.setForm(ws, id, pageForm{Kind: formWait, Step: f.Step})
		err = a.focusWaitForm(ctx, ws, id, mac)
	case actionWaitFrom:
		f.Step, err = stringValue(ev.Value)
		f.Error = ""
		a.setForm(ws, id, f)
	case actionWaitSave:
		out, err = a.saveWaits(ctx, ev, id, c, f, mac)
	default:
		return nil, false, nil
	}
	return out, true, err
}

func (a *app) saveWaits(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, f pageForm, mac bool) (any, error) {
	ws := ev.WorkspaceID
	args := cardWaitArgs{Card: c.ID}
	if f.Kind == formWaits || ev.Seen != "" {
		if f.Kind != formWaits || ev.Seen != waitsRevision(c) {
			return nil, errFormChanged
		}
		args.Seen = ev.Seen
		kept, ok := listField(ev.Value, id+waitsSuffix)
		if !ok {
			return nil, errFormChanged
		}
		for _, w := range c.openWaits() {
			if !slices.Contains(kept, w.Card) {
				args.On = append(args.On, w.Card)
			}
		}
		if len(args.On) == 0 {
			return a.closeWaitForm(ctx, ws, id, c, mac)
		}
		args.Remove = true
	} else {
		if f.At == "" {
			return nil, nil
		}
		b, _ := a.store.board(ws, c.Board)
		args.On, args.Step = []string{f.At}, cmp.Or(fieldsValue(ev.Value)[id+"/form/from"], f.Step, waitStep(b, c, ""))
	}
	if _, err := a.run(ctx, ev, cmdid.FactoryCardWait, args); err != nil {
		if errors.Is(err, context.Canceled) || f.Kind == formWaits {
			return nil, err
		}
		f.Step, f.Error = args.Step, capital(strings.TrimPrefix(err.Error(), invalidParams))
		a.setForm(ws, id, f)
		return nil, nil
	}
	return a.closeWaitForm(ctx, ws, id, c, mac)
}

func listField(raw json.RawMessage, key string) ([]string, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return nil, false
	}
	var out []string
	value, ok := fields[key]
	return out, ok && json.Unmarshal(value, &out) == nil
}
