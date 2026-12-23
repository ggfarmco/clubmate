package main

import (
	"cmp"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/textsearch"
	"clubmate/plugins/internal/agentsapi"
)

const (
	groupPrefix  = "wt:"
	expandPrefix = "s:"
	closedKey    = "closed:"
	serviceKey   = "service:"
	pausedKey    = "paused:"
	pausedTitle  = "Paused until %s"
	pausedIcon   = "pause.circle"
	moreID       = groupPrefix + "more:closed"
	olderKey     = "older:"
	olderMoreID  = groupPrefix + "more:older"
	olderTitle   = "Older"
	olderIcon    = "clock.arrow.circlepath"
	closedShown  = 3
	closedBatch  = 25
	closedMore   = "Show %d more"
	closedLeft   = "Show %d more · %d left"
	serviceIcon  = "gearshape.2"
	runPrefix    = "run:"
	runsGroupKey = "runs:"
	runsTitle    = "Runs"
	graphIcon    = "point.3.connected.trianglepath.dotted"
	graphRun     = "Graph run"

	noSessions    = "No agent sessions"
	deleteConfirm = "Delete this agent session, its transcript and its checkpoints?"
	deleteTree    = "Delete this agent session and its %d child sessions, their transcripts and checkpoints?"

	searchNode = "search"
	searchTree = "searchResults"
	hitPrefix  = "hit:"
	noMatches  = "No sessions match “%s”"

	asksWord    = "↑ asks"
	foldedBelow = "%s · %d below"
	failedWord  = "failed"
	docWord     = "▤ doc"
	docWaitLine = "▤ wants to show %s"
	clockForm   = "15:04"
	dayToday    = "today"

	statusAsks       = "asks"
	statusAsksParent = "asksParent"
	childrenRunning  = "childrenRunning"
	childrenWaiting  = "childrenWaiting"
	stoppedDetail    = "error"
	autoClosedLabel  = "auto"
)

var (
	statusIcons = map[string]string{
		statusRunning:    "play.circle",
		statusWaiting:    "exclamationmark.circle",
		statusAsks:       "exclamationmark.circle",
		statusAsksParent: "arrow.up.circle",
		statusDone:       "checkmark.circle",
		statusReview:     "eye.circle",
		statusIdle:       "circle",
		statusError:      "xmark.circle",
		statusClosed:     "archivebox",
		childrenRunning:  "play.circle",
		childrenWaiting:  "exclamationmark.circle",
	}
	statusTones = map[string]string{
		statusRunning:    "accent",
		statusWaiting:    "warning",
		statusAsks:       "warning",
		statusAsksParent: "accent",
		statusError:      "danger",
		statusReview:     "accent",
		childrenRunning:  "accent",
		childrenWaiting:  "warning",
	}
	statusLabels = map[string]string{
		statusRunning:    "Running",
		statusWaiting:    "waiting",
		statusAsks:       "asking",
		statusAsksParent: "asking parent",
		statusDone:       "Done",
		statusReview:     "review",
		statusIdle:       "idle",
		statusError:      "Stopped",
		statusClosed:     "Closed",
		childrenRunning:  "Waiting for child sessions",
		childrenWaiting:  "Child session waiting",
	}
	closedGlyphs = map[string]string{statusDone: statusDone, statusError: statusError}
	hitIcons     = map[string]string{textsearch.HitPrompt: "person", textsearch.HitReply: "text.bubble", textsearch.HitAgent: "cpu"}
	childDisplay = map[string]string{statusRunning: childrenRunning, statusWaiting: childrenWaiting}
	notifyLabels = map[string]string{notifyNeedsInput: "Input only", notifyMuted: "Muted"}
	notifyMenu   = []notifyChoice{
		{action: actNotifyAll, policy: notifyAll, label: "Notify About Everything"},
		{action: actNotifyNeeds, policy: notifyNeedsInput, label: "Notify Only When It Needs Input"},
		{action: actNotifyMuted, policy: notifyMuted, label: "Mute Notifications"},
	}
)

type sessionRow struct {
	Rec        *record
	Ungated    *ungatedView
	Activity   string
	Started    time.Time
	Notify     string
	Children   string
	CloseAsk   string
	Branch     string
	Detached   bool
	Asking     bool
	Since      time.Time
	Review     *reviewProgress
	RunNeed    *runNeed
	GateAsk    *runNeed
	RunRow     *agentsapi.RunRow
	Nest       *reviewerNest
	Open       int
	Landing    *landingView
	Group      string
	Until      int64
	Older      bool
	Owner      *queueOwned
	AgentWords string
}

type sidebarPlus struct {
	picker sdui.Node
	runs   []agentsapi.RunRow
	dock   []agentsapi.DockRow
	gates  []sdui.TreeItem
	graphs []sdui.TreeItem
	open   string
	older  olderSide
	away   *awayEntry

	inboxMore map[string]bool
	tools     *rowTools
	label     func(worktree, branch string) string
}

type olderSide struct {
	count int
	left  int
	mixed bool
	rank  map[string]int
}

const (
	sessionsTree    = "sessions"
	removeKey       = "cmd+delete"
	actRemoveRun    = "removeRun"
	openRun         = "run"
	openSessionPage = "session"
	openAwayPage    = "page"
	actNewGate      = "newGate"
	actNewGraph     = "newGraph"
	dockGateHelp    = "gate-help"
	dockGraphHelp   = "graph-help"
	dockCap         = 6
)

func runMenu(r agentsapi.RunRow) []sdui.MenuEntry {
	if r.State == runRunning || r.State == runAsks {
		return nil
	}
	return []sdui.MenuEntry{{Action: actRemoveRun, Label: "Remove run…", Confirm: "Remove graph run “" + cmp.Or(r.Title, graphRun) + "” from the list? Its sessions stay.", Key: removeKey}}
}

