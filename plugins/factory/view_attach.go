package main

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/factoryapi"
)

const (
	actionAttachOpen   = "attachOpen"
	actionAttachSearch = "attachSearch"
	actionAttachPick   = "attachPick"
	actionPlaceOpen    = "placeOpen"
	actionPlaceDetach  = "placeDetach"

	formAttach     = "attach"
	attachListNode = "form/places"
	allPlaces      = "places"
	moreRowID      = "more"

	keyAttach   = "l"
	keyCopyLink = "shift+l"

	labelAttach   = "Attach"
	labelCopyLink = "Copy link"
	labelDetach   = "Detach"
	iconAttach    = "paperclip"
	attachSearch  = "Search wiki pages, cards and tasks"
)

var (
	errPageOnMac = errors.New("this version of the app cannot open it here: open the page in the Wiki tab")

	placeGone = map[string]error{
		placeWiki: errors.New("this wiki page was deleted or moved"),
		placeTask: errors.New("this task was deleted"),
	}
)

type attachDraft struct {
	Query string
	More  map[string]int
	Focus string
	Error string
}

// mayAttach: factory.attach and factory.detach take only the owner.
func (a *app) mayAttach(c Card) bool { return a.ownerReads() && c.Part == nil }

func (a *app) attachButtons(id string, c Card) []sdui.Node {
	if c.Part != nil {
		return nil
	}
	link := sdui.WithShortcut(sdui.WithCopy(sdui.Button(id+"/copyLink", labelCopyLink, "doc.on.doc"), "card #"+cardNo(c)), keyCopyLink)
	out := []sdui.Node{sdui.WithMenu(link, sdui.MenuWords{Label: labelCopyLink, Group: menuLink})}
	if !a.mayAttach(c) {
		return out
	}
	attach := sdui.WithAction(sdui.Button(id+"/attachOpen", labelAttach, iconAttach), actionAttachOpen)
	return append([]sdui.Node{sdui.WithMenu(attach, sdui.MenuWords{Label: labelAttach, Group: menuLink})}, out...)
}

func (a *app) warmPlaces(ctx context.Context, ws string) {
	if a.names == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, namesTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for _, kind := range []string{placeWiki, placeTask} {
		if l := a.names.kept(nameKey{ws, kind}); l != nil && !l.stale {
			continue
		}
		wg.Go(func() {
			_, err := a.readNames(ctx, ws, kind)
			logUI("search the "+kind+" names", err)
		})
	}
	wg.Wait()
}

func (a *app) attachSource(ws string, c Card, query string) []attachGroup {
	wiki, tasks := a.names.kept(nameKey{ws, placeWiki}), a.names.kept(nameKey{ws, placeTask})
	pages := attachGroup{Kind: placeWiki, Title: "Wiki pages"}
	if wiki != nil {
		pages.Rows = wikiRows(wiki.items)
	} else {
		pages.Note = wikiSilent
	}
	if query == "" {
		kept := a.pins.all()
		there := func(r attachRow) bool {
			on, _ := a.store.card(ws, r.Ref)
			return pinned(kept, ws, r.place(), c, on)
		}
		named := attachGroup{Kind: placeCard, Title: "Mentioned in this card", Rows: slices.DeleteFunc(a.mentionedRows(ws, c), there)}
		named.Rows = named.Rows[:min(len(named.Rows), attachMentioned)]
		pages.Title, pages.Rows = "Recent wiki pages", slices.DeleteFunc(pages.Rows, there)
		pages.Rows = pages.Rows[:min(len(pages.Rows), attachRows)]
		if a.names == nil {
			return []attachGroup{named}
		}
		return []attachGroup{named, pages}
	}
	pages.Rows = slices.DeleteFunc(pages.Rows, func(r attachRow) bool {
		return queryNumber(query) != 0 || !attachMatches(query, 0, r.Label, r.Place)
	})
	cards := attachGroup{Kind: placeCard, Title: "Cards"}
	all := a.store.cards(ws, "")
	slices.SortStableFunc(all, func(x, y Card) int {
		return cmp.Or(cmp.Compare(endedLast(closed(x.State)), endedLast(closed(y.State))), cmp.Compare(y.Number, x.Number))
	})
	for _, one := range all {
		if one.ID != c.ID && attachMatches(query, one.Number, one.Title) {
			cards.Rows = append(cards.Rows, a.cardChoice(ws, one, ""))
		}
	}
	if a.names == nil {
		return []attachGroup{cards}
	}
	list := attachGroup{Kind: placeTask, Title: "Tasks"}
	if tasks == nil {
		list.Note = backlogSilent
	} else {
		found := slices.DeleteFunc(slices.Clone(tasks.items), func(n contract.Name) bool { return !attachMatches(query, n.Number, n.Title) })
		slices.SortStableFunc(found, func(x, y contract.Name) int {
			return cmp.Or(cmp.Compare(endedLast(x.Ended), endedLast(y.Ended)), cmp.Compare(y.Number, x.Number))
		})
		for _, n := range found {
			word, icon := taskState(n)
			list.Rows = append(list.Rows, attachRow{Kind: placeTask, Ref: strconv.Itoa(n.Number), Label: "#" + strconv.Itoa(n.Number) + " " + n.Title, State: word, Icon: icon, Title: n.Title})
		}
	}
	return []attachGroup{pages, cards, list}
}

