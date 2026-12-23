package main

import (
	"cmp"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	actionWaitOpen = "waitOpen"
	actionWaitAdd  = "waitAdd"
	actionWaitPick = "waitPick"
	actionWaitBack = "waitBack"
	actionWaitFrom = "waitFrom"
	actionWaitSave = "waitSave"
	actionStartNow = "startNow"

	formWait     = "wait"
	waitListNode = "form/cards"
	formWaits    = "waits"

	keyWait       = "h"
	queryAll      = "all"
	allWaiters    = "waiters"
	allBusy       = "busy"
	waitsSuffix   = "/form/waits"
	maxWaitChoice = 200

	groupWaiting = "waiting"

	labelWait     = "Wait for a card"
	labelWaits    = "Waits for"
	labelStart    = "Start now"
	labelLand     = "Land now"
	labelChange   = "Change"
	labelAdd      = "Add a card"
	goesOnSoon    = "goes on soon"
	headWaiting   = "Waiting for this card"
	labelCardWait = "Waited for another card"
	saveKeyLine   = "⌘↩ save · Esc cancel"
	pickKeyLine   = "↑ ↓ pick · ↩ take the card · Esc cancel"
)

func (a *app) spotOf(ws string, b, at Board, on Card) waitSpot {
	step, _ := stepOf(at, on.Step)
	s := waitSpot{
		Card: on.ID, No: on.Number, State: on.State, Off: !at.Live, Draft: on.Draft, Back: on.LimitBack,
		Step: longStep(at, on.Step), Role: roleTitle(at, step),
		Landing: on.Landing != nil && on.Landing.Asked,
	}
	if !onBoard(b, on) {
		s.On = at.Title
	}
	if a.watches() {
		s.Off, s.Asks = false, leadWaitsFor+a.whom()
	} else if _, err := a.engineState(ws, at.ID); err != nil {
		if other, ok := errors.AsType[engineElsewhere](err); ok {
			s.Mac = other.mac
		}
	}
	if _, asks := a.expertAsks(ws, on); asks {
		s.State = stateAsksYou
	}
	waits := on.holding(at)
	if on.State == stateParts {
		switch parts := a.partsNow(ws, at, on); {
		case parts.Asks != nil:
			s.State = stateAsksYou
		case parts.Bad != nil:
			s.State = stateBlocked
		case parts.Calm:
			s.State, waits = stateWaitsForCard, parts.Waits
		}
	}
	for _, w := range waits {
		if !slices.Contains(s.After, w.No) {
			s.After = append(s.After, w.No)
		}
	}
	return s
}

func (a *app) waitSpots(ws string, b Board, waits []CardWait) []waitSpot {
	var out []waitSpot
	for _, w := range waits {
		on, ok := a.store.card(ws, w.Card)
		if !ok || slices.ContainsFunc(out, func(s waitSpot) bool { return s.Card == w.Card }) {
			continue
		}
		at, _ := a.store.board(ws, on.Board)
		out = append(out, a.spotOf(ws, b, at, on))
	}
	return spotOrder(out)
}

func (a *app) turnWords(ws string, c Card) string {
	runs := a.store.pastRuns(ws, c.ID)
	i := slices.IndexFunc(runs, pastRun.turnOpen)
	if i < 0 {
		return fmt.Sprintf(goesOnAfter, "the agent")
	}
	return fmt.Sprintf(goesOnAfter, a.whoName(ws, runs[i].Agent))
}

func (a *app) waitTileOf(ws string, b Board, c Card) string {
	held := c.holding(b)
	switch {
	case c.waitsOut > 0:
		return waitTile(make([]waitSpot, len(held)+c.waitsOut), approved(b, c), 0, true)
	case a.watches() && len(held) == 0:
		return cmp.Or(capital(c.Waits), leadWaitsCard+anotherCard)
	}
	return cmp.Or(waitTile(a.waitSpots(ws, b, held), approved(b, c), 0, false), a.turnWords(ws, c))
}

func isWaitForm(kind string) bool { return kind == formWait || kind == formWaits }

