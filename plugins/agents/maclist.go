package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	landWord      = "Land"
	askingWord    = "Waits for you"
	pastTitle     = "Earlier runs"
	workingCount  = "%d working"
	workingWord   = "working"
	failedCount   = "%d failed"
	childWord     = "child session"
	awaitingCount = "awaiting %d %s"
	cardStepWord  = "session"
	runningWord   = "running"
)

var (
	macTitles = map[macGroup]string{
		macMine:    "My sessions",
		macClosed:  closedTitle,
		macCards:   "Board cards",
		macRuns:    "Other runs",
		macLanding: "Landing",
		macService: "Service",
		macOlder:   olderTitle,
		macBack:    "Background",
	}
	macIcons = map[macGroup]string{
		macCards:   boardIcon,
		macRuns:    graphIcon,
		macLanding: "arrow.triangle.merge",
		macService: serviceIcon,
		macOlder:   "archivebox",
	}
	sourceWords = map[string]string{jobCron: "Cron", jobTrigger: "Trigger", jobGraph: "Graph", jobMemory: "Memory"}
)

// macDraw draws one reply: the base of the list or one part.
type macDraw struct {
	index     *listIndex
	pick      listPick
	list      []sessionRow
	rows      map[string]sessionRow
	kids      map[string][]sessionRow
	runs      map[string][]sessionRow
	landers   map[string]string
	collapsed map[string]bool
	now       time.Time
	plus      sidebarPlus
}

// newMacDraw takes the rows of the pick, in the order of the list.
func newMacDraw(x *listIndex, p listPick, rows []sessionRow, asks map[string]bool, plus sidebarPlus) macDraw {
	d := macDraw{index: x, pick: p, list: rows, rows: make(map[string]sessionRow, len(rows)), kids: map[string][]sessionRow{}, runs: map[string][]sessionRow{}, landers: map[string]string{}, collapsed: map[string]bool{}, plus: plus}
	for _, row := range rows {
		id, run := row.Rec.ID, runID(*row.Rec)
		d.rows[id] = row
		// All rows are drawn open, then folds() sets how they start.
		d.collapsed[expandPrefix+id], d.collapsed[asidesKey+id] = false, false
		if row.GateAsk != nil {
			d.landers[row.GateAsk.Run] = id
		}
		parent, shown := x.tree.up[id]
		if run != "" {
			d.collapsed[expandPrefix+runPrefix+run] = false
			if shown && !asks[id] {
				d.runs[run] = append(d.runs[run], row)
			}
		}
		if shown && parent != "" && !p.lifted[id] {
			d.kids[parent] = append(d.kids[parent], row)
		}
	}
	return d
}

// sharedNames are the names that more than one row of the list has.
func (x *listIndex) sharedNames() map[string]bool {
	shared, names := map[string]bool{}, map[string]bool{}
	add := func(name string) { shared[name], names[name] = names[name], true }
	for _, rec := range x.tree.kids[""] {
		if u := x.mac.byRoot[rec.ID]; (u == nil || u.Group != macRuns) && !rec.closed() {
			add(cmp.Or(rec.Title, newSessionText))
		}
	}
	for _, s := range x.mac.sources {
		add(s.Name)
	}
	return shared
}

func treeRoots(rows []sessionRow, order map[string]string, label func(worktree, branch string) string) []sdui.TreeRoot {
	at := map[string]int{}
	var out []sdui.TreeRoot
	for _, row := range rows {
		rec := row.Rec
		if rec.closed() || rec.restricted() || rec.Worktree == "" || boardGroup(rec) != "" && !rec.isAside() {
			continue
		}
		i, ok := at[rec.Worktree]
		if !ok {
			i = len(out)
			at[rec.Worktree] = i
			out = append(out, sdui.TreeRoot{Path: rec.Worktree, Name: label(rec.Worktree, row.Branch)})
		}
		if rec.isAside() {
			out[i].Asides = append(out[i].Asides, rec.ID)
		}
	}
	slices.SortStableFunc(out, func(x, y sdui.TreeRoot) int { return strings.Compare(order[x.Path], order[y.Path]) })
	return out
}

func (d macDraw) nested(row sessionRow) sdui.TreeItem {
	return nestedItem(row, d.kids, d.collapsed, d.now, map[string]bool{})
}