func gateRemoveMenu(name, repo string) []sdui.MenuEntry {
	return []sdui.MenuEntry{{Action: actGateDelete, Label: "Delete gate…", Confirm: gateDeleteConfirm(name, repo), Key: removeKey}}
}

func openDock(current, id string, expand bool) string {
	if expand {
		return id
	}
	if current == id {
		return ""
	}
	return current
}

func (plus sidebarPlus) treeDock(service []sdui.TreeItem, query string, sessions map[string]bool) []sdui.TreeDock {
	rows := map[string][]sdui.TreeItem{dockService: service, dockGates: plus.gates, dockGraphs: plus.graphs}
	for id, items := range rows {
		rows[id] = markActivities(slices.Clone(items), sessions)
	}
	add := map[string]*sdui.TreeAdd{dockGates: {Action: actNewGate, Label: "New gate…"}, dockGraphs: {Action: actNewGraph, Label: "New graph…"}}
	out := make([]sdui.TreeDock, 0, len(plus.dock))
	matched := false
	for _, d := range plus.dock {
		section := sdui.TreeDock{ID: d.ID, Label: d.Label, Icon: d.Icon, Detail: d.Detail, State: d.State, Attention: d.Attention, Rows: rows[d.ID], Add: add[d.ID], Cap: dockCap, Expanded: d.ID == plus.open}
		if d.ID == dockTimes {
			section.Open, section.Activity, section.Expanded = timesPageID, pageActivityID(timesPageID), false
		}
		if query != "" {
			section.Rows = dockMatches(section.Rows, strings.ToLower(query))
			section.Expanded = len(section.Rows) > 0 && !matched
			matched = matched || section.Expanded
		}
		out = append(out, section)
	}
	return out
}

func dockMatches(items []sdui.TreeItem, query string) []sdui.TreeItem {
	var out []sdui.TreeItem
	for _, item := range items {
		if strings.Contains(strings.ToLower(item.Label), query) {
			out = append(out, item)
			continue
		}
		if children := dockMatches(item.Children, query); len(children) > 0 {
			item.Children = children
			out = append(out, item)
		}
	}
	return out
}

type sidebarSearch struct {
	query   string
	results []textsearch.Result
}

type notifyChoice struct {
	action string
	policy string
	label  string
}

