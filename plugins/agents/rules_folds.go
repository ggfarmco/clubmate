package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	waitsOne  = "1 needs you"
	waitsMany = "%d need you"
)

type waitTally struct {
	kids map[string][]sessionRow
	rows map[string]bool
	asks map[runKey]bool
}

func waitsIn(rows []sessionRow, kids map[string][]sessionRow) int {
	t := waitTally{kids: kids, rows: map[string]bool{}, asks: map[runKey]bool{}}
	return t.sum(rows)
}

func waitsBelow(row sessionRow, kids map[string][]sessionRow) int {
	t := waitTally{kids: kids, rows: map[string]bool{row.Rec.ID: true}, asks: map[runKey]bool{}}
	return t.sum(kids[row.Rec.ID]) + t.ask(row.GateAsk)
}

func (t waitTally) sum(rows []sessionRow) int {
	n := 0
	for _, row := range rows {
		if t.rows[row.Rec.ID] {
			continue
		}
		t.rows[row.Rec.ID] = true
		n += ownWaits(*row.Rec) + failedRepos(*row.Rec) + t.ask(row.RunNeed) + t.ask(row.GateAsk) + t.sum(t.kids[row.Rec.ID])
	}
	return n
}

func (t waitTally) ask(n *runNeed) int {
	if n == nil || t.asks[keyOfRun(*n)] {
		return 0
	}
	t.asks[keyOfRun(*n)] = true
	return 1
}

func ownWaits(rec record) int {
	if len(rec.repoEntries()) == 0 {
		return boolInt(needsYou(rec))
	}
	n := 0
	if rec.Status == statusWaiting && !rec.AsksParent {
		n++
	}
	if rec.connectWaits() {
		n += len(rec.pendingRepos())
	}
	if rec.Task != nil && !rec.closed() {
		for _, r := range rec.Task.Repos {
			n += boolInt(r.Request != "")
		}
	}
	return max(n, boolInt(needsYouItself(rec)))
}

func failedRepos(rec record) int {
	if rec.Task == nil || rec.closed() {
		return 0
	}
	n := 0
	for _, r := range rec.Task.Repos {
		n += boolInt(r.Request == "" && r.State == landFailed)
	}
	return n
}

func needsWords(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return waitsOne
	}
	return fmt.Sprintf(waitsMany, n)
}

func treeWaits(n int) *sdui.TreeWaits {
	if n == 0 {
		return nil
	}
	return &sdui.TreeWaits{Count: n, Text: needsWords(n)}
}

func foldedWaits(row sessionRow, kids map[string][]sessionRow) *sdui.TreeWaits {
	rec := *row.Rec
	below := waitsBelow(row, kids)
	own := ownWaits(rec)
	switch {
	case len(rec.repoEntries()) > 0:
		return treeWaits(repoWaits(rec, below))
	case below == 0:
		return nil
	case own == 0:
		return treeWaits(below)
	}
	word := asksWord
	if askHeaderWord(rec) == askHeaderWhy {
		word = askWriteWhy
	}
	return &sdui.TreeWaits{Count: own + below, Text: fmt.Sprintf(foldedBelow, word, below)}
}

func foldedLine(row sessionRow, kids map[string][]sessionRow) (words, tone string) {
	if waits := foldedWaits(row, kids); waits != nil {
		return waits.Text, ""
	}
	return failedLine(*row.Rec, 0)
}

func failedLine(rec record, waits int) (words, tone string) {
	failed := failedRepos(rec)
	if waits > 0 || failed == 0 {
		return "", ""
	}
	return fmt.Sprintf(taskFailedFormat, failed), toneDanger
}

func repoWaits(rec record, below int) int {
	n := ownWaits(rec) + below
	if n > 0 {
		n += failedRepos(rec)
	}
	return n
}

type foldStep struct {
	Row  string
	Key  string
	Open bool
}

type foldFacts struct {
	index  macIndex
	asks   map[string]bool
	rows   map[string]*sessionRow
	up     map[string]string
	asides map[string]int
	runs   map[string]string
	under  map[string]string
}

func foldFactsOf(l listRows, runs []agentsapi.RunRow, mac macIndex) foldFacts {
	byRun := runsByID(runs)
	index := infoIndex(l.infos)
	f := foldFacts{index: mac, asks: asksOf(inboxOf(l.infos)), rows: make(map[string]*sessionRow, len(l.recs)), up: map[string]string{}, asides: map[string]int{}, runs: map[string]string{}, under: map[string]string{}}
	for _, info := range l.infos {
		if info.Kind == kindRun && info.RowUnder != "" {
			f.under[info.ID] = info.RowUnder
		}
	}
	rows := make([]sessionRow, 0, len(l.recs))
	for _, rec := range l.recs {
		row := sessionRow{Rec: rec, RunRow: byRun[runID(*rec)]}
		if i, ok := index[rec.ID]; ok {
			row.pausedAs(l.infos[i])
		}
		if n, ok := l.nests[rec.ID]; ok {
			nested := n
			row.Nest = &nested
		}
		rows = append(rows, row)
		f.rows[rec.ID] = &rows[len(rows)-1]
	}
	open := openByID(rows)
	var roots []*record
	for i := range rows {
		rec := rows[i].Rec
		switch parent, shown := treeParent(&rows[i], open); {
		case !shown:
		case parent == "":
			roots = append(roots, rec)
		default:
			f.up[rec.ID] = parent
			f.asides[parent] += boolInt(rec.isAside())
			f.step(rec)
		}
	}
	for _, rec := range roots {
		f.step(rec)
	}
	return f
}

