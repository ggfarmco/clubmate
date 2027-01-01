package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	// chatBytes keeps the last rows of a chat under a frame (sdui.MaxFrame) with room for the header, the composer and the cards.
	chatBytes    = 160 << 10
	nodeBytes    = 200
	noteNode     = "/note/"
	resultNode   = "/" + resultPrefix
	heldNodePart = "/held/"
	rowNode      = "/row/"

	// resultPageID stands before each id of the result page, which shows cards that the transcript under it has too.
	resultPageID = "page:"

	stateTranscript = "transcript_"
	stateMore       = "more_"
	stateResult     = "result_"
)

// chatLog reads a transcript as rows. A row is a piece that never splits: a message, or a run of tool cards with all it says.
type chatLog struct {
	sc      screen
	shown   []*entry
	shas    map[int]string
	notes   map[int]string
	rows    []windowRow
	results map[int]resultPart
	quiet   chatQuiet
}

func logOf(sc screen) chatLog {
	l := chatLog{sc: sc, shown: gateUnderCalls(openItemsLast(sc.View.Entries)), notes: sc.Notes, shas: map[int]string{}, results: resultParts(sc)}
	if l.notes == nil {
		l.notes = turnNotes(sc.View)
	}
	var reports []*entry
	for _, t := range sc.View.Turns {
		if t.report != nil {
			reports = append(reports, t.report)
		}
		l.shas[t.Turn] = t.CheckpointSha
	}
	if len(reports) > 0 {
		shown := make([]*entry, 0, len(l.shown)+len(reports))
		for _, en := range l.shown {
			for len(reports) > 0 && reports[0].Turn < en.Turn {
				shown, reports = append(shown, reports[0]), reports[1:]
			}
			shown = append(shown, en)
		}
		l.shown = append(shown, reports...)
	}
	l.rows = windowRows(sc, l.shown, l.notes)
	l.quiet = quietOf(sc, l.shown, l.notes, l.results)
	return l
}

func (l chatLog) sid() string { return l.sc.View.Session.ID }

// at draws the entry i and all that stands under it, in order.
func (l chatLog) at(i int) (nodes []sdui.Node, cost int) {
	sc, sid, en := l.sc, l.sid(), l.shown[i]
	add := func(more ...sdui.Node) {
		for _, n := range more {
			cost += nodeCost(n)
		}
		nodes = append(nodes, more...)
	}
	if b := entryNode(sc, en, l.shas[en.Turn]); b.shown && !pending(sc, en) && !foldsIntoPlan(l.shown, i) {
		node := l.quiet.mark(sc, en, thoughtDuration(b.node, l.shown, i))
		// The Mac quotes the message itself. Authorize the same row
		// in the live tail and when fetched by id from older history.
		if sc.Asides.ask && node.Type == "message" && en.Kind == entryAgent {
			node = onEvent(node, sdui.OnMenu, sdui.Event(actAsideQuote))
		}
		nodes, cost = append(nodes, node), b.cost
		add(heldNodes(sc, en)...)
	}
	if aboveOpenItems(l.shown, i) {
		add(l.results[en.Turn].body...)
	}
	if lastOfTurn(l.shown, i) {
		add(l.results[en.Turn].last...)
		if note := l.notes[en.Turn]; note != "" {
			add(l.quiet.note(sdui.WithID(sdui.MutedText(note), sid+noteNode+strconv.Itoa(en.Turn)), en.Turn))
		}
		if sc.OfferTurn > 0 && en.Turn == sc.OfferTurn {
			add(offerRow(sid, sc.View.Session.Agent))
		}
	}
	return nodes, cost
}

func (l chatLog) count() int {
	if len(l.shown) == 0 {
		return 0
	}
	return max(1, len(l.rows))
}

func (l chatLog) span(k int) (from, to int) {
	to = len(l.shown)
	if k > 0 {
		from = l.rows[k].at
	}
	if k+1 < len(l.rows) {
		to = l.rows[k+1].at
	}
	return from, to
}

func (l chatLog) rowAt(i int) int {
	return max(0, sort.Search(len(l.rows), func(k int) bool { return l.rows[k].at > i })-1)
}

func (l chatLog) row(k int) (nodes []sdui.Node, cost, size int) {
	from, to := l.span(k)
	for i := from; i < to; i++ {
		more, c := l.at(i)
		nodes, cost = append(nodes, more...), cost+c
	}
	nodes = groupToolCards(nodes)
	boundPreviews(l.sid(), nodes)
	if k == 0 && l.sc.View.Session.isAside() {
		nodes = slices.Insert(nodes, 0, forkedBlock(l.sc.View.Session))
	}
	for j, n := range nodes {
		if n.ID == "" {
			nodes[j].ID = l.sid() + rowNode + entryKey(l.shown[from]) + "/" + strconv.Itoa(j)
		}
		size += nodeSize(n)
	}
	return nodes, cost, size
}