func (a *app) spotRow(ws string, s waitSpot, mac bool) sdui.Item {
	on, _ := a.store.card(ws, s.Card)
	text, icon, tone := s.at(false), iconWork, toneAccent
	switch {
	case s.State == stateDone:
		text, icon, tone = "done", "checkmark", ""
	case s.loud() == spotNeedsYou:
		act, sign := a.needAction(ws, on)
		if act == labelApprove {
			act = labelApproveShort
		}
		text, icon, tone = joinRow(spotNeedsYou, act), sign, toneWarning
		if a.watches() {
			text, icon, tone = s.Asks, "clock", ""
		}
	case s.loud() != "":
		icon, tone = "exclamationmark.triangle", toneDanger
	case s.Off || s.Draft:
		icon, tone = "stop.circle", ""
	case s.State == stateWaitsForCard || s.State == stateWaitsForLimit:
		icon, tone = "clock", ""
	case s.State == statePullRequest:
		icon, tone = iconPR, ""
	case s.Landing || s.Mac != "":
	case s.State == stateQueued:
		text, icon, tone = joinRow(s.Step, "queued"), "clock", ""
	default:
		text = joinRow(s.Step, "working")
	}
	return a.cardRow(ws, on, joinRow(s.On, text), icon, tone, mac)
}

func (a *app) cardRow(ws string, c Card, text, icon, tone string, mac bool) sdui.Item {
	item := sdui.Item{ID: a.cardTarget(ws, c.ID), Label: cardTitle(c), Caption: text, Icon: icon, Tone: tone}
	if !mac {
		return item
	}
	now := sdui.GridNow{Text: text}
	if tone == toneWarning || tone == toneDanger {
		now.Tone = tone
	}
	item.Grid = &sdui.ItemGrid{Label: item.Label, Wide: true, Apart: true, Now: []sdui.GridNow{now}}
	return item
}

func (a *app) spotList(ws, id string, b Board, waits []CardWait, mac bool) []sdui.Node {
	var nodes []sdui.Node
	var items []sdui.Item
	for _, s := range a.waitSpots(ws, b, waits) {
		items = append(items, a.spotRow(ws, s, mac))
	}
	if len(items) > 0 {
		nodes = append(nodes, sdui.WithPickLocal(sdui.WithAction(sdui.List(id, items, ""), actionOpen)))
	}
	return nodes
}

func outsideNodes(c Card) []sdui.Node {
	switch n := c.waitsOut; n {
	case 0:
		return nil
	case 1:
		return []sdui.Node{sdui.MutedText("1 card on another board")}
	default:
		return []sdui.Node{sdui.MutedText(fmt.Sprintf("%d cards on other boards", n))}
	}
}

func doneWords(list []CardWait, named bool) string {
	switch {
	case len(list) == 1:
		return waitNames(list) + " is done"
	case len(list) == 2 && named:
		return waitNames(list) + " are done"
	case len(list) == 2:
		return "both are done"
	}
	return fmt.Sprintf("all %d are done", len(list))
}

func (a *app) goesOnText(ws string, b Board, c Card, held []CardWait) []string {
	var out []string
	off := 0
	for _, s := range a.waitSpots(ws, b, held) {
		if s.Off && s.loud() == "" {
			on, _ := a.store.card(ws, s.Card)
			at, _ := a.store.board(ws, on.Board)
			out = append(out, fmt.Sprintf("#%d does not move until you switch %s on.", s.No, at.Title))
			off++
		}
	}
	if off == len(held) {
		return out
	}
	done := doneWords(held, approved(b, c))
	switch {
	case c.State == stateParts:
		started, all := 0, 0
		for _, p := range a.store.partsOf(ws, c.ID) {
			if p.Part.over() {
				continue
			}
			all++
			if !p.Part.Started.IsZero() {
				started++
			}
		}
		if started > 0 {
			return append(out, partsGoOn(started, all, done))
		}
	case c.State != stateWaitsForCard:
		return append(out, "This step goes on. Its next start waits until "+done+".")
	case approved(b, c) && endsOf(b, c) == endsPR:
		return append(out, a.boardWords(ws, b).in("The pull request opens by itself when ")+done+".")
	case approved(b, c):
		return append(out, "Lands by itself when "+done+".")
	}
	return append(out, "Goes on by itself when "+done+".")
}

func partsGoOn(started, all int, done string) string {
	head := fmt.Sprintf("%d of %d parts had started and go on.", started, all)
	if started == 1 {
		head = fmt.Sprintf("1 of %d parts had started and goes on.", all)
	}
	switch left := all - started; left {
	case 0:
		return fmt.Sprintf("All %d parts had started and go on. The card goes on when %s.", all, done)
	case 1:
		return head + " The other one starts when " + done + "."
	default:
		return fmt.Sprintf("%s The other %d start when %s.", head, left, done)
	}
}

