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
	kindTimeline = "timeline"
	nameTimeline = "Timeline"

	actionTimelineOpen  = "timelineOpen"
	actionTimelineMoves = "timelineMoves"

	queryMoves  = "moves"
	queryBefore = "before"

	labelAllEntries = "All entries"
	labelMovesOnly  = "Moves only"
	textNoPosts     = "Nothing in the thread yet"
)

func timelinePage(card string) string { return kindTimeline + ":" + card }

func timelineAt(card, key, value string, moves bool) string {
	q := url.Values{}
	if key != "" {
		q.Set(key, value)
	}
	if moves {
		q.Set(queryMoves, "1")
	}
	if len(q) == 0 {
		return timelinePage(card)
	}
	return timelinePage(card) + "?" + q.Encode()
}

func asksTimeline(q url.Values) bool {
	return q.Get(queryMoves) != "" || q.Get(queryBefore) != "" || q.Get(paramAt) != ""
}

type timelineView struct {
	before int
	moves  bool
	from   string
	mac    bool
}

func (a *app) timelineView(ws, id, ref string, mac bool) sdui.Node {
	base, q := pageQuery(ref)
	c, ok := a.store.card(ws, base)
	b, found := a.store.board(ws, c.Board)
	if !ok || !found {
		return sdui.Empty(textGone)
	}
	before, _ := strconv.Atoi(q.Get(queryBefore))
	v := timelineView{before: before, moves: q.Get(queryMoves) != "", from: q.Get(paramAt), mac: mac}
	p := cardSubpage{id: id, title: nameTimeline, card: c, mac: mac, body: a.timelineNodes(ws, id, b, c, v), foot: []sdui.Node{postForm(id, a.postField(ws, b, c), mac)}}
	f := a.form(ws, id)
	if f.Kind == formAskRun {
		p.foot = []sdui.Node{a.askRunForm(ws, id, b, c, f.Step, "", mac)}
	}
	p.actions = timelineActions(timelineKeyFacts{Card: c.ID, Mac: mac, Form: f.Kind, Moves: v.moves, Ask: a.mayAskPost(ws, id, b, c)})
	if mac {
		all, moves := timelinePage(c.ID), timelineAt(c.ID, "", "", true)
		picked := all
		if v.moves {
			picked = moves
		}
		p.beside = []sdui.Node{sdui.WithAction(sdui.WithSegmented(sdui.Tabs(id+"/show", []sdui.Item{{ID: all, Label: labelAllEntries}, {ID: moves, Label: labelMovesOnly}}, picked)), actionOpen)}
	} else {
		label := labelMovesOnly
		if v.moves {
			label = labelAllEntries
		}
		p.buttons = []sdui.Node{sdui.WithAction(sdui.Button(id+"/moves", label, "line.3.horizontal.decrease"), actionTimelineMoves)}
	}
	return p.node()
}

func (a *app) timelineAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	base, q := pageQuery(ref)
	c, ok := a.store.card(ws, base)
	if !ok {
		return nil, errCardNotFound
	}
	other := timelineAt(c.ID, "", "", q.Get(queryMoves) == "")
	turn := func() (any, error) {
		if mac {
			return a.show(ctx, ws, other, mac)
		}
		a.openAnew(ws, other)
		return replacePage(other), nil
	}
	switch ev.Action {
	case actionTimelineMoves:
		return turn()
	case actionKey:
	default:
		return a.onCard(ctx, ev, id, ref, mac)
	}
	combo, err := stringValue(ev.Value)
	if err != nil {
		return nil, err
	}
	switch combo {
	case "f":
		return turn()
	case "t", "shift+2":
		if !mac {
			return nil, nil
		}
		return nil, a.focusNode(ctx, ws, id, "post/text")
	case agentsapi.AskKey:
		b, _ := a.store.board(ws, c.Board)
		return a.askKey(ctx, ev, id, b, c, "")
	case sdui.KeyEsc:
		if a.form(ws, id).Kind != "" {
			a.setForm(ws, id, pageForm{})
			if !mac {
				return nil, nil
			}
			return nil, a.focusKeys(ctx, ws, id)
		}
	}
	return a.subpageAct(ctx, ev, id, mac)
}

