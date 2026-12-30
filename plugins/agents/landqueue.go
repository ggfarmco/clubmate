package main

import (
	"cmp"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/texts"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/landgate"
)

const (
	landQueueKey     = "landQueue/"
	queueEntryPrefix = "lq"
	queueStateGit    = "queued"
	queueStateRefuse = "refused"

	queueWaiting = "waiting"
	queueReady   = "ready"
	queueHead    = "head"
	queueAsks    = "asks"
	queueBlocked = "blocked"

	queueModeBranch = "branch"
	queueModeIndex  = "index"
	queueModeDirty  = "dirty"

	queueLoopEnv   = "CLUBMATE_AGENTS_QUEUE_LOOP"
	queueLoopEvery = 30 * time.Second
	queueStuckEnv  = "CLUBMATE_AGENTS_QUEUE_STUCK"
	landQueueStuck = 15 * time.Minute
	queueUser      = "the user"

	queueRemovedFormat = "[Clubmate landing queue] The user removed the landing of %s into %s from the queue. Don't call git_land for it again unless the user asks."
	queueLeftFormat    = "queued: your entry is no longer in the landing queue into %s, so nothing was committed. If the user removed it, don't call git_land again unless the user asks; else call git_land again to take a place."

	commandClockSlack = 2 * time.Second
)

var (
	queueStuck = envDelay(queueStuckEnv, landQueueStuck)

	errQueueUnknown = errors.New("no such landing queue or entry")
	errQueueIndex   = errors.New("another session's change is staged")
	errQueuePlace   = errors.New("to is a place from 1 to the queue's length")
	errQueueOrder   = errors.New("staged (index) entries stay before branch entries")
	errQueueDirty   = errors.New("a dirty entry stays until its files are committed or dropped")
)

type landQueue struct {
	ID        string       `json:"id"`
	Common    string       `json:"common"`
	Into      string       `json:"into"`
	Repo      string       `json:"repo"`
	Target    string       `json:"target"`
	Workspace string       `json:"workspace"`
	Tip       string       `json:"tip,omitempty"`
	Entries   []queueEntry `json:"entries"`
	Done      []queueEntry `json:"done,omitempty"`
	Updated   time.Time    `json:"updated"`
}

type queueEntry struct {
	ID         string    `json:"id"`
	Session    string    `json:"session,omitempty"`
	Source     string    `json:"source,omitempty"`
	Worktree   string    `json:"worktree,omitempty"`
	By         string    `json:"by,omitempty"`
	Mode       string    `json:"mode"`
	State      string    `json:"state"`
	Why        string    `json:"why,omitempty"`
	Old        string    `json:"old,omitempty"`
	OldTree    string    `json:"oldTree,omitempty"`
	Tree       string    `json:"tree,omitempty"`
	Files      []string  `json:"files,omitempty"`
	Since      time.Time `json:"since"`
	PromptedAt time.Time `json:"promptedAt,omitzero"`
	CalledAt   time.Time `json:"calledAt,omitzero"`
	HeadAt     time.Time `json:"headAt,omitzero"`
	DoneAt     time.Time `json:"doneAt,omitzero"`
	Tip        string    `json:"tip,omitempty"`
	SourceHead string    `json:"sourceHead,omitempty"`
	Checked    string    `json:"checked,omitempty"`
	Clean      bool      `json:"clean,omitempty"`
	Turn       bool      `json:"turn,omitempty"`
	Passed     bool      `json:"passed,omitempty"`
	Told       bool      `json:"told,omitempty"`
	Skips      int       `json:"skips,omitempty"`
	UserYes    bool      `json:"userYes,omitempty"`
	Ask        *queueAsk `json:"ask,omitempty"`
	Ahead      bool      `json:"ahead,omitempty"`
	AheadOn    string    `json:"aheadOn,omitempty"`
	AheadBase  string    `json:"aheadBase,omitempty"`
	AheadHead  string    `json:"aheadHead,omitempty"`
	AheadOld   string    `json:"aheadOld,omitempty"`
	AheadTree  string    `json:"aheadTree,omitempty"`
}

type queueTurn struct {
	Head bool
	Text string
}

type queuePlace struct {
	Queue string `json:"queue"`
	Into  string `json:"into"`
	Place int    `json:"place"`
	Of    int    `json:"of"`
	State string `json:"state"`
	Why   string `json:"why,omitempty"`
}

type queueRefused struct {
	text string
}