func sidebarView(rows []sessionRow, selected string, collapsed map[string]bool, now time.Time, home string, worktreeOrder map[string]string, search sidebarSearch, closedExtra int, plus sidebarPlus, inbox []inboxEntry) sdui.Node {
	label := plus.label
	if label == nil {
		label = spaceFolders{}.label
	}
	newButton := sdui.WithHint(sdui.WithIconOnly(sdui.WithVariant(sdui.WithOpens(sdui.WithAction(sdui.Button("new", "New", "plus"), actNew), sdui.OpensSession), sdui.VariantGhost)), "cmd+n")
	picker := plus.picker
	if picker.Type == "" {
		picker = sdui.WithPopover(sdui.WithOpen(sdui.WithShortcut(sdui.WithIconOnly(sdui.WithVariant(sdui.WithAction(sdui.Button(newWithNode, pickerLabel, "chevron.down"), actNewWith), sdui.VariantGhost)), newWithKey), false), sdui.Form(newWithForm))
	}
	head := func(lead sdui.Node) []sdui.Node {
		return []sdui.Node{sdui.HStack(lead, newButton, picker)}
	}
	roots, kids := sidebarTree(rows)
	sessions := make(map[string]bool, len(rows))
	for _, row := range rows {
		sessions[row.Rec.ID] = true
	}
	var serviceRows []sessionRow
	for _, row := range roots {
		if row.Rec.restricted() && !row.Rec.closed() {
			serviceRows = append(serviceRows, row)
		}
	}
	docked := func(tree sdui.Node) sdui.Node {
		service := runItems(serviceRows, serviceKey, kids, collapsed, now, map[string]bool{}, map[string]time.Time{})
		if search.query != "" {
			service = slices.DeleteFunc(service, func(item sdui.TreeItem) bool {
				return slices.ContainsFunc(search.results, func(r textsearch.Result) bool { return r.Session == item.ID })
			})
		}
		return sdui.WithTreeDock(tree, plus.treeDock(service, search.query, sessions))
	}
	emptied := plus.emptiedRuns()
	var top []sdui.TreeItem
	if search.query == "" {
		top = markActivities(append(inboxGroups(inbox, nil, nil, collapsed, plus.inboxMore, now, nil), plus.awayItems()...), nil)
	}
	dockOnly := func(nodes ...sdui.Node) sdui.Node {
		groups := top
		if len(emptied) > 0 {
			folded, ok := collapsed[closedKey]
			group := groupItem(closedKey, "Closed", statusIcons[statusClosed], emptied, ok && !folded)
			group.Detail = strconv.Itoa(len(emptied))
			groups = append(groups, group)
		}
		if len(plus.dock) > 0 || len(groups) > 0 {
			nodes = append(nodes, docked(sdui.Tree(sessionsTree, groups, selected)))
		}
		return sdui.VStack(nodes...)
	}
	if !slices.ContainsFunc(rows, func(row sessionRow) bool { return row.Nest == nil || row.Nest.Shown }) {
		nodes := head(sdui.Spacer())
		if len(top) == 0 {
			nodes = append(nodes, sdui.Empty(noSessions))
		}
		return dockOnly(nodes...)
	}
	field := sdui.WithAction(sdui.WithLive(sdui.TextField(searchNode, search.query, "Search sessions")), actSearch)
	if search.query != "" {
		results := searchResults(search, selected, now, numberedSet(roots))
		if results.Type != "tree" {
			return dockOnly(append(head(field), results)...)
		}
		return sdui.VStack(append(head(field), docked(results))...)
	}
	numbered := numberedSet(roots)
	oldest := markRoots(roots, kids)
	type bucket struct {
		label    string
		detached bool
		board    bool
		open     []sessionRow
	}
	var order []string
	var closed, older, runRoots []sessionRow
	var resets []int64
	paused := map[int64][]sessionRow{}
	buckets := map[string]*bucket{}
	for _, row := range roots {
		switch {
		case row.Older:
			older = append(older, row)
			continue
		case row.Rec.closed():
			closed = append(closed, row)
			continue
		case row.Rec.restricted():
			continue
		case row.Group == groupPaused:
			if _, ok := paused[row.Until]; !ok {
				resets = append(resets, row.Until)
			}
			paused[row.Until] = append(paused[row.Until], row)
			continue
		case row.RunRow != nil && row.RunRow.ListGroupKey == runsListGroup:
			runRoots = append(runRoots, row)
			continue
		}
		wt := groupOf(row.Rec)
		b, ok := buckets[wt]
		if !ok {
			b = &bucket{label: label(wt, row.Branch), detached: row.Detached}
			if boardGroup(row.Rec) != "" {
				b = &bucket{label: boardTitle(row.Rec), board: true}
			}
			buckets[wt] = b
			order = append(order, wt)
		}
		b.open = append(b.open, row)
	}
	slices.SortStableFunc(order, func(x, y string) int { return cmp.Compare(worktreeOrder[x], worktreeOrder[y]) })
	mirrors := inboxGroups(inbox, roots, kids, collapsed, plus.inboxMore, now, oldest)
	var groups []sdui.TreeItem
	for _, wt := range order {
		b := buckets[wt]
		children := runItems(b.open, wt, kids, collapsed, now, map[string]bool{}, oldest)
		if len(order) == 1 && wt == home && len(mirrors) == 0 && len(runRoots) == 0 {
			groups = children
			break
		}
		needs := anyNeeds(b.open, oldest)
		icon := "arrow.triangle.branch"
		if b.board {
			icon = boardIcon
		}
		group := groupItem(wt, b.label, icon, children, !collapsed[wt] || needs)
		group.Fixed = needs
		group.Truncate = "middle"
		group.Faint = b.detached
		group.Detail = strconv.Itoa(len(b.open))
		if plus.tools != nil && !b.board {
			group.Marks, group.Menu = plus.tools.marks(wt), plus.tools.menu(wt)
		}
		groups = append(groups, group)
	}
	if len(runRoots) > 0 {
		children := runItems(runRoots, runsGroupKey, kids, collapsed, now, map[string]bool{}, oldest)
		needs := anyNeeds(runRoots, oldest)
		group := groupItem(runsGroupKey, runsTitle, graphIcon, children, !collapsed[runsGroupKey] || needs)
		group.Fixed = needs
		group.Detail = strconv.Itoa(len(children))
		groups = append(groups, group)
	}
	mirrors = append(mirrors, plus.awayItems()...)
	groups = append(append(mirrors, pausedGroups(resets, paused, kids, collapsed, now, oldest)...), groups...)
	if len(closed) > 0 || len(emptied) > 0 {
		folded, ok := collapsed[closedKey]
		items := closedItems(closed, selected, closedShown+closedExtra, kids, collapsed, now, oldest)
		group := groupItem(closedKey, "Closed", statusIcons[statusClosed], append(items, emptied...), ok && !folded)
		group.Detail = strconv.Itoa(len(closed) + len(emptied))
		groups = append(groups, group)
	}
	if len(older) > 0 {
		slices.SortStableFunc(older, func(x, y sessionRow) int { return cmp.Compare(plus.older.at(x.Rec.ID), plus.older.at(y.Rec.ID)) })
		folded, ok := collapsed[olderKey]
		items := pageItems(older, plus.older.left, plus.older.mixed, olderKey, olderMoreID, kids, collapsed, now, oldest)
		group := groupItem(olderKey, olderTitle, olderIcon, items, ok && !folded)
		group.Detail = strconv.Itoa(plus.older.count)
		groups = append(groups, group)
	}
	pointHome(groups, asksHome(inbox))
	groups = markActivities(groups, sessions)
	uniqueItemIDs(groups, map[string]int{})
	numberRows(groups, numbered)
	return sdui.VStack(append(head(field), docked(sdui.WithInboxCap(sdui.WithTreeHold(sdui.Tree(sessionsTree, groups, selected), sessionsTree), inboxCap)))...)
}

const dupMark = "@dup"

const dupLogKeep = 256

var dupLogged = struct {
	mu   sync.Mutex
	seen map[string]bool
}{seen: map[string]bool{}}

func asksHome(inbox []inboxEntry) map[string]bool {
	out := map[string]bool{}
	for _, entry := range inbox {
		switch {
		case entry.Open, entry.Gate, entry.Own:
		case entry.Run:
			out[runPrefix+entry.ID] = true
		default:
			out[entry.ID] = true
		}
	}
	return out
}

func pointHome(items []sdui.TreeItem, asks map[string]bool) {
	for i := range items {
		switch {
		case !asks[items[i].ID]:
		case foldsNeeds(items[i]):
			if strings.HasPrefix(items[i].Detail, asksWord) {
				items[i].Tone = ""
			}
		default:
			items[i].Detail, items[i].DetailTone, items[i].DetailFaint, items[i].Tone = asksWord, "", false, ""
		}
		pointHome(items[i].Children, asks)
	}
}

func foldsNeeds(item sdui.TreeItem) bool {
	return !item.Expanded && item.DetailTone == statusTones[statusWaiting] && (item.Detail == repoNeedsOne || strings.HasSuffix(item.Detail, " need you") || strings.HasPrefix(item.Detail, asksWord+" · "))
}

func (plus sidebarPlus) awayItems() []sdui.TreeItem {
	if plus.away == nil {
		return nil
	}
	item := sdui.TreeItem{ID: awayPageID, Label: awayTitle, Caption: plus.away.Words, Icon: awayIcon, Open: openAwayPage}
	if plus.away.Broken {
		item.Tone = "danger"
	}
	return []sdui.TreeItem{item}
}

