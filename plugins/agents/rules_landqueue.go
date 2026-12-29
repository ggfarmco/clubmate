package main

import (
	"clubmate/pkg/contract"
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	queueFilesMax = 10
	queueDoneMax  = 8
	queueDoneAge  = 24 * time.Hour

	queuedFormat        = "queued: place %d of %d into %s; ahead: %s. End your turn; Clubmate prompts you when it is your turn."
	queueAheadFormat    = "\"%s\" (%s)"
	queueTurnFormat     = "[Clubmate landing queue] Your turn to land into %s. Its head is now %s. Call git_land again; rebase only if it reports a conflict."
	queueIndexFormat    = "another session's change is staged in %s; wait for it to land, then stage yours"
	queueDirtyFormat    = "[Clubmate landing queue] Your uncommitted edits in %s (%s) overlap the queued landing of \"%s\" (%s) into %s, which waits for them. Stage them and call git_land with mode index to land them first, or drop them."
	queueGoneFormat     = "[Clubmate landing queue] The landing queue into %s was dropped because its target is gone; your landing is not queued any more."
	queuePassedFormat   = "[Clubmate landing queue] The earlier session's places in the landing queue are yours now: %s. Clubmate prompts you when it is your turn; then call git_land. Keep the branch as it is until then, unless it has to be fixed or rebased."
	queuePlaceFormat    = "%s (worktree %s) into %s, place %d of %d"
	queuePlaceAsks      = ", waits for the user's yes"
	queueStaged         = "staged"
	queueEditsIn        = "edits in %s"
	queueWhyHead        = "waits for uncommitted edits in %s"
	queueWhyDirty       = "uncommitted edits in %s"
	queueWhyStuck       = "silent for %s; no entry behind it is ready to pass it"
	queueDirtyRanFormat = "[Clubmate landing queue] Uncommitted files in %s (%s) changed while your command ran, and they overlap the queued landing of \"%s\" (%s) into %s, which waits for them. If you changed them, stage them and call git_land with mode index to land them first, or drop them. If you did not, leave them and tell the user."

	queueAskApproved = "review approved"
	queueAskTests    = "tests pass"
	queueAskNoGate   = "no land gate"
	queueAskSep      = " · "

	queueToldSep = "\x00"

	queueGlyph     = "arrow.down.to.line"
	queueTitle     = "%s → %s"
	queueInLine    = "%d in line"
	queueNeedYou   = "%d %s you"
	queueLineText  = "%s of %d in line · %s"
	queueUserEdits = "Edits by the user"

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
)

type readState int

const (
	readOK readState = iota
	readMissing
	readFailed
)

type entryRead struct {
	state readState
	head  string
	tree  string
	clean bool
}

type dirtyGroup struct {
	id    string
	owner string
	files []string
	ran   bool
}

type entryFacts struct {
	title  string
	step   string
	marks  []queueMark
	active bool
	last   time.Time
}

type editedFile struct {
	root string
	rel  string
}

type editNote struct {
	file  string
	entry queueEntry
	into  string
	key   string
}

func (q *landQueue) head() int {
	return slices.IndexFunc(q.Entries, func(e queueEntry) bool { return e.Mode != queueModeDirty })
}

func (q *landQueue) entry(id string) int {
	return slices.IndexFunc(q.Entries, func(e queueEntry) bool { return e.ID == id })
}

func (q *landQueue) own(args landGateArgs) int {
	return slices.IndexFunc(q.Entries, func(e queueEntry) bool {
		return e.Session == args.Session && e.Source == args.Source && e.Mode != queueModeDirty
	})
}

func (e queueEntry) landsFor(session string) bool {
	return e.Session == session && e.Mode != queueModeDirty
}

func entryWaits(e queueEntry) bool {
	return e.Mode != queueModeDirty && (e.State == queueWaiting || e.State == queueReady || e.State == queueBlocked)
}