func (r queueRefused) Error() string { return r.text }

func (r queueRefused) Unwrap() error { return errQueueIndex }

type queueTell struct {
	session string
	entry   string
	text    string
}

type landQueues struct {
	mu       sync.Mutex
	unread   map[string]bool
	unlisted bool
	reader   queueReader
	byID     map[string]*landQueue
	locks    map[string]*queueLock
	active   map[string]time.Time
	ahead    map[string]bool
	shown    bool
	live     atomic.Bool
}

func (l *landQueues) markLocked() {
	live := false
	for _, q := range l.byID {
		live = live || len(q.Entries) > 0
	}
	l.live.Store(live)
}

type queueLock struct {
	sync.Mutex
	users int
}

func (l *landQueues) lock(qid string) *queueLock {
	l.mu.Lock()
	if l.locks == nil {
		l.locks = map[string]*queueLock{}
	}
	m, ok := l.locks[qid]
	if !ok {
		m = &queueLock{}
		l.locks[qid] = m
	}
	m.users++
	l.mu.Unlock()
	m.Lock()
	return m
}

func (l *landQueues) unlock(qid string, m *queueLock) {
	m.Unlock()
	l.mu.Lock()
	if m.users--; m.users == 0 {
		delete(l.locks, qid)
	}
	l.mu.Unlock()
}

type landQueueResult struct {
	Queues []queueRow `json:"queues"`
}

type queueRow struct {
	ID         string          `json:"id"`
	Repo       string          `json:"repo"`
	Into       string          `json:"into"`
	NeedsYou   bool            `json:"needsYou"`
	Entries    []queueEntryRow `json:"entries"`
	Title      string          `json:"title"`
	Glyph      string          `json:"glyph"`
	Detail     string          `json:"detail"`
	DetailTone string          `json:"detailTone,omitempty"`
	Owner      string          `json:"owner,omitempty"`
}

func (q queueRow) inLine() int {
	n := 0
	for _, e := range q.Entries {
		if e.Mode != queueModeDirty {
			n++
		}
	}
	return n
}

type queueEntryRow struct {
	ID         string           `json:"id"`
	Session    string           `json:"session,omitempty"`
	Title      string           `json:"title"`
	Source     string           `json:"source,omitempty"`
	Mode       string           `json:"mode"`
	State      string           `json:"state"`
	Place      int              `json:"place"`
	Files      []string         `json:"files"`
	More       int              `json:"more,omitempty"`
	Overlaps   []string         `json:"overlaps"`
	Why        string           `json:"why,omitempty"`
	Skips      int              `json:"skips,omitempty"`
	NeedsYou   bool             `json:"needsYou"`
	Word       string           `json:"word"`
	Glyph      string           `json:"glyph"`
	Tone       string           `json:"tone,omitempty"`
	Line       string           `json:"line"`
	Marks      []queueMark      `json:"marks"`
	Actions    []queueAction    `json:"actions"`
	FileGroups []queueFileGroup `json:"fileGroups"`
}

type queueEntryArgs struct {
	Queue string `json:"queue"`
	Entry string `json:"entry"`
	To    int    `json:"to"`
}

func queueID(common, into string) string {
	sum := sha1.Sum([]byte(common + "\x00" + into))
	return hex.EncodeToString(sum[:])[:16]
}

func (l *landQueues) all() []landQueue {
	l.mu.Lock()
	var out []landQueue
	for _, q := range l.byID {
		if len(q.Entries) > 0 {
			out = append(out, q.clone())
		}
	}
	l.mu.Unlock()
	slices.SortFunc(out, func(x, y landQueue) int {
		return cmp.Or(strings.Compare(x.Repo, y.Repo), strings.Compare(x.Into, y.Into))
	})
	return out
}

func (q *landQueue) clone() landQueue {
	c := *q
	c.Entries = slices.Clone(q.Entries)
	for i := range c.Entries {
		c.Entries[i].Files = slices.Clone(c.Entries[i].Files)
	}
	c.Done = slices.Clone(q.Done)
	return c
}

type queueReader struct {
	store   sessionStore
	lander  func(session string) string
	keep    func(ctx context.Context, q *landQueue)
	advance func(ctx context.Context, from, to string)
}

