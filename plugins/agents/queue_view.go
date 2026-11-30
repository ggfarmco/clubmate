package main

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	landLinePrefix  = "lq:"
	queueGlyph      = "arrow.down.to.line"
	queueBranchIcon = "arrow.triangle.branch"
	queueTitle      = "%s → %s"
	queueInLine     = "%d in line"
	queueTrainWord  = "merge train"
	queueNeedYou    = "%d %s you"
	queueLineText   = "%s of %d in line · %s"
	queueShares     = "Shares %s with %s"
	queueAlso       = "Also changes"
	queueOwnedLine  = "%s · %s → %s"
	gatesMoreID     = "gate-more"
	gatesMore       = "%d more %s · nothing in line"
	gatesIdle       = "%s · nothing in line"
	queueUserEdits  = "Edits by the user"
	queueRemoveAsk  = "Remove this landing from the line? The session and its branch stay."
	markCarried     = "carried"
	markKept        = "Review kept"
	markKeptHelp    = "Review kept: %s moved in other files only"
	markAhead       = "ahead"
	markAheadLabel  = "Reviewed ahead"
	markAheadHelp   = "Reviewed ahead on the tree %s holds after the landing before it lands"

	headReviewing  = "reviewing"
	headTesting    = "testing"
	headCommitting = "committing"
	headFailed     = "failed"

	wordReviewing = "reviewing"
	wordTesting   = "testing"
	wordLanding   = "landing"
	wordInBlock   = "blocked"
	wordReady     = "ready"

	glyphRunning = "play.circle"
	glyphFailed  = "xmark.circle"
	glyphAsking  = "exclamationmark.circle"
	glyphBlocked = "minus.circle"
	glyphReady   = "circle.inset.filled"
	glyphWaits   = "circle"

	whyReviewing  = "review runs on the branch as it is now"
	whyTesting    = "tests run before it commits"
	whyCommitting = "every action is off until it is in"
	whyTurn       = "its turn: it calls git_land"
	whyFailed     = "its review or tests failed; the agent fixes it"
	whyAsking     = "waits for your yes"
	whyReady      = "waits for the head to land"
	whyPassed     = "passed once; waits until it calls git_land again"
	whyConflicts  = "conflicts with the tip; rebase before its turn"
	whyWaits      = "waits for its turn"

	queueActUp     = "up"
	queueActDown   = "down"
	queueActSkip   = "skip"
	queueActOpen   = "open"
	queueActRemove = "remove"

	actQueuePlace  = "queuePlace"
	actQueueUp     = "queueUp"
	actQueueDown   = "queueDown"
	actQueueSkip   = "queueSkip"
	actQueueOpen   = "queueOpen"
	actQueueRemove = "queueRemove"
)

var queueMenuActions = map[string]string{
	queueActUp:     actQueueUp,
	queueActDown:   actQueueDown,
	queueActSkip:   actQueueSkip,
	queueActOpen:   actQueueOpen,
	queueActRemove: actQueueRemove,
}

type queueAction struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Enabled bool   `json:"enabled"`
	To      int    `json:"to,omitempty"`
	Confirm string `json:"confirm,omitempty"`
	Divider bool   `json:"divider,omitempty"`
}

type queueMark struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Help  string `json:"help"`
}

type queueFileGroup struct {
	Title  string   `json:"title"`
	Shared bool     `json:"shared,omitempty"`
	Files  []string `json:"files"`
}

func entryLook(state, step string, needs bool) (string, string, string) {
	switch state {
	case queueHead:
		switch step {
		case headReviewing:
			return wordReviewing, glyphRunning, toneAccent
		case headTesting:
			return wordTesting, glyphRunning, toneAccent
		case headFailed:
			return wordFailed, glyphFailed, toneDanger
		}
		return wordLanding, glyphRunning, toneAccent
	case queueAsks:
		return wordAsking, glyphAsking, toneWarning
	case queueBlocked:
		if needs {
			return wordInBlock, glyphBlocked, toneWarning
		}
		return wordInBlock, glyphBlocked, ""
	case queueReady:
		return wordReady, glyphReady, ""
	}
	return wordWaits, glyphWaits, ""
}