func (a *app) whyLines(ws string, waits []CardWait) []sdui.Node {
	var out []sdui.Node
	var said []string
	for _, w := range waits {
		if text := a.shortName(ws, w.By) + ": " + w.Why; w.Why != "" && !slices.Contains(said, text) {
			said = append(said, text)
			out = append(out, sdui.MutedText(text))
		}
	}
	return out
}

func (a *app) shownWaits(b Board, c Card) []CardWait {
	held := c.holding(b)
	if len(held) == 0 {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(c.After), func(w CardWait) bool {
		return !holds(b, w, c.Step) || !w.open() && (w.End != waitDone || w.Told != "")
	})
}

func (a *app) cardWaits(ws, id string, b Board, c Card, mac bool) []sdui.Node {
	if closed(c.State) {
		return nil
	}
	held, later := c.holding(b), c.laterWaits(b)
	var out []sdui.Node
	change := a.mayWait(c)
	if n := a.heldBlock(ws, id, b, c, held, mac); len(n) > 0 {
		out = append(out, sdui.WithGap(sdui.VStack(n...), buttonGap))
		change = change && len(held) == 0
	}
	names := stepNames(b, routeOrder(b))
	var steps []string
	for _, step := range routeOrder(b) {
		if slices.ContainsFunc(later, func(w CardWait) bool { return w.Step == step }) {
			steps = append(steps, step)
		}
	}
	for i, step := range steps {
		waits := slices.DeleteFunc(slices.Clone(later), func(w CardWait) bool { return w.Step != step })
		nodes := []sdui.Node{sdui.StrongText(names[step] + " " + leadWaitsFor[:len(leadWaitsFor)-1])}
		nodes = append(nodes, a.spotList(ws, id+"/later/"+step, b, waits, mac)...)
		if len(held) == 0 {
			nodes = append(nodes, sdui.MutedText("Starts by itself when "+doneWords(waits, false)+". The steps before it go on."))
		}
		nodes = append(nodes, a.whyLines(ws, waits)...)
		if change && i == len(steps)-1 {
			nodes = append(nodes, sdui.HStack(changeButton(id, mac)))
		}
		out = append(out, sdui.WithGap(sdui.VStack(nodes...), buttonGap))
	}
	return out
}

func changeButton(id string, mac bool) sdui.Node {
	button := sdui.WithAction(sdui.Button(id+"/wait/change", labelChange, ""), actionWaitOpen)
	if !mac {
		return sdui.WithFill(sdui.WithVariant(button, sdui.VariantSecondary))
	}
	return sdui.WithHint(sdui.WithVariant(button, sdui.VariantGhost), keyWait)
}

func (a *app) heldBlock(ws, id string, b Board, c Card, held []CardWait, mac bool) []sdui.Node {
	if len(held) == 0 && c.waitsOut == 0 {
		if c.State == stateWaitsForCard && !a.watches() {
			return []sdui.Node{sdui.MutedText(a.turnWords(ws, c) + ".")}
		}
		return nil
	}
	var nodes []sdui.Node
	if c.State != stateWaitsForCard && c.State != stateParts {
		nodes = append(nodes, sdui.StrongText(labelWaits))
	}
	nodes = append(append(nodes, a.spotList(ws, id+"/waitsFor", b, a.shownWaits(b, c), mac)...), outsideNodes(c)...)
	if c.State == stateWaitsForApproval || a.asksNow(ws, c) {
		if !a.mayWait(c) {
			return nodes
		}
		return append(nodes, sdui.HStack(changeButton(id, mac)))
	}
	if len(held) > 0 && c.waitsOut == 0 {
		for _, text := range a.goesOnText(ws, b, c, held) {
			nodes = append(nodes, sdui.MutedText(text))
		}
	}
	nodes = append(nodes, a.whyLines(ws, held)...)
	if a.watches() {
		return nodes
	}
	var acts []sdui.Node
	if c.State == stateWaitsForCard || c.State == stateParts {
		acts = append(acts, a.startButton(ws, id, b, c, held))
	}
	if r, ok := a.finalYes(ws, c); ok {
		text := fmt.Sprintf("%s approved the merge at %s", upperFirst(a.shortName(ws, r.Verdict.By)), whenText(r.Verdict.At, a.now()))
		if r.Fallback != nil {
			text += ": " + strings.Replace(a.noAnswer(), "do not", "did not", 1) + " for " + waitText(r.Fallback.After)
		}
		nodes = append(nodes, sdui.MutedText(text+"."))
		acts = append(acts, takeBackButton(id))
	}
	if a.mayWait(c) {
		acts = append(acts, changeButton(id, mac))
	}
	if len(acts) == 0 {
		return nodes
	}
	if !mac {
		for i := range acts {
			acts[i] = sdui.WithFill(acts[i])
		}
	}
	return append(nodes, sdui.WithGap(sdui.HStack(acts...), buttonGap))
}