func (plus sidebarPlus) emptiedRuns() []sdui.TreeItem {
	var out []sdui.TreeItem
	for _, r := range plus.runs {
		if len(r.Sessions) == 0 {
			out = append(out, sdui.TreeItem{ID: runPrefix + r.ID, Label: cmp.Or(r.Title, graphRun), Icon: graphIcon, Help: r.Detail, Faint: true, Open: openRun, Menu: runMenu(r)})
		}
	}
	return out
}

func uniqueItemIDs(items []sdui.TreeItem, seen map[string]int) {
	for i := range items {
		id := items[i].ID
		seen[id]++
		if n := seen[id]; n > 1 {
			items[i].ID = id + dupMark + strconv.Itoa(n)
			if !strings.HasPrefix(id, runPrefix) {
				logDuplicate(id, items[i].ID)
			}
		}
		uniqueItemIDs(items[i].Children, seen)
	}
}

func logDuplicate(id, shown string) {
	dupLogged.mu.Lock()
	defer dupLogged.mu.Unlock()
	if dupLogged.seen[id] {
		return
	}
	if len(dupLogged.seen) >= dupLogKeep {
		clear(dupLogged.seen)
	}
	dupLogged.seen[id] = true
	fmt.Fprintf(os.Stderr, "agents: sidebar tree: duplicate item id %.120q, shown as %s\n", id, shown)
}

func undup(id string) string {
	base, n, ok := strings.Cut(id, dupMark)
	if !ok || n == "" || strings.Trim(n, "0123456789") != "" {
		return id
	}
	return base
}

func pausedGroups(resets []int64, paused map[int64][]sessionRow, kids map[string][]sessionRow, collapsed map[string]bool, now time.Time, oldest map[string]time.Time) []sdui.TreeItem {
	slices.Sort(resets)
	out := make([]sdui.TreeItem, 0, len(resets))
	for _, until := range resets {
		key := pausedKey + strconv.FormatInt(until, 10)
		rows := paused[until]
		group := groupItem(key, fmt.Sprintf(pausedTitle, limitClock(time.Unix(until, 0), now)), pausedIcon, runItems(rows, key, kids, collapsed, now, map[string]bool{}, oldest), !collapsed[pausedKey])
		group.Detail = strconv.Itoa(len(rows))
		out = append(out, group)
	}
	return out
}

func foldKey(id string) string {
	if wt, ok := strings.CutPrefix(id, groupPrefix); ok {
		if strings.HasPrefix(wt, pausedKey) {
			return pausedKey
		}
		return wt
	}
	if strings.HasPrefix(id, runPrefix) {
		return expandPrefix + runPrefix + runOf(id)
	}
	return expandPrefix + id
}

func runOf(id string) string {
	run, _, _ := strings.Cut(strings.TrimPrefix(id, runPrefix), "@")
	return run
}

func closedItems(rows []sessionRow, selected string, limit int, kids map[string][]sessionRow, collapsed map[string]bool, now time.Time, oldest map[string]time.Time) []sdui.TreeItem {
	slices.SortStableFunc(rows, func(x, y sessionRow) int { return y.Rec.UpdatedAt.Compare(x.Rec.UpdatedAt) })
	shown := rows[:min(len(rows), limit)]
	if i := slices.IndexFunc(rows, func(row sessionRow) bool { return row.Rec.ID == selected }); i >= limit {
		shown = append(slices.Clone(shown), rows[i])
	}
	worktrees := map[string]bool{}
	for _, row := range rows {
		worktrees[row.Rec.Worktree] = true
	}
	return pageItems(shown, len(rows)-len(shown), len(worktrees) > 1, closedKey, moreID, kids, collapsed, now, oldest)
}

func olderSidebar(units []olderUnit, selected string, limit int) (olderSide, map[string]bool) {
	side := olderSide{count: len(units), rank: make(map[string]int, min(len(units), limit+1))}
	show := map[string]bool{}
	worktrees := map[string]bool{}
	pick := -1
	for i, u := range units {
		for _, info := range u.rows {
			if info.ID == u.root {
				worktrees[info.Worktree] = true
			}
			if info.ID == selected && i >= limit {
				pick = i
			}
		}
	}
	add := func(i int) {
		side.rank[units[i].root] = i
		for _, info := range units[i].rows {
			show[info.ID] = true
		}
	}
	for i := range min(limit, len(units)) {
		add(i)
	}
	if pick >= 0 {
		add(pick)
	}
	side.left = len(units) - len(side.rank)
	side.mixed = len(worktrees) > 1
	return side, show
}

func (side olderSide) at(id string) int {
	if r, ok := side.rank[id]; ok {
		return r
	}
	return math.MaxInt
}

func pageItems(shown []sessionRow, left int, mixed bool, scope, more string, kids map[string][]sessionRow, collapsed map[string]bool, now time.Time, oldest map[string]time.Time) []sdui.TreeItem {
	items := runItems(shown, scope, kids, collapsed, now, map[string]bool{}, oldest)
	if mixed {
		short := map[string]string{}
		for _, row := range shown {
			short[row.Rec.ID] = path.Base(cmp.Or(row.Branch, row.Rec.Worktree))
		}
		for i := range items {
			if name, ok := short[items[i].ID]; ok {
				items[i].Detail = name
			}
		}
	}
	if left > 0 {
		label := fmt.Sprintf(closedMore, left)
		if left > closedBatch {
			label = fmt.Sprintf(closedLeft, closedBatch, left)
		}
		items = append(items, sdui.TreeItem{ID: more, Label: label, Faint: true, Action: true})
	}
	return items
}

