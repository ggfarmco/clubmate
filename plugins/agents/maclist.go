package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/textsearch"
	"clubmate/plugins/internal/agentsapi"
)

const (
	landWord      = "Land"
	askingWord    = "Waits for you"
	pastTitle     = "Earlier runs"
	emptyListWord = "Nothing here"
	emptyListID   = groupPrefix + "mac:empty"
	workingCount  = "%d working"
	workingWord   = "working"
	failedCount   = "%d failed"
	childWord     = "child session"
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

type macDraw struct {
	history   string
	rows      map[string]sessionRow
	kids      map[string][]sessionRow
	runs      map[string][]sessionRow
	landers   map[string]string
	shared    map[string]bool
	index     macIndex
	folds     macFolds
	selected  string
	collapsed map[string]bool
	now       time.Time
	home      string
	plus      sidebarPlus
}

func macSidebar(rows []sessionRow, built listTree, selected string, collapsed map[string]bool, now time.Time, home string, worktreeOrder map[string]string, search sidebarSearch, plus sidebarPlus, inbox []inboxEntry) sdui.Node {
	if plus.label == nil {
		plus.label = spaceFolders{}.label
	}
	picker := plus.picker
	if picker.Type == "" {
		picker = sdui.WithPopover(sdui.WithOpen(newWithButton(), false), sdui.Form(newWithForm))
	}
	field := sdui.WithGap(sdui.HStack(sdui.WithAction(sdui.WithLive(sdui.TextField(searchNode, search.query, "Search sessions")), actSearch), picker), 0)
	roots, kids := built.roots, built.kids
	numbered := numberedSet(roots)
	d := newMacDraw(rows, roots, kids, inbox, plus)
	d.folds.collapsed, d.folds.more, d.folds.picked = collapsed, plus.more, d.index.unit(selected)
	d.selected, d.collapsed, d.now, d.home = selected, collapsed, now, home
	finish := func(id string, items []sdui.TreeItem) sdui.Node {
		sessions := make(map[string]bool, len(rows))
		for _, row := range rows {
			sessions[row.Rec.ID] = true
		}
		items = markActivities(items, sessions)
		uniqueItemIDs(items, map[string]int{})
		numberRows(onScreen(items), numbered)
		tree := sdui.WithTreeRoots(sdui.Tree(id, items, selected), treeRoots(rows, worktreeOrder, plus.label))
		return sdui.WithTreeDock(tree, plus.treeDock())
	}
	if search.query != "" {
		items := d.found(search)
		if len(items) == 0 {
			return sdui.VStack(field, sdui.Empty(fmt.Sprintf(noMatches, search.query)), finish(sessionsTree, nil))
		}
		return sdui.VStack(field, finish(searchTree, items))
	}
	d.folds.collapsed = d.index.sourceFolds(d.folds)
	d.collapsed = d.folds.collapsed
	needs := d.needs(inbox)
	items := d.lists(needs)
	pointHome(items, asksHome(inbox), failedHome(rows))
	items = slices.Concat(plus.awayItems(), d.needsGroup(needs), items)
	tree := sdui.WithSelectedIn(sdui.WithInboxCap(sdui.WithTreeHold(finish(sessionsTree, items), sessionsTree+string(openList(collapsed))), inboxCap), plus.selectedIn(items, selected))
	switch {
	case len(rows) > 0 || len(d.index.units) > 0 || len(d.index.sources) > 0:
		return sdui.VStack(field, tree)
	case len(items) > 0:
		return sdui.VStack(picker, tree)
	}
	return sdui.VStack(picker, sdui.Empty(noSessions), tree)
}

func newMacDraw(rows, roots []sessionRow, kids map[string][]sessionRow, inbox []inboxEntry, plus sidebarPlus) macDraw {
	d := macDraw{rows: make(map[string]sessionRow, len(rows)), kids: make(map[string][]sessionRow, len(kids)), runs: map[string][]sessionRow{}, landers: map[string]string{}, shared: map[string]bool{}, index: withStrays(plus.index, roots), plus: plus}
	asks := asksOf(inbox)
	lifted := maps.Clone(asks)
	for _, row := range rows {
		d.rows[row.Rec.ID] = row
		if row.GateAsk != nil {
			d.landers[row.GateAsk.Run] = row.Rec.ID
		}
		if run := runID(*row.Rec); run != "" && !asks[row.Rec.ID] && (row.Nest == nil || row.Nest.Shown) {
			d.runs[run] = append(d.runs[run], row)
			if asks[runPrefix+run] {
				lifted[row.Rec.ID] = true
			}
		}
	}
	for parent, in := range kids {
		d.kids[parent] = slices.DeleteFunc(slices.Clone(in), func(row sessionRow) bool { return lifted[row.Rec.ID] })
	}
	d.folds.lifted = lifted
	names := map[string]bool{}
	for _, row := range roots {
		if u := d.index.byRoot[row.Rec.ID]; u != nil && u.Group == macRuns {
			continue
		}
		if name := cmp.Or(row.Rec.Title, newSessionText); !row.Rec.closed() {
			d.shared[name], names[name] = names[name], true
		}
	}
	for _, s := range d.index.sources {
		d.shared[s.Name], names[s.Name] = d.shared[s.Name] || names[s.Name], true
	}
	return d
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

func onScreen(items []sdui.TreeItem) []sdui.TreeItem {
	if i := slices.IndexFunc(items, func(item sdui.TreeItem) bool { return item.OpensList && item.Expanded }); i >= 0 {
		return items[i : i+1]
	}
	return items
}

func (d macDraw) nested(row sessionRow) sdui.TreeItem {
	return nestedItem(row, d.kids, d.collapsed, d.now, map[string]bool{})
}

func (d macDraw) run(rows []sessionRow) sdui.TreeItem {
	return runItems(rows, "", d.kids, d.collapsed, d.now, map[string]bool{})[0]
}

func (d macDraw) place(row sessionRow, name string) string {
	if row.Rec.Worktree == "" || row.Rec.Worktree == d.home && !d.shared[name] {
		return ""
	}
	return d.plus.label(row.Rec.Worktree, row.Branch)
}

func (d macDraw) children(row sessionRow) string {
	n := 0
	for _, kid := range d.kids[row.Rec.ID] {
		n += boolInt(!kid.Rec.isAside())
	}
	if n == 0 {
		return ""
	}
	return counted(n, childWord)
}

func (d macDraw) twoLines(row sessionRow, item sdui.TreeItem) sdui.TreeItem {
	state := cmp.Or(tickingRowWords(row, d.now).Line, item.Detail)
	switch {
	case row.Group == groupPaused:
		state = fmt.Sprintf(pausedTitle, limitClock(time.Unix(row.Until, 0), d.now))
	case len(row.Rec.repoEntries()) > 0:
		state = item.Detail
	}
	item.Second = strings.Join(nonEmpty(upperFirst(state), d.children(row), d.place(row, item.Label)), " · ")
	item.Detail, item.DetailFaint = "", false
	return item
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

func (d macDraw) needs(inbox []inboxEntry) []sdui.TreeItem {
	var items []sdui.TreeItem
	var names, places []string
	add := func(item sdui.TreeItem, place string) {
		item.DetailTone = toneWarning
		items, names, places = append(items, item), append(names, item.Label), append(places, place)
	}
	for _, entry := range inbox {
		switch {
		case entry.Open:
		case entry.Gate:
			add(gateInboxItem(entry), "")
		case entry.Card:
			item := cardInboxItem(entry, d.now)
			if row, ok := d.rows[item.ID]; ok {
				talk := d.nested(row)
				talk.Label, talk.Second, talk.Detail = item.Label, item.Second, ""
				item = talk
			}
			add(item, "")
		default:
			for _, ask := range entry.Asks {
				if item, row, ok := d.asker(ask); ok {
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
	return items
}

func (d macDraw) asker(ask inboxAsk) (sdui.TreeItem, sessionRow, bool) {
	words := cmp.Or(ask.Words, askingWord)
	if run, ok := strings.CutPrefix(ask.ID, runPrefix); ok {
		item, row := sdui.TreeItem{ID: ask.ID, Label: ask.Label, Open: openRun}, sessionRow{Rec: &record{}}
		if rows := d.runs[run]; len(rows) > 0 {
			item, row = d.run(rows), rows[0]
		}
		item.Second, item.Detail, item.Waits = sourceWords[jobGraph]+" · "+words, "", nil
		if host, ok := d.rows[d.landers[run]]; ok {
			item.Label = cmp.Or(host.Rec.Title, newSessionText)
			item.Second, row = fmt.Sprintf(reviewRoundLabel, max(host.Landing.Round, 1))+" · "+words, host
		}
		return item, row, true
	}
	row, ok := d.rows[ask.ID]
	if !ok {
		return sdui.TreeItem{}, row, false
	}
	item := d.nested(row)
	item.Detail, item.Waits = "", nil
	kind := ""
	if u := d.index.byRoot[ask.ID]; u != nil && u.Group == macRuns {
		kind = sourceWords[sourceOf(u.Mark, "", ask.ID, nil).Kind]
	}
	if row.Nest != nil {
		kind = row.Nest.Round.Label
		if host, ok := d.rows[row.Nest.Lander]; ok {
			item.Label = cmp.Or(host.Rec.Title, newSessionText)
		}
	}
	item.Second = strings.Join(nonEmpty(kind, words), " · ")
	return item, row, true
}

func (d macDraw) needsGroup(needs []sdui.TreeItem) []sdui.TreeItem {
	if len(needs) == 0 {
		return nil
	}
	group := groupItem(inboxNeedsKey, inboxNeedsWord, "", capInbox(needs, d.plus.inboxMore, d.selected), !d.collapsed[inboxFoldKey])
	group.Detail, group.DetailTone, group.Help = strconv.Itoa(len(needs)), toneWarning, inboxNeedsHelp
	return []sdui.TreeItem{group}
}

func (d macDraw) lists(needs []sdui.TreeItem) []sdui.TreeItem {
	lists := d.index.macGroups(d.folds)
	at := slices.IndexFunc(lists, func(l macList) bool { return l.Key == macService })
	landing := d.landing(needs)
	lists = slices.Insert(lists, at, macList{Key: macLanding, Open: d.folds.all || openList(d.collapsed) == macLanding, Count: len(landing)})
	waiting := d.waiting()
	var out []sdui.TreeItem
	for _, l := range lists {
		list := slices.Contains(macLists, l.Key)
		if l.Count == 0 && l.Failed == 0 && (d.folds.all || !(list && l.Open)) {
			continue
		}
		children := landing
		if l.Key != macLanding {
			children = d.listRows(l)
		}
		children = append(children, moreItem(string(l.Key), l.Left)...)
		item := groupItem(string(l.Key), macTitles[l.Key], macIcons[l.Key], children, l.Open)
		item.Detail = thousands(l.Count)
		if list {
			item.OpensList, item.Count = true, l.Count
			d.summary(&item, l)
			if l.Open && len(children) == 0 {
				item.Children = []sdui.TreeItem{{ID: emptyListID, Label: emptyListWord, Faint: true, Fixed: true}}
			}
		}
		if d.folds.all {
			item.Expanded = l.Key == macMine
		}
		out = append(out, withWaits(item, waiting[l.Key], d.kids))
	}
	return out
}

func (d macDraw) waiting() map[macGroup][]sessionRow {
	out := map[macGroup][]sessionRow{}
	for _, u := range d.index.units {
		if row, ok := d.rows[u.Root.ID]; ok && !d.folds.up(u) && u.Group != macCards {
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
		if c.Open {
			for _, u := range c.Units {
				if row, ok := d.rows[u.Root.ID]; ok {
					item := d.nested(row)
					item.Label, item.Badges, item.Truncate = u.Label, nil, "middle"
					steps = append(steps, item)
				}
			}
		}
		card := groupItem(c.Key, cmp.Or(c.Card.Title, cardRowLabel(c.Card)), cardIcon, steps, c.Open)
		card.Help = cardRowLabel(c.Card)
		state := counted(c.Count, cardStepWord)
		if c.Busy {
			state = workingWord
		}
		card.Second = strings.Join(nonEmpty(c.Card.Ref(), state), " · ")
		cards = append(cards, card)
	}
	board := groupItem(b.Key, cmp.Or(b.Title, boardLabel), "", append(cards, moreItem(b.Key, b.Left)...), b.Open)
	board.Detail = thousands(b.Count)
	return board
}

func (d macDraw) entry(e macEntry) (sdui.TreeItem, sessionRow) {
	var rows []sessionRow
	for _, u := range e.Units {
		if row, ok := d.rows[u.Root.ID]; ok && !d.folds.up(u) {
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
	kids := 0
	if !strings.HasPrefix(latest.ID, runPrefix) {
		kids = len(d.kids[row.Rec.ID])
	}
	if past := s.Entries[1:]; len(past) > 0 {
		item.HasChildren, item.Expanded = true, d.folds.unfolded(expandPrefix+latest.ID)
		if item.Expanded {
			item.Children = append(item.Children, d.past(s))
		}
	}
	state, broke := "", ""
	item.DetailTone, item.Detail = "", ""
	switch {
	case latest.busy():
		state = runningWord
	case row.Group == groupPaused:
		state = fmt.Sprintf(pausedTitle, limitClock(time.Unix(row.Until, 0), d.now))
	}
	if !s.Broke.IsZero() {
		broke, item.DetailTone = failedWord+" "+d.day(s.Broke), toneDanger
	}
	if state == "" && broke == "" {
		state = d.day(latest.At)
	}
	below := ""
	if kids > 0 {
		below = d.children(row)
	}
	item.Second = strings.Join(nonEmpty(sourceWords[s.Kind], state, broke, below, d.place(row, item.Label)), " · ")
	return item
}

func (d macDraw) past(s macSource) sdui.TreeItem {
	key := macPastKey + s.Key
	items := make([]sdui.TreeItem, 0, len(s.Past)+1)
	for _, e := range s.Past {
		item, _ := d.entry(e)
		item.Label = startText(e.At, d.now)
		if failed, _ := e.result(); failed {
			item.Detail, item.DetailTone = failedWord, toneDanger
		}
		items = append(items, item)
	}
	group := groupItem(key, pastTitle, olderIcon, append(items, moreItem(key, s.Left)...), d.folds.unfolded(key))
	group.Detail = strconv.Itoa(len(s.Entries) - 1)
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

func (d macDraw) found(search sidebarSearch) []sdui.TreeItem {
	in := map[macGroup][]sdui.TreeItem{}
	for _, res := range search.results {
		key, u := macMine, d.index.unit(res.Session)
		switch {
		case u != nil:
			key = u.Group
		case res.Status == statusClosed:
			key = macClosed
		}
		in[key] = append(in[key], d.hit(res, u, key))
	}
	in[macLanding] = dockMatches(d.landing(nil), strings.ToLower(search.query))
	var out []sdui.TreeItem
	for _, key := range slices.Concat(macOwn, macLists) {
		if items := in[key]; len(items) > 0 {
			group := groupItem(string(key), macTitles[key], "", items, true)
			group.Detail, group.Fixed = strconv.Itoa(len(items)), true
			out = append(out, group)
		}
	}
	return out
}

func (d macDraw) hit(res textsearch.Result, u *macUnit, key macGroup) sdui.TreeItem {
	item := sdui.TreeItem{ID: res.Session, Label: cmp.Or(res.Title, newSessionText), Help: timeHelp(res.UpdatedAt, d.now), DetailTone: statusTones[res.Status]}
	row, shown := d.rows[res.Session]
	switch {
	case key == macCards:
		item.Second, item.DetailTone = strings.Join(nonEmpty(cardRowLabel(u.Mark.aboutCard()), strings.ToLower(statusLabels[res.Status])), " · "), ""
	case res.Status == statusClosed:
		item.Detail = d.day(res.UpdatedAt)
	case shown && needsYou(*row.Rec):
		item.Second, item.DetailTone = askingWord, toneWarning
	case shown:
		item.Second = strings.Join(nonEmpty(upperFirst(statusLabels[res.Status]), d.place(row, item.Label)), " · ")
	default:
		item.Second = upperFirst(statusLabels[res.Status])
	}
	for i, hit := range res.Hits {
		if hit.Kind != textsearch.HitTitle {
			item.Children = append(item.Children, sdui.TreeItem{ID: hitPrefix + res.Session + ":" + strconv.Itoa(i), Label: hit.Snippet, Icon: hitIcons[hit.Kind], Muted: true})
		}
	}
	item.HasChildren = len(item.Children) > 0
	item.Expanded, item.Fixed = item.HasChildren, item.HasChildren
	return item
}

func thousands(n int) string {
	s := strconv.Itoa(n)
	for at := len(s) - 3; at > 0; at -= 3 {
		s = s[:at] + "," + s[at:]
	}
	return s
}

// completeTree includes the children even for a group folded by default.
// Nothing here is chosen by a window. Only the client slices and folds it.
func (d macDraw) completeTree(rows []sessionRow, inbox []inboxEntry, order map[string]string) sdui.Node {
	open, more := map[string]bool{}, map[string]int{}
	for _, row := range rows {
		open[expandPrefix+row.Rec.ID] = false
		if row.Rec.Run != nil {
			open[expandPrefix+runPrefix+row.Rec.Run.ID] = false
		}
	}
	for _, u := range d.index.units {
		if u.Group == macCards {
			open[u.cardKey()] = false
			more[u.boardKey()] = len(rows)
		}
	}
	for _, s := range d.index.sources {
		for _, e := range s.Entries {
			open[expandPrefix+e.ID] = false
		}
		open[macPastKey+s.Key] = false
		more[macPastKey+s.Key] = len(s.Entries)
	}
	for _, key := range append(slices.Clone(macLists), macClosed) {
		open[string(key)] = false
		more[string(key)] = len(rows) + len(d.index.sources)
	}
	d.folds.collapsed, d.folds.more, d.folds.all = open, more, true
	d.collapsed = open
	needs := d.needs(inbox)
	var items []sdui.TreeItem
	items = append(items, d.plus.awayItems()...)
	if len(needs) > 0 {
		group := groupItem(inboxNeedsKey, inboxNeedsWord, "", needs, true)
		group.Count, group.Detail, group.DetailTone, group.Help = len(needs), thousands(len(needs)), toneWarning, inboxNeedsHelp
		items = append(items, group)
	}
	groups := phoneGroups(d.index, d.folds.lifted, needs, d.now)
	if d.history != "" {
		d.selectHistory(groups)
	}
	lists := d.lists(needs)
	pointHome(lists, asksHome(inbox), failedHome(rows))
	items = append(items, lists...)
	ids := make(map[string]bool, len(rows))
	links := map[string]string{}
	reports := map[string]map[string]string{}
	for _, row := range rows {
		ids[row.Rec.ID] = true
		if start := row.Rec.ClientStart; start != nil && start.From != "" && !row.Rec.closed() {
			links[start.From] = row.Rec.ID
			reports[row.Rec.ID] = map[string]string{"id": start.From, "title": start.Title}
		}
	}
	d.initialSessionFolds(items)
	items = markActivities(items, ids)
	uniqueItemIDs(items, map[string]int{})
	roots, _ := sidebarTree(rows)
	numberRows(items, numberedSet(roots))
	menus := sharedHistoryMenus(items, d.rows)
	tree := sdui.WithInboxCap(sdui.WithTreeHold(sdui.Tree(sessionsTree, items, ""), sessionsTree), inboxCap)
	tree = sdui.WithTreeDock(sdui.WithTreeRoots(tree, treeRoots(rows, order, d.plus.label)), d.plus.treeDock())
	if len(menus) > 0 {
		tree.Props["historyMenus"] = menus
	}
	tree.Props["phoneGroups"] = groups
	tree.Props["continuedIn"], tree.Props["phoneDock"] = links, d.plus.dock
	tree.Props["runs"] = d.plus.runs
	tree.Props["continues"] = reports
	return tree
}

// Building the complete tree needs every child. Only repository tasks start
// expanded. The client can then override the default without another fetch.
func (d macDraw) initialSessionFolds(items []sdui.TreeItem) {
	for i := range items {
		item := &items[i]
		if row, ok := d.rows[item.ID]; ok && item.HasChildren {
			item.Expanded = !row.Rec.closed() && len(row.Rec.repoEntries()) > 0
			if !item.Expanded {
				item.Waits = foldedWaits(row, d.kids)
			}
		}
		d.initialSessionFolds(item.Children)
	}
}

// A long history has thousands of equal menus. Send each menu once and
// name its rows after disambiguating duplicate ids in the tree.
type historyMenu struct {
	Items []string         `json:"items"`
	Menu  []sdui.MenuEntry `json:"menu"`
}

func sharedHistoryMenus(items []sdui.TreeItem, rows map[string]sessionRow) []historyMenu {
	var menus []historyMenu
	indices := map[string]int{}
	var visit func([]sdui.TreeItem)
	visit = func(items []sdui.TreeItem) {
		for i := range items {
			n := &items[i]
			visit(n.Children)
			if len(n.Menu) == 0 {
				continue
			}
			row, ok := rows[undup(n.ID)]
			if !ok || !row.Rec.closed() {
				continue
			}
			raw, err := json.Marshal(n.Menu)
			if err != nil {
				continue
			}
			key := string(raw)
			j, ok := indices[key]
			if !ok {
				j = len(menus)
				indices[key] = j
				menus = append(menus, historyMenu{Menu: n.Menu})
			}
			menus[j].Items = append(menus[j].Items, n.ID)
			n.Menu = nil
		}
	}
	visit(items)
	return menus
}