func boundPreviews(sid string, nodes []sdui.Node) {
	// Cached cards also serve other views. Only shorten the copy for this row.
	for i, n := range nodes {
		body, ok := n.Props["body"].(sdui.ToolBody)
		if !ok || n.Type != "toolCard" {
			continue
		}
		limit := chatBytes / len(nodes)
		if len(body.Text)*6 <= limit {
			continue
		}
		text := body.Text
		for len(text) > 0 {
			raw, _ := json.Marshal(text)
			if len(raw) <= limit {
				break
			}
			end := len(text) * limit / len(raw)
			for end > 0 && !utf8.RuneStart(text[end]) {
				end--
			}
			text = text[:end]
		}
		if len(text) == len(body.Text) {
			continue
		}
		body.Text = text
		props := maps.Clone(n.Props)
		props["body"] = body
		if props["truncated"] != true {
			acts, _ := props["actions"].([]sdui.CardAction)
			props["actions"] = append(slices.Clone(acts), showAllOutput(strings.TrimPrefix(n.ID, sid+"/tool/")))
			props["truncated"] = true
		}
		nodes[i].Props = props
	}
}

// nodeSize is near the length of the JSON of a node: the texts make nearly all of a long one.
func nodeSize(n sdui.Node) int {
	size := nodeBytes * nodeCost(n)
	for _, v := range n.Props {
		switch v := v.(type) {
		case string:
			size += len(v)
		case *sdui.ToolBody:
			size += len(v.Text)
		case sdui.ToolBody:
			size += len(v.Text)
		}
	}
	for _, c := range n.Children {
		size += nodeSize(c)
	}
	return size
}

// tail draws the last rows, at least one. first is the first row in it.
func (l chatLog) tail() (nodes []sdui.Node, first int) {
	budget, room := nodeBudget, chatBytes
	var parts [][]sdui.Node
	k := l.count()
	if k == 0 && l.sc.View.Session.isAside() {
		// Before the first message there is no row to carry the quote.
		return []sdui.Node{forkedBlock(l.sc.View.Session)}, 0
	}
	for k > 0 && len(parts) < transcriptRows {
		part, cost, size := l.row(k - 1)
		if len(parts) > 0 && (cost > budget || size > room) {
			break
		}
		budget, room, k = budget-cost, room-size, k-1
		parts = append(parts, part)
	}
	slices.Reverse(parts)
	return slices.Concat(parts...), k
}

// above is the id of the node over the row k.
func (l chatLog) above(k int) string {
	for k--; k >= 0; k-- {
		if nodes, _, _ := l.row(k); len(nodes) > 0 {
			return nodes[len(nodes)-1].ID
		}
	}
	return ""
}

// namedByEntry says that the id of the only node of an entry comes from the entry, so nothing has to be drawn to know it.
func namedByEntry(en *entry) bool {
	switch en.Kind {
	case entryUser, entryAgent, entryThought, entryPlan, entryPermission, entryElicitation:
		return true
	case entryTool:
		return len(en.HeldCalls) == 0 && !blockShown(en)
	}
	return false
}

func (l chatLog) find(id string) (k, j int, ok bool) {
	in := func(i int) bool {
		k = l.rowAt(i)
		nodes, _, _ := l.row(k)
		j = slices.IndexFunc(nodes, func(n sdui.Node) bool { return n.ID == id })
		return j >= 0
	}
	sid := l.sid()
	for _, part := range []string{noteNode, resultNode} {
		if rest, found := strings.CutPrefix(id, sid+part); found {
			turn, err := strconv.Atoi(rest)
			for i := len(l.shown) - 1; err == nil && i >= 0; i-- {
				if l.shown[i].Turn == turn && in(i) {
					return k, j, true
				}
			}
			return 0, 0, false
		}
	}
	for i, en := range l.shown {
		if entryNodeID(sid, en) == id && in(i) {
			return k, j, true
		}
	}
	for i, en := range l.shown {
		if !namedByEntry(en) && in(i) {
			return k, j, true
		}
	}
	return 0, 0, l.count() > 0 && in(0)
}