func (a *app) startButton(ws, id string, b Board, c Card, held []CardWait) sdui.Node {
	start := func(label, icon string) sdui.Node {
		return sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/wait/start", label, icon), actionStartNow), sdui.VariantSecondary)
	}
	if !approved(b, c) {
		return start(labelStart, "play")
	}
	names := numbersOf(held)
	code := "code of " + orNumbers(held)
	if endsOf(b, c) != endsPR {
		return sdui.WithConfirmMessage(start(labelLand, ""), fmt.Sprintf("Land #%s without %s?", cardNo(c), names),
			fmt.Sprintf("The card lands in %s at once. If its branch holds %s, that code lands too.", landsIn(c, b), code))
	}
	w := a.boardWords(ws, b)
	return sdui.WithConfirmMessage(start("Open "+w.Short+" now", ""), fmt.Sprintf("Open the %s without %s?", w.Short, names),
		fmt.Sprintf("Clubmate pushes %s. If the branch holds %s, %s holds it too.", a.pushText(ws, b, c), code, w.in("the pull request")))
}

func orNumbers(list []CardWait) string {
	text := numbersOf(list)
	if i := strings.LastIndex(text, " and "); i >= 0 {
		return text[:i] + " or " + text[i+len(" and "):]
	}
	return text
}

func (a *app) heldLine(ws string, b Board, c Card, step string) *lineWords {
	held := c.holding(b)
	if c.State != stateWaitsForCard && (c.State != stateParts || len(held) == 0) {
		return nil
	}
	w := lineWords{Icon: "clock"}
	at := time.Time{}
	if log := a.store.log(ws, c.ID); len(log) > 0 && c.State == stateWaitsForCard {
		at = log[len(log)-1].At
	} else if len(held) > 0 {
		at = held[0].At
	}
	if !at.IsZero() {
		w.Detail = "since " + whenText(at, a.now())
	}
	switch {
	case len(held)+c.waitsOut == 0:
		w.Text, w.Detail = joinRow(step, goesOnSoon), ""
		if a.watches() {
			w.Text, w.Detail = joinRow(step, c.Waits), ""
			break
		}
		if done := slices.DeleteFunc(slices.Clone(c.After), func(w CardWait) bool { return w.End != waitDone || w.Told != "" }); len(done) > 0 {
			w.Detail = doneWords(done, true)
		}
	case approved(b, c):
		w.Text = joinRow(titleOfStep(b, c.Step), "approved, "+leadWaitsFor+waitNamesOut(held, c.waitsOut, true))
	default:
		w.Text = joinRow(step, leadWaitsFor+waitNamesOut(held, c.waitsOut, false))
	}
	return &w
}

func waitNamesOut(held []CardWait, out int, both bool) string {
	switch n := len(held) + out; {
	case out > 0:
		return hiddenCards(n)
	case n == 2 && !both:
		return hiddenCards(n)
	}
	return waitNames(held)
}

type awaiting struct {
	Card Card
	Wait CardWait
	Now  bool
	Text string
}

func (a *app) awaitedBy(ws string, on Card) []awaiting {
	var out []awaiting
	for _, c := range a.store.cardsAll(ws) {
		w, ok := c.waitOn(on.ID)
		if !ok || !w.open() || closed(c.State) || c.Part != nil && partClosed(c) {
			continue
		}
		b, _ := a.store.board(ws, c.Board)
		step := longStep(b, w.Step)
		one := awaiting{Card: c, Wait: w, Text: "will wait at " + step}
		if holds(b, w, c.Step) {
			one.Now, one.Text = a.waitsForCard(ws, b, c), joinRow(titleOfStep(b, c.Step), "its next start waits")
		}
		if one.Now {
			one.Text = joinRow(titleOfStep(b, c.Step), "waits since "+whenText(w.At, a.now()))
		}
		if live, _ := a.store.board(ws, liveBoard(c.Board)); !onBoard(live, on) {
			one.Text = joinRow(live.Title, one.Text)
		}
		out = append(out, one)
	}
	slices.SortStableFunc(out, func(x, y awaiting) int {
		if x.Now != y.Now {
			if x.Now {
				return -1
			}
			return 1
		}
		return x.Wait.At.Compare(y.Wait.At)
	})
	return out
}