func (a *app) restoreQueues(ctx context.Context) error {
	a.queues.reader = queueReader{store: a.host, lander: a.openLander, keep: a.storeQueue, advance: a.leaveQueues}
	keys, err := a.host.StorageList(ctx, landQueueKey)
	if err != nil {
		a.queues.mu.Lock()
		a.queues.unlisted = true
		a.queues.mu.Unlock()
		return err
	}
	a.queues.mu.Lock()
	a.queues.byID, a.queues.active, a.queues.unread = map[string]*landQueue{}, map[string]time.Time{}, map[string]bool{}
	for _, key := range keys {
		a.queues.unread[strings.TrimPrefix(key, landQueueKey)] = true
	}
	a.queues.mu.Unlock()
	for _, key := range keys {
		logError("restore landing queue", a.queues.load(ctx, strings.TrimPrefix(key, landQueueKey)))
	}
	shown := a.aheadEnabled(ctx)
	a.queues.mu.Lock()
	a.queues.shown = shown
	live := liveTells(a.queues.byID)
	complete := len(a.queues.unread) == 0
	a.queues.mu.Unlock()
	if !complete {
		return nil
	}
	for _, s := range a.allSessions() {
		s.mu.Lock()
		kept := liveQueue(s.queue, live)
		dropped := len(kept) < len(s.queue)
		s.queue = kept
		s.mu.Unlock()
		if dropped {
			s.changed(changeUpdate, true)
		}
	}
	return nil
}

func (l *landQueues) load(ctx context.Context, qid string) error {
	l.mu.Lock()
	_, known := l.byID[qid]
	due := !known && (l.unlisted || l.unread[qid])
	l.mu.Unlock()
	if !due {
		return nil
	}
	q, passed, err := l.reader.read(ctx, landQueueKey+qid)
	if err != nil {
		return fmt.Errorf("read the stored landing queue %s: %w", qid, err)
	}
	l.mu.Lock()
	delete(l.unread, qid)
	if q != nil {
		if l.byID == nil {
			l.byID = map[string]*landQueue{}
		}
		l.byID[qid] = q
		l.markLocked()
	}
	l.mu.Unlock()
	if q == nil {
		return nil
	}
	if h := q.head(); h >= 0 {
		l.markActive(q.Entries[h].ID, time.Now().UTC())
	}
	go func() {
		for from, to := range passed {
			l.reader.advance(ctx, from, to)
		}
	}()
	return nil
}

func (r queueReader) read(ctx context.Context, key string) (*landQueue, map[string]string, error) {
	get, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var raw json.RawMessage
	if found, err := r.store.StorageGet(get, key, &raw); err != nil || !found {
		return nil, nil, err
	}
	var q landQueue
	if err := json.Unmarshal(raw, &q); err != nil {
		logError("decode landing queue "+key, err)
		return nil, nil, nil
	}
	passed := q.passTo(r.lander)
	q.pruneDone(time.Now().UTC())
	r.keep(ctx, &q)
	if q.empty() {
		return nil, nil, nil
	}
	return &q, passed, nil
}

func (a *app) openLander(session string) string {
	s := a.session(session)
	if s != nil && s.snapshot().handingOff() {
		return session // its place waits for the next session
	}
	if s != nil && s.snapshot().closed() {
		s = a.handedTo(s)
	}
	if s == nil || s.snapshot().closed() {
		return ""
	}
	return s.snapshot().ID
}

func (q *landQueue) empty() bool {
	return len(q.Entries) == 0 && len(q.Done) == 0
}

func (a *app) mutateQueue(ctx context.Context, qid string, fresh *landQueue, caller string, change func(*landQueue) error) (landQueue, error) {
	lock := a.queues.lock(qid)
	waited := a.queues.waiters(qid)
	q, tells, synced, changed, err := a.mutateLocked(ctx, qid, fresh, caller, change)
	a.queues.unlock(qid, lock)
	if err != nil {
		return q, err
	}
	for _, s := range synced {
		a.saveNow(ctx, s)
	}
	if changed {
		a.kick(q.Workspace)
	}
	a.tellQueue(tells)
	a.notifyLeft(waited, q, tells)
	return q, nil
}

func (l *landQueues) waiters(qid string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var ids []string
	if q := l.byID[qid]; q != nil {
		for _, e := range q.Entries {
			if e.Session != "" && entryWaits(e) && !slices.Contains(ids, e.Session) {
				ids = append(ids, e.Session)
			}
		}
	}
	return ids
}