func (l chatLog) page(ask sdui.RowsAsk) pluginsdk.Rows {
	if len(ask.IDs) > 0 {
		return pluginsdk.Rows{Rows: withAllEvents(l.pick(ask.IDs))}
	}
	anchor, step := ask.After, 1
	if ask.Before != "" {
		anchor, step = ask.Before, -1
	}
	k, j, ok := l.find(anchor)
	if !ok {
		return pluginsdk.Rows{}
	}
	var nodes []sdui.Node
	size := 0
	for ; k >= 0 && k < l.count(); k += step {
		part, _, _ := l.row(k)
		if j >= 0 {
			if step < 0 {
				part = part[:j]
			} else {
				part = part[j+1:]
			}
			j = -1
		}
		if len(part) == 0 {
			continue
		}
		if len(nodes) > 0 && len(nodes)+len(part) > ask.Count {
			break
		}
		part = withAllEvents(part)
		raw, _ := json.Marshal(part)
		if len(nodes) > 0 && size+len(raw) > chatBytes {
			break
		}
		size += len(raw)
		if step < 0 {
			nodes = append(part, nodes...)
		} else {
			nodes = append(nodes, part...)
		}
	}
	return pluginsdk.Rows{Rows: nodes, Start: k < 0, End: k >= l.count()}
}

func (l chatLog) pick(ids []string) []sdui.Node {
	var out []sdui.Node
	drawn := map[int][]sdui.Node{}
	for _, id := range ids {
		k, j, ok := l.find(id)
		if !ok {
			continue
		}
		if drawn[k] == nil {
			drawn[k], _, _ = l.row(k)
		}
		out = append(out, drawn[k][j])
	}
	return out
}

// rowRef is what one open screen last knew of a row. The client may hold rows that the plugin does not draw any more, so the
// plugin names those that changed or went.
type rowRef struct {
	key   string
	stamp uint64
	ids   []string
}

func (l chatLog) refs(last []rowRef) []rowRef {
	words := sumText(sumStart, editorWords(l.sc.Editors)+fmt.Sprint(l.sc.FromTitles, l.sc.Asides.ask))
	results := map[int]uint64{}
	for _, r := range l.sc.Result.ended() {
		main := ""
		if r.Branch != nil {
			main = r.Branch.Main
		}
		results[r.Turn] = sumText(sumStart, fmt.Sprint(len(r.Landings), len(r.Files), r.Edited, main, r.Words != nil))
	}
	old := byKey(last)
	out := make([]rowRef, 0, len(l.rows))
	for k, row := range l.rows {
		sum := words
		from, to := l.span(k)
		for i, en := range l.shown[from:to] {
			sum = l.quiet.stamp(sumNumber(sumNumber(sum, uint64(en.seq)), uint64(en.minor)), en)
			if lastOfTurn(l.shown, from+i) {
				sum = sumNumber(sumText(sum, l.notes[en.Turn]+l.quiet.notes[en.Turn]), results[en.Turn])
			}
		}
		ref := rowRef{key: row.key, stamp: sum}
		if was, ok := old.at(k, row.key); ok && was.stamp == ref.stamp {
			ref.ids = was.ids
		} else {
			ref.ids = l.ids(k)
		}
		out = append(out, ref)
	}
	return out
}

const (
	sumStart uint64 = 14695981039346656037
	sumPrime uint64 = 1099511628211
)

func sumText(sum uint64, text string) uint64 {
	for i := range len(text) {
		sum = (sum ^ uint64(text[i])) * sumPrime
	}
	return sum
}

func sumNumber(sum, n uint64) uint64 {
	for ; n > 0; n >>= 8 {
		sum = (sum ^ n&0xff) * sumPrime
	}
	return (sum ^ 0x100) * sumPrime
}

// rowIndex finds a row by its key. Rows seldom move, so it looks at the same place first and makes its map only then.
type rowIndex struct {
	rows []rowRef
	keys map[string]int
}

func byKey(rows []rowRef) *rowIndex { return &rowIndex{rows: rows} }

func (x *rowIndex) at(k int, key string) (rowRef, bool) {
	if k < len(x.rows) && x.rows[k].key == key {
		return x.rows[k], true
	}
	if x.keys == nil {
		x.keys = make(map[string]int, len(x.rows))
		for i, r := range x.rows {
			x.keys[r.key] = i
		}
	}
	i, ok := x.keys[key]
	if !ok {
		return rowRef{}, false
	}
	return x.rows[i], true
}

func (l chatLog) ids(k int) []string {
	from, to := l.span(k)
	var out []string
	for i := from; i < to; i++ {
		en := l.shown[i]
		if !namedByEntry(en) {
			nodes, _, _ := l.row(k)
			out = out[:0]
			for _, n := range nodes {
				out = append(out, n.ID)
			}
			return out
		}
		out = append(out, entryNodeID(l.sid(), en))
		if lastOfTurn(l.shown, i) {
			turn := strconv.Itoa(en.Turn)
			out = append(out, l.sid()+noteNode+turn, l.sid()+resultNode+turn)
		}
	}
	return out
}