func (a *app) mayAskPost(ws, id string, b Board, c Card) bool {
	lines := a.postLines(ws, id, b, c)
	return slices.ContainsFunc([]string{lines.opened, lines.last}, func(post string) bool {
		t, ok := a.askedPost(ws, b, c, post)
		return ok && t.Ask
	})
}

func (a *app) entriesShown(ws string, c Card, v timelineView) (entries []Entry, start int, more bool) {
	total := a.tl.count(ws, c.ID)
	if v.from == "" {
		entries = a.tl.list(ws, c.ID, v.before, timelineChunk)
		if v.before > 0 {
			total = min(v.before, total)
		}
		return entries, total - len(entries), false
	}
	all := a.tl.list(ws, c.ID, 0, total)
	asked, isQuestion := a.store.request(ws, v.from)
	isQuestion = isQuestion && asked.Card == c.ID && asked.Kind == requestQuestion
	start = slices.IndexFunc(all, func(e Entry) bool {
		return e.ID == v.from || isQuestion && !e.At.Before(asked.Created)
	})
	if start < 0 {
		start = len(all)
	}
	for start > 0 && start < len(all) && !isQuestion && quietEntry(all[start]) {
		start--
	}
	entries = all[start:min(start+timelineChunk, len(all))]
	more = start+len(entries) < len(all)
	if isQuestion {
		entries = append([]Entry{{ID: asked.ID, At: asked.Created, By: asked.From, Kind: entryQuestion, Step: asked.Step, Text: asked.Ask}}, entries...)
	}
	return entries, start, more
}

type entryRows struct {
	app    *app
	ws     string
	id     string
	board  Board
	card   Card
	mac    bool
	posts  postLines
	picked string
	day    string
	nodes  []sdui.Node
	items  []sdui.Item
	lists  int
}

func (a *app) entryRows(ws, id string, b Board, c Card, mac bool) *entryRows {
	return &entryRows{app: a, ws: ws, id: id, board: b, card: c, mac: mac, posts: a.postLines(ws, id, b, c)}
}

func (r *entryRows) flush() {
	if len(r.items) == 0 {
		return
	}
	list := sdui.WithAction(sdui.List(listOf(r.id+"/timeline", r.lists), r.items, ""), actionEntry)
	if r.picked != "" {
		list = list.WithKeyCursor()
		if slices.ContainsFunc(r.items, func(it sdui.Item) bool { return it.ID == r.picked }) {
			list = list.WithFocus(r.picked)
		}
	}
	r.nodes = append(r.nodes, list)
	r.lists++
	r.items = nil
}

func (r *entryRows) put(n sdui.Node) {
	r.flush()
	r.nodes = append(r.nodes, n)
}

func (r *entryRows) add(e Entry) {
	a := r.app
	if s := a.daySection(e); s.Label != r.day {
		r.day = s.Label
		r.items = append(r.items, s)
	}
	if councilMark(e) {
		r.items = append(r.items, a.councilRows(r.ws, r.id, r.board, r.card, e)...)
		return
	}
	row := a.eventRow(r.ws, r.board, e)
	if e.Kind == entryQuestion {
		row.Tone = ""
	}
	if e.Kind != entryPost {
		r.items = append(r.items, row)
		if chat, ok := a.chatButton(r.id, e.Run, r.mac); ok && talkEnded(e) {
			r.put(sdui.WithInset(sdui.HStack(chat), sdui.InsetEvent))
		}
		return
	}
	long := len([]rune(e.Text)) > timelinePostLen || blockMark.MatchString(e.Text) || len(a.numbersIn(r.ws, r.card, e.Text)) > 0
	if long {
		row = wholePost(row, "")
	} else {
		row = wholePost(row, e.Text)
	}
	line, told := r.posts.of(e)
	asked, asks := r.posts.asks[e.ID]
	if told && !asks {
		row = line.under(row)
	}
	r.items = append(r.items, row)
	if long {
		r.put(sdui.WithLines(a.prose(r.ws, r.card, e.Text), postLinesMax))
	}
	if asks {
		r.put(sdui.WithInset(sdui.VStack(a.askFoot(r.id, asked)), sdui.InsetEvent))
	} else if n, ok := r.posts.buttons(r.id, e, line); ok {
		r.put(n)
	}
}