func entryWhat(e queueEntry) string {
	switch e.Mode {
	case queueModeIndex:
		return queueStaged
	case queueModeDirty:
		return fmt.Sprintf(queueEditsIn, strings.Join(e.Files, ", "))
	}
	return e.Source
}

func landingName(e queueEntry) string {
	return cmp.Or(e.Source, queueStaged+" change")
}

func (q *landQueue) dropAll() []queueTell {
	var tells []queueTell
	told := map[string]bool{}
	for _, e := range q.Entries {
		if e.Session != "" && e.Mode != queueModeDirty && !told[e.Session] {
			told[e.Session] = true
			tells = append(tells, queueTell{session: e.Session, text: fmt.Sprintf(queueGoneFormat, q.Into)})
		}
	}
	q.Entries, q.Done = nil, nil
	return tells
}

func (q *landQueue) landed(tree, parent string, now time.Time) {
	for i := 0; i < len(q.Entries); {
		e := q.Entries[i]
		if e.Mode == queueModeDirty || e.Tree != tree || e.Old != parent {
			i++
			continue
		}
		e.DoneAt = now
		q.Done = append(q.Done, e)
		if len(q.Done) > queueDoneMax {
			q.Done = q.Done[len(q.Done)-queueDoneMax:]
		}
		q.Entries = slices.Delete(q.Entries, i, i+1)
	}
}

func (q *landQueue) pruneDone(now time.Time) {
	q.Done = slices.DeleteFunc(q.Done, func(e queueEntry) bool { return now.Sub(e.DoneAt) > queueDoneAge })
}

func (e queueEntry) checkDue(head, tip string) bool {
	return e.Mode == queueModeBranch && (head != e.SourceHead || e.Checked != tip)
}

func (q *landQueue) refreshed(tipTree string, reads []entryRead) {
	for i := len(reads) - 1; i >= 0; i-- {
		r := reads[i]
		if r.state == readFailed {
			continue
		}
		e := &q.Entries[i]
		due := r.state == readOK && e.checkDue(r.head, q.Tip)
		if r.state == readMissing || due && r.clean && r.tree == tipTree {
			q.Entries = slices.Delete(q.Entries, i, i+1)
			continue
		}
		if due {
			e.SourceHead, e.Checked, e.Clean = r.head, q.Tip, r.clean
		}
	}
}

func (q *landQueue) overlap(changed []string) []string {
	h := q.head()
	if h < 0 {
		return nil
	}
	staged := map[string]bool{}
	for _, e := range q.Entries {
		if e.Mode == queueModeIndex {
			for _, f := range e.Files {
				staged[f] = true
			}
		}
	}
	var out []string
	for _, f := range changed {
		if !staged[f] && slices.Contains(q.Entries[h].Files, f) {
			out = append(out, f)
		}
	}
	return out
}

func groupDirty(overlap []string, owners map[string]string, ran map[string]bool) []dirtyGroup {
	var groups []dirtyGroup
	for _, f := range overlap {
		i := slices.IndexFunc(groups, func(g dirtyGroup) bool { return g.owner == owners[f] })
		if i < 0 {
			i = len(groups)
			groups = append(groups, dirtyGroup{owner: owners[f]})
		}
		groups[i].files = append(groups[i].files, f)
		groups[i].ran = groups[i].ran || ran[f]
	}
	return groups
}