// movedRows names the rows over the last ones that changed since the last draw, and those that are gone.
func movedRows(last, now []rowRef, first int) (changed, gone []string) {
	was, is := byKey(last), byKey(now)
	for k, r := range now[:min(first, len(now))] {
		if old, ok := was.at(k, r.key); ok && old.stamp != r.stamp {
			changed = append(changed, r.ids...)
		}
	}
	for k, r := range last {
		if _, ok := is.at(k, r.key); !ok {
			gone = append(gone, r.ids...)
		}
	}
	return changed, gone
}

func showIf(n sdui.Node, expr string) sdui.Node {
	n.ShowIf = sdui.Expr(expr)
	return n
}

func onEvent(n sdui.Node, event string, act sdui.Action) sdui.Node {
	n.On = maps.Clone(n.On)
	if n.On == nil {
		n.On = map[string]sdui.Action{}
	}
	n.On[event] = act
	return n
}

// onTap gives a node an action of the client in place of its event.
func onTap(n sdui.Node, act sdui.Action) sdui.Node {
	n.Props = maps.Clone(n.Props)
	delete(n.Props, "action")
	return onEvent(n, sdui.OnTap, act)
}

func setState(name string, value bool) sdui.Action {
	return sdui.Action{Do: sdui.DoSet, State: name, Value: value}
}

// liveResult is the result of a turn as one row. What is open in it is a state of the client.
func liveResult(sc screen, v resultView, current bool) sdui.Node {
	turn := strconv.Itoa(v.Result.Turn)
	var nodes []sdui.Node
	if current {
		nodes = append([]sdui.Node{resultHead(v, sc.Result.Foldable)}, liveNodes(v)...)
		if n, ok := v.shots(); ok {
			nodes = append(nodes, n)
		}
	} else {
		state := stateResult + turn
		toggle := sdui.Action{Do: sdui.DoToggle, State: state}
		inside := v.opened()
		if n, ok := v.shots(); ok {
			inside = append(inside, n)
		}
		nodes = []sdui.Node{
			showIf(onTap(sdui.WithID(v.line(false), v.id("closed")), toggle), "!"+state),
			showIf(onTap(sdui.WithID(v.line(true), v.id("open")), toggle), state),
			showIf(sdui.WithGap(sdui.VStack(inside...), gapFact), state),
		}
	}
	return sdui.WithID(sdui.WithGap(sdui.VStack(nodes...), gapRow), v.Session+resultNode+turn)
}

func liveNodes(v resultView) []sdui.Node {
	v.More = false
	less := v.nodes()
	if v.Result.Words != nil || len(v.Result.Landings) <= landingsShown {
		return less
	}
	state := stateMore + strconv.Itoa(v.Result.Turn)
	v.More = true
	return []sdui.Node{showIf(sdui.VStack(less...), "!"+state), showIf(sdui.VStack(v.nodes()...), state)}
}

// livePage is the result page over a transcript that starts folded.
func livePage(sc screen) sdui.Node {
	return onEach(resultPage(sc), pageNode)
}

func pageNode(n sdui.Node) sdui.Node {
	if other, ok := n.Props["other"].(sdui.ChoiceOther); ok && other.ID != "" {
		n.Props = maps.Clone(n.Props)
		other.ID = resultPageID + other.ID
		n.Props["other"] = other
	}
	if items, ok := n.Props["returned"].([]sdui.Returned); ok {
		fields := slices.Clone(items)
		for i := range fields {
			if fields[i].Field != "" {
				fields[i].Field = resultPageID + fields[i].Field
			}
		}
		n = sdui.GiveBack(n, fields)
	}
	if n.ID != "" {
		n.ID = resultPageID + n.ID
	}
	return n
}

// onEach changes a node, its children and what an older client draws in its place.
func onEach(n sdui.Node, fn func(sdui.Node) sdui.Node) sdui.Node {
	n = fn(n)
	n.Children = slices.Clone(n.Children)
	for i, c := range n.Children {
		n.Children[i] = onEach(c, fn)
	}
	if n.Fallback != nil {
		older := onEach(*n.Fallback, fn)
		n.Fallback = &older
	}
	return n
}

