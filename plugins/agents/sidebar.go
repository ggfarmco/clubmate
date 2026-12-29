package main

import (
	"clubmate/plugins/agents/graphs"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"cmp"
	"context"
	"fmt"
	"os"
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
	pausedKey    = "paused:"
	pausedTitle  = "paused until %s"
	pausedWord   = "paused"
	olderKey     = "older:"
	olderTitle   = "Older"
	olderIcon    = "clock.arrow.circlepath"
	closedBatch  = 25
	closedMore   = "Show %d more"
	closedLeft   = "Show %d more · %d left"
	serviceIcon  = "gearshape.2"
	runPrefix    = "run:"
	runsGroupKey = "runs:"
	runsTitle    = "Runs"
	graphIcon    = "point.3.connected.trianglepath.dotted"
	graphRun     = "Graph run"

	noSessions = "No agent sessions"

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
	Menu       *objectFacts
	Branch     string
	Detached   bool
	Permission bool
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
	Owner      *queueOwned
	AgentWords string
}

type sidebarPlus struct {
	picker sdui.Node
	runs   []agentsapi.RunRow
	dock   []agentsapi.DockRow
	gates  []sdui.TreeItem
	counts gateCount
	index  macIndex
	more   map[string]int
	away   *awayEntry
	over   func(id string) []foldStep

	inboxMore map[string]bool
	label     func(worktree, branch string) string
}

