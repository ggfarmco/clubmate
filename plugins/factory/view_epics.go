package main

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	iconEpics    = "square.stack.3d.up"
	iconQuestion = "questionmark.bubble"
	doneOpen     = "epicsDone"

	titleNoEpics = "No epics yet"
	textNoEpics  = "A card that is too big for one change becomes an epic when you approve its list of cards."
)

// epicRow is an epic in the list, as the person who reads it sees it.
type epicRow struct {
	Board Board
	Facts epicFacts
	Now   epicNow
	// Lines stand under the epic in the list: what asks, who works and what is stuck.
	Lines []sdui.Item
}

func (a *app) addEpicRoutes(h *pluginsdk.Host) {
	h.Route(screenEpics, a.epicsScreen)
	h.Route(screenEpic, a.epicScreen)
	for _, act := range epicEvents {
		h.On(screenEpic, act, a.onEpic)
	}
	h.Route(screenEpicForm, a.epicFormScreen)
	for _, act := range []string{actionAddCard, actionJoinCard, actionWontDo} {
		h.On(screenEpicForm, act, a.onEpicForm)
	}
}

func (a *app) epicsScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	if err := a.ensureScreens(ctx, r.WorkspaceID); err != nil {
		return sdui.Screen{}, err
	}
	a = a.seenBy(ctx, r.WorkspaceID, r.Person)
	return sdui.Screen{
		Tree:  a.forReader(r.Route, pageEpics, epicsView(a.epicRows(ctx, r.WorkspaceID))),
		Meta:  sdui.ScreenMeta{Title: nameEpics},
		State: map[string]sdui.StateDef{doneOpen: {Type: "bool", Default: false, Scope: sdui.ScopeKept}},
	}, nil
}

// epicRows gives the epics of all boards that this person sees.
func (a *app) epicRows(ctx context.Context, ws string) []epicRow {
	var out []epicRow
	for _, b := range a.store.boards(ws) {
		for _, e := range a.store.cardsAll(ws, b.ID) {
			if e.Epic != nil {
				f := a.epicFacts(ws, e)
				now := epicState(f)
				out = append(out, epicRow{Board: b, Facts: f, Now: now, Lines: a.here(b.ID).epicLineItems(ctx, ws, b, f, now)})
			}
		}
	}
	return out
}

func (a *app) epicFacts(ws string, e Card) epicFacts {
	f := epicFacts{Epic: e, Members: a.store.membersOf(ws, e.ID), Asks: map[string]bool{}}
	for _, c := range slices.Concat([]Card{e}, f.Members) {
		if !closed(c.State) && a.waitsForMe(ws, c) && a.cardNeedsYou(ws, c) {
			f.Asks[c.ID] = true
		}
	}
	return f
}

// activeEpics counts the epics that are not closed, on the boards of this store.
func (s *store) activeEpics(ws string) int {
	n := 0
	for _, b := range s.boards(ws) {
		for _, c := range s.cardsAll(ws, b.ID) {
			if c.Epic != nil && !closed(c.State) {
				n++
			}
		}
	}
	return n
}

// epicsEntry is the row of the home page. It stays with no number when no epic is open.
func epicsEntry(active int) sdui.Item {
	row := sdui.Item{ID: pageEpics, Label: nameEpics, Icon: iconEpics, Activity: pageActivity(pageEpics)}
	if active > 0 {
		row.Detail = fmt.Sprintf("%d active", active)
	}
	return row
}

// epicLineItems says what goes on in an epic: first its own state, then the questions, the cards at work and the stuck ones.
func (a *app) epicLineItems(ctx context.Context, ws string, b Board, f epicFacts, now epicNow) []sdui.Item {
	out := a.ownLines(ctx, ws, b, f)
	if closed(f.Epic.State) {
		return out
	}
	for _, c := range now.Asks {
		n, _ := a.at(ws, c).needOf(ws, b, c)
		out = append(out, sdui.Item{ID: c.ID, Label: "#" + cardNo(c), Detail: n.Question, Icon: iconQuestion, Tone: toneWarning})
	}
	for _, c := range f.Members {
		if f.Asks[c.ID] || !a.atWork(ws, c) {
			continue
		}
		out = append(out, sdui.Item{ID: c.ID, Label: joinRow(a.shownAgent(ws, b, c).Name, "#"+cardNo(c)), Detail: c.Title, Icon: iconWork})
	}
	for _, c := range now.Stuck {
		if !f.Asks[c.ID] {
			out = append(out, sdui.Item{ID: c.ID, Label: joinRow(wordStuck, "#"+cardNo(c)), Detail: c.Title, Icon: iconStuck, Tone: toneDanger})
		}
	}
	return out
}