func (a *app) notifyLeft(waited []string, q landQueue, tells []queueTell) {
	for _, id := range q.left(waited, tells) {
		if a.queues.waits(id) {
			continue
		}
		if s := a.session(id); s != nil {
			s.mu.Lock()
			t := s.turnLocked()
			s.mu.Unlock()
			a.notifyEnd(s, t)
		}
	}
}

func (a *app) mutateLocked(ctx context.Context, qid string, fresh *landQueue, caller string, change func(*landQueue) error) (landQueue, []queueTell, []*session, bool, error) {
	if err := a.queues.load(ctx, qid); err != nil {
		return landQueue{}, nil, nil, false, err
	}
	a.queues.mu.Lock()
	cur, known := a.queues.byID[qid]
	var q landQueue
	switch {
	case known:
		q = cur.clone()
	case fresh != nil:
		q = *fresh
	default:
		a.queues.mu.Unlock()
		return landQueue{}, nil, nil, false, errQueueUnknown
	}
	a.queues.mu.Unlock()
	before := q.clone()
	if change != nil {
		if err := change(&q); err != nil {
			return before, nil, nil, false, err
		}
	}
	now := time.Now().UTC()
	tells := a.settle(ctx, &q, now, caller)
	tells = append(tells, a.passStuck(ctx, &q, now)...)
	q.pruneDone(now)
	changed := !known || before.Tip != q.Tip || !reflect.DeepEqual(before.Entries, q.Entries) || len(before.Done) != len(q.Done)
	a.queues.mu.Lock()
	if a.queues.byID == nil {
		a.queues.byID = map[string]*landQueue{}
	}
	for _, e := range before.Entries {
		if q.entry(e.ID) < 0 {
			delete(a.queues.active, e.ID)
		}
	}
	if q.empty() {
		delete(a.queues.byID, qid)
	} else {
		stored := q.clone()
		a.queues.byID[qid] = &stored
	}
	a.queues.markLocked()
	a.queues.mu.Unlock()
	if !changed {
		return q, tells, nil, false, nil
	}
	a.storeQueue(ctx, &q)
	return q, tells, a.syncAsks(before, q), true, nil
}

func (a *app) joinQueue(ctx context.Context, workspaceID string, args landGateArgs) (queueTurn, error) {
	_, common, err := gitrepo.Dirs(ctx, args.Target)
	if err != nil {
		return queueTurn{}, err
	}
	files := landFiles(ctx, args.Target, args.Old, args.Tree)
	oldTree, _ := gitrepo.TreeOf(ctx, args.Target, args.Old)
	repo := primaryOf(ctx, args.Target)
	now := time.Now().UTC()
	qid := queueID(common, args.Into)
	fresh := &landQueue{ID: qid, Common: common, Into: args.Into}
	q, err := a.mutateQueue(ctx, qid, fresh, args.Session, func(q *landQueue) error {
		q.Target, q.Workspace, q.Repo = args.Target, workspaceID, cmp.Or(repo, q.Repo)
		var dir string
		var dirs map[string]string
		if args.Source == "" {
			dir, dirs = gitrepo.Canonical(args.Worktree), indexDirs(q.Entries)
		}
		i, err := q.place(args, dir, dirs, id.New(queueEntryPrefix), now)
		if err != nil {
			return err
		}
		q.rejoin(i, args, oldTree, files, now)
		return nil
	})
	if err != nil {
		return queueTurn{}, err
	}
	if repo != "" {
		go a.rehook(context.WithoutCancel(ctx), repo)
	}
	if args.Source != "" {
		a.leaveOtherQueues(ctx, qid, common, args.Session, args.Source)
	}
	return q.turn(args, a.entryTitles(q.Entries)), nil
}

func indexDirs(entries []queueEntry) map[string]string {
	dirs := map[string]string{}
	for _, e := range entries {
		if e.Mode == queueModeIndex {
			dirs[e.ID] = gitrepo.Canonical(e.Worktree)
		}
	}
	return dirs
}

func (a *app) leaveOtherQueues(ctx context.Context, joined, common, session, source string) {
	for _, q := range a.queues.all() {
		if q.ID == joined || q.Common != common || !slices.ContainsFunc(q.Entries, func(e queueEntry) bool { return e.Session == session && e.Source == source }) {
			continue
		}
		_, err := a.mutateQueue(ctx, q.ID, nil, "", func(q *landQueue) error {
			q.Entries = slices.DeleteFunc(q.Entries, func(e queueEntry) bool { return e.Session == session && e.Source == source })
			return nil
		})
		logError("leave landing queue", err)
	}
}