func entryWhy(e queueEntry, step string) string {
	switch e.State {
	case queueHead:
		switch step {
		case headReviewing:
			return whyReviewing
		case headTesting:
			return whyTesting
		case headCommitting:
			return whyCommitting
		case headFailed:
			return whyFailed
		}
		return whyTurn
	case queueAsks:
		return whyAsking
	case queueReady:
		return whyReady
	case queueWaiting:
		switch {
		case e.Passed:
			return whyPassed
		case !e.Clean && e.Mode == queueModeBranch:
			return whyConflicts
		}
		return whyWaits
	}
	return ""
}

func (a *app) headStep(q landQueue, e queueEntry) string {
	s := a.session(e.Session)
	if s == nil || e.State != queueHead {
		return ""
	}
	st := s.landReview(q.Into, e.Source)
	if _, ok := a.reviewing(e.Session, st); ok {
		return headReviewing
	}
	if a.checking(st) {
		return headTesting
	}
	if st.Tree == "" || st.Tree != e.Tree {
		return ""
	}
	switch st.Last {
	case gateApproved:
		return headCommitting
	case gateChanges:
		return headFailed
	}
	return ""
}

func (a *app) entryMarks(q landQueue, e queueEntry) []queueMark {
	s := a.session(e.Session)
	if s == nil || e.Mode != queueModeBranch {
		return []queueMark{}
	}
	if h := q.head(); h >= 0 && q.entry(e.ID) == h+1 && a.aheadShown() && aheadValid(q.Entries[h], e) {
		return []queueMark{{ID: markAhead, Label: markAheadLabel, Help: fmt.Sprintf(markAheadHelp, q.Into)}}
	}
	st := s.landReview(q.Into, e.Source)
	if st.Carried == "" || st.Last != gateApproved || st.Tree == "" || st.Tree != e.Tree {
		return []queueMark{}
	}
	return []queueMark{{ID: markCarried, Label: markKept, Help: fmt.Sprintf(markKeptHelp, q.Into)}}
}

func ordinal(n int) string {
	suffix := "th"
	switch n % 10 {
	case 1:
		suffix = "st"
	case 2:
		suffix = "nd"
	case 3:
		suffix = "rd"
	}
	if n%100 >= 11 && n%100 <= 13 {
		suffix = "th"
	}
	return strconv.Itoa(n) + suffix
}

func dressQueue(row *queueRow, steps map[string]string) {
	n := len(row.Entries)
	needs := 0
	for i := range row.Entries {
		e := &row.Entries[i]
		e.Word, e.Glyph, e.Tone = entryLook(e.State, steps[e.ID], e.NeedsYou)
		e.Line = fmt.Sprintf(queueLineText, ordinal(e.Place), n, e.Word)
		e.Actions = entryActions(row.Entries, i, steps)
		e.FileGroups = fileGroups(row.Entries, i)
		if e.Marks == nil {
			e.Marks = []queueMark{}
		}
		if e.NeedsYou {
			needs++
		}
	}
	row.Title = fmt.Sprintf(queueTitle, cmp.Or(filepath.Base(row.Repo), row.Repo), row.Into)
	row.Glyph = queueGlyph
	row.Detail = fmt.Sprintf(queueInLine, row.inLine())
	if needs > 0 {
		row.Detail, row.DetailTone = fmt.Sprintf(queueNeedYou, needs, plural(needs, "needs", "need")), toneWarning
	}
}

func entryActions(entries []queueEntryRow, i int, steps map[string]string) []queueAction {
	e := entries[i]
	n := len(entries)
	committing := func(j int) bool { return steps[entries[j].ID] == headCommitting }
	movable := e.Mode != queueModeDirty && !committing(i)
	up := movable && i > 0 && entries[i-1].Mode != queueModeDirty && !committing(i-1) && (e.Mode != queueModeBranch || entries[i-1].Mode == queueModeBranch)
	down := movable && i < n-1 && (e.Mode == queueModeBranch || entries[i+1].Mode != queueModeBranch)
	return []queueAction{
		{ID: queueActUp, Label: "Move up", Enabled: up, To: max(i, 1)},
		{ID: queueActDown, Label: "Move down", Enabled: down, To: min(i+2, n)},
		{ID: queueActSkip, Label: "Skip once", Enabled: down},
		{ID: queueActOpen, Label: "Open session", Enabled: e.Session != "" && !committing(i), Divider: true},
		{ID: queueActRemove, Label: "Remove from line", Enabled: movable, Confirm: queueRemoveAsk, Divider: true},
	}
}