func wikiRows(items []contract.Name) []attachRow {
	items = slices.DeleteFunc(slices.Clone(items), func(n contract.Name) bool { return n.Service })
	slices.SortStableFunc(items, func(x, y contract.Name) int { return cmp.Compare(y.At, x.At) })
	rows := make([]attachRow, 0, len(items))
	for _, n := range items {
		rows = append(rows, attachRow{Kind: placeWiki, Ref: placeRef(placeWiki, n), Label: n.Title, Icon: iconWikiPage, Place: n.State, Title: n.Title})
	}
	return rows
}

func (a *app) cardChoice(ws string, c Card, lead string) attachRow {
	ref := a.cardRef(ws, c)
	return attachRow{Kind: placeCard, Ref: c.ID, Label: lead + ref.Label(), State: ref.State, Icon: ref.Icon, Title: c.Title}
}

func (a *app) mentionedRows(ws string, c Card) []attachRow {
	texts := []string{c.Text, c.AcceptWhen}
	entries := a.tl.list(ws, c.ID, 0, maxTimelinePage)
	for _, e := range slices.Backward(entries) {
		if e.Kind == entryPost {
			texts = append(texts, e.Text)
		}
	}
	var rows []attachRow
	seen := map[string]bool{c.ID: true}
	for _, text := range texts {
		targets := a.numbersIn(ws, c, text)
		for _, n := range docrender.Numbers([]byte(text)) {
			id := targets[n.ID].Card
			one, ok := a.store.card(ws, id)
			if !ok || seen[id] {
				continue
			}
			seen[id] = true
			rows = append(rows, a.cardChoice(ws, one, "Card "))
		}
	}
	return rows
}

func (a *app) attachGroups(ws string, c Card, d attachDraft) []attachGroup {
	kept := a.pins.all()
	var out []attachGroup
	for _, g := range a.attachSource(ws, c, d.Query) {
		if len(g.Rows) == 0 && g.Note == "" {
			continue
		}
		g = g.cut(d.More[g.Kind])
		for i, r := range g.Rows {
			on, _ := a.store.card(ws, r.Ref)
			no := pinRefusal(kept, ws, r.place(), c, on)
			words := no.words()
			g.Rows[i].Why = words.row
			if no.why == pinOwnFull {
				g.Rows[i].Why, g.Note = r.State, words.form
			}
		}
		out = append(out, g)
	}
	return out
}

func (a *app) attachForm(ws, id string, c Card, d attachDraft, mac bool) sdui.Node {
	groups := a.attachGroups(ws, c, d)
	list := sdui.WithAction(sdui.List(id+"/"+attachListNode, attachItems(groups, d, mac), ""), actionAttachPick)
	if !mac {
		return section(sdui.WithAction(sdui.WithLive(sdui.TextField(id+"/form/query", d.Query, attachSearch)), actionAttachSearch), list)
	}
	list = list.WithSearch(attachSearch, actionAttachSearch, d.Query).WithFocus(cmp.Or(d.Focus, firstFree(groups)))
	cancel := sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCloseForm)
	return section(sdui.StrongText(attachTitle(c)), list, sdui.HStack(sdui.WithVariant(cancel, sdui.VariantGhost)))
}

func attachTitle(c Card) string { return "Attach card #" + cardNo(c) + " to" }