func (a *app) entryTitles(entries []queueEntry) []string {
	titles := make([]string, len(entries))
	for i, e := range entries {
		titles[i] = queueUser
		if e.Session != "" {
			titles[i] = cmp.Or(texts.FirstLine(a.titleOf(e.Session)), e.Session)
		}
	}
	return titles
}

func (a *app) settle(ctx context.Context, q *landQueue, now time.Time, caller string) []queueTell {
	tip, state := readTip(ctx, q)
	switch state {
	case readFailed:
		return nil
	case readMissing:
		return q.dropAll()
	}
	if tip != q.Tip {
		if tree, parent, ok := readLanding(ctx, q.Target, tip); ok {
			q.landed(tree, parent, now)
		}
		q.Tip = tip
	}
	if tipTree, err := gitrepo.TreeOf(ctx, q.Target, q.Tip); err == nil {
		q.refreshed(tipTree, readEntries(ctx, q))
	}
	var tells []queueTell
	if changed, ok := dirtyFiles(ctx, q.Target); ok {
		tells = a.blockOnDirty(q, changed, now)
	}
	return append(tells, q.giveTurn(caller, now)...)
}

func readTip(ctx context.Context, q *landQueue) (string, readState) {
	tip, err := revParseIn(ctx, q.Target, headsPrefix+q.Into)
	if err == nil {
		return tip, readOK
	}
	if _, serr := os.Stat(q.Target); errors.Is(serr, os.ErrNotExist) || refMissing(ctx, err) {
		return "", readMissing
	}
	return "", readFailed
}

func readLanding(ctx context.Context, target, tip string) (tree, parent string, ok bool) {
	out, err := gitrepo.Run(ctx, target, "rev-parse", tip+"^{tree}", tip+"^")
	lines := strings.Fields(string(out))
	if err != nil || len(lines) != 2 {
		return "", "", false
	}
	return lines[0], lines[1], true
}

func readEntries(ctx context.Context, q *landQueue) []entryRead {
	reads := make([]entryRead, len(q.Entries))
	for i, e := range q.Entries {
		switch e.Mode {
		case queueModeIndex:
			if nothingStaged(ctx, cmp.Or(e.Worktree, q.Target), q.Tip) {
				reads[i].state = readMissing
			}
		case queueModeBranch:
			reads[i] = readBranch(ctx, q, e)
		}
	}
	return reads
}

func readBranch(ctx context.Context, q *landQueue, e queueEntry) entryRead {
	head, err := revParseIn(ctx, q.Target, headsPrefix+e.Source)
	switch {
	case err != nil && refMissing(ctx, err):
		return entryRead{state: readMissing}
	case err != nil:
		return entryRead{state: readFailed}
	case !e.checkDue(head, q.Tip):
		return entryRead{head: head}
	}
	out, err := gitrepo.Run(ctx, q.Target, "merge-tree", "--write-tree", "--name-only", "--no-messages", q.Tip, head)
	tree, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return entryRead{head: head, tree: tree, clean: err == nil}
}

func (a *app) blockOnDirty(q *landQueue, changed []string, now time.Time) []queueTell {
	overlap := q.overlap(changed)
	owners, ran := a.dirtyOwners(q.Target, overlap)
	groups := groupDirty(overlap, owners, ran)
	for i := range groups {
		groups[i].id = id.New(queueEntryPrefix)
	}
	title := ""
	if len(groups) > 0 {
		h := q.head()
		title = a.entryTitles(q.Entries[h : h+1])[0]
	}
	return q.blockHead(groups, title, now)
}

func nothingStaged(ctx context.Context, worktree, tip string) bool {
	_, err := gitrepo.Run(ctx, worktree, "diff", "--cached", "--quiet", tip, "--")
	return err == nil
}

func refMissing(ctx context.Context, err error) bool {
	ee, ok := errors.AsType[*exec.ExitError](err)
	return ok && ee.ExitCode() == 1 && ctx.Err() == nil
}

func dirtyFiles(ctx context.Context, worktree string) ([]string, bool) {
	out, err := gitrepo.Run(ctx, worktree, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--no-renames")
	if err != nil {
		return nil, false
	}
	var files []string
	for rec := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if len(rec) > 3 {
			files = append(files, rec[3:])
		}
	}
	return files, true
}