// ownLines is the line of the epic itself: its question, its end check, why it is stuck, or how it ended.
func (a *app) ownLines(ctx context.Context, ws string, b Board, f epicFacts) []sdui.Item {
	e, row := f.Epic, sdui.Item{ID: "own"}
	switch {
	case closed(e.State):
		words, from := a.epicWords(ctx, f)
		row.Label = clip(words, clippedPostChars)
		if words == "" && from.ID != "" {
			row.Label = cardTitle(from)
		}
		if e.State == stateWontDo && e.Ended != nil {
			row.Label = cmp.Or(capital(e.Ended.Reason), row.Label)
		}
	case f.Asks[e.ID]:
		n, _ := a.at(ws, e).needOf(ws, b, e)
		row.Label, row.Icon, row.Tone = n.Question, iconQuestion, toneWarning
	case stopped(e.State):
		row.Label, row.Detail = wordStuck, cmp.Or(capital(shownWhy(e.Why)), a.stuckReason(ws, b, e))
		row.Icon, row.Tone = iconStuck, toneDanger
	case e.State == stateEpic:
		if row.Label = a.makingLine(ws, e); row.Label != "" {
			row.Icon = iconWork
		}
	default:
		words := a.stateWords(ws, b, e)
		row.Label, row.Icon = words.line(), iconWork
		if words.Who != "" {
			row.Label, row.Detail = words.Who, cmp.Or(a.liveLine(ws, e), words.Doing)
		}
	}
	if row.Label == "" {
		return nil
	}
	return []sdui.Item{row}
}

// epicWords is what a closed epic brought. A shared branch has the words of Accept and land, read when they are shown: epics that closed before have them too. With no words it gives that card alone.
func (a *app) epicWords(ctx context.Context, f epicFacts) (string, Card) {
	if f.Epic.Epic.Result != "" || f.Epic.State != stateDone {
		return f.Epic.Epic.Result, Card{}
	}
	accept, ok := acceptOf(f.Members)
	if !ok {
		return "", Card{}
	}
	said, _ := a.resultOf(ctx, accept)
	return said.Changed, accept
}

func (a *app) makingLine(ws string, e Card) string {
	_, unmade := a.store.epicCards(ws, e)
	return epicMaking(e, unmade, a.failsOf(epicBranchKey+e.ID))
}

// epicsView is the list of all epics. The client folds the closed ones.
func epicsView(rows []epicRow) sdui.Node {
	nodes := []sdui.Node{sdui.Header(nameEpics, sdui.HeaderProps{Icon: iconEpics, Large: true})}
	if len(rows) == 0 {
		return sdui.VStack(append(nodes, sdui.EmptyState(textNoEpics, sdui.EmptyProps{Title: titleNoEpics, Icon: iconEpics, Center: true}))...)
	}
	var groups []sdui.Node
	for _, group := range []string{groupNeeds, groupProgress, groupChecking, groupDone} {
		in := slices.DeleteFunc(slices.Clone(rows), func(r epicRow) bool { return r.Now.Group != group })
		if len(in) == 0 {
			continue
		}
		slices.SortStableFunc(in, epicOrder)
		title := counted(epicWords[group], len(in))
		blocks := make([]sdui.Node, len(in))
		for i, r := range in {
			blocks[i] = r.node()
		}
		body := sdui.WithGap(sdui.VStack(blocks...), formGap)
		if group == groupDone {
			groups = append(groups, foldRows(pageEpics, doneOpen, title, body))
			continue
		}
		head := sdui.StrongText(title)
		if group == groupNeeds {
			head = sdui.WithTone(head, toneWarning)
		}
		groups = append(groups, section(head, body))
	}
	reading := sdui.WithInset(sdui.WithGap(sdui.VStack(groups...), sectionGap), sdui.InsetReading)
	return sdui.VStack(append(nodes, sdui.Scroll(sdui.WithInset(sdui.VStack(reading), sdui.InsetPage)))...)
}

// epicOrder puts the closed epics that ended last first, and the others by their numbers.
func epicOrder(x, y epicRow) int {
	ended := func(r epicRow) time.Time {
		if r.Facts.Epic.Ended == nil {
			return time.Time{}
		}
		return r.Facts.Epic.Ended.At
	}
	return cmp.Or(ended(y).Compare(ended(x)), cmp.Compare(x.Facts.Epic.Number, y.Facts.Epic.Number))
}

// node is the epic with its lines. It is a list of its own, so a press on any line opens the epic.
func (r epicRow) node() sdui.Node {
	e := r.Facts.Epic
	about := []string{r.Board.Title}
	if r.Now.Count.Total > 0 {
		about = append(about, r.Now.Count.String())
	}
	if closed(e.State) && r.Now.Word != epicWords[groupDone] {
		about = append(about, r.Now.Word)
	}
	items := []sdui.Item{{ID: e.ID, Label: fmt.Sprintf("Epic #%d", e.Number) + keySeparator + e.Title, Excerpt: joinRow(about...), ExcerptTone: "neutral", Strong: true}}
	for _, l := range r.Lines {
		l.Under = true
		items = append(items, l)
	}
	for i := range items {
		items[i].Activity = pageActivity(epicPageID(e.ID))
	}
	return homeRows(pageEpics+"/"+e.ID, goes(sdui.DoPush, screenEpic, map[string]any{paramCard: e.ID}), items...)
}