func (q *landQueue) blockHead(groups []dirtyGroup, title string, now time.Time) []queueTell {
	var old []queueEntry
	rest := slices.DeleteFunc(slices.Clone(q.Entries), func(e queueEntry) bool {
		if e.Mode == queueModeDirty {
			old = append(old, e)
			return true
		}
		return false
	})
	if len(rest) == 0 {
		q.Entries = rest
		return nil
	}
	head := &rest[0]
	var dirty []queueEntry
	var tells []queueTell
	var all []string
	for _, g := range groups {
		all = append(all, g.files...)
		e := queueEntry{ID: g.id, Session: g.owner, Mode: queueModeDirty, Since: now}
		if i := slices.IndexFunc(old, func(o queueEntry) bool { return o.Session == g.owner }); i >= 0 {
			e = old[i]
		}
		files := strings.Join(g.files, ", ")
		e.Files, e.State, e.Why = g.files, queueBlocked, fmt.Sprintf(queueWhyDirty, files)
		if g.owner != "" && !e.Told {
			e.Told = true
			format := queueDirtyFormat
			if g.ran {
				format = queueDirtyRanFormat
			}
			tells = append(tells, queueTell{session: g.owner, entry: e.ID, text: fmt.Sprintf(format, q.Target, files, title, entryWhat(*head), q.Into)})
		}
		dirty = append(dirty, e)
	}
	if len(dirty) > 0 {
		head.State, head.Why, head.Turn = queueBlocked, fmt.Sprintf(queueWhyHead, strings.Join(all, ", ")), false
	} else if head.State == queueBlocked {
		head.State = queueHead
	}
	q.Entries = append(dirty, rest...)
	return tells
}

func (q *landQueue) giveTurn(caller string, now time.Time) []queueTell {
	// A landing starts a review, so one whose author lost the right to start agents leaves the queue and does not hold the others.
	q.Entries = slices.DeleteFunc(q.Entries, func(e queueEntry) bool { return !contract.AuthorMayStart(e.By) })
	h := q.head()
	for i := range q.Entries {
		e := &q.Entries[i]
		if i == h || e.Mode == queueModeDirty {
			continue
		}
		e.Turn, e.Why = false, ""
		e.State = queueWaiting
		if !e.Passed && (e.Mode == queueModeIndex || e.Clean) {
			e.State = queueReady
		}
	}
	if h < 0 {
		return nil
	}
	e := &q.Entries[h]
	if e.State == queueBlocked || e.State == queueAsks && e.Turn && e.Tip == q.Tip {
		return nil
	}
	e.State, e.Why = queueHead, ""
	if e.Turn && e.Tip == q.Tip {
		return nil
	}
	e.Turn, e.Tip = true, q.Tip
	if e.HeadAt.IsZero() {
		e.HeadAt = now
	}
	if e.Session == caller || e.Session == "" {
		return nil
	}
	e.PromptedAt = now
	return []queueTell{{session: e.Session, entry: e.ID, text: fmt.Sprintf(queueTurnFormat, q.Into, q.Tip)}}
}

func liveTells(queues map[string]*landQueue) map[string]bool {
	live := map[string]bool{}
	for _, q := range queues {
		for _, e := range q.Entries {
			live[e.ID] = e.Turn || e.Mode == queueModeDirty
		}
	}
	return live
}

func (q *landQueue) passable() (int, bool) {
	h := q.head()
	if h < 0 || !q.Entries[h].Turn {
		return h, false
	}
	return h, q.Entries[h].State == queueHead || q.Entries[h].State == queueAsks
}

func (e queueEntry) silent(last, now time.Time, limit time.Duration) bool {
	for _, t := range []time.Time{e.HeadAt, e.PromptedAt, e.CalledAt} {
		if t.After(last) {
			last = t
		}
	}
	return now.Sub(last) >= limit
}

func (q *landQueue) readyBehind(h int) int {
	j := slices.IndexFunc(q.Entries[h+1:], func(e queueEntry) bool { return e.State == queueReady })
	if j < 0 {
		return j
	}
	return h + 1 + j
}

func (q *landQueue) pass(h int) bool {
	j := q.readyBehind(h)
	if j < 0 {
		return false
	}
	passed := q.Entries[h]
	passed.Skips++
	passed.Passed, passed.Turn, passed.State = true, false, queueWaiting
	next := q.Entries[j]
	q.Entries = slices.Delete(q.Entries, j, j+1)
	q.Entries[h] = next
	q.Entries = slices.Insert(q.Entries, h+1, passed)
	return true
}