func (a *app) dirtyOwners(worktree string, files []string) (map[string]string, map[string]bool) {
	owners, ran := map[string]string{}, map[string]bool{}
	if len(files) == 0 {
		return owners, ran
	}
	dir := gitrepo.Canonical(worktree)
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = filepath.Join(dir, filepath.FromSlash(f))
	}
	var open []*session
	newest := map[string]time.Time{}
	for _, s := range a.allSessions() {
		rec := s.snapshot()
		if rec.closed() || rec.GateFor != nil || rec.Worktree == "" || gitrepo.Canonical(rec.Worktree) != dir {
			continue
		}
		open = append(open, s)
		edited := s.editedSet()
		for i, f := range files {
			if edited[paths[i]] && (owners[f] == "" || rec.UpdatedAt.After(newest[f])) {
				owners[f], newest[f] = rec.ID, rec.UpdatedAt
			}
		}
	}
	var spans [][]commandSpan
	for i, f := range files {
		if owners[f] != "" {
			continue
		}
		info, err := os.Lstat(paths[i])
		if err != nil {
			continue
		}
		if spans == nil {
			spans = make([][]commandSpan, len(open))
			for j, s := range open {
				spans[j] = s.commandSpans()
			}
		}
		var start time.Time
		for j, s := range open {
			if at, ok := commandStart(spans[j], info.ModTime()); ok && at.After(start) {
				owners[f], ran[f], start = s.snapshot().ID, true, at
			}
		}
	}
	return owners, ran
}

type commandSpan struct {
	start, end time.Time
	ended      bool
}

func (c commandSpan) coversFile(t time.Time) bool {
	return !c.start.After(t.Add(commandClockSlack)) && !(c.ended && c.end.Before(t))
}

func (s *session) commandSpans() []commandSpan {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	open := turnActive(s.rec)
	var spans []commandSpan
	consider := func(en *entry, after []*entry) {
		if en.Kind != entryTool || en.At.IsZero() || toolKind(en.Tool) != "execute" {
			return
		}
		end, ended := commandEnd(after, en.At)
		if !ended && !open {
			return
		}
		spans = append(spans, commandSpan{start: en.At, end: end, ended: ended})
	}
	for i, en := range s.entries {
		consider(en, s.entries[i+1:])
	}
	for _, sub := range s.subagents {
		root := sub
		for root.parent != nil {
			root = root.parent
		}
		var after []*entry
		if i := slices.Index(s.entries, root.entry); i >= 0 {
			after = s.entries[i+1:]
		}
		for _, en := range sub.entries {
			consider(en, after)
		}
	}
	return spans
}

func commandStart(spans []commandSpan, t time.Time) (time.Time, bool) {
	var start time.Time
	for _, c := range spans {
		if c.coversFile(t) && c.start.After(start) {
			start = c.start
		}
	}
	return start, !start.IsZero()
}

func toolKind(tool map[string]json.RawMessage) string {
	var kind string
	if raw, ok := tool["kind"]; ok {
		_ = json.Unmarshal(raw, &kind)
	}
	return kind
}

func commandEnd(after []*entry, start time.Time) (time.Time, bool) {
	for _, en := range after {
		switch en.Kind {
		case entryAgent, entryThought, entryUser:
			if !en.At.IsZero() && !en.At.Before(start) {
				return en.At, true
			}
		}
	}
	return time.Time{}, false
}

func (s *session) editedSet() map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	seen, set := map[string]bool{}, map[string]bool{}
	add := func(entries []*entry) {
		for _, en := range entries {
			if en.Tool == nil {
				continue
			}
			for _, p := range editedPaths(en.Tool) {
				if !seen[p] {
					seen[p] = true
					set[gitrepo.Canonical(p)] = true
				}
			}
		}
	}
	add(s.entries)
	for _, sub := range s.subagents {
		add(sub.entries)
	}
	return set
}

func landFiles(ctx context.Context, dir, old, tree string) []string {
	files, _ := diffFiles(ctx, dir, old, tree)
	return files
}

func revParseIn(ctx context.Context, dir, rev string) (string, error) {
	out, err := gitrepo.Run(ctx, dir, "rev-parse", "-q", "--verify", rev)
	return strings.TrimSpace(string(out)), err
}

func (a *app) storeQueue(ctx context.Context, q *landQueue) {
	q.Updated = time.Now().UTC()
	if len(q.Entries) == 0 && len(q.Done) == 0 {
		logError("forget landing queue", a.host.StorageDelete(ctx, landQueueKey+q.ID))
	} else {
		logError("store landing queue", a.host.StorageSet(ctx, landQueueKey+q.ID, q))
	}
	logError("write landing queue mark", landgate.WriteQueueMark(landgate.QueueDir(a.hooksDir(), q.Common), q.Into, len(q.Entries) > 0))
}

