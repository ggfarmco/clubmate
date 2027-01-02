package main

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	kindDetails = "details"
	nameDetails = "Details"

	queryOpen = "open"

	groupDecisions = "decisions"
	groupThread    = "thread"
	groupTimeline  = "timeline"
	groupSteps     = "steps"
	groupText      = "text"
	groupPlaces    = "places"
	groupFiles     = "files"
	groupParts     = "parts"

	nameThread = "Thread"
	nameFiles  = "All files and versions"
	namePlaces = "Attached to"

	groupSuffix = "/group/"
)

// detailsPage is the page with all that the card keeps behind its menu. A group in open stands open there, and the other groups are as the reader left them.
func detailsPage(card, open string) string {
	page := kindDetails + ":" + card
	if open == "" {
		return page
	}
	return page + "?" + url.Values{queryOpen: {open}}.Encode()
}

// detailGroup is one fold of Details. Note is what stands at the right of its name.
type detailGroup struct {
	Key, Name, Note string
	Body            []sdui.Node
}

// groupState is the client's own state of a fold. A group that a press names opens on this page only, so it takes another name.
func groupState(key, open string) string {
	if key == open {
		return "opened" + upperFirst(key)
	}
	return "details" + upperFirst(key)
}

type cardDetails struct {
	cardSheet
	blocks cardBlocks
	parts  partsView
	groups []detailGroup
}

func (a *app) detailsOf(ws, id, ref string, mac bool) (cardDetails, bool) {
	s, ok := a.sheetOf(ws, id, ref, mac)
	if !ok {
		return cardDetails{}, false
	}
	d := cardDetails{cardSheet: s, blocks: a.blocksOf(ws, id, s.b, s.c, nil, s.q.Get(queryAll) == allPlaces, mac)}
	add := func(key, name, note string, body ...sdui.Node) {
		if len(body) > 0 {
			d.groups = append(d.groups, detailGroup{Key: key, Name: name, Note: note, Body: body})
		}
	}
	if parts, ok := a.partsNode(ws, id, s.b, s.c, s.q, mac); ok {
		d.parts = parts
		add(groupParts, "Parts", "", parts.node)
	}
	if s.isPart {
		add(groupParts, headAbout, "", a.partFacts(ws, s.parent, s.c)...)
	}
	add(groupDecisions, "Decisions", countNote(d.blocks.decided), d.blocks.decisions...)
	posts, thread := s.thread()
	add(groupThread, nameThread, countNote(posts), thread...)
	add(groupTimeline, nameTimeline, countNote(a.tl.count(ws, s.c.ID)), s.timeline()...)
	note, steps := s.steps()
	add(groupSteps, nameSteps, note, steps...)
	d.addText(add)
	add(groupPlaces, namePlaces, countNote(d.blocks.attached), d.blocks.places...)
	add(groupFiles, nameFiles, countNote(d.blocks.papers), d.blocks.documents...)
	return d, true
}