func (q *landQueue) place(args landGateArgs, dir string, dirs map[string]string, fresh string, now time.Time) (int, error) {
	if args.Source == "" && slices.ContainsFunc(q.Entries, func(e queueEntry) bool {
		return e.Mode == queueModeIndex && e.Session != args.Session && dirs[e.ID] == dir
	}) {
		return 0, queueRefused{text: fmt.Sprintf(queueIndexFormat, args.Worktree)}
	}
	if i := slices.IndexFunc(q.Entries, func(e queueEntry) bool { return e.Session == args.Session && e.Source == args.Source }); i >= 0 {
		if args.Source == "" {
			q.Entries[i].Mode = queueModeIndex
		}
		return i, nil
	}
	e := queueEntry{ID: fresh, Session: args.Session, Source: args.Source, Mode: queueModeBranch, Since: now}
	if args.Source != "" {
		q.Entries = append(q.Entries, e)
		return len(q.Entries) - 1, nil
	}
	e.Mode = queueModeIndex
	at := slices.IndexFunc(q.Entries, func(e queueEntry) bool { return e.Mode == queueModeBranch })
	if at < 0 {
		at = len(q.Entries)
	}
	q.Entries = slices.Insert(q.Entries, at, e)
	return at, nil
}

func (q *landQueue) rejoin(i int, args landGateArgs, oldTree string, files []string, now time.Time) {
	e := &q.Entries[i]
	same := e.Old == args.Old && e.Tree == args.Tree
	asks := same && e.State == queueAsks
	e.UserYes = same && e.UserYes
	e.Worktree, e.Old, e.OldTree, e.Tree, e.Files, e.CalledAt, e.Tip = args.Worktree, args.Old, oldTree, args.Tree, files, now, args.Old
	e.SourceHead, e.Checked, e.Clean, e.By = args.Head, args.Old, true, args.by
	e.State, e.Why, e.Passed = queueReady, "", false
	if asks {
		e.State = queueAsks
	}
}

func (q *landQueue) turn(args landGateArgs, titles []string) queueTurn {
	i := q.own(args)
	if i < 0 {
		return queueTurn{}
	}
	if s := q.Entries[i].State; s == queueHead || s == queueAsks {
		return queueTurn{Head: true}
	}
	var ahead []string
	for j, e := range q.Entries[:i] {
		ahead = append(ahead, fmt.Sprintf(queueAheadFormat, titles[j], entryWhat(e)))
	}
	return queueTurn{Text: fmt.Sprintf(queuedFormat, i+1, len(q.Entries), q.Into, strings.Join(ahead, ", "))}
}

func (q *landQueue) userEntry(id string) (int, error) {
	i := q.entry(id)
	switch {
	case i < 0:
		return 0, errQueueUnknown
	case q.Entries[i].Mode == queueModeDirty:
		return 0, errQueueDirty
	}
	return i, nil
}

func (q *landQueue) ordered() error {
	branch := false
	for _, e := range q.Entries {
		if e.Mode == queueModeBranch {
			branch = true
		} else if branch {
			return errQueueOrder
		}
	}
	return nil
}

func (q *landQueue) move(args queueEntryArgs) error {
	i, err := q.userEntry(args.Entry)
	if err != nil {
		return err
	}
	if args.To < 1 || args.To > len(q.Entries) {
		return errQueuePlace
	}
	e := q.Entries[i]
	q.Entries = slices.Insert(slices.Delete(q.Entries, i, i+1), args.To-1, e)
	return q.ordered()
}

func (q *landQueue) skip(args queueEntryArgs) error {
	i, err := q.userEntry(args.Entry)
	if err != nil || i == len(q.Entries)-1 {
		return err
	}
	e := q.Entries[i]
	e.Skips++
	e.Turn = false
	q.Entries = slices.Insert(slices.Delete(q.Entries, i, i+1), i+1, e)
	return q.ordered()
}