func searchResults(search sidebarSearch, selected string, now time.Time, numbered map[string]bool) sdui.Node {
	if len(search.results) == 0 {
		return sdui.Empty(fmt.Sprintf(noMatches, search.query))
	}
	items := make([]sdui.TreeItem, 0, len(search.results))
	for _, res := range search.results {
		item := sdui.TreeItem{ID: res.Session, Label: cmp.Or(res.Title, "New session"), Help: timeHelp(res.UpdatedAt, now), Icon: statusIcons[res.Status], Tone: statusTones[res.Status]}
		for i, hit := range res.Hits {
			if hit.Kind == textsearch.HitTitle {
				continue
			}
			item.Children = append(item.Children, sdui.TreeItem{ID: hitPrefix + res.Session + ":" + strconv.Itoa(i), Label: hit.Snippet, Icon: hitIcons[hit.Kind], Muted: true})
		}
		item.HasChildren = len(item.Children) > 0
		item.Expanded = item.HasChildren
		items = append(items, item)
	}
	numberRows(items, numbered)
	return sdui.Tree(searchTree, items, selected)
}

func stepSession(sidebar []byte, by int, from string) string {
	items, selected, ok := sentTree(sidebar)
	if by == 0 || !ok {
		return ""
	}
	selected = cmp.Or(from, selected)
	ids := shownSessions(items)
	if len(ids) == 0 {
		return ""
	}
	at := slices.Index(ids, selected)
	if at < 0 && by < 0 {
		at = 0
	}
	return ids[((at+by)%len(ids)+len(ids))%len(ids)]
}

func findTree(n sdui.Node) (sdui.Node, bool) {
	if n.Type == "tree" && (n.ID == "sessions" || n.ID == searchTree) {
		return n, true
	}
	for _, c := range n.Children {
		if tree, ok := findTree(c); ok {
			return tree, true
		}
	}
	return sdui.Node{}, false
}

func shownSessions(items []sdui.TreeItem) []string {
	var ids []string
	for _, item := range items {
		if undup(item.ID) == item.ID && item.ID != awayPageID && !strings.HasPrefix(item.ID, groupPrefix) && !strings.HasPrefix(item.ID, mirrorPrefix) && !strings.HasPrefix(item.ID, hitPrefix) && !strings.HasPrefix(item.ID, repoPrefix) && !strings.HasPrefix(item.ID, runPrefix) {
			ids = append(ids, item.ID)
		}
		ids = append(ids, shownSessions(item.Children)...)
	}
	return ids
}

func hitSession(id string) (string, bool) {
	rest, ok := strings.CutPrefix(id, hitPrefix)
	if !ok {
		return "", false
	}
	session, _, _ := strings.Cut(rest, ":")
	return session, true
}

func sidebarTree(rows []sessionRow) ([]sessionRow, map[string][]sessionRow) {
	byID := make(map[string]bool, len(rows))
	open := make(map[string]bool, len(rows))
	for _, row := range rows {
		byID[row.Rec.ID] = true
		open[row.Rec.ID] = !row.Rec.closed()
	}
	kids := map[string][]sessionRow{}
	var roots []sessionRow
	for _, row := range rows {
		parent := row.Rec.ParentSession
		if n := row.Nest; n != nil {
			if !n.Shown {
				continue
			}
			parent = ""
			if open[n.Lander] {
				parent = n.Lander
			}
		}
		if parent != "" && byID[parent] {
			kids[parent] = append(kids[parent], row)
			continue
		}
		roots = append(roots, row)
	}
	return roots, kids
}

type treeTally struct {
	kids   map[string][]sessionRow
	oldest map[string]time.Time
	seen   map[string]bool
	open   int
}

func markRoots(roots []sessionRow, kids map[string][]sessionRow) map[string]time.Time {
	t := treeTally{kids: kids, oldest: map[string]time.Time{}, seen: map[string]bool{}}
	for i, row := range roots {
		clear(t.seen)
		t.open = 0
		t.walk(row)
		roots[i].Open = t.open
	}
	return t.oldest
}

func (t *treeTally) walk(row sessionRow) time.Time {
	t.seen[row.Rec.ID] = true
	t.open += row.Rec.OpenCount
	var at time.Time
	if needsYou(*row.Rec) {
		at = cmp.Or(row.Since, row.Rec.UpdatedAt)
	}
	for _, n := range []*runNeed{row.RunNeed, row.GateAsk} {
		if n == nil {
			continue
		}
		if at.IsZero() || n.Since.Before(at) {
			at = n.Since
		}
	}
	for _, kid := range t.kids[row.Rec.ID] {
		if t.seen[kid.Rec.ID] {
			continue
		}
		if k := t.walk(kid); !k.IsZero() && (at.IsZero() || k.Before(at)) {
			at = k
		}
	}
	if !at.IsZero() {
		t.oldest[row.Rec.ID] = at
	}
	return at
}