func (a *app) timelineNodes(ws, id string, b Board, c Card, v timelineView) []sdui.Node {
	entries, start, more := a.entriesShown(ws, c, v)
	rows := a.entryRows(ws, id, b, c, v.mac)
	if v.mac && v.from != "" && len(entries) > 0 {
		rows.picked = entries[0].ID
	}
	var kept []Entry
	for i, e := range entries {
		if v.moves && e.Kind != entryMove || quietEntry(e) || !v.moves && i > 0 && returnPair(entries[i-1], e) {
			continue
		}
		kept = append(kept, e)
	}
	link := func(target, label, icon string) {
		rows.items = append(rows.items, sdui.Item{ID: target, Label: label, Icon: icon, Activity: pageActivity(target)})
	}
	earlier := func(icon string) {
		if start > 0 {
			link(timelineAt(c.ID, queryBefore, strconv.Itoa(start), v.moves), "Show earlier", icon)
		}
	}
	if v.from == "" {
		if total := a.tl.count(ws, c.ID); v.before > 0 && v.before < total {
			target := timelineAt(c.ID, "", "", v.moves)
			if next := v.before + timelineChunk; next < total {
				target = timelineAt(c.ID, queryBefore, strconv.Itoa(next), v.moves)
			}
			link(target, "Show later", "arrow.up")
		}
		slices.Reverse(kept)
	} else {
		earlier("arrow.up")
	}
	for _, e := range kept {
		rows.add(e)
	}
	if v.from == "" {
		earlier("arrow.down")
	}
	if more {
		link(timelineAt(c.ID, paramAt, entries[len(entries)-1].ID, v.moves), "Show later", "arrow.down")
	}
	rows.flush()
	switch {
	case len(rows.nodes) > 0:
		return []sdui.Node{section(rows.nodes...)}
	case v.moves:
		return []sdui.Node{sdui.MutedText("The card has not moved yet")}
	}
	return []sdui.Node{sdui.MutedText(textNoPosts)}
}

func (a *app) threadBlock(ws, id string, b Board, c Card, mac bool) sdui.Node {
	var posts, shown []Entry
	for _, e := range a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID)) {
		if e.Kind == entryPost && !quietEntry(e) {
			posts = append(posts, e)
		}
	}
	rows := a.entryRows(ws, id, b, c, mac)
	for _, r := range a.stepAsks(ws, c) {
		rows.posts.apart[r.Person.Post] = true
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
		if i == last || e.ID == answered || rows.posts.waits(e, t) {
			shown = append(shown, e)
		}
	}
	for _, e := range shown {
		rows.add(e)
	}
	rows.flush()
	title := "Thread"
	if len(posts) > 0 {
		title += keySeparator + strconv.Itoa(len(posts))
	} else {
		rows.nodes = append(rows.nodes, sdui.MutedText(textNoPosts))
	}
	return section(slices.Concat([]sdui.Node{sdui.StrongText(title)}, rows.nodes, openTimeline(id, c, mac))...)
}

// openTimeline is the row under the thread on the Mac; a touch client has the Timeline row beside the steps.
func openTimeline(id string, c Card, mac bool) []sdui.Node {
	if !mac {
		return nil
	}
	return []sdui.Node{pageRows(id+"/thread", sdui.Item{ID: timelinePage(c.ID), Label: "Open timeline", Caption: "moves and posts", Icon: "clock.arrow.circlepath"})}
}

func isPageEntry(value string) bool {
	return strings.HasPrefix(value, kindCard+":") || strings.HasPrefix(value, kindTimeline+":")
}