func (d macDraw) run(rows []sessionRow) sdui.TreeItem {
	return runItems(rows, "", d.kids, d.collapsed, d.now, map[string]bool{})[0]
}

func (d macDraw) place(row sessionRow, name string) string {
	if row.Rec.Worktree == "" || row.Rec.Worktree == d.index.home && !d.index.shared[name] {
		return ""
	}
	return d.plus.label(row.Rec.Worktree, row.Branch)
}

func (d macDraw) children(row sessionRow) int {
	n := 0
	for _, kid := range d.index.tree.kids[row.Rec.ID] {
		n += boolInt(!kid.isAside() && !d.pick.lifted[kid.ID])
	}
	return n
}

func (d macDraw) twoLines(row sessionRow, item sdui.TreeItem) sdui.TreeItem {
	words := tickingRowWords(row, d.now)
	display := displayStatus(*row.Rec, row.Children)
	short, childState := macStateWords[display]
	childState = childState && words.Word == "" && words.Line == ""
	if childState {
		item.Detail = short
	}
	state := cmp.Or(words.Line, item.Detail)
	switch {
	case row.Group == groupPaused:
		state = d.paused(row)
	case len(row.Rec.repoEntries()) > 0:
		state = item.Detail
	}
	total := ""
	if n := d.children(row); n > 0 {
		total = counted(n, childWord)
		// The state of the children names their count itself, so the row does not say it again.
		if childState && state == short {
			item.Help = strings.Join(nonEmpty(item.Help, total), "\n")
			total = ""
			if display == childrenRunning {
				state = fmt.Sprintf(awaitingCount, n, plural(n, "child", "children"))
			}
		}
	}
	parts := []string{upperFirst(state), total, d.place(row, item.Label)}
	if words := row.Rec.EndWords.Text; words != "" && state == words {
		parts = []string{doneWord, total, words}
	}
	// The line of a doc names the doc, which is not Clubmate's word: that row stays one line.
	if words.Word != docWord {
		item.Keep = strings.Join(nonEmpty(parts[:2]...), " · ")
	}
	item.Second = strings.Join(nonEmpty(parts...), " · ")
	item.Detail, item.DetailFaint = "", false
	return item
}

// paused names the reset, or says that the paused job of the session holds it.
func (d macDraw) paused(row sessionRow) string {
	if row.InCron {
		return limitPausedWord
	}
	return fmt.Sprintf(pausedTitle, limitClock(time.Unix(row.Until, 0), d.now))
}

func (d macDraw) oneLine(row sessionRow, u *macUnit) sdui.TreeItem {
	item := d.nested(row)
	item.Label, item.Badges = u.Label, nil
	item.Help = strings.Join(nonEmpty(cmp.Or(u.Root.Title, newSessionText), closedBranch(row), closedHelp(u.Root.CreatedAt, u.Root.UpdatedAt, d.now), row.AgentWords), "\n")
	if item.Waits == nil {
		item.Detail, item.DetailTone, item.DetailFaint = cmp.Or(u.Time, d.day(u.At)), "", false
	}
	return item
}

func (d macDraw) day(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	if at = at.Local(); sameDay(at, d.now.Local()) {
		return at.Format(clockForm)
	}
	return at.Format(closedDay)
}

// needs has the rows of the group, and by row id the words of each request for its card on the phone.
func (d macDraw) needs(inbox []inboxEntry) ([]sdui.TreeItem, map[string]needCard) {
	var items []sdui.TreeItem
	cards := map[string]needCard{}
	var names, places []string
	add := func(item sdui.TreeItem, place string) {
		item.DetailTone = toneWarning
		// The question is amber already.
		item.Edge, item.Unread = "", false
		items, names, places = append(items, item), append(names, item.Label), append(places, place)
	}
	for _, entry := range inbox {
		switch {
		case entry.Open:
		case entry.Gate:
			item := gateInboxItem(entry)
			cards[item.ID] = entry.Need.inList("", entry.Words)
			add(item, "")
		case entry.Card:
			item := cardInboxItem(entry, d.now)
			if row, ok := d.rows[item.ID]; ok {
				talk := d.nested(row)
				talk.Label, talk.Second, talk.Detail = item.Label, item.Second, ""
				item = talk
			}
			cards[item.ID] = entry.Need.inList("", entry.Words)
			add(item, "")
		default:
			for _, ask := range entry.Asks {
				if item, row, who, ok := d.asker(ask); ok {
					cards[item.ID] = ask.Need.inList(who, ask.Words)
					add(item, d.plus.label(row.Rec.Worktree, row.Branch))
				}
			}
		}
	}
	shared := sharedNames(names)
	for i := range items {
		if shared[names[i]] && places[i] != "." {
			items[i].Detail, items[i].DetailFaint = places[i], true
		}
	}
	return items, cards
}