func attachItems(groups []attachGroup, d attachDraft, mac bool) []sdui.Item {
	var items []sdui.Item
	head := func(id, text, tone string) {
		items = append(items, sdui.Item{ID: "head/" + id, Label: text, Section: true, Tone: tone})
	}
	if d.Error != "" {
		head("error", d.Error, toneDanger)
	}
	rows := 0
	for _, g := range groups {
		if len(g.Rows) == 0 {
			head(g.Kind+"/note", g.Note, "")
		}
		rows += len(g.Rows)
	}
	if rows == 0 && d.Query != "" {
		head("none", "No match for “"+d.Query+"”", "")
	}
	for _, g := range groups {
		if len(g.Rows) == 0 {
			continue
		}
		head(g.Kind, g.Title, "")
		if g.Note != "" {
			head(g.Kind+"/note", g.Note, "")
		}
		for _, r := range g.Rows {
			item := sdui.Item{ID: r.id(), Label: r.Label, Icon: r.Icon, Disabled: r.Why != ""}
			if text := cmp.Or(r.Why, r.State); mac {
				item.Detail = text
			} else {
				item.Caption = cmp.Or(text, r.Place)
			}
			items = append(items, item)
		}
		if g.Left > 0 {
			items = append(items, sdui.Item{ID: moreRowID + "/" + g.Kind, Label: g.moreText(), Icon: "chevron.right"})
		}
	}
	return items
}

func (a *app) attachFormView(ws, id string, c Card, d attachDraft) sdui.Node {
	header := sdui.WithInline(sdui.Header(attachTitle(c), sdui.HeaderProps{Large: true}))
	return sdui.VStack(header, sdui.Scroll(sdui.WithInset(sdui.VStack(a.attachForm(ws, id, c, d, false)), sdui.InsetPage)))
}

func (a *app) attachAct(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, q url.Values, mac bool) (out any, handled bool, err error) {
	ws := ev.WorkspaceID
	switch ev.Action {
	case actionPlaceOpen, actionPlaceDetach:
		row, err := stringValue(ev.Value)
		if err != nil {
			return nil, true, err
		}
		if ev.Action == actionPlaceDetach {
			return nil, true, a.detachRow(ctx, ev, c, row)
		}
		at := stopPlace + row
		kind, ref, _ := strings.Cut(row, "/")
		if kind == moreRowID {
			if rows := a.placeItems(ws, c, true, mac); len(rows) > placeRows {
				at = placeStops(append(rows[placeRows:], sdui.Item{ID: moreRowID}))[0]
			}
			out, err = a.show(ctx, ws, cardPage(c.ID+"?"+url.Values{queryAll: {allPlaces}}.Encode()), mac)
		} else {
			out, err = a.openPlace(ctx, ev, kind, ref, mac)
		}
		if mac {
			a.moveCursor(ws, cursorPage(id), func(string) string { return at })
		}
		return out, true, err
	case actionAttachOpen:
		out, err = a.openAttach(ctx, ws, id, c, mac)
		return out, true, err
	}
	f := a.waitForm(ws, id, c, q)
	if f.Kind != formAttach {
		return nil, false, nil
	}
	switch ev.Action {
	case actionCloseForm:
		out, err = a.closeWaitForm(ctx, ws, id, c, mac)
	case actionAttachSearch:
		query, err := choiceValue(ev.Value)
		if err != nil {
			return nil, true, err
		}
		a.warmPlaces(ctx, ws)
		a.setForm(ws, id, pageForm{Kind: formAttach, Attach: attachDraft{Query: strings.TrimSpace(query)}})
	case actionAttachPick:
		row, err := stringValue(ev.Value)
		if err != nil {
			return nil, true, err
		}
		out, err = a.attachPick(ctx, ev, id, c, f.Attach, row, mac)
		return out, true, err
	default:
		return nil, false, nil
	}
	return out, true, err
}

func (a *app) openAttach(ctx context.Context, ws, id string, c Card, mac bool) (any, error) {
	if !a.mayAttach(c) {
		return nil, nil
	}
	a.warmPlaces(ctx, ws)
	if !mac {
		page := waitFormPage(c.ID, formAttach)
		a.setForm(ws, page, pageForm{})
		return openPage(page), nil
	}
	a.setForm(ws, id, pageForm{Kind: formAttach})
	return nil, a.focusNode(ctx, ws, id, attachListNode)
}