func (a *app) awaitedNode(ws, id string, c Card, whole, mac bool) (sdui.Node, bool) {
	if closed(c.State) {
		return sdui.Node{}, false
	}
	list := a.awaitedBy(ws, c)
	if len(list)+c.awaitedOut == 0 {
		return sdui.Node{}, false
	}
	nodes := []sdui.Node{sdui.StrongText(headWaiting)}
	items := make([]sdui.Item, 0, len(list))
	for _, w := range list {
		items = append(items, a.cardRow(ws, w.Card, w.Text, "clock", "", mac))
	}
	if len(items) > 0 {
		nodes = append(nodes, moreCards(id+"/awaited", items, c.ID, allWaiters, whole, mac))
	}
	switch n := c.awaitedOut; {
	case n == 1:
		nodes = append(nodes, sdui.MutedText("1 card on another board waits for this card"))
	case n > 1:
		nodes = append(nodes, sdui.MutedText(fmt.Sprintf("%d cards on other boards wait for this card", n)))
	}
	return section(nodes...), true
}

func moreCards(id string, items []sdui.Item, card, what string, whole, mac bool) sdui.Node {
	if more := len(items) - maxWaitRows; more > 0 && !whole {
		page := cardPage(card + "?" + url.Values{queryAll: {what}}.Encode())
		row := sdui.Item{ID: page, Label: "Show " + countNoun(more, "more card"), Icon: "chevron.down"}
		if mac {
			row.Grid = &sdui.ItemGrid{Label: row.Label, Wide: true, Apart: true}
		}
		items = append(slices.Clone(items[:maxWaitRows]), row)
	}
	return sdui.WithPickLocal(sdui.WithAction(sdui.List(id, items, ""), actionOpen))
}

func awaitedWords(list []awaiting) string {
	waits := make([]CardWait, 0, len(list))
	for _, w := range list {
		waits = append(waits, CardWait{No: w.Card.Number})
	}
	slices.SortFunc(waits, func(x, y CardWait) int { return cmp.Compare(x.No, y.No) })
	waits = slices.Compact(waits)
	switch len(waits) {
	case 0:
		return ""
	case 1:
		return waitNames(waits) + " waits for this card."
	}
	return waitNames(waits) + " wait for this card."
}

func onceDone(b Board, c Card) string {
	held := c.holding(b)
	switch {
	case c.waitsOut > 0:
		return " once " + hiddenCards(len(held)+c.waitsOut) + " " + oneOrMany(len(held)+c.waitsOut, "is", "are") + " done"
	case len(held) == 0:
		return ""
	}
	return " once " + doneWords(held, true)
}

func (a *app) lostWaits(b Board, c Card) []string {
	lost := c.lostWaits(b)
	out := make([]string, 0, len(lost))
	for _, w := range lost {
		what := "was closed as Won't do"
		if w.End == waitGone {
			what = "was deleted"
		}
		out = append(out, fmt.Sprintf("#%d %s at %s. This card was to land after it.", w.No, what, whenText(w.EndAt, a.now())))
	}
	return out
}

func (a *app) heldNote(b Board, c Card) string {
	held := c.holding(b)
	switch {
	case approved(b, c):
		return "approved"
	case len(held)+c.waitsOut == 0:
		return goesOnSoon
	}
	return leadWaitsFor + waitNamesOut(held, c.waitsOut, true)
}

func (a *app) blockedGroup(ws string, b Board, c Card) string {
	if a.waitsForCard(ws, b, c) {
		return groupWaiting
	}
	return groupStuck
}

func (a *app) blockedColumn(ws string, b Board, in []Card) ([]sdui.BoardGroup, []Card) {
	var broken, waiting []Card
	for _, c := range in {
		if a.blockedGroup(ws, b, c) == groupStuck {
			broken = append(broken, c)
		} else {
			waiting = append(waiting, c)
		}
	}
	if len(broken) == 0 {
		return nil, waiting
	}
	groups := []sdui.BoardGroup{{ID: groupStuck, Title: wordStuck, Count: len(broken)}}
	if len(waiting) > 0 {
		groups = append(groups, sdui.BoardGroup{ID: groupWaiting, Title: "Waiting for a card", Count: len(waiting)})
	}
	return groups, append(broken, waiting...)
}