// inList is the card in the list of the sessions: a row there says that it opens, so there is no action word.
func (c *needCard) inList(who, words string) needCard {
	var out needCard
	if c != nil {
		out = *c
	}
	out.Question, out.Who, out.Word = cmp.Or(out.Question, words, askingWord), cmp.Or(who, out.Who), ""
	return out
}

func (d macDraw) asker(ask inboxAsk) (item sdui.TreeItem, of sessionRow, who string, ok bool) {
	words := cmp.Or(ask.Words, askingWord)
	if run, ok := strings.CutPrefix(ask.ID, runPrefix); ok {
		item, row := sdui.TreeItem{ID: ask.ID, Label: ask.Label, Open: openRun}, sessionRow{Rec: &record{}}
		if rows := d.runs[run]; len(rows) > 0 {
			item, row = d.run(rows), rows[0]
		}
		who = sourceWords[jobGraph]
		item.Detail, item.Waits = "", nil
		if host, ok := d.rows[d.landers[run]]; ok {
			item.Label = cmp.Or(host.Rec.Title, newSessionText)
			who, row = fmt.Sprintf(reviewRoundLabel, max(host.Landing.Round, 1)), host
		}
		item.Second = who + " · " + words
		return item, row, who, true
	}
	row, ok := d.rows[ask.ID]
	if !ok {
		return sdui.TreeItem{}, row, "", false
	}
	item = d.nested(row)
	item.Detail, item.Waits = "", nil
	kind := ""
	if u := d.index.mac.byRoot[ask.ID]; u != nil && u.Group == macRuns {
		kind = sourceWords[sourceOf(u.Mark, "", ask.ID, nil).Kind]
	}
	if row.Nest != nil {
		kind = row.Nest.Round.Label
		if host, ok := d.rows[row.Nest.Lander]; ok {
			item.Label = cmp.Or(host.Rec.Title, newSessionText)
		}
	}
	item.Second = strings.Join(nonEmpty(kind, words), " · ")
	return item, row, kind, true
}

func (d macDraw) needsGroup(needs []sdui.TreeItem) []sdui.TreeItem {
	count := len(needs)
	if !d.pick.part.base() {
		needs = slices.DeleteFunc(slices.Clone(needs), func(item sdui.TreeItem) bool { return item.ID != d.pick.needs })
	}
	if len(needs) == 0 {
		return nil
	}
	group := groupItem(inboxNeedsKey, inboxNeedsWord, "", needs, true)
	group.Count, group.Detail, group.DetailTone, group.Help = count, thousands(count), toneWarning, inboxNeedsHelp
	return []sdui.TreeItem{group}
}

func (d macDraw) lists(needs []sdui.TreeItem) []sdui.TreeItem {
	lists := slices.Insert(d.index.mac.listsOf(d.pick), 2, macList{Key: macBack})
	var landing []sdui.TreeItem
	if d.pick.part.base() {
		landing = d.landing(needs)
		lists = append(lists, macList{Key: macLanding, Count: len(landing)})
	}
	waiting := d.waiting()
	// From the last to the first: a group comes after the lists that stand in it.
	inside := map[macGroup][]sdui.TreeItem{}
	for _, l := range slices.Backward(lists) {
		children := landing
		if l.Key != macLanding {
			children = d.listRows(l)
		}
		item, ok := d.listItem(l, children, inside[l.Key])
		if !ok {
			continue
		}
		item = withWaits(item, waiting[l.Key], d.kids)
		if l.Key == macBack {
			item.Detail, item.DetailTone = backWords(failedIn(lists), item.Children)
		}
		in := macInside[l.Key]
		inside[in] = slices.Insert(inside[in], 0, item)
	}
	return inside[""]
}