func (f foldFacts) step(rec *record) {
	run := runID(*rec)
	if _, ok := f.runs[run]; run != "" && (!ok || !rec.closed()) {
		f.runs[run] = rec.ID
	}
}

func (row *sessionRow) pausedAs(info sessionInfo) {
	if info.PausedUntil != nil {
		row.Group, row.Until, row.InCron = info.Group, *info.PausedUntil, info.pausedInCron
	}
}

func (row sessionRow) listGroup() (key, fold string) {
	switch {
	case row.Group == groupPaused:
		return pausedKey + strconv.FormatInt(row.Until, 10), pausedKey
	case row.RunRow != nil && row.RunRow.ListGroupKey == runsListGroup:
		return runsGroupKey, runsGroupKey
	}
	group := groupOf(row.Rec)
	return group, group
}

func (f foldFacts) over(id string) []foldStep {
	steps, sources := f.path(id), f.index.sourceRows(f.asks)
	for i, step := range steps {
		steps[i].Key = cmp.Or(sources[step.Row], step.Key)
	}
	return steps
}

func (f foldFacts) path(id string) []foldStep {
	page := strings.HasPrefix(id, runPrefix)
	if lander, ok := f.under[runOf(id)]; page && ok {
		return append(f.path(lander), f.parent(lander))
	}
	needs := foldStep{Row: groupPrefix + inboxNeedsKey, Key: inboxFoldKey, Open: true}
	entry := runPrefix + runOf(id)
	if page {
		if f.asks[entry] {
			return []foldStep{needs}
		}
		id = f.runs[runOf(id)]
	}
	row, ok := f.rows[id]
	if !ok {
		return f.index.stepsToRun(entry, f.asks)
	}
	var steps []foldStep
	home := func(first ...foldStep) []foldStep {
		slices.Reverse(steps)
		return append(first, steps...)
	}
	seen := map[string]bool{}
	for {
		rec := row.Rec
		seen[rec.ID] = true
		if f.asks[rec.ID] && !page {
			return home(needs)
		}
		if run := runPrefix + runID(*rec); rec.Run != nil && !page {
			steps = append(steps, foldStep{Row: run, Key: expandPrefix + run})
			if f.asks[run] {
				return home(needs)
			}
		}
		page = false
		parent, nested := f.up[rec.ID]
		if !nested || seen[parent] {
			break
		}
		if rec.isAside() && f.asides[parent] >= asidesFoldAt {
			steps = append(steps, foldStep{Row: groupPrefix + asidesKey + parent, Key: asidesKey + parent})
		}
		row = f.rows[parent]
		steps = append(steps, f.parent(parent))
	}
	u := f.index.byRoot[row.Rec.ID]
	if u == nil {
		u = macUnitOf(row.Rec, nil, nil, closedIndex{})
	}
	return home(f.index.stepsTo(u, f.asks)...)
}

func (f foldFacts) parent(id string) foldStep {
	row, ok := f.rows[id]
	return foldStep{Row: id, Key: expandPrefix + id, Open: ok && len(row.Rec.repoEntries()) > 0 && !row.Rec.closed()}
}

func unfolds(steps []foldStep, collapsed map[string]bool) map[string]bool {
	out := map[string]bool{}
	for _, step := range steps {
		folded, stored := collapsed[step.Key]
		if folded || !stored && !step.Open {
			out[step.Key] = false
		}
	}
	if len(steps) > 0 {
		maps.Copy(out, closedLists(collapsed, steps[0].Key))
	}
	return out
}

func closedLists(collapsed map[string]bool, but string) map[string]bool {
	out := map[string]bool{}
	for _, key := range macLists {
		if folded, ok := collapsed[string(key)]; string(key) != but && ok && !folded {
			out[string(key)] = true
		}
	}
	return out
}

func foldedOver(items []sdui.TreeItem, steps []foldStep) string {
	for _, step := range steps {
		if item, ok := treeItem(items, step.Row); ok && item.HasChildren && !item.Expanded {
			return item.ID
		}
	}
	return ""
}

func treeItem(items []sdui.TreeItem, id string) (sdui.TreeItem, bool) {
	for _, item := range items {
		if item.ID == id {
			return item, true
		}
		if found, ok := treeItem(item.Children, id); ok {
			return found, true
		}
	}
	return sdui.TreeItem{}, false
}

func showsRow(items []sdui.TreeItem, id string) bool {
	return slices.ContainsFunc(items, func(item sdui.TreeItem) bool {
		return item.ID == id || item.MirrorOf == id || showsRow(item.Children, id)
	})
}