func fileGroups(entries []queueEntryRow, i int) []queueFileGroup {
	e := entries[i]
	var out []queueFileGroup
	shared := map[string]bool{}
	for _, oid := range e.Overlaps {
		j := slices.IndexFunc(entries, func(o queueEntryRow) bool { return o.ID == oid })
		if j < 0 {
			continue
		}
		var files []string
		for _, f := range e.Files {
			if slices.Contains(entries[j].Files, f) {
				files = append(files, f)
				shared[f] = true
			}
		}
		if len(files) > 0 {
			out = append(out, queueFileGroup{Title: fmt.Sprintf(queueShares, counted(len(files), "file"), entries[j].Title), Shared: true, Files: files})
		}
	}
	rest := slices.DeleteFunc(slices.Clone(e.Files), func(f string) bool { return shared[f] })
	if len(rest) > 0 {
		out = append(out, queueFileGroup{Title: queueAlso, Files: rest})
	}
	if out == nil {
		return []queueFileGroup{}
	}
	return out
}

func (a *app) queueOwner(q landQueue, recs []record) string {
	if q.Target == "" || q.Target == q.Repo {
		return ""
	}
	inLine := map[string]bool{}
	for _, e := range q.Entries {
		if e.Mode != queueModeDirty {
			inLine[e.Session] = true
		}
	}
	owner := ""
	var best record
	for _, rec := range recs {
		if rec.Worktree != q.Target || rec.closed() || rec.restricted() || inLine[rec.ID] || rec.GateFor != nil {
			continue
		}
		if owner == "" || startedFirst(rec, best) < 0 {
			owner, best = rec.ID, rec
		}
	}
	return owner
}

func (a *app) queueTrees(workspaceID string, recs []record) []queueRow {
	out := []queueRow{}
	for _, q := range a.queueList() {
		if !a.queueInWorkspace(q, workspaceID) {
			continue
		}
		row := a.queueRowOf(q, time.Now().UTC())
		row.Owner = a.queueOwner(q, recs)
		withSessionState(&row, recs)
		out = append(out, row)
	}
	return out
}

func withSessionState(row *queueRow, recs []record) {
	byID := make(map[string]record, len(recs))
	for _, rec := range recs {
		byID[rec.ID] = rec
	}
	for i := range row.Entries {
		e := &row.Entries[i]
		rec, ok := byID[e.Session]
		if !ok || e.Mode == queueModeDirty || !needsYou(rec) && rec.Status != statusError {
			continue
		}
		d := displayStatus(rec, "")
		e.Word, e.Glyph, e.Tone = statusLabels[d], statusIcons[d], statusTones[d]
		e.Line = fmt.Sprintf(queueLineText, ordinal(e.Place), len(row.Entries), e.Word)
	}
}

type queueOwned struct {
	Queue    string `json:"queue"`
	Into     string `json:"into"`
	Branches int    `json:"branches"`
	Word     string `json:"word"`
	Tone     string `json:"tone"`
	Line     string `json:"line"`
	Waits    bool   `json:"-"`
}

func (a *app) queueOwners(workspaceID string, recs []record) map[string]*queueOwned {
	return a.ownersOf(a.queuesIn(workspaceID), recs)
}

func (a *app) sessionQueueOwner(workspaceID, id string) *queueOwned {
	queues := a.queuesIn(workspaceID)
	if len(queues) == 0 {
		return nil
	}
	return a.ownersOf(queues, a.roster.records(a, workspaceID, nil))[id]
}