// listItem draws one group with its own rows, and below them the lists that stand in it. It is false when there is nothing to draw.
func (d macDraw) listItem(l macList, rows, below []sdui.TreeItem) (sdui.TreeItem, bool) {
	own := l.Count > 0 || l.Failed > 0
	if len(below) == 0 && (!own || !d.pick.part.base() && len(rows) == 0) {
		return sdui.TreeItem{}, false
	}
	item := l.group(string(l.Key), macTitles[l.Key], macIcons[l.Key], slices.Concat(rows, below))
	if own {
		item.Detail = thousands(l.Count)
	}
	if slices.Contains(macLists, l.Key) {
		item.OpensList, item.Count = true, l.Count
		d.summary(&item, l)
	}
	item.Expanded = l.Key == macMine
	return item, true
}

func failedIn(lists []macList) int {
	n := 0
	for _, l := range lists {
		n += l.Failed
	}
	return n
}

// backWords: the folded group of the background speaks only when something in it waits for you or broke.
func backWords(failed int, lists []sdui.TreeItem) (words, tone string) {
	waits := 0
	for _, item := range lists {
		if item.Waits != nil {
			waits += item.Waits.Count
		}
	}
	switch {
	case waits > 0:
		return needsWords(waits), toneWarning
	case failed > 0:
		return fmt.Sprintf(failedCount, failed), toneDanger
	}
	return "", ""
}

func (m listMore) group(key, label, icon string, children []sdui.TreeItem) sdui.TreeItem {
	item := groupItem(key, label, icon, children, true)
	item.Part, item.Left = m.Part, m.Left
	return item
}

func (d macDraw) waiting() map[macGroup][]sessionRow {
	out := map[macGroup][]sessionRow{}
	for _, row := range d.list {
		if u := d.index.mac.byRoot[row.Rec.ID]; u != nil && !d.pick.lifted[row.Rec.ID] && u.Group != macCards {
			out[u.Group] = append(out[u.Group], row)
		}
	}
	return out
}

func (d macDraw) summary(item *sdui.TreeItem, l macList) {
	switch {
	case l.Key == macLanding:
		item.Detail = cmp.Or(d.plus.counts.words(), item.Detail)
	case l.Working > 0:
		item.Detail = fmt.Sprintf(workingCount, l.Working)
	case l.Failed > 0:
		item.Detail, item.DetailTone = fmt.Sprintf(failedCount, l.Failed), toneDanger
	}
}

func (d macDraw) listRows(l macList) []sdui.TreeItem {
	var out []sdui.TreeItem
	for _, u := range l.Units {
		row, ok := d.rows[u.Root.ID]
		switch {
		case !ok:
		case u.Root.closed():
			out = append(out, d.oneLine(row, u))
		default:
			out = append(out, d.twoLines(row, d.nested(row)))
		}
	}
	for _, b := range l.Boards {
		out = append(out, d.board(b))
	}
	for _, s := range l.Sources {
		out = append(out, d.source(s))
	}
	return out
}

func (d macDraw) board(b macBoard) sdui.TreeItem {
	var cards []sdui.TreeItem
	for _, c := range b.Cards {
		var steps []sdui.TreeItem
		for _, u := range c.Units {
			if row, ok := d.rows[u.Root.ID]; ok {
				item := d.nested(row)
				item.Label, item.Badges, item.Truncate = u.Label, nil, "middle"
				steps = append(steps, item)
			}
		}
		card := c.group(c.Key, cmp.Or(c.Card.Title, cardRowLabel(c.Card)), cardIcon, steps)
		card.Help, card.Expanded = cardRowLabel(c.Card), false
		state := counted(c.Count, cardStepWord)
		if c.Busy {
			state = workingWord
		}
		card.Second = strings.Join(nonEmpty(c.Card.Ref(), state), " · ")
		cards = append(cards, card)
	}
	board := b.group(b.Key, cmp.Or(b.Title, boardLabel), "", cards)
	board.Detail = thousands(b.Count)
	return board
}

func (d macDraw) entry(e macEntry) (sdui.TreeItem, sessionRow) {
	var rows []sessionRow
	for _, u := range e.Units {
		if row, ok := d.rows[u.Root.ID]; ok && !d.pick.lifted[u.Root.ID] {
			rows = append(rows, row)
		}
	}
	switch {
	case len(rows) > 0 && strings.HasPrefix(e.ID, runPrefix):
		return d.run(rows), rows[0]
	case len(rows) > 0:
		return d.nested(rows[0]), rows[0]
	}
	item, none := sdui.TreeItem{ID: e.ID, Open: openRun}, sessionRow{Rec: &record{}}
	if i := slices.IndexFunc(d.plus.runs, func(r agentsapi.RunRow) bool { return runPrefix+r.ID == e.ID }); i >= 0 {
		none.Rec.Worktree, item.Help, item.Menu = d.plus.runs[i].Worktree, d.plus.runs[i].Detail, runMenu(d.plus.runs[i])
	}
	return item, none
}