func countNote(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func (d cardDetails) addText(add func(key, name, note string, body ...sdui.Node)) {
	note := ""
	if d.c.AcceptWhen != "" {
		note = headAccept
	}
	add(groupText, nameText, note, d.textNodes(d.ws, d.c)...)
}

// thread is the field and the posts that still matter: the last one, a question with its answer, and those that wait.
func (s cardSheet) thread() (int, []sdui.Node) {
	var out []sdui.Node
	told := map[string]bool{}
	if r, ok := s.acceptOf(s.ws, s.c); ok {
		for _, t := range s.decisionTalk(s.ws, s.b, s.c, r) {
			told[t.Post] = t.Post != ""
		}
		if n, ok := s.gateTalk(s.ws, s.id, s.b, s.c, r, s.mac); ok {
			out = append(out, n)
		}
	}
	posts, rows := s.threadRows(s.ws, s.id, s.b, s.c, s.entries(), told, s.mac)
	out = append(out, rows...)
	if s.f.Kind == formAskRun {
		return posts, append(out, s.askRunForm(s.ws, s.id, s.b, s.c, s.f.Step, "", s.mac))
	}
	if !s.watches() && !s.isPart {
		field := s.postField(s.ws, s.b, s.c)
		field.Open = s.q.Get(queryOpen) == groupThread
		out = append(out, postForm(s.id, field, s.mac))
	}
	return posts, out
}

// threadRows are the posts of a card that still matter, without those in told, and the number of all its posts.
func (a *app) threadRows(ws, id string, b Board, c Card, entries []Entry, told map[string]bool, mac bool) (int, []sdui.Node) {
	rows := a.entryRows(ws, id, b, c, mac)
	for _, r := range a.stepAsks(ws, c) {
		rows.posts.apart[r.Person.Post] = true
	}
	var posts []Entry
	for _, e := range entries {
		if e.Kind == entryPost && !quietEntry(e) {
			posts = append(posts, e)
		}
	}
	last := len(posts) - 1
	for last >= 0 && rows.posts.apart[posts[last].ID] {
		last--
	}
	answered := ""
	if last >= 0 {
		answered = rows.posts.questionOf(posts[last].ID)
	}
	for i, e := range posts {
		t, _ := rows.posts.of(e)
		if !told[e.ID] && (i == last || e.ID == answered || rows.posts.waits(e, t)) {
			rows.add(e)
		}
	}
	rows.flush()
	if len(posts) == 0 {
		rows.nodes = append(rows.nodes, sdui.MutedText(textNoPosts))
	}
	return len(posts), rows.nodes
}

// timeline holds the same posts as Thread does, so its rows only read: the buttons under a post stand in Thread.
func (s cardSheet) timeline() []sdui.Node {
	return append(s.timelineNodes(s.ws, s.id, s.b, s.c, timelineView{mac: s.mac, inside: true}),
		pageRows(s.id+"/moves", sdui.Item{ID: timelineAt(s.c.ID, "", "", true), Label: labelMovesOnly, Icon: "line.3.horizontal.decrease"}))
}

func (s cardSheet) steps() (string, []sdui.Node) {
	sums := s.spendingsOf(s.ws, s.b, s.c)
	body, n := s.stepsNodes(s.ws, s.id, s.b, s.c, sums, s.mac)
	body = append(body, pageRows(s.id+"/pages", sdui.Item{ID: boardPage(s.c.Board), Label: labelOnBoard, Caption: s.b.Title, Icon: "rectangle.split.3x1"}))
	span, cost := sums.sums()
	return joinRow(strconv.Itoa(n), span, strings.TrimSuffix(cost, atRates)), body
}

func (a *app) detailsView(ws, id, ref string, mac bool) sdui.Node {
	d, ok := a.detailsOf(ws, id, ref, mac)
	if !ok {
		return sdui.Empty(textGone)
	}
	body := d.formsHere()
	body = append([]sdui.Node{sdui.WithLines(sdui.TitleText(d.c.Title), titleLines)}, body...)
	groups := make([]sdui.Node, 0, len(d.groups))
	for _, g := range d.groups {
		groups = append(groups, d.group(g))
	}
	body = append(body, sdui.WithInset(sdui.WithGap(sdui.VStack(groups...), 0), sdui.InsetFolds))
	header := sdui.Header(nameDetails, sdui.HeaderProps{Number: "#" + cardNo(d.c), State: a.headState(ws, d.b, d.c, d.line), Epic: d.epicLink(), Large: true}, d.menu()...)
	if !mac {
		header = sdui.WithTitleBelow(header)
	}
	nodes := []sdui.Node{header, sdui.Scroll(gateInset(mac, sectionGap, body...))}
	return pageKeys(id, d.keys(), sdui.VStack(nodes...))
}

// formsHere are the forms of the card that Details opens with a key. The form of a question to an agent stands in Thread.
func (d cardDetails) formsHere() []sdui.Node {
	if d.f.Kind == formAskRun {
		return nil
	}
	return d.formNodes()
}

func (d cardDetails) group(g detailGroup) sdui.Node {
	name := groupState(g.Key, d.q.Get(queryOpen))
	if d.visit != nil {
		if d.visit.state == nil {
			d.visit.state = map[string]sdui.StateDef{}
		}
		def := sdui.StateDef{Type: "bool", Default: false, Scope: sdui.ScopeKept}
		if g.Key == d.q.Get(queryOpen) {
			def = sdui.StateDef{Type: "bool", Default: true}
		}
		d.visit.state[name] = def
	}
	row := func(end, icon string, when sdui.Expr) sdui.Node {
		n := sdui.List(d.id+groupSuffix+g.Key+end, []sdui.Item{{ID: g.Key, Label: g.Name, Detail: g.Note, Icon: icon}}, "")
		n = sdui.WithOn(n, sdui.OnSelect, sdui.Action{Do: sdui.DoToggle, State: name})
		n.ShowIf = when
		return n
	}
	body := sdui.WithInset(sdui.WithGap(sdui.VStack(g.Body...), sectionGap), sdui.InsetIcon)
	body.ShowIf = sdui.Expr(name)
	return sdui.VStack(row("", "chevron.right", sdui.Expr("!"+name)), row("/close", "chevron.down", sdui.Expr(name)), body)
}

func (d cardDetails) keys() []pageAction {
	if d.f.Kind != "" {
		keyed := d.cardKeyed()
		keyed.Gate = nil
		return cardActions(keyed)
	}
	own := []pageAction{}
	if len(d.blocks.stops) > 0 {
		own = append(own, press("open the row", keyReturn), press("row", stepCombos...))
	}
	own = append(own, partsActions(d.parts.keyed())...)
	if d.offersGate(d.ws, d.b, d.c) {
		own = append(own, press("make this gate apply", "y").on("/gateApply"))
	}
	if d.mayAskPost(d.ws, d.id, d.b, d.c) {
		own = append(own, press("ask about your comment", agentsapi.AskKey))
	}
	return joinActions(own, threadActions(d.mac && !d.isPart), subpageLeave("", d.mac))
}

// detailsAct takes the presses of Details. What the groups share with the card goes the way of the card, with the ids of this page.
func (a *app) detailsAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	base, q := pageQuery(ref)
	c, ok := a.store.card(ws, base)
	if !ok {
		return nil, errCardNotFound
	}
	switch ev.Action {
	case actionStepShow:
		return a.openStep(ctx, ev, cardPage(c.ID), mac)
	case actionKey:
	default:
		return a.onCard(ctx, ev, id, ref, mac)
	}
	combo, err := stringValue(ev.Value)
	if err != nil {
		return nil, err
	}
	b, _ := a.store.board(ws, c.Board)
	if mac {
		if handled, err := a.pickKey(ctx, ev, id, b, c, combo); handled {
			return nil, err
		}
	}
	if a.form(ws, id).Kind != "" {
		if combo == sdui.KeyEsc {
			a.setForm(ws, id, pageForm{})
			if mac {
				return nil, a.focusKeys(ctx, ws, id)
			}
		}
		return nil, nil
	}
	if mac && slices.Contains(cardRowKeys, combo) {
		if out, handled, err := a.rowKey(ctx, ev, id, c, q, combo); handled {
			return out, err
		}
	}
	if out, handled, err := a.partsKey(ctx, ev, id, c, q, combo, mac); handled {
		return out, err
	}
	switch combo {
	case "y":
		return a.gateApply(ctx, ev, c)
	case agentsapi.AskKey:
		return a.askKey(ctx, ev, id, b, c, "")
	}
	return a.subpageAct(ctx, ev, id, mac)
}

// groupOfStop is the group that holds a row which the keys can pick.
func groupOfStop(stop string) string {
	switch {
	case strings.HasPrefix(stop, stopPlace):
		return groupPlaces
	case strings.HasPrefix(stop, stopFile):
		return groupFiles
	case strings.HasPrefix(stop, stopDecided), stop == stopMoreDecided:
		return groupDecisions
	}
	return groupParts
}

// openStops leaves the rows of the groups that stand open on the screen of the reader.
func openStops(stops []string, state map[string]any, open string) []string {
	return slices.DeleteFunc(slices.Clone(stops), func(stop string) bool {
		key := groupOfStop(stop)
		shown, known := state[groupState(key, open)].(bool)
		return !shown && (known || key != open)
	})
}