func (a *app) waitLinks(ws string, cards map[string]bool) (linked []Card, ended bool) {
	if len(cards) == 0 {
		return nil, false
	}
	ids := map[string]bool{}
	for _, c := range a.store.cardsAll(ws) {
		for _, w := range c.openWaits() {
			switch {
			case cards[w.Card]:
				ids[c.ID] = true
				on, ok := a.store.card(ws, w.Card)
				ended = ended || endOf(on, ok) != ""
			case cards[c.ID]:
				ids[w.Card] = true
			}
		}
	}
	for id := range ids {
		if c, ok := a.store.card(ws, id); ok && !cards[id] {
			linked = append(linked, c)
		}
	}
	return linked, ended
}

func (a *app) yesGoneNode(ws string, b Board, g YesGone, at time.Time) sdui.Node {
	approval := "The approval"
	if !g.Yes.IsZero() {
		approval = a.yesOwner("Your approval", "The approval") + " at " + whenText(g.Yes, a.now())
	}
	nodes := []sdui.Node{
		sdui.Markdown(fmt.Sprintf("**Sent back from %s to %s** · %s", titleOfStep(b, g.From), longStep(b, g.To), whenText(at, a.now()))),
		sdui.Text(g.Why),
		sdui.MutedText(fmt.Sprintf("%s was for landing after #%d, so it no longer counts.", approval, g.No)),
	}
	if route := mainRoute(b); slices.Contains(route, g.To) && slices.Contains(route, g.From) {
		from, to := slices.Index(route, g.To)+1, slices.Index(route, g.From)
		steps := make([]string, 0, len(route))
		for i := from; i < to; i++ {
			steps = append(steps, shortLabel(b, route[i]))
		}
		s, _ := stepOf(b, g.From)
		decides := a.deciderName(ws, b, s) + " decides"
		if decides == plainYou+" decides" {
			decides = plainYou + " decide"
		}
		steps = append(steps, decides+" at "+titleOfStep(b, g.From))
		nodes = append(nodes, sdui.MutedText("Next: "+strings.Join(steps, " → ")+"."))
	}
	return section(nodes...)
}

func (a *app) changedNode(c Card, step string) (sdui.Node, bool) {
	g := c.YesGone
	if g == nil || g.From != step {
		return sdui.Node{}, false
	}
	return section(sdui.Markdown("**"+a.sinceYes(*g)+"**"+keySeparator+whenText(g.At, a.now())), sdui.Text(g.Why)), true
}

func (a *app) yesOwner(you, other string) string {
	if a.forOther() {
		return other
	}
	return you
}

func longStep(b Board, step string) string {
	return cmp.Or(stepNames(b, routeOrder(b))[step], titleOfStep(b, step))
}

func (a *app) sinceYes(g YesGone) string {
	if g.Yes.IsZero() {
		return "What changed since the approval"
	}
	return "What changed since " + a.yesOwner("your approval", "the approval") + " at " + whenText(g.Yes, a.now())
}

func (a *app) waitLines(ws string, b Board, c Card, lines []agentsapi.DecisionLine) []agentsapi.DecisionLine {
	var out []agentsapi.DecisionLine
	for _, text := range a.lostWaits(b, c) {
		out = append(out, agentsapi.DecisionLine{Text: text, Tone: toneWarning})
	}
	out = append(out, lines...)
	if text := awaitedWords(a.awaitedBy(ws, c)); text != "" {
		out = append(out, agentsapi.DecisionLine{Text: text})
	}
	return out
}

func (a *app) gateWaits(ws, id string, b Board, c Card, mac bool) (sdui.Node, bool) {
	held := c.holding(b)
	if len(held)+c.waitsOut == 0 {
		return sdui.Node{}, false
	}
	heading := sdui.StrongText(labelWaits)
	if !mac {
		heading = sdui.MutedText(labelWaits)
	}
	nodes := append([]sdui.Node{heading}, a.spotList(ws, id+"/waitsFor", b, held, mac)...)
	return section(append(nodes, outsideNodes(c)...)...), true
}

func (a *app) decisionWaits(ws string, b Board, c Card) []agentsapi.DecisionCard {
	var out []agentsapi.DecisionCard
	for _, s := range a.waitSpots(ws, b, c.holding(b)) {
		row := a.spotRow(ws, s, false)
		out = append(out, agentsapi.DecisionCard{Card: s.Card, Title: row.Label, Text: row.Caption, Icon: row.Icon})
	}
	return out
}