func (a *app) tellQueue(tells []queueTell) {
	for _, t := range tells {
		s := a.session(t.session)
		if s == nil {
			continue
		}
		if err := a.submit(s, &promptArgs{Text: t.text, QueueEntry: t.entry}); err != nil && !errors.Is(err, errClosed) {
			fmt.Fprintln(os.Stderr, "agents: landing queue prompt:", err)
		}
	}
}

func (a *app) advanceQueue(ctx context.Context, common, into string) {
	if _, err := a.mutateQueue(ctx, queueID(common, into), nil, "", nil); err != nil && !errors.Is(err, errQueueUnknown) {
		logError("advance landing queue", err)
	}
}

func (a *app) passStuck(ctx context.Context, q *landQueue, now time.Time) []queueTell {
	h, ok := q.passable()
	if !ok {
		return nil
	}
	if e := q.Entries[h]; e.State == queueHead {
		if a.headActive(q, e) {
			a.queues.markActive(e.ID, now)
			return nil
		}
		if !e.silent(a.queues.activeAt(e.ID), now, queueStuck) {
			return nil
		}
	}
	if !q.pass(h) {
		return nil
	}
	return a.settle(ctx, q, now, "")
}

func (l *landQueues) markActive(id string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.active == nil {
		l.active = map[string]time.Time{}
	}
	l.active[id] = now
}

func (l *landQueues) activeAt(id string) time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.active[id]
}

func (a *app) headActive(q *landQueue, e queueEntry) bool {
	s := a.session(e.Session)
	if s == nil {
		return false
	}
	rec := s.snapshot()
	if rec.Status == statusRunning {
		return true
	}
	st := s.landReview(q.Into, e.Source)
	if st.Run == "" || st.Last != "" || st.Request != "" {
		return false
	}
	_, reviewing := a.reviewing(rec.ID, st)
	return reviewing || a.checking(st) || a.gateRunOpen(st.Run)
}

func (a *app) landQueueLoop(every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-a.quit:
			return
		case <-t.C:
			a.checkQueues("")
		}
	}
}

func (a *app) checkQueues(workspaceID string) {
	ctx, cancel := context.WithTimeout(a.host.Own("check the land queues"), cleanupLimit)
	defer cancel()
	a.queues.mu.Lock()
	var ids []string
	for id, q := range a.queues.byID {
		if workspaceID == "" || q.Workspace == workspaceID {
			ids = append(ids, id)
		}
	}
	for id := range a.queues.unread {
		ids = append(ids, id)
	}
	a.queues.mu.Unlock()
	for _, id := range ids {
		if _, err := a.mutateQueue(ctx, id, nil, "", nil); err != nil && !errors.Is(err, errQueueUnknown) {
			logError("check landing queue", err)
		}
		go a.reviewAhead(id)
	}
}

func (a *app) advanceLanded(ctx context.Context, args landGateArgs) {
	if _, common, err := gitrepo.Dirs(ctx, args.Target); err == nil {
		a.advanceQueue(ctx, common, args.Into)
	}
}

func (a *app) leaveQueues(ctx context.Context, session, heir string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupLimit)
	defer cancel()
	for _, q := range a.queues.all() {
		if !slices.ContainsFunc(q.Entries, func(e queueEntry) bool { return e.landsFor(session) }) {
			continue
		}
		_, err := a.mutateQueue(ctx, q.ID, nil, "", func(q *landQueue) error {
			q.leave(session, heir)
			return nil
		})
		logError("leave landing queue", err)
	}
}

func (l *landQueues) timesOf(args landGateArgs) (since, head time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, q := range l.byID {
		if q.Into != args.Into {
			continue
		}
		for _, e := range slices.Concat(q.Entries, q.Done) {
			if e.Session == args.Session && e.Source == args.Source && e.Tree == args.Tree && !e.HeadAt.IsZero() {
				return e.Since, e.HeadAt
			}
		}
	}
	return time.Time{}, time.Time{}
}