func (a *app) attachPick(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, d attachDraft, row string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	kind, ref, _ := strings.Cut(row, "/")
	if kind == moreRowID {
		d.More = maps.Clone(d.More)
		if d.More == nil {
			d.More = map[string]int{}
		}
		shown := attachRows + d.More[ref]
		d.More[ref] += attachPage
		for _, g := range a.attachGroups(ws, c, d) {
			if g.Kind == ref && len(g.Rows) > shown {
				d.Focus = g.Rows[shown].id()
			}
		}
		d.Error = ""
		a.setForm(ws, id, pageForm{Kind: formAttach, Attach: d})
		return nil, nil
	}
	place, err := a.placeOf(ws, kind, ref)
	if err != nil {
		return nil, err
	}
	out, err := a.run(ctx, ev, cmdid.FactoryAttach, factoryapi.Attach{Cards: []string{c.ID}, PinPlace: place})
	if err != nil {
		return nil, err
	}
	if done, _ := out.(factoryapi.Attached); len(done.Skipped) > 0 {
		on, _ := a.store.card(ws, ref)
		if no := pinRefusal(a.pins.all(), ws, place, c, on); no.why != pinThere {
			d.Error = cmp.Or(no.words().form, capital(done.Skipped[0].Why))
			a.setForm(ws, id, pageForm{Kind: formAttach, Attach: d})
			return nil, nil
		}
	}
	return a.closeWaitForm(ctx, ws, id, c, mac)
}

func (a *app) placeOf(ws, kind, ref string) (factoryapi.PinPlace, error) {
	place := factoryapi.PinPlace{Kind: kind, Ref: ref}
	if kind == placeCard {
		return place, nil
	}
	n, ok := a.names.kept(nameKey{ws, kind}).find(ref)
	if !ok {
		return place, errPinPlace
	}
	place.Title = n.Title
	return place, nil
}

func (a *app) placeItems(ws string, c Card, whole, mac bool) []sdui.Item {
	if a.watches() || c.Part != nil {
		return nil
	}
	again := func() { a.touch(ws, c.ID, "") }
	lists := map[string]*nameList{}
	items := map[string][]sdui.Item{}
	for _, p := range a.pins.list(func(p pin) bool { return p.Workspace == ws && p.has(c.ID) }) {
		if _, read := lists[p.Kind]; !read && p.Kind != placeCard {
			lists[p.Kind] = a.placeList(ws, p.Kind, again)
		}
		items[p.Kind] = append(items[p.Kind], a.placeRow(ws, c, p, lists[p.Kind], mac))
	}
	rows := slices.Concat(items[placeWiki], items[placeCard], items[placeTask])
	if more := len(rows) - placeRows; more > 0 && !whole {
		row := sdui.Item{ID: moreRowID, Label: "Show " + strconv.Itoa(more) + " more", Icon: "chevron.down"}
		if mac {
			row.Grid = &sdui.ItemGrid{Label: row.Label, Wide: true, Apart: true}
		}
		rows = append(rows[:placeRows:placeRows], row)
	}
	return rows
}

func placeStops(rows []sdui.Item) []string {
	var stops []string
	for _, r := range rows {
		if !r.Disabled {
			stops = append(stops, stopPlace+r.ID)
		}
	}
	return stops
}

func (v *cardBlocks) placeNodes(id string, rows []sdui.Item, mac bool) {
	v.order = slices.Clone(v.stops)
	for _, r := range rows {
		v.order = append(v.order, stopPlace+r.ID)
	}
	if len(rows) == 0 {
		return
	}
	list := sdui.WithAction(sdui.List(id+"/places", rows, ""), actionPlaceOpen)
	stops := placeStops(rows)
	if mac {
		picked := ""
		if slices.Contains(stops, v.at) {
			picked = strings.TrimPrefix(v.at, stopPlace)
		}
		list = list.WithFocus(picked).WithKeyCursor()
	} else {
		list = sdui.WithPickLocal(list)
	}
	v.stops = append(v.stops, stops...)
	v.places = []sdui.Node{section(sdui.StrongText("Attached to"), list)}
}