func (q *landQueue) remove(id string) (queueEntry, error) {
	i, err := q.userEntry(id)
	if err != nil {
		return queueEntry{}, err
	}
	gone := q.Entries[i]
	q.Entries = slices.Delete(q.Entries, i, i+1)
	return gone, nil
}

func (q *landQueue) leave(session, heir string) {
	if heir == "" {
		q.Entries = slices.DeleteFunc(q.Entries, func(e queueEntry) bool { return e.landsFor(session) })
		return
	}
	for i := range q.Entries {
		e := &q.Entries[i]
		if !e.landsFor(session) {
			continue
		}
		e.Session, e.Turn = heir, e.Turn && e.State == queueAsks
		e.Ahead, e.AheadOn, e.AheadBase, e.AheadHead, e.AheadOld, e.AheadTree = false, "", "", "", "", ""
	}
}

func (q *landQueue) passTo(lander func(session string) string) map[string]string {
	passed := map[string]string{}
	q.Entries = slices.DeleteFunc(q.Entries, func(e queueEntry) bool {
		if e.Mode == queueModeDirty {
			return false
		}
		to := lander(e.Session)
		if to != "" && to != e.Session {
			passed[e.Session] = to
		}
		return to == ""
	})
	return passed
}

func (q *landQueue) left(waited []string, tells []queueTell) []string {
	return slices.DeleteFunc(slices.Clone(waited), func(id string) bool {
		return slices.ContainsFunc(q.Entries, func(e queueEntry) bool { return e.Session == id }) ||
			slices.ContainsFunc(tells, func(t queueTell) bool { return t.session == id })
	})
}

func passedText(queues []landQueue, session string) string {
	var places []string
	for _, q := range queues {
		for i, e := range q.Entries {
			if !e.landsFor(session) {
				continue
			}
			place := fmt.Sprintf(queuePlaceFormat, entryWhat(e), e.Worktree, q.Into, i+1, len(q.Entries))
			if e.State == queueAsks {
				place += queuePlaceAsks
			}
			places = append(places, place)
		}
	}
	if len(places) == 0 {
		return ""
	}
	return fmt.Sprintf(queuePassedFormat, strings.Join(places, "; "))
}

func asksBeforeLand(rec record) bool {
	return rec.ParentSession == "" && rec.GateFor == nil && rec.Run == nil && (rec.Card == nil || !rec.CardLand) && rec.Finish != finishMerge
}

func askDetail(g *gateConfig, source string, n int) string {
	parts := []string{queueStaged}
	if source != "" {
		parts = parts[:0]
		if n > 0 {
			parts = append(parts, counted(n, "commit"))
		}
	}
	switch {
	case g == nil:
		parts = append(parts, queueAskNoGate)
	case g.Test != "":
		parts = append(parts, queueAskApproved, queueAskTests)
	default:
		parts = append(parts, queueAskApproved)
	}
	return strings.Join(parts, queueAskSep)
}

func (q *landQueue) ask(args landGateArgs, yes bool, ask queueAsk) (bool, error) {
	i := q.own(args)
	if i < 0 {
		return yes, errQueueUnknown
	}
	e := &q.Entries[i]
	if yes = yes || e.UserYes; yes || e.State == queueAsks {
		return yes, nil
	}
	ask.Source = e.Source
	e.State, e.Ask = queueAsks, &ask
	return false, nil
}

func (q *landQueue) answer(id, request string, land bool) error {
	i := q.entry(id)
	if i < 0 || q.Entries[i].State != queueAsks || q.Entries[i].Ask == nil || q.Entries[i].Ask.Request != request {
		return errLandStale
	}
	if !land {
		q.Entries = slices.Delete(q.Entries, i, i+1)
		return nil
	}
	e := &q.Entries[i]
	e.UserYes, e.State, e.Ask = true, queueHead, nil
	return nil
}