func compareSince(x, y time.Time) int {
	switch {
	case x.IsZero() || y.IsZero():
		return cmp.Compare(boolInt(x.IsZero()), boolInt(y.IsZero()))
	}
	return x.Compare(y)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func anyNeeds(rows []sessionRow, oldest map[string]time.Time) bool {
	return slices.ContainsFunc(rows, func(row sessionRow) bool { return !oldest[row.Rec.ID].IsZero() })
}

func nestedItem(row sessionRow, kids map[string][]sessionRow, collapsed map[string]bool, now time.Time, path map[string]bool, oldest map[string]time.Time) sdui.TreeItem {
	path[row.Rec.ID] = true
	defer delete(path, row.Rec.ID)
	var children, asides []sessionRow
	for _, kid := range kids[row.Rec.ID] {
		switch {
		case path[kid.Rec.ID]:
		case kid.Rec.isAside():
			asides = append(asides, kid)
		default:
			children = append(children, kid)
		}
	}
	item := sessionItem(row, descendantCount(row.Rec.ID, kids, map[string]bool{}), now)
	if row.Nest != nil {
		item = reviewItem(item, *row.Nest)
	}
	if row.Rec.isAside() {
		return asideItem(item, *row.Rec)
	}
	if entries := row.Rec.repoEntries(); len(entries) > 0 {
		item = taskParent(item, row, entries, children, kids, collapsed, now, path, oldest)
		if len(asides) > 0 && (item.Expanded || anyNeeds(asides, oldest)) {
			item.Children = append(item.Children, asideItems(row.Rec.ID, asides, kids, collapsed, now, path, oldest)...)
		}
		return item
	}
	ask, asks := gateAskItem(row)
	if len(children) == 0 && len(asides) == 0 && !asks {
		return item
	}
	item.HasChildren = true
	folded, ok := collapsed[expandPrefix+row.Rec.ID]
	item.Expanded = ok && !folded
	if !item.Expanded {
		if words := foldedWords(row, kids); words != "" {
			item.Detail, item.DetailTone, item.DetailFaint = words, statusTones[statusWaiting], false
		}
		return item
	}
	item.Children = append(runItems(children, row.Rec.ID, kids, collapsed, now, path, oldest), asideItems(row.Rec.ID, asides, kids, collapsed, now, path, oldest)...)
	if asks {
		item.Children = append([]sdui.TreeItem{ask}, item.Children...)
	}
	return item
}

func foldedWords(row sessionRow, kids map[string][]sessionRow) string {
	rec := *row.Rec
	if len(rec.repoEntries()) > 0 {
		if rec.closed() {
			return ""
		}
		var recs []*record
		for _, kid := range kids[rec.ID] {
			if !kid.Rec.isAside() {
				recs = append(recs, kid.Rec)
			}
		}
		if summary, urgent := repoSummary(rec, recs); urgent {
			return summary
		}
		return ""
	}
	n := needsBelow(rec.ID, kids, map[string]bool{})
	switch {
	case n == 0:
		return ""
	case !needsYou(rec):
		return foldedNeeds(n)
	case askHeaderWord(rec) == askHeaderWhy:
		return fmt.Sprintf(foldedBelow, askWriteWhy, n)
	}
	return fmt.Sprintf(foldedBelow, asksWord, n)
}

func needsBelow(id string, kids map[string][]sessionRow, seen map[string]bool) int {
	seen[id] = true
	n := 0
	for _, kid := range kids[id] {
		if seen[kid.Rec.ID] {
			continue
		}
		if needsYou(*kid.Rec) || kid.RunNeed != nil || kid.GateAsk != nil {
			n++
		}
		n += needsBelow(kid.Rec.ID, kids, seen)
	}
	return n
}

func foldedNeeds(n int) string {
	if n == 1 {
		return repoNeedsOne
	}
	return fmt.Sprintf(repoNeedsMany, n)
}

func gateAskItem(row sessionRow) (sdui.TreeItem, bool) {
	l, n := row.Landing, row.GateAsk
	if l == nil || n == nil || l.Run != n.Run {
		return sdui.TreeItem{}, false
	}
	return sdui.TreeItem{ID: runPrefix + n.Run, Label: fmt.Sprintf(reviewRoundLabel, max(l.Round, 1)), Icon: landingIcon, Tone: toneWarning, Detail: n.Text, DetailTone: toneWarning}, true
}

func asideItems(parent string, rows []sessionRow, kids map[string][]sessionRow, collapsed map[string]bool, now time.Time, path map[string]bool, oldest map[string]time.Time) []sdui.TreeItem {
	rows = slices.Clone(rows)
	slices.SortStableFunc(rows, func(x, y sessionRow) int { return startedFirst(*x.Rec, *y.Rec) })
	items := make([]sdui.TreeItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, nestedItem(row, kids, collapsed, now, path, oldest))
	}
	if len(items) < asidesFoldAt {
		return items
	}
	key := asidesKey + parent
	folded, ok := collapsed[key]
	needs := anyNeeds(rows, oldest)
	group := groupItem(key, fmt.Sprintf(asidesLabel, len(items)), asideIcon, items, ok && !folded || needs)
	group.Fixed = needs
	if needs {
		group.DetailTone = statusTones[statusWaiting]
	}
	return []sdui.TreeItem{group}
}

func asideItem(item sdui.TreeItem, rec record) sdui.TreeItem {
	state := asideState(rec)
	item.Icon, item.Detail, item.Tone, item.DetailTone, item.DetailFaint, item.Badges = asideIcon, asideDetails[state], "", "", false, nil
	if state == asideAsks {
		item.Tone, item.DetailTone = statusTones[statusWaiting], statusTones[statusWaiting]
	}
	item.Menu = slices.DeleteFunc(item.Menu, func(m sdui.MenuEntry) bool { return m.Action == actArchive })
	return item
}

func runItems(rows []sessionRow, scope string, kids map[string][]sessionRow, collapsed map[string]bool, now time.Time, path map[string]bool, oldest map[string]time.Time) []sdui.TreeItem {
	type entry struct {
		row  sessionRow
		run  *agentsapi.Run
		rows []sessionRow
	}
	var entries []*entry
	byRun := map[string]*entry{}
	for _, row := range rows {
		r := row.Rec.Run
		if r == nil {
			entries = append(entries, &entry{row: row})
			continue
		}
		e, ok := byRun[r.ID]
		if !ok {
			e = &entry{run: r}
			byRun[r.ID] = e
			entries = append(entries, e)
		}
		e.rows = append(e.rows, row)
	}
	items := make([]sdui.TreeItem, 0, len(entries))
	for _, e := range entries {
		if e.run == nil {
			items = append(items, nestedItem(e.row, kids, collapsed, now, path, oldest))
			continue
		}
		slices.SortStableFunc(e.rows, func(x, y sessionRow) int { return startedFirst(*x.Rec, *y.Rec) })
		nodes := make([]sdui.TreeItem, 0, len(e.rows))
		for _, row := range e.rows {
			item := nestedItem(row, kids, collapsed, now, path, oldest)
			item.Label = nodeLabel(*row.Rec)
			nodes = append(nodes, item)
		}
		folded, ok := collapsed[expandPrefix+runPrefix+e.run.ID]
		run := sdui.TreeItem{ID: runPrefix + e.run.ID, Label: cmp.Or(e.run.Title, graphRun), Icon: graphIcon, HasChildren: true, Open: openRun}
		run.Fixed = anyNeeds(e.rows, oldest)
		run.Expanded = ok && !folded || run.Fixed
		if run.Expanded {
			run.Children = nodes
		}
		run.Help = runActivity(e.rows, now)
		if rr := e.rows[0].RunRow; rr != nil {
			run.Help = rr.Detail
			run.Menu = runMenu(*rr)
			if rr.Pointer != "" {
				run.Detail = rr.Detail
			}
			if rr.NeedsYou {
				run.Tone = statusTones[statusWaiting]
			}
		} else if n := e.rows[0].RunNeed; n != nil {
			run.Help, run.Tone = n.Text, statusTones[statusWaiting]
		}
		items = append(items, run)
	}
	return items
}