const (
	sessionsTree    = "sessions"
	removeKey       = "cmd+delete"
	actRemoveRun    = "removeRun"
	openRun         = "run"
	openSessionPage = "session"
	openAwayPage    = "page"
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

func (plus sidebarPlus) treeDock() []sdui.TreeDock {
	var out []sdui.TreeDock
	for _, d := range plus.dock {
		if d.ID == dockTimes {
			out = append(out, sdui.TreeDock{ID: d.ID, Label: d.Label, Icon: d.Icon, Detail: d.Detail, State: d.State, Attention: d.Attention, Cap: dockCap, Open: timesPageID, Activity: pageActivityID(timesPageID)})
		}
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

func (plus sidebarPlus) selectedIn(items []sdui.TreeItem, selected string) string {
	if plus.over == nil || selected == "" {
		return ""
	}
	if _, home := treeItem(items, selected); home {
		return ""
	}
	return foldedOver(onScreen(items), plus.over(selected))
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

func failedHome(rows []sessionRow) map[string]bool {
	out := map[string]bool{}
	for _, row := range rows {
		if failedRepos(*row.Rec) > 0 {
			out[row.Rec.ID] = true
		}
	}
	return out
}

func pointHome(items []sdui.TreeItem, asks, failed map[string]bool) {
	for i := range items {
		switch {
		case !asks[items[i].ID]:
		case items[i].Waits != nil:
			if strings.HasPrefix(items[i].Waits.Text, asksWord) || strings.HasPrefix(items[i].ID, runPrefix) {
				items[i].Tone = ""
			}
		case failed[items[i].ID] && !items[i].Expanded:
			items[i].Tone = ""
		default:
			items[i].Detail, items[i].DetailTone, items[i].DetailFaint, items[i].Tone = asksWord, "", false, ""
		}
		pointHome(items[i].Children, asks, failed)
	}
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

func foldKey(id string) string {
	if wt, ok := strings.CutPrefix(id, groupPrefix); ok {
		if wt == inboxNeedsKey {
			return inboxFoldKey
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

func stepSession(sidebar []byte, by int, from string) string {
	sent, ok := sentTree(sidebar)
	if by == 0 || !ok {
		return ""
	}
	selected := cmp.Or(from, sent.selected)
	ids := shownSessions(onScreen(sent.items))
	if len(ids) == 0 {
		return ""
	}
	at := slices.Index(ids, selected)
	switch {
	case at >= 0:
	case selected == sent.selected && sent.selectedIn != "":
		at = hiddenPlace(sent, ids, by)
	case by < 0:
		at = 0
	}
	return ids[((at+by)%len(ids)+len(ids))%len(ids)]
}

func hiddenPlace(sent listSent, ids []string, by int) int {
	at := slices.Index(ids, sent.selectedIn) + 1
	if at == 0 {
		at = len(shownSessions(rowsBefore(onScreen(sent.items), sent.selectedIn)))
	}
	if by > 0 {
		at--
	}
	return at
}

func rowsBefore(items []sdui.TreeItem, id string) []sdui.TreeItem {
	before, _ := cutTree(items, id)
	return before
}

func cutTree(items []sdui.TreeItem, id string) ([]sdui.TreeItem, bool) {
	for i, item := range items {
		if item.ID == id {
			return items[:i], true
		}
		if children, found := cutTree(item.Children, id); found {
			out := slices.Clone(items[:i+1])
			out[i].Children = children
			return out, true
		}
	}
	return items, false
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
		if agentsapi.Valid(item.ID) {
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
	open := openByID(rows)
	sizes := map[string]int{}
	total := 0
	for i := range rows {
		if parent, shown := treeParent(&rows[i], open); shown {
			sizes[parent]++
			total++
		}
	}
	buf := make([]sessionRow, total)
	kids := make(map[string][]sessionRow, len(sizes))
	at := 0
	for parent, n := range sizes {
		kids[parent] = buf[at : at : at+n]
		at += n
	}
	for i := range rows {
		if parent, shown := treeParent(&rows[i], open); shown {
			kids[parent] = append(kids[parent], rows[i])
		}
	}
	roots := kids[""]
	delete(kids, "")
	return roots, kids
}

type treeTally struct {
	kids map[string][]sessionRow
	seen map[string]bool
	open int
}

func markRoots(roots []sessionRow, kids map[string][]sessionRow) {
	t := treeTally{kids: kids, seen: map[string]bool{}}
	for i, row := range roots {
		clear(t.seen)
		t.open = 0
		t.walk(row)
		roots[i].Open = t.open
	}
}

func (t *treeTally) walk(row sessionRow) {
	t.seen[row.Rec.ID] = true
	t.open += row.Rec.OpenCount
	for _, kid := range t.kids[row.Rec.ID] {
		if !t.seen[kid.Rec.ID] {
			t.walk(kid)
		}
	}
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

func nestedItem(row sessionRow, kids map[string][]sessionRow, collapsed map[string]bool, now time.Time, path map[string]bool) sdui.TreeItem {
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
	item := sessionItem(row, now)
	if row.Nest != nil {
		item = reviewItem(item, *row.Nest)
	}
	if row.Rec.isAside() {
		return asideItem(item, *row.Rec)
	}
	if entries := row.Rec.repoEntries(); len(entries) > 0 {
		item = taskParent(item, row, entries, children, kids, collapsed, now, path)
		if len(asides) > 0 && item.Expanded {
			item.Children = append(item.Children, asideItems(row.Rec.ID, asides, kids, collapsed, now, path)...)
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
		if item.Waits = foldedWaits(row, kids); item.Waits != nil {
			item.Detail, item.DetailTone, item.DetailFaint = "", "", false
		}
		return item
	}
	item.Children = append(runItems(children, row.Rec.ID, kids, collapsed, now, path), asideItems(row.Rec.ID, asides, kids, collapsed, now, path)...)
	if asks {
		item.Children = append([]sdui.TreeItem{ask}, item.Children...)
	}
	return item
}

func gateAskItem(row sessionRow) (sdui.TreeItem, bool) {
	l, n := row.Landing, row.GateAsk
	if l == nil || n == nil || l.Run != n.Run {
		return sdui.TreeItem{}, false
	}
	return sdui.TreeItem{ID: runPrefix + n.Run, Label: fmt.Sprintf(reviewRoundLabel, max(l.Round, 1)), Icon: landingIcon, Tone: toneWarning, Detail: n.Text, DetailTone: toneWarning}, true
}

func asideItems(parent string, rows []sessionRow, kids map[string][]sessionRow, collapsed map[string]bool, now time.Time, path map[string]bool) []sdui.TreeItem {
	rows = slices.Clone(rows)
	slices.SortStableFunc(rows, func(x, y sessionRow) int { return startedFirst(*x.Rec, *y.Rec) })
	items := make([]sdui.TreeItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, nestedItem(row, kids, collapsed, now, path))
	}
	if len(items) < asidesFoldAt {
		return items
	}
	key := asidesKey + parent
	folded, ok := collapsed[key]
	group := groupItem(key, fmt.Sprintf(asidesLabel, len(items)), asideIcon, items, ok && !folded)
	return []sdui.TreeItem{withWaits(group, rows, kids)}
}

func asideItem(item sdui.TreeItem, rec record) sdui.TreeItem {
	state := asideState(rec)
	item.Icon, item.Detail, item.Tone, item.DetailTone, item.DetailFaint, item.Badges = asideIcon, asideDetails[state], "", "", false, nil
	if state == asideAsks {
		item.Tone, item.DetailTone = statusTones[statusWaiting], statusTones[statusWaiting]
	}
	return item
}

func runItems(rows []sessionRow, scope string, kids map[string][]sessionRow, collapsed map[string]bool, now time.Time, path map[string]bool) []sdui.TreeItem {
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
			items = append(items, nestedItem(e.row, kids, collapsed, now, path))
			continue
		}
		slices.SortStableFunc(e.rows, func(x, y sessionRow) int { return startedFirst(*x.Rec, *y.Rec) })
		nodes := make([]sdui.TreeItem, 0, len(e.rows))
		for _, row := range e.rows {
			item := nestedItem(row, kids, collapsed, now, path)
			item.Label = nodeLabel(*row.Rec)
			nodes = append(nodes, item)
		}
		folded, ok := collapsed[expandPrefix+runPrefix+e.run.ID]
		run := sdui.TreeItem{ID: runPrefix + e.run.ID, Label: cmp.Or(e.run.Title, graphRun), Icon: graphIcon, HasChildren: true, Open: openRun}
		run.Expanded = ok && !folded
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
		if run = withWaits(run, e.rows, kids); run.Waits != nil {
			run.Detail = ""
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

func withWaits(item sdui.TreeItem, rows []sessionRow, kids map[string][]sessionRow) sdui.TreeItem {
	if !item.Expanded {
		item.Waits = treeWaits(waitsIn(rows, kids))
	}
	return item
}

func sessionItem(row sessionRow, now time.Time) sdui.TreeItem {
	rec := *row.Rec
	display := displayStatus(rec, row.Children)
	words := tickingRowWords(row, now)
	word, tone := words.Word, words.Tone
	switch {
	case word != "":
	case display == statusError && rec.LimitWait.pausing():
		word = pausedWord
	default:
		word = strings.ToLower(cmp.Or(statusLabels[display], rec.Status))
		if tone = statusTones[display]; tone == statusTones[statusRunning] {
			tone = ""
		}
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
	icon := statusIcons[display]
	if row.Permission {
		icon = "hand.raised"
	}
	var mayAsk string
	if rec.MayAsk && display == statusDone && rec.OpenCount == 0 {
		mayAsk = mayAskDetail
	}
	return sdui.TreeItem{
		ID:         rec.ID,
		Label:      cmp.Or(rec.Title, "New session"),
		Detail:     word,
		TouchIcon:  icon,
		DetailTone: tone,
		Menu:       row.menu(),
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
	if d := displayStatus(rec, row.Children); rec.cardTalk() != nil && (d == statusDone || d == statusIdle) {
		return rowWords{Glyph: agentsapi.TalkIcon}
	}
	if docs := rec.UnreadDocs; len(docs) > 0 {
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
	return needsYouItself(rec) || !rec.isAside() && rec.taskWaits()
}

func needsYouItself(rec record) bool {
	if rec.quiet() {
		return false
	}
	if rec.isAside() {
		return asideState(rec) == asideAsks
	}
	return rec.Status == statusWaiting && !rec.AsksParent || rec.Status == statusDone && rec.Asks && rec.ParentSession == "" && rec.Night == "" || rec.connectWaits() || rec.askWaits() || rec.askDocWaits() || rec.askNoDoc() || rec.gateWaits() || rec.browserWaits()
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

type listRoutes struct {
	chat         *chatRoutes
	inFolders    func(context.Context, pluginsdk.Workspace, string) bool
	refs         func(string) []*record
	closedIndex  func(workspaceID string, recs []*record, runs []graphs.RunSnapshot) closedIndex
	infosOf      func(workspaceID string, recs []*record, skip rowSkip) listRows
	graphState   func(ctx context.Context, workspace string, l listRows, runs []graphs.RunSnapshot) graphState
	spaceFolders func(ctx context.Context, w pluginsdk.Workspace) spaceFolders
	rowTools     func(w pluginsdk.Workspace) rowTools
	sessionRow   func(ctx context.Context, rec record, children string) sessionRow
	objectFacts  func(m menuSources, row sessionRow) *objectFacts
	firstScreen  func(ctx context.Context, workspace pluginsdk.Workspace, empty, phone bool) firstScreen
	search       func(workspaceID, query string) []textsearch.Result
	pickFirst    func(ctx context.Context, agentID string) error
	runSetupFix  func(context.Context, string) error
	firstAct     func(ctx context.Context, ev pluginsdk.UIEvent) error
	host         *pluginsdk.Host
	graphs       *graphs.Engine
	news         *newsWire
}

func (a listRoutes) sessionsScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	ws := r.WorkspaceID
	w, err := a.host.GetWorkspace(ctx, ws)
	if err != nil {
		return sdui.Screen{}, err
	}
	home, _, _ := workRoot(w)
	all := a.refs(ws)
	order := groupKeys(all, home)
	runs := a.graphs.Runs(ws)
	closed := a.closedIndex(ws, all, runs)
	index := macIndexOf(all, closed, runs)
	skip := closed.skipQuiet()
	skip.guest = pluginsdk.AskedBy(ctx) != ""
	l := a.infosOf(ws, all, skip)
	graphs := a.graphState(ctx, ws, l, runs)
	plus := graphs.plus(nil)
	plus.index = index
	if !skip.guest {
		plus.away = awayEntryOf(a.news.View(ws))
	}
	folders, tools := a.spaceFolders(ctx, w), a.rowTools(w)
	plus.label = folders.label
	menus := menuSourcesOf(all, tools, folders)
	infoAt, byRun, nest := infoIndex(l.infos), runsByID(graphs.runs), nestsOf(all)
	rows := make([]sessionRow, 0, len(all))
	for _, rec := range all {
		// Closed history needs neither a live process nor a Git lookup.
		row := sessionRow{Rec: rec, Children: l.children[rec.ID], Branch: rec.ClosedBranch, AgentWords: rowAgentWords(*rec)}
		if !skip.skips(rec.ID) {
			row = a.sessionRow(ctx, *rec, l.children[rec.ID])
			if i, ok := infoAt[rec.ID]; ok {
				row.pausedAs(l.infos[i])
				row.Owner = l.infos[i].QueueOwner
				pending := l.infos[i].PendingSummary
				row.Permission = pending != nil && pending.Kind == entryPermission
			}
			row.Menu = a.objectFacts(menus, row)
			row.Menu.ContextOpen = false
		} else {
			row.Menu = &objectFacts{Rec: *rec, Descendants: menus.descendants(rec.ID, map[string]bool{})}
		}
		row.attachNeeds(l.needs, nest)
		if rec.Run != nil {
			row.RunRow = byRun[rec.Run.ID]
		}
		rows = append(rows, row)
	}
	roots, kids := sidebarTree(rows)
	inbox := inboxOf(l.infos)
	d := newMacDraw(rows, roots, kids, inbox, plus)
	d.now, d.home = time.Now(), home
	d.history = r.Params["history"]
	tree := sdui.WithPickLocal(d.completeTree(rows, inbox, order))
	var open int
	for _, info := range l.infos {
		if !info.closed() {
			open += info.OpenCount
		}
	}
	if open > 0 {
		plus.dock = append([]agentsapi.DockRow{countRow("open", "Open items", "tray", open)}, plus.dock...)
		tree.Props["phoneDock"] = plus.dock
	}
	field := sdui.WithLive(sdui.TextField(searchNode, "", "Search sessions"))
	field.On = map[string]sdui.Action{sdui.OnSubmit: sdui.Event(actSearch)}
	add := sdui.WithShortcut(sdui.WithHiddenButton(sdui.Button(newWithNode, pickerLabel, "chevron.down")), newWithKey)
	add.Right = contract.RightAgentPrompt
	add.On = map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoPresent, Route: routeNew}}
	body := []sdui.Node{add, foldersView(w, folders, folders.uses(roots, order), tools)}
	if len(rows) > 0 {
		body = append(body, field)
	} else if items, ok := tree.Props["items"].([]sdui.TreeItem); ok && len(items) == 0 {
		body = append(body, sdui.WithID(sdui.Empty(noSessions), "noSessions"))
	}
	body = append(body, tree)
	if len(rows) == 0 {
		first := a.firstScreen(ctx, w, true, false)
		node := first.node()
		firstActions(&node)
		body = append(body, node)
	}
	return sdui.Screen{Tree: sdui.VStack(body...), Meta: sdui.ScreenMeta{Title: "Agents"}}, nil
}