func (a *app) queuesIn(workspaceID string) []landQueue {
	var queues []landQueue
	for _, q := range a.queueList() {
		if a.queueInWorkspace(q, workspaceID) {
			queues = append(queues, q)
		}
	}
	return queues
}

func (a *app) ownersOf(queues []landQueue, recs []record) map[string]*queueOwned {
	owners := map[string]string{}
	for _, q := range queues {
		owners[q.ID] = a.queueOwner(q, recs)
	}
	return queueOwners(queues, owners, recs)
}

func queueOwners(queues []landQueue, owners map[string]string, recs []record) map[string]*queueOwned {
	byID := make(map[string]record, len(recs))
	for _, rec := range recs {
		byID[rec.ID] = rec
	}
	out := map[string]*queueOwned{}
	for _, q := range queues {
		counts := map[string]int{}
		waits := map[string]bool{}
		var order []string
		for _, e := range q.Entries {
			rec, ok := byID[e.Session]
			if !ok || e.Mode == queueModeDirty {
				continue
			}
			owner := owners[q.ID]
			if parent, ok := byID[rec.ParentSession]; owner == "" && ok && !parent.closed() {
				owner = parent.ID
			}
			owner = cmp.Or(owner, rec.ID)
			if counts[owner] == 0 {
				order = append(order, owner)
			}
			counts[owner]++
			waits[owner] = waits[owner] || entryWaits(e)
		}
		for _, id := range order {
			prev := out[id]
			if prev != nil && prev.Branches >= counts[id] {
				prev.Waits = prev.Waits || waits[id]
				continue
			}
			n := counts[id]
			out[id] = &queueOwned{Queue: q.ID, Into: q.Into, Branches: n, Word: wordLanding, Tone: toneAccent, Line: fmt.Sprintf(queueOwnedLine, wordLanding, strconv.Itoa(n)+" "+plural(n, "branch", "branches"), q.Into), Waits: waits[id] || prev != nil && prev.Waits}
		}
	}
	return out
}

func queueDockItems(queues []queueRow) []sdui.TreeItem {
	out := make([]sdui.TreeItem, 0, len(queues))
	for _, q := range queues {
		row := sdui.TreeItem{ID: landLinePrefix + q.ID, Label: q.Title, Icon: q.Glyph, Detail: queueTrainWord, Truncate: "middle", Help: q.Title + " · " + fmt.Sprintf(queueInLine, q.inLine())}
		if q.DetailTone != "" {
			row.Detail, row.DetailTone = q.Detail, q.DetailTone
		}
		for _, e := range q.Entries {
			row.Children = append(row.Children, queueDockEntry(q, e))
		}
		out = append(out, row)
	}
	return out
}

func queueDockEntry(q queueRow, e queueEntryRow) sdui.TreeItem {
	item := sdui.TreeItem{ID: landLinePrefix + q.ID + ":" + e.ID, Label: cmp.Or(e.Source, e.Title), Icon: queueBranchIcon, Tone: e.Tone, Detail: e.Word, DetailTone: e.Tone, Place: strconv.Itoa(e.Place), Truncate: "middle", Menu: queueMenu(e)}
	if e.Mode != queueModeBranch {
		item.Icon = e.Glyph
	}
	help := []string{item.Label, e.Line}
	for _, m := range e.Marks {
		item.Badges = append(item.Badges, sdui.HeaderBadge{Text: m.Label, Outline: true})
		help = append(help, m.Help)
	}
	item.Help = strings.Join(nonEmpty(append(help, e.Why)...), " · ")
	return item
}

func queueMenu(e queueEntryRow) []sdui.MenuEntry {
	menu := []sdui.MenuEntry{{Action: actQueuePlace, Label: e.Line, Disabled: true}}
	for _, act := range e.Actions {
		menu = append(menu, sdui.MenuEntry{Action: queueMenuActions[act.ID], Label: act.Label, Disabled: !act.Enabled, Confirm: act.Confirm, Divider: act.Divider})
	}
	return menu
}

func queueItemOf(id string) (qid, eid string, ok bool) {
	rest, ok := strings.CutPrefix(id, landLinePrefix)
	if !ok {
		return "", "", false
	}
	qid, eid, _ = strings.Cut(rest, ":")
	return qid, eid, true
}