func nodeLabel(rec record) string {
	label := cmp.Or(rec.Title, "New session")
	if rec.Run == nil || rec.Run.Title == "" {
		return label
	}
	return cmp.Or(strings.TrimPrefix(label, rec.Run.Title+" · "), label)
}

func runActivity(rows []sessionRow, now time.Time) string {
	var running bool
	var latest time.Time
	for _, row := range rows {
		if needsYou(*row.Rec) {
			return nodeLabel(*row.Rec) + " needs you"
		}
		running = running || row.Rec.Status == statusRunning || row.Children != ""
		if row.Rec.UpdatedAt.After(latest) {
			latest = row.Rec.UpdatedAt
		}
	}
	if running {
		return statusLabels[statusRunning]
	}
	return ago(latest, now)
}

func groupItem(key, label, icon string, children []sdui.TreeItem, expanded bool) sdui.TreeItem {
	item := sdui.TreeItem{ID: groupPrefix + key, Label: label, Icon: icon, Action: true, HasChildren: true, Expanded: expanded}
	if expanded {
		item.Children = children
	}
	return item
}

func descendantCount(id string, kids map[string][]sessionRow, seen map[string]bool) int {
	seen[id] = true
	n := 0
	for _, kid := range kids[id] {
		if !seen[kid.Rec.ID] && !kid.Rec.isAside() {
			n += 1 + descendantCount(kid.Rec.ID, kids, seen)
		}
	}
	return n
}

func sessionItem(row sessionRow, descendants int, now time.Time) sdui.TreeItem {
	rec := *row.Rec
	confirm := deleteConfirm
	if descendants > 0 {
		confirm = fmt.Sprintf(deleteTree, descendants)
	}
	var menu []sdui.MenuEntry
	if handoffRefused(rec) == nil {
		menu = append(menu, sdui.MenuEntry{Action: actHandoff, Label: "Hand Off to New Session"})
	}
	for _, n := range notifyMenu {
		if n.policy != cmp.Or(rec.Notify, notifyAll) {
			menu = append(menu, sdui.MenuEntry{Action: n.action, Label: n.label})
		}
	}
	if !rec.closed() {
		menu = append(menu, sdui.MenuEntry{Action: actClose, Label: "Close Session", Confirm: row.CloseAsk})
	}
	if canArchive(row) {
		menu = append(menu, sdui.MenuEntry{Action: actArchive, Label: archiveMenu})
	}
	if rec.closed() && ownsTask(rec) {
		menu = append(menu, sdui.MenuEntry{Action: actRestore, Label: restoreMenu})
	}
	menu = append(menu, sdui.MenuEntry{Action: actDelete, Label: "Delete Session", Confirm: confirm, Key: removeKey})
	display := displayStatus(rec, row.Children)
	icon := statusIcons[cmp.Or(closedGlyphs[rec.ClosedStatus], display)]
	tone := statusTones[display]
	if reviewRow(row) {
		icon = statusIcons[statusReview]
	}
	if display == statusError && rec.LimitWait.pausing() {
		icon, tone = pausedIcon, ""
	}
	words := tickingRowWords(row, now)
	if l := row.Landing; l != nil && l.Glyph != "" && display != statusError && display != statusAsks && !needsYou(rec) {
		icon, tone = l.Glyph, l.GlyphTone
	} else if words.Glyph != "" {
		icon, tone = words.Glyph, cmp.Or(words.GlyphTone, words.Tone)
	}
	var badges []sdui.HeaderBadge
	if rec.OpenCount > 0 && (display == statusDone || display == statusReview) {
		badges = append(badges, openBadge(rec.OpenCount))
	}
	if rec.Card != nil {
		if chip := cardChip(rec.Card, rec.Title); chip != "" {
			badges = append(badges, sdui.HeaderBadge{Text: chip, Outline: true})
		}
	}
	var mayAsk string
	if rec.MayAsk && display == statusDone && rec.OpenCount == 0 {
		mayAsk = mayAskDetail
	}
	return sdui.TreeItem{
		ID:         rec.ID,
		Label:      cmp.Or(rec.Title, "New session"),
		Detail:     words.Word,
		DetailTone: words.Tone,
		Icon:       icon,
		Tone:       tone,
		Menu:       menu,
		Badges:     badges,
		Offer:      offerMark(rec),
		Open:       openSessionPage,
		KeepFolded: true,
		Help:       strings.Join(nonEmpty(rowHelp(row), strings.Join(nonEmpty(afkDetail(rec), notifyLabels[row.Notify], tipActivity(row, now), mayAsk), " · "), strings.Join(nonEmpty(row.AgentWords, timeHelp(rec.UpdatedAt, now)), " · ")), "\n"),
	}
}

func offerMark(rec record) string {
	if rec.closed() || len(rec.Offers) == 0 {
		return ""
	}
	return offerRowHelp
}

type rowWords struct {
	Word      string
	Line      string
	Tone      string
	Glyph     string
	GlyphTone string
}