func (e macEntry) busy() bool {
	return e.Run != nil && e.Run.Status == graphRunning || slices.ContainsFunc(e.Units, func(u *macUnit) bool { return u.Busy })
}

func (d macDraw) source(s macSource) sdui.TreeItem {
	latest := s.Entries[0]
	item, row := d.entry(latest)
	item.Label = cmp.Or(s.Name, graphRun)
	if len(s.Entries) > 1 {
		item.HasChildren, item.Children = true, append(item.Children, d.past(s))
	}
	state, broke := "", ""
	item.DetailTone, item.Detail = "", ""
	switch {
	case latest.busy():
		state = runningWord
	case row.Group == groupPaused:
		state = d.paused(row)
	}
	if !s.Broke.IsZero() {
		broke, item.DetailTone = failedWord+" "+d.day(s.Broke), toneDanger
	}
	if state == "" && broke == "" {
		state = d.day(latest.At)
	}
	below := ""
	if !strings.HasPrefix(latest.ID, runPrefix) {
		if n := d.children(row); n > 0 {
			below = counted(n, childWord)
		}
	}
	item.Second = strings.Join(nonEmpty(sourceWords[s.Kind], state, broke, below, d.place(row, item.Label)), " · ")
	return item
}

func (d macDraw) past(s macSource) sdui.TreeItem {
	key := macPastKey + s.Key
	items := make([]sdui.TreeItem, 0, len(s.Past))
	for _, e := range s.Past {
		item, _ := d.entry(e)
		item.Label = startText(e.At, d.now)
		if failed, _ := e.result(); failed {
			item.Detail, item.DetailTone = failedWord, toneDanger
		}
		items = append(items, item)
	}
	group := s.group(key, pastTitle, olderIcon, items)
	group.Detail, group.Expanded = strconv.Itoa(len(s.Entries)-1), false
	return group
}

func (d macDraw) landing(needs []sdui.TreeItem) []sdui.TreeItem {
	asked := map[string]bool{}
	for _, item := range needs {
		asked[item.MirrorOf] = true
	}
	var out []sdui.TreeItem
	for _, item := range d.plus.gates {
		if item.ID == dockGateHelp || item.ID == gatesMoreID || asked[item.ID] {
			continue
		}
		if len(item.Children) > 0 {
			item.HasChildren, item.Expanded, item.Fixed = true, true, true
		}
		out = append(out, item)
	}
	return out
}

func thousands(n int) string {
	s := strconv.Itoa(n)
	for at := len(s) - 3; at > 0; at -= 3 {
		s = s[:at] + "," + s[at:]
	}
	return s
}

// tree draws the reply. The client only folds it and adds the parts to the base.
func (d macDraw) tree(inbox []inboxEntry, order map[string]string) sdui.Node {
	base := d.pick.part.base()
	needs, cards := d.needs(inbox)
	lists := d.lists(needs)
	pointHome(lists, asksHome(inbox), failedHome(d.list))
	items := slices.Concat(d.needsGroup(needs), lists)
	if base {
		items = slices.Concat(d.plus.awayItems(), items)
	}
	d.finish(items)
	ids := make(map[string]bool, len(d.list))
	links := map[string]string{}
	reports := map[string]map[string]string{}
	for _, row := range d.list {
		ids[row.Rec.ID] = true
		if start := row.Rec.ClientStart; start != nil && start.From != "" && !row.Rec.closed() {
			links[start.From] = row.Rec.ID
			reports[row.Rec.ID] = map[string]string{"id": start.From, "title": start.Title}
		}
	}
	items = markActivities(items, ids)
	uniqueItemIDs(items, map[string]int{})
	if base {
		numberRows(items, numberedSet(d.roots()))
	}
	menus := sharedMenus(items)
	tree := sdui.WithTreeHold(sdui.Tree(sessionsTree, items, ""), sessionsTree)
	if len(menus) > 0 {
		tree.Props["historyMenus"] = menus
	}
	if groups := d.phoneRows(needs, cards); groups != nil {
		tree.Props["phoneGroups"] = groups
	}
	if !base {
		return tree
	}
	tree = sdui.WithTreeDock(sdui.WithTreeRoots(sdui.WithInboxCap(tree, inboxCap), treeRoots(d.list, order, d.plus.label)), d.plus.treeDock())
	tree.Props["continuedIn"], tree.Props["phoneDock"] = links, d.plus.dock
	tree.Props["continues"] = reports
	return tree
}