// state declares what a client keeps open in the results. folded is the turn whose transcript starts folded.
func (l chatLog) state(folded int) map[string]sdui.StateDef {
	out := map[string]sdui.StateDef{openStateName(l.sid()): {Type: "bool", Default: false}}
	for _, r := range l.sc.Result.ended() {
		turn := strconv.Itoa(r.Turn)
		out[stateResult+turn] = sdui.StateDef{Type: "bool", Default: false}
		out[stateMore+turn] = sdui.StateDef{Type: "bool", Default: false}
		out[stateTranscript+turn] = sdui.StateDef{Type: "bool", Default: r.Turn != folded, Scope: "kept"}
	}
	return out
}

// body is what stands between the header and the dock: the transcript and, when a turn ended, the page of its result in its place.
func (l chatLog) body() (nodes []sdui.Node, first int) {
	sc, sid := l.sc, l.sid()
	rows, first := l.tail()
	if sc.Held != nil {
		rows = append(rows, sdui.WithID(heldNode(sid, *sc.Held), sid+heldNodePart+"turn"))
	}
	if n, ok := sendingNode(sc); ok {
		rows = append(rows, n)
	}
	if card, ok := reposCard(sc); ok {
		rows = append(rows, card)
	}
	seen := map[string]bool{}
	rows = slices.DeleteFunc(rows, func(n sdui.Node) bool {
		twice := seen[n.ID]
		seen[n.ID] = true
		return twice
	})
	list := sdui.Transcript(chatList(sid), rows...)
	list.Props = map[string]any{}
	if sc.AskPeople {
		list = sdui.WithAskPerson(list, sid, "")
	}
	if above := l.above(first); above != "" {
		list.Props[sdui.PropAbove] = above
	}
	if sc.Asides.ask {
		list = sdui.WithAsideAction(list, actAsideQuote)
	}
	if line := liveLine(sc, l.shown); line != nil {
		list = sdui.WithWorking(list, *line)
	}
	newest, ok := sc.Result.newest()
	if !ok || !sc.Result.Foldable {
		return []sdui.Node{list}, first
	}
	state := stateTranscript + strconv.Itoa(newest.Turn)
	list.Props["foldShortcut"] = foldShortcut
	list = showIf(onEvent(list, sdui.OnCollapse, setState(state, false)), state)
	page := showIf(onEvent(livePage(sc), sdui.OnExpand, setState(state, true)), "!"+state)
	return []sdui.Node{page, list}, first
}

func chatList(sid string) string { return sid + "/transcript" }

// chatEvents are the presses that a node of the chat sends with no prop that names them.
var chatEvents = map[string]map[string]string{
	"composer":            {sdui.OnSubmit: actSend, sdui.OnTap: actStop, sdui.OnSelect: actMode, sdui.OnChange: actConfig, sdui.OnMenu: actAttachSelection, sdui.OnExpand: actContext},
	"message":             {sdui.OnSelect: actOpenDoc, sdui.OnTap: actOpenLocation},
	"permissionCard":      {sdui.OnTap: actPermission},
	"request.connectRepo": {sdui.OnTap: actConnectAnswer},
	"request.land":        {sdui.OnTap: actLandAnswer},
}

// withEvents names the events of the nodes, and turns a press that only moves the client into an action of the client.
func withEvents(n sdui.Node) sdui.Node { return onEach(n, withOwnEvents) }

func withOwnEvents(n sdui.Node) sdui.Node {
	for event, action := range chatEvents[n.Type] {
		if _, ok := n.On[event]; !ok {
			a := sdui.Event(action)
			if action == actSend {
				a.Offline, a.Title, a.Cant = sdui.OfflineQueue, "Message", "send this message"
			}
			n = onEvent(n, event, a)
		}
	}
	if n.Type == "message" && n.Props["rewind"] != nil {
		n = onEvent(n, sdui.OnMenu, sdui.Event(actRewind))
	}
	turn := resultTurnOf(n.ID)
	switch n.Props["action"] {
	case actBack:
		n = onTap(n, sdui.Action{Do: sdui.DoPop})
	case actResultShow:
		n = onTap(n, setState(stateTranscript+turn, true))
	case actResultHide:
		n = onTap(n, setState(stateTranscript+turn, false))
	case actResultMore:
		n = onTap(n, setState(stateMore+turn, true))
	}
	return n
}

func resultTurnOf(id string) string {
	_, rest, _ := strings.Cut(id, resultNode)
	turn, _, _ := strings.Cut(rest, "/")
	return turn
}

func withAllEvents(nodes []sdui.Node) []sdui.Node {
	out := make([]sdui.Node, len(nodes))
	for i, n := range nodes {
		out[i] = withEvents(n)
	}
	return out
}