func tickingRowWords(row sessionRow, now time.Time) rowWords {
	rec := *row.Rec
	if !askHolding(rec) || rec.Status == statusError {
		return rowWordsOf(row)
	}
	word := fmt.Sprintf(askHoldWord, agentsapi.AskHoldLeft(rec.AskHoldUntil, now))
	return rowWords{Word: word, Line: word, Glyph: statusIcons[statusRunning], GlyphTone: statusTones[statusRunning]}
}

func rowWordsOf(row sessionRow) rowWords {
	rec := *row.Rec
	switch {
	case rec.closed():
		return rowWords{}
	case rec.Status == statusError && !rec.LimitWait.pausing():
		word := strings.Join(nonEmpty(failedWord, failureWord(rec.Error)), " · ")
		return rowWords{Word: word, Line: word, Tone: toneDanger}
	case rec.AskDocLine == askWriteWhy:
		return rowWords{Word: askWriteWhy, Line: askWriteWhy}
	}
	if word, tone := rowGateChip(row); word != "" {
		return rowWords{Word: word, Line: cmp.Or(row.Landing.Line, word), Tone: tone}
	}
	if o := row.Owner; o != nil {
		words := rowWords{Word: o.Word, Line: o.Line, Tone: o.Tone}
		if d := displayStatus(rec, row.Children); o.Waits && (d == statusDone || d == statusIdle) {
			words.Glyph = queueGlyph
		}
		return words
	}
	if docs := rec.OpenOnSelect; len(docs) > 0 {
		return rowWords{Word: docWord, Line: fmt.Sprintf(docWaitLine, docName(docs[0]))}
	}
	return rowWords{}
}

func docName(doc gatedDoc) string {
	return cmp.Or(doc.Title, filepath.Base(doc.Path))
}

func tipActivity(row sessionRow, now time.Time) string {
	act := rowActivity(row, now)
	if act == ago(row.Rec.UpdatedAt, now) {
		return ""
	}
	return act
}

func timeHelp(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format(clockForm) + " · " + ago(t, now)
}

func rowHelp(row sessionRow) string {
	if l := row.Landing; l != nil && (l.MacLine != "" || l.Glyph == trustGlyph && l.Line != "") {
		return cmp.Or(row.Rec.Title, "New session") + " · " + cmp.Or(l.MacLine, l.Line)
	}
	return ""
}

func rowGateChip(row sessionRow) (string, string) {
	l := row.Landing
	if l == nil || l.Asking && l.Ask == "" || needsYou(*row.Rec) || row.Rec.Status == statusError {
		return "", ""
	}
	return l.Words, l.Tone
}

func reviewRow(row sessionRow) bool {
	if row.Review == nil {
		return false
	}
	switch displayStatus(*row.Rec, row.Children) {
	case statusDone, statusIdle, statusReview:
		return true
	}
	return false
}

func rowActivity(row sessionRow, now time.Time) string {
	if reviewRow(row) {
		return row.Review.Short
	}
	return activity(row, now)
}

func afkDetail(rec record) string {
	if rec.AFK {
		return afkLabel
	}
	return ""
}

func displayStatus(rec record, children string) string {
	if display, ok := childDisplay[children]; ok {
		return display
	}
	if rec.AsksParent {
		return statusAsksParent
	}
	if needsYou(rec) && rec.Status == statusDone || rec.browserWaits() || rec.heldWaits() || len(rec.callRequests()) > 0 {
		return statusAsks
	}
	if rec.Review && rec.Status == statusDone {
		return statusReview
	}
	return rec.Status
}

func needsYou(rec record) bool {
	if rec.isAside() {
		return asideState(rec) == asideAsks
	}
	return rec.Status == statusWaiting && !rec.AsksParent || rec.Status == statusDone && rec.Asks && rec.ParentSession == "" && rec.Night == "" || rec.connectWaits() || rec.askWaits() || rec.askDocWaits() || rec.askNoDoc() || rec.taskWaits() || rec.gateWaits() || rec.browserWaits()
}

func activity(row sessionRow, now time.Time) string {
	rec := *row.Rec
	display := displayStatus(rec, row.Children)
	label := cmp.Or(statusLabels[display], rec.Status)
	if !rec.AskHoldUntil.IsZero() && !rec.closed() {
		return fmt.Sprintf(askHoldWord, agentsapi.AskHoldLeft(rec.AskHoldUntil, now))
	}
	if display == statusAsks && rec.askDocWaits() && rec.AskDocLine != "" {
		return rec.AskDocLine
	}
	switch display {
	case statusWaiting:
		if row.Asking {
			return statusLabels[statusAsks]
		}
		return label
	case childrenRunning, childrenWaiting, statusAsks, statusAsksParent, statusIdle, statusReview:
		return label
	case statusRunning:
		var parts []string
		if !row.Started.IsZero() {
			parts = append(parts, elapsed(now.Sub(row.Started)))
		}
		return cmp.Or(strings.Join(nonEmpty(append(parts, row.Activity)...), " · "), label)
	case statusError:
		return failureOf(rec).Word
	case statusClosed:
		if rec.AutoClosed {
			return autoClosedLabel
		}
	}
	return ago(rec.UpdatedAt, now)
}

func elapsed(d time.Duration) string {
	mins := int(d / time.Minute)
	switch {
	case mins < 1:
		return "<1 min"
	case mins < 60:
		return strconv.Itoa(mins) + " min"
	}
	return strconv.Itoa(mins/60) + " h " + strconv.Itoa(mins%60) + " min"
}

func ago(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + " min ago"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + " h ago"
	case d < 48*time.Hour:
		return "yesterday"
	}
	return t.Local().Format("Jan 2")
}

const (
	newWithNode = "newWith"
	newWithForm = "newWith/form"
	newWithKey  = "ctrl+cmd+n"
	blockedWord = "can't run here"
)