func (d macDraw) roots() []sessionRow {
	var out []sessionRow
	for _, rec := range d.index.tree.kids[""] {
		if row, ok := d.rows[rec.ID]; ok {
			out = append(out, row)
		}
	}
	return out
}

func treeWeight(tree sdui.Node) int {
	items, _ := tree.Props["items"].([]sdui.TreeItem)
	var count func([]sdui.TreeItem) int
	count = func(items []sdui.TreeItem) int {
		n := len(items)
		for _, item := range items {
			n += count(item.Children)
		}
		return n
	}
	return count(items)
}

// finish names the part of each row with children that are not here, and sets
// how the rows start: only an open task with its repos is unfolded. The client
// keeps what the person folds.
func (d macDraw) finish(items []sdui.TreeItem) {
	for i := range items {
		item := &items[i]
		if item.Fixed {
			continue
		}
		d.finish(item.Children)
		row, session := d.rows[item.ID]
		run, isRun := strings.CutPrefix(item.ID, runPrefix)
		switch {
		case session:
			d.markMore(item, d.index.tree.kids[item.ID])
			if !item.HasChildren {
				continue
			}
			repos := len(row.Rec.repoEntries()) > 0
			if repos && item.Part != "" && !slices.ContainsFunc(item.Children, func(kid sdui.TreeItem) bool { _, ok := d.rows[kid.ID]; return ok }) {
				item.Children = nil
			}
			if item.Expanded = repos && !row.Rec.closed(); !item.Expanded {
				item.Waits = foldedWaits(row, d.kids)
			}
		case isRun:
			d.markMore(item, d.index.tree.runs[run])
			if item.HasChildren {
				item.Expanded = false
				*item = withWaits(*item, d.runs[run], d.kids)
			}
		case strings.HasPrefix(item.ID, groupPrefix+asidesKey):
			item.Expanded = false
			*item = withWaits(*item, d.asides(item.Children), d.kids)
		}
	}
}

func (d macDraw) markMore(item *sdui.TreeItem, all []*record) {
	missing := 0
	for _, rec := range all {
		_, drawn := d.rows[rec.ID]
		missing += boolInt(!drawn && (!d.pick.lifted[rec.ID] || d.pick.lifted[item.ID]))
	}
	more := d.pick.moreOf(partUnder+item.ID, missing)
	item.Part, item.Left = more.Part, more.Left
	item.HasChildren = item.HasChildren || missing > 0
}

func (d macDraw) asides(items []sdui.TreeItem) []sessionRow {
	var out []sessionRow
	for _, item := range items {
		if row, ok := d.rows[item.ID]; ok {
			out = append(out, row)
		}
	}
	return out
}

// Many rows have equal menus. Send such a menu once and name its rows after
// disambiguating duplicate ids in the tree.
type historyMenu struct {
	Items []string         `json:"items"`
	Menu  []sdui.MenuEntry `json:"menu"`
}

func sharedMenus(items []sdui.TreeItem) []historyMenu {
	rows := map[string][]*sdui.TreeItem{}
	var order []string
	var visit func([]sdui.TreeItem)
	visit = func(items []sdui.TreeItem) {
		for i := range items {
			n := &items[i]
			visit(n.Children)
			if len(n.Menu) == 0 {
				continue
			}
			raw, err := json.Marshal(n.Menu)
			if err != nil {
				continue
			}
			if rows[string(raw)] == nil {
				order = append(order, string(raw))
			}
			rows[string(raw)] = append(rows[string(raw)], n)
		}
	}
	visit(items)
	var menus []historyMenu
	for _, key := range order {
		same := rows[key]
		if len(same) < 2 {
			continue
		}
		menu := historyMenu{Menu: same[0].Menu}
		for _, n := range same {
			menu.Items, n.Menu = append(menu.Items, n.ID), nil
		}
		menus = append(menus, menu)
	}
	return menus
}