func (a *app) queueEntryRow(qid, eid string) (landQueue, queueEntryRow, bool) {
	for _, q := range a.queueList() {
		if q.ID != qid {
			continue
		}
		row := a.queueRowOf(q, time.Now().UTC())
		i := slices.IndexFunc(row.Entries, func(e queueEntryRow) bool { return e.ID == eid })
		if i < 0 {
			return q, queueEntryRow{}, false
		}
		return q, row.Entries[i], true
	}
	return landQueue{}, queueEntryRow{}, false
}

func (a *app) openQueueItem(ctx context.Context, workspaceID, qid, eid string) error {
	q, e, ok := a.queueEntryRow(qid, eid)
	if ok && e.Session != "" {
		if s := a.session(e.Session); s != nil && s.snapshot().Workspace == workspaceID {
			return a.selectSession(ctx, workspaceID, e.Session)
		}
	}
	if q.ID == "" {
		return errQueueUnknown
	}
	gate := a.queueGate(ctx, workspaceID, q)
	if gate == "" {
		return a.selectPage(ctx, workspaceID, dockGateHelp)
	}
	return a.selectPage(ctx, workspaceID, gatePrefix+gate)
}

func (a *app) queueGate(ctx context.Context, workspaceID string, q landQueue) string {
	gates, _, err := a.workspaceGates(ctx, workspaceID)
	if err != nil {
		return ""
	}
	rows := make([]gateRow, 0, len(gates))
	for _, g := range gates {
		rows = append(rows, gateRow{gateConfig: g, Landings: a.gateLandings(workspaceID, g.ID)})
	}
	var sessions []string
	for _, e := range q.Entries {
		sessions = append(sessions, e.Session)
	}
	return queueGateOf(q.Repo, q.Into, sessions, rows)
}

func queueGateOf(repo, into string, sessions []string, rows []gateRow) string {
	best, rank := "", 0
	for _, r := range rows {
		if r.Repo != repo || r.Point != gatePointLand {
			continue
		}
		if slices.ContainsFunc(r.Landings, func(l gateLanding) bool { return l.Lander != "" && slices.Contains(sessions, l.Lander) }) {
			return r.ID
		}
		if n := intoRank(r.Into, into, "", ""); n > rank {
			best, rank = r.ID, n
		}
	}
	return best
}

func (a *app) toggleGatesMore(ctx context.Context, workspaceID string) error {
	if err := a.restoreCollapsed(ctx, workspaceID); err != nil {
		return err
	}
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	unfolded := gatesMoreUnfolded(p.collapsed)
	a.uiMu.Unlock()
	return a.setCollapsed(ctx, workspaceID, map[string]bool{gatesMoreID: unfolded})
}

func gatesMoreUnfolded(collapsed map[string]bool) bool {
	folded, ok := collapsed[gatesMoreID]
	return ok && !folded
}

func (a *app) queueAct(ctx context.Context, ev pluginsdk.UIEvent) error {
	id, err := itemID(ev)
	if err != nil {
		return err
	}
	if ev.Action == actQueuePlace {
		return nil
	}
	qid, eid, ok := queueItemOf(id)
	if !ok {
		return errQueueUnknown
	}
	_, e, ok := a.queueEntryRow(qid, eid)
	if !ok {
		return errQueueUnknown
	}
	act, ok := entryAction(e, ev.Action)
	if !ok || !act.Enabled {
		return nil
	}
	args := queueEntryArgs{Queue: qid, Entry: e.ID, To: act.To}
	switch ev.Action {
	case actQueueUp, actQueueDown:
		return a.moveEntry(ctx, args)
	case actQueueSkip:
		return a.skipEntry(ctx, args)
	case actQueueRemove:
		return a.removeEntry(ctx, args)
	}
	return a.openQueueItem(ctx, ev.WorkspaceID, qid, eid)
}

func entryAction(e queueEntryRow, action string) (queueAction, bool) {
	for _, act := range e.Actions {
		if queueMenuActions[act.ID] == action {
			return act, true
		}
	}
	return queueAction{}, false
}