func (l *landQueues) placeOf(session string) *queuePlace {
	l.mu.Lock()
	defer l.mu.Unlock()
	var best *queuePlace
	for _, q := range l.byID {
		for i, e := range q.Entries {
			if e.Session != session || e.Mode == queueModeDirty {
				continue
			}
			p := queuePlace{Queue: q.ID, Into: q.Into, Place: i + 1, Of: len(q.Entries), State: e.State, Why: e.Why}
			if best == nil || p.Place < best.Place || p.Place == best.Place && p.Queue < best.Queue {
				best = &p
			}
		}
	}
	return best
}

func (l *landQueues) waits(session string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, q := range l.byID {
		if slices.ContainsFunc(q.Entries, func(e queueEntry) bool { return e.Session == session && entryWaits(e) }) {
			return true
		}
	}
	return false
}

func (a *app) childWaits(parent string) bool {
	a.queues.mu.Lock()
	var waiting []string
	for _, q := range a.queues.byID {
		for _, e := range q.Entries {
			if entryWaits(e) {
				waiting = append(waiting, e.Session)
			}
		}
	}
	a.queues.mu.Unlock()
	return slices.ContainsFunc(waiting, func(id string) bool {
		s := a.session(id)
		return s != nil && s.snapshot().ParentSession == parent
	})
}

func (l *landQueues) has(session string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, q := range l.byID {
		if slices.ContainsFunc(q.Entries, func(e queueEntry) bool { return e.Session == session }) {
			return true
		}
	}
	return false
}

func (a *app) landQueueCommand(_ context.Context, cmd pluginsdk.CommandRun, _ struct{}) (any, error) {
	return landQueueResult{Queues: a.queueTrees(cmd.WorkspaceID, a.refs(cmd.WorkspaceID))}, nil
}

func (a *app) queueInWorkspace(q landQueue, workspaceID string) bool {
	if q.Workspace == workspaceID {
		return true
	}
	return slices.ContainsFunc(q.Entries, func(e queueEntry) bool {
		s := a.session(e.Session)
		return s != nil && s.snapshot().Workspace == workspaceID
	})
}

func (a *app) rowFacts(q landQueue) []entryFacts {
	facts := make([]entryFacts, len(q.Entries))
	titles := a.entryTitles(q.Entries)
	for i, e := range q.Entries {
		facts[i] = entryFacts{title: titles[i], step: a.headStep(q, e), marks: a.entryMarks(q, e)}
		if q.mayStick(i) {
			facts[i].active, facts[i].last = a.headActive(&q, e), a.queues.activeAt(e.ID)
		}
	}
	return facts
}

func (a *app) landQueueMoveCommand(ctx context.Context, cmd pluginsdk.CommandRun, args queueEntryArgs) (any, error) {
	if !a.userWord(cmd) {
		return nil, errUserOnly
	}
	return nil, a.reorderQueue(ctx, cmd.WorkspaceID, args, (*landQueue).move)
}

// reorderQueue gives a queue of another workspace the answer of one that is not there.
func (a *app) reorderQueue(ctx context.Context, workspaceID string, args queueEntryArgs, change func(*landQueue, queueEntryArgs) error) error {
	_, err := a.mutateQueue(ctx, args.Queue, nil, "", func(q *landQueue) error {
		if workspaceID != "" && !a.queueInWorkspace(*q, workspaceID) {
			return errQueueUnknown
		}
		return change(q, args)
	})
	return err
}

func (a *app) landQueueSkipCommand(ctx context.Context, cmd pluginsdk.CommandRun, args queueEntryArgs) (any, error) {
	if !a.userWord(cmd) {
		return nil, errUserOnly
	}
	return nil, a.reorderQueue(ctx, cmd.WorkspaceID, args, (*landQueue).skip)
}

func (a *app) landQueueRemoveCommand(ctx context.Context, cmd pluginsdk.CommandRun, args queueEntryArgs) (any, error) {
	if !a.userWord(cmd) {
		return nil, errUserOnly
	}
	return nil, a.removeEntry(ctx, cmd.WorkspaceID, args)
}

func (a *app) removeEntry(ctx context.Context, workspaceID string, args queueEntryArgs) error {
	var gone queueEntry
	into := ""
	err := a.reorderQueue(ctx, workspaceID, args, func(q *landQueue, args queueEntryArgs) (err error) {
		into = q.Into
		gone, err = q.remove(args.Entry)
		return err
	})
	if err == nil && gone.Session != "" {
		a.tellQueue([]queueTell{{session: gone.Session, text: fmt.Sprintf(queueRemovedFormat, landingName(gone), into)}})
	}
	return err
}