func (a *app) placeRow(ws string, c Card, p pin, names *nameList, mac bool) sdui.Item {
	r := attachRow{Kind: p.Kind, Ref: p.Ref, Label: p.Place}
	switch p.Kind {
	case placeCard:
		r.Ref = p.other(c.ID)
		if on, ok := a.store.card(ws, r.Ref); ok {
			r = a.cardChoice(ws, on, "Card ")
		} else {
			r.Label, r.State, r.Icon, r.Why = p.titleOf(r.Ref), refNoBoard, iconRefGone, refNoBoard
		}
	case placeWiki:
		r.State, r.Icon = placeIsWiki, iconWikiPage
		if n, ok := names.find(p.Ref); ok {
			r.Label = n.Title
		} else if names != nil && len(names.items) > 0 {
			r.State, r.Why = pageDeleted, pageDeleted
		}
	case placeTask:
		r.Icon = iconTask
		title := p.Place
		if n, ok := names.find(p.Ref); ok {
			title = n.Title
			r.State, r.Icon = taskState(n)
		} else if names != nil {
			r.State, r.Why = taskDeleted, taskDeleted
		}
		r.Label = "Task #" + p.Ref + " " + title
	}
	item := sdui.Item{ID: r.id(), Label: r.Label, Caption: r.State, Icon: r.Icon, Disabled: r.Why != ""}
	if a.mayAttach(c) {
		item.Menu = []sdui.MenuEntry{{Action: actionPlaceDetach, Label: labelDetach}}
	}
	switch {
	case mac:
		item.Grid = &sdui.ItemGrid{Label: r.Label, Wide: true, Apart: true}
		if r.State != "" {
			item.Grid.Now = []sdui.GridNow{{Text: r.State}}
		}
	case r.Why != "":
	case p.Kind == placeCard:
		item.Activity = a.pageActivity(ws, a.cardTarget(ws, r.Ref))
	case p.Kind == placeWiki:
		item.Activity = wikiActivity + p.Ref
	case p.Kind == placeTask:
		item.Activity = taskActivity + p.Ref
	}
	return item
}

func (p pin) titleOf(card string) string {
	if p.Card == card {
		return "Card #" + strconv.Itoa(p.Number) + " " + p.Title
	}
	return "Card " + p.Place
}

func (r attachRow) place() factoryapi.PinPlace {
	return factoryapi.PinPlace{Kind: r.Kind, Ref: r.Ref, Title: r.Title}
}

func (a *app) detachRow(ctx context.Context, ev pluginsdk.UIEvent, c Card, row string) error {
	kind, ref, _ := strings.Cut(row, "/")
	_, err := a.run(ctx, ev, cmdid.FactoryDetach, factoryapi.Detach{Card: c.ID, PinPlace: factoryapi.PinPlace{Kind: kind, Ref: ref}})
	return err
}

func (a *app) openPlace(ctx context.Context, ev pluginsdk.UIEvent, kind, ref string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	guest := !ev.Agent && ev.Caller == "" && guestPressed(ev.By)
	if !guest && !ev.IsOwner() {
		return nil, errUserOnlyDoc
	}
	if kind == placeCard {
		if _, ok := a.store.card(ws, ref); !ok {
			return nil, errCardNotFound
		}
		return a.show(ctx, ws, a.cardTarget(ws, ref), mac)
	}
	if guest {
		return nil, errOwnerOpensHere
	}
	if a.watches() {
		return nil, errReadOnly
	}
	var command string
	var args any
	var onMac error
	switch kind {
	case placeWiki:
		command, args, onMac = cmdid.WikiReveal, map[string]string{"page": ref}, errPageOnMac
	case placeTask:
		id, err := strconv.Atoi(ref)
		if err != nil {
			return nil, errPinPlace
		}
		command, args, onMac = cmdid.BacklogReveal, map[string]int{"id": id}, errTaskOnMac
	default:
		return nil, errPinPlace
	}
	ctx, cancel := context.WithTimeout(ctx, docOpenTimeout)
	defer cancel()
	err := onMac
	if mac {
		err = a.host.RunCommand(ctx, command, ws, args, nil)
	}
	if err != nil && a.isGone(ctx, ws, kind, ref) {
		return nil, placeGone[kind]
	}
	return nil, err
}

func (a *app) isGone(ctx context.Context, ws, kind, ref string) bool {
	a.names.old(ws, kind)
	fresh, err := a.readNames(context.WithoutCancel(ctx), ws, kind)
	if err != nil {
		logUI("read the "+kind+" names", err)
		return false
	}
	a.touchPlaces(ws, kind)
	_, there := fresh.find(ref)
	return !there
}

func (a *app) touchPlaces(ws, kind string) {
	for _, p := range a.pins.list(func(p pin) bool { return p.Kind == kind && (ws == "" || p.Workspace == ws) }) {
		a.touch(p.Workspace, p.Card, "")
	}
}

func endedLast(ended bool) int {
	if ended {
		return 1
	}
	return 0
}