func (q *landQueue) asksWanted() map[string]queueAsk {
	want := map[string]queueAsk{}
	for _, e := range q.Entries {
		if e.State == queueAsks && e.Ask != nil && e.Session != "" {
			ask := *e.Ask
			ask.Queue, ask.Into = q.ID, q.Into
			want[e.Session] = ask
		}
	}
	return want
}

func putAsk(asks []queueAsk, queue string, ask queueAsk, wanted bool) ([]queueAsk, bool) {
	i := slices.IndexFunc(asks, func(qa queueAsk) bool { return qa.Queue == queue })
	switch {
	case i < 0 && !wanted:
		return asks, false
	case i >= 0 && wanted && asks[i] == ask:
		return asks, false
	}
	out := slices.DeleteFunc(slices.Clone(asks), func(qa queueAsk) bool { return qa.Queue == queue })
	if wanted {
		out = append(out, ask)
	}
	return out, true
}

func editNotes(queues []landQueue, roots []string, session string, told []string, edits []editedFile) []editNote {
	var notes []editNote
	for _, f := range edits {
		for i, q := range queues {
			if roots[i] != f.root {
				continue
			}
			for _, e := range q.Entries {
				if e.Mode == queueModeDirty || e.Session == session || !slices.Contains(e.Files, f.rel) {
					continue
				}
				key := strings.Join([]string{session, f.rel, e.ID}, queueToldSep)
				if slices.Contains(told, key) || slices.ContainsFunc(notes, func(n editNote) bool { return n.key == key }) {
					continue
				}
				notes = append(notes, editNote{file: f.rel, entry: e, into: q.Into, key: key})
			}
		}
	}
	return notes
}

func stepOf(e queueEntry, st landReview, reviewing, checking bool) string {
	switch {
	case reviewing:
		return headReviewing
	case checking:
		return headTesting
	case st.Tree == "" || st.Tree != e.Tree:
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

func (q *landQueue) mayStick(i int) bool {
	e := q.Entries[i]
	return i == q.head() && e.State == queueHead && e.Turn && len(q.Entries) > i+1 && q.readyBehind(i) < 0
}

func queueRowOf(q landQueue, facts []entryFacts, limit time.Duration, now time.Time) queueRow {
	row := queueRow{ID: q.ID, Repo: q.Repo, Into: q.Into, Entries: []queueEntryRow{}}
	steps := map[string]string{}
	for i, e := range q.Entries {
		f := facts[i]
		steps[e.ID] = f.step
		r := queueEntryRow{ID: e.ID, Session: e.Session, Title: f.title, Source: e.Source, Mode: e.Mode, State: e.State, Place: i + 1, Why: cmp.Or(e.Why, entryWhy(e, f.step)), Skips: e.Skips, Overlaps: []string{}, Marks: f.marks}
		if e.Session == "" {
			r.Title = queueUserEdits
		}
		r.Files = slices.Clone(e.Files)
		if len(r.Files) > queueFilesMax {
			r.Files, r.More = r.Files[:queueFilesMax], len(r.Files)-queueFilesMax
		}
		if r.Files == nil {
			r.Files = []string{}
		}
		for _, o := range q.Entries {
			if o.ID != e.ID && slices.ContainsFunc(o.Files, func(f string) bool { return slices.Contains(e.Files, f) }) {
				r.Overlaps = append(r.Overlaps, o.ID)
			}
		}
		switch {
		case e.State == queueAsks:
			r.NeedsYou = true
		case e.Mode == queueModeDirty:
			r.NeedsYou = e.Session == ""
		case q.mayStick(i) && !f.active && e.silent(f.last, now, limit):
			r.NeedsYou, r.Why = true, fmt.Sprintf(queueWhyStuck, limit)
		}
		row.NeedsYou = row.NeedsYou || r.NeedsYou
		row.Entries = append(row.Entries, r)
	}
	dressQueue(&row, steps)
	return row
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
