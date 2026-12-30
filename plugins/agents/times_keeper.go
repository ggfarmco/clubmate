package main

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/files"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/internal/claudectx"
	"clubmate/plugins/agents/internal/eventlog"
	"clubmate/plugins/agents/internal/turntimes"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/claudecli"
)

const (
	timesDirName   = "times"
	timesTodoName  = "todo"
	timesInfoExt   = ".json"
	timesAfterEnv  = "CLUBMATE_AGENTS_TIMES_AFTER"
	timesAfter     = 2 * time.Second
	timesAgain     = 30 * time.Second
	timesLive      = 5 * time.Second
	timesOpenStop  = time.Minute
	timesFresh     = 5 * time.Minute
	timesPace      = 2 * time.Second
	timesUnused    = 10 * time.Minute
	timesTick      = time.Hour
	timesWait      = 8 * time.Second
	timesOpenRetry = time.Minute
	timesTodoRetry = time.Minute
	timesTodoTries = 3
	timesTodoAge   = 24 * time.Hour
	timesReports   = 32
	timesQuitEvery = 256
)

var (
	errTimesStopped = errors.New("the plugin stops")
	errTimesLate    = errors.New("the numbers are not ready yet")
)

type reportKey struct {
	Workspace string
	Session   string
	Turn      int
	Filter    turntimes.Filter
}

type timesKeeper struct {
	a     *app
	dir   string
	after time.Duration
	wake  chan struct{}

	mu      sync.Mutex
	due     map[string]time.Time
	todo    []string
	wants   []timesWant
	puts    []stopsPut
	stale   []reportKey
	cache   map[reportKey]*timesReport
	gens    map[string]int
	cursors map[string]int64
	old     []oldLog
	oldRead int
	oldAll  int

	store   *turntimes.Store
	meters  map[string]*timesMeter
	rows    timesRows
	failed  map[string]bool
	tries   map[string]int
	retried map[string]bool
	oldAt   time.Time
	todoAt  time.Time
	pruneAt time.Time

	confirmed map[string][]string
	stopsLost bool
}

type timesWant struct {
	key  reportKey
	done chan timesAnswer
}

type timesAnswer struct {
	report turntimes.Report
	err    error
}

type timesReport struct {
	report turntimes.Report
	ready  bool
	queued bool
	gen    int
	at     time.Time
	used   time.Time
	again  time.Time
}

type timesMeter struct {
	*turntimes.Meter
	off    int64
	readAt time.Time
	paths  map[string]string
	read   map[string]int64
}

type timesBatch struct {
	rows  map[string]turntimes.Row
	stops *turntimes.StopBook
}

type oldLog struct {
	id    string
	stops bool
	tries int
}

type timesSource struct {
	ID        string          `json:"session"`
	Workspace string          `json:"workspace"`
	Agent     string          `json:"agent"`
	Hidden    bool            `json:"hidden,omitempty"`
	Card      *agentsapi.Card `json:"card,omitempty"`
	path      string
	working   func() bool
}

type timesRows struct {
	from  time.Time
	used  time.Time
	rows  map[string][]turntimes.Row
	index map[string]int
}

func newTimesKeeper(a *app) *timesKeeper {
	return &timesKeeper{
		a:     a,
		dir:   filepath.Join(a.stateDir, timesDirName),
		after: envDelay(timesAfterEnv, timesAfter),
		wake:  make(chan struct{}, 1),

		due:     map[string]time.Time{},
		cache:   map[reportKey]*timesReport{},
		gens:    map[string]int{},
		cursors: map[string]int64{},
		meters:  map[string]*timesMeter{},
		failed:  map[string]bool{},
		tries:   map[string]int{},
		retried: map[string]bool{},

		confirmed: map[string][]string{},
	}
}

func (k *timesKeeper) run() {
	for {
		err := k.open()
		if err == nil {
			break
		}
		logError("open the times store", err)
		if !k.sleep(timesOpenRetry) {
			return
		}
	}
	for !k.a.stopping() {
		if k.step() {
			continue
		}
		if !k.sleep(k.idle()) {
			return
		}
	}
}

func (k *timesKeeper) ended(session string) {
	k.mu.Lock()
	k.due[session] = time.Now().Add(k.after)
	k.mu.Unlock()
	k.poke()
}

func (k *timesKeeper) report(key reportKey) (turntimes.Report, bool) {
	works := k.works(key)
	k.mu.Lock()
	defer k.mu.Unlock()
	c := k.cache[key]
	if c == nil {
		c = &timesReport{}
		k.cache[key] = c
		k.dropReportsLocked()
	}
	c.used = time.Now()
	every := againAfter(c.report, works)
	switch {
	case c.queued:
	case !c.ready || c.gen != k.genLocked(key) || time.Since(c.at) > timesFresh || every > 0 && time.Since(c.at) > every:
		k.queueLocked(key, c)
		k.poke()
	case every > 0 && c.again.IsZero():
		c.again = c.at.Add(every)
		k.poke()
	}
	return c.report, c.ready
}

func againAfter(r turntimes.Report, works bool) time.Duration {
	switch {
	case works || r.Live():
		return timesLive
	case r.Standing:
		return timesOpenStop
	}
	return 0
}

func (k *timesKeeper) works(key reportKey) bool {
	if key.Session == "" {
		return false
	}
	s := k.a.session(key.Session)
	return s != nil && s.working()
}

func (k *timesKeeper) want(ctx context.Context, key reportKey) (turntimes.Report, error) {
	w := timesWant{key: key, done: make(chan timesAnswer, 1)}
	k.mu.Lock()
	k.wants = append(k.wants, w)
	k.mu.Unlock()
	k.poke()
	ctx, cancel := context.WithTimeout(ctx, timesWait)
	defer cancel()
	select {
	case r := <-w.done:
		return r.report, r.err
	case <-ctx.Done():
	case <-k.a.quit:
	}
	r, ready := k.report(key)
	if !ready {
		return turntimes.Report{}, errTimesLate
	}
	return r, errTimesLate
}

func (k *timesKeeper) progress() (read, of int) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.oldRead, k.oldAll
}

func (k *timesKeeper) keepLog(rec record, size int64) (target string, ok bool) {
	k.mu.Lock()
	cursor, known := k.cursors[rec.ID]
	k.mu.Unlock()
	if rec.ImportedFrom != "" || size <= 0 || known && cursor == size {
		return "", false
	}
	info := timesSource{ID: rec.ID, Workspace: rec.Workspace, Agent: rec.Agent, Hidden: timesHidden(rec), Card: rec.Card}
	raw, err := json.Marshal(info)
	if err == nil {
		err = files.Save(k.todoPath(rec.ID, timesInfoExt), raw)
	}
	if err != nil {
		logError("keep the log of a deleted session for its times", err)
		return "", false
	}
	return k.todoPath(rec.ID, eventlog.Ext), true
}

func (k *timesKeeper) dropLog(session string) {
	logError("drop the times note of a session", removeFile(k.todoPath(session, timesInfoExt)))
}

func (k *timesKeeper) deleted(session string) {
	k.mu.Lock()
	k.todo = append(k.todo, session)
	delete(k.due, session)
	k.mu.Unlock()
	k.poke()
}

func timesHidden(rec record) bool {
	return rec.Night != "" || rec.isAside()
}

func (k *timesKeeper) poke() {
	select {
	case k.wake <- struct{}{}:
	default:
	}
}

func (k *timesKeeper) sleep(d time.Duration) bool {
	t := time.NewTimer(max(d, time.Millisecond))
	defer t.Stop()
	select {
	case <-k.a.quit:
		return false
	case <-k.wake:
	case <-t.C:
	}
	return true
}

func (k *timesKeeper) open() error {
	now := time.Now()
	store, err := turntimes.OpenStore(k.dir, now)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(k.dir, timesTodoName), 0o700); err != nil {
		return err
	}
	k.store, k.pruneAt = store, now.Add(timesTick)
	todo, err := k.sweepTodo()
	if err != nil {
		return err
	}
	old := k.unread(now)
	if store.StopsSince().IsZero() {
		old = append(old, k.stopLogs(now)...)
	}
	if len(old) == 0 {
		k.oldOver()
	}
	k.mu.Lock()
	k.todo = append(todo, k.todo...)
	k.old, k.oldAll, k.oldRead = old, len(old), 0
	k.mu.Unlock()
	return nil
}

func (k *timesKeeper) sweepTodo() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(k.dir, timesTodoName))
	if err != nil {
		return nil, err
	}
	var logs []string
	for _, e := range entries {
		if id, ok := strings.CutSuffix(e.Name(), eventlog.Ext); ok {
			logs = append(logs, id)
		}
	}
	for _, e := range entries {
		id := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		if filepath.Ext(e.Name()) != eventlog.Ext && !slices.Contains(logs, id) {
			logError("drop a lone times note", removeFile(filepath.Join(k.dir, timesTodoName, e.Name())))
		}
	}
	return logs, nil
}

func (k *timesKeeper) unread(now time.Time) []oldLog {
	type found struct {
		id string
		at time.Time
	}
	var logs []found
	cursors := map[string]int64{}
	for _, s := range k.a.allSessions() {
		rec := s.snapshot()
		if rec.ImportedFrom != "" {
			continue
		}
		cursor := k.store.Cursor(rec.ID).Off
		cursors[rec.ID] = cursor
		info, err := os.Stat(s.log.Path())
		if err != nil || info.Size() == cursor || now.Sub(info.ModTime()) > turntimes.Keep {
			continue
		}
		logs = append(logs, found{id: rec.ID, at: info.ModTime()})
	}
	slices.SortFunc(logs, func(a, b found) int { return b.at.Compare(a.at) })
	list := make([]oldLog, 0, len(logs))
	for _, l := range logs {
		list = append(list, oldLog{id: l.id})
	}
	k.mu.Lock()
	maps.Copy(k.cursors, cursors)
	k.mu.Unlock()
	return list
}

func (k *timesKeeper) step() bool {
	now := time.Now()
	if now.After(k.pruneAt) {
		k.pruneAt = now.Add(timesTick)
		logError("prune the times store", k.store.Prune(now))
	}
	k.dropUnused(now)
	switch {
	case k.stepTodo(now), k.stepDue(now), k.stepPut(), k.stepWant(now), k.stepStale(now):
		return true
	}
	return k.stepOld(now)
}

func (k *timesKeeper) idle() time.Duration {
	now := time.Now()
	next := k.pruneAt
	sooner := func(at time.Time) {
		if at.Before(next) {
			next = at
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, at := range k.due {
		sooner(at)
	}
	for key, c := range k.cache {
		sooner(c.used.Add(timesUnused))
		if c.queued && slices.Contains(k.stale, key) {
			sooner(c.at.Add(timesPace))
		}
		if !c.again.IsZero() {
			sooner(c.again)
		}
	}
	if len(k.old) > 0 {
		sooner(k.oldAt)
	}
	if len(k.todo) > 0 {
		sooner(k.todoAt)
	}
	if k.rows.rows != nil {
		sooner(k.rows.used.Add(timesUnused))
	}
	return next.Sub(now)
}

func (k *timesKeeper) stepTodo(now time.Time) bool {
	k.mu.Lock()
	if len(k.todo) == 0 || now.Before(k.todoAt) {
		k.mu.Unlock()
		return false
	}
	id := k.todo[0]
	k.todo = k.todo[1:]
	k.mu.Unlock()
	err := k.readDeleted(id)
	if errors.Is(err, errTimesStopped) {
		return true
	}
	delete(k.meters, id)
	if err == nil {
		k.dropTodo(id)
		return true
	}
	k.tries[id]++
	info, statErr := os.Stat(k.todoPath(id, timesInfoExt))
	if k.tries[id] < timesTodoTries && statErr == nil && now.Sub(info.ModTime()) < timesTodoAge {
		k.mu.Lock()
		k.todo = append(k.todo, id)
		k.todoAt = now.Add(timesTodoRetry)
		k.mu.Unlock()
		return true
	}
	logError("the times of deleted session "+id+" are lost", err)
	k.dropTodo(id)
	return true
}

func (k *timesKeeper) readDeleted(id string) error {
	raw, err := os.ReadFile(k.todoPath(id, timesInfoExt))
	if err != nil {
		return err
	}
	var src timesSource
	if err := json.Unmarshal(raw, &src); err != nil {
		return err
	}
	src.path = k.todoPath(id, eventlog.Ext)
	if err := k.read(src); err != nil {
		return err
	}
	info, err := os.Stat(k.todoPath(id, timesInfoExt))
	if err != nil {
		return err
	}
	return k.endStop(src, info.ModTime())
}

func (k *timesKeeper) dropTodo(id string) {
	delete(k.tries, id)
	logError("drop a read log", errors.Join(removeFile(k.todoPath(id, eventlog.Ext)), removeFile(k.todoPath(id, timesInfoExt))))
	k.mu.Lock()
	delete(k.cursors, id)
	k.mu.Unlock()
}

func (k *timesKeeper) todoPath(id, ext string) string {
	return filepath.Join(k.dir, timesTodoName, id+ext)
}

func (k *timesKeeper) stepDue(now time.Time) bool {
	k.mu.Lock()
	var id string
	for s, at := range k.due {
		if !at.After(now) && (id == "" || at.Before(k.due[id])) {
			id = s
		}
	}
	delete(k.due, id)
	k.mu.Unlock()
	if id == "" {
		return false
	}
	src, ok := k.source(id)
	if !ok {
		delete(k.meters, id)
		return true
	}
	k.tell(src, k.read(src))
	if mt := k.meters[id]; mt != nil {
		if turn := mt.Untold(); turn != "" && !k.retried[turn] {
			k.retried[turn] = true
			k.mu.Lock()
			k.due[id] = now.Add(timesAgain)
			k.mu.Unlock()
		}
	}
	if s := k.a.session(id); s == nil || s.snapshot().closed() {
		delete(k.meters, id)
	}
	return true
}

func (k *timesKeeper) stepWant(now time.Time) bool {
	k.mu.Lock()
	if len(k.wants) == 0 {
		k.mu.Unlock()
		return false
	}
	w := k.wants[0]
	k.wants = k.wants[1:]
	k.mu.Unlock()
	r, err := k.compute(w.key, now)
	logError("compute times", err)
	w.done <- timesAnswer{report: r, err: err}
	return true
}

func (k *timesKeeper) stepStale(now time.Time) bool {
	k.mu.Lock()
	for key, c := range k.cache {
		if c.again.IsZero() || c.again.After(now) || c.queued {
			continue
		}
		c.again = time.Time{}
		k.queueLocked(key, c)
	}
	i := slices.IndexFunc(k.stale, func(key reportKey) bool {
		c := k.cache[key]
		return c == nil || !c.ready || now.Sub(c.at) >= timesPace
	})
	if i < 0 {
		k.mu.Unlock()
		return false
	}
	key := k.stale[i]
	k.stale = slices.Delete(k.stale, i, i+1)
	c := k.cache[key]
	if c == nil || c.ready && now.Sub(c.used) > timesFresh {
		if c != nil {
			c.queued = false
		}
		k.mu.Unlock()
		return true
	}
	k.mu.Unlock()
	r, err := k.compute(key, now)
	k.mu.Lock()
	c = k.cache[key]
	if c == nil {
		k.mu.Unlock()
		return true
	}
	c.queued, c.at = false, now
	if err == nil {
		c.report, c.ready, c.gen = r, true, k.genLocked(key)
	}
	k.mu.Unlock()
	if err != nil {
		logError("compute times", err)
		return true
	}
	// A subscribed client calls report on refresh and schedules the next live sample.
	if k.a.host != nil {
		logError("refresh times", k.a.host.Invalidate(k.a.host.Own("redraw the times"), key.Workspace, routeTimesPage, nil))
	}
	k.a.kick(key.Workspace)
	return true
}

func (k *timesKeeper) stepOld(now time.Time) bool {
	k.mu.Lock()
	if len(k.old) == 0 || now.Before(k.oldAt) {
		k.mu.Unlock()
		return false
	}
	log := k.old[0]
	k.mu.Unlock()
	err := k.readOld(log)
	if errors.Is(err, errTimesStopped) {
		return true
	}
	k.oldAt = time.Now().Add(time.Since(now))
	k.mu.Lock()
	k.old = k.old[1:]
	if log.tries++; log.stops && err != nil && log.tries < timesTodoTries {
		k.old = append(k.old, log)
		k.oldAt = now.Add(timesTodoRetry)
		k.mu.Unlock()
		return true
	}
	k.stopsLost = k.stopsLost || log.stops && err != nil
	k.oldRead++
	over := len(k.old) == 0
	if over {
		k.old, k.oldAll, k.oldRead = nil, 0, 0
	}
	k.mu.Unlock()
	if over {
		k.oldOver()
		k.touchAll()
	}
	return true
}

func (k *timesKeeper) readOld(log oldLog) error {
	src, ok := k.source(log.id)
	if !ok {
		return nil
	}
	if log.stops {
		err := k.readOldStops(src)
		k.tell(src, err)
		return err
	}
	err := k.read(src)
	if errors.Is(err, errTimesStopped) {
		return err
	}
	k.tell(src, err)
	if !src.working() {
		delete(k.meters, log.id)
	}
	return nil
}

func (k *timesKeeper) touchAll() {
	k.mu.Lock()
	defer k.mu.Unlock()
	for key, c := range k.cache {
		c.gen = -1
		k.queueLocked(key, c)
	}
}

func (k *timesKeeper) queueLocked(key reportKey, c *timesReport) {
	if c.queued {
		return
	}
	c.queued = true
	k.stale = append(k.stale, key)
}

func (k *timesKeeper) tell(src timesSource, err error) {
	switch {
	case err == nil:
		delete(k.failed, src.ID)
	case errors.Is(err, errTimesStopped), k.failed[src.ID]:
	default:
		k.failed[src.ID] = true
		logError("read the times of session "+src.ID, err)
	}
}

func (k *timesKeeper) source(id string) (timesSource, bool) {
	s := k.a.session(id)
	if s == nil {
		return timesSource{}, false
	}
	rec := s.snapshot()
	if rec.ImportedFrom != "" {
		return timesSource{}, false
	}
	return timesSource{ID: id, Workspace: rec.Workspace, Agent: rec.Agent, Hidden: timesHidden(rec), Card: rec.Card, path: s.log.Path(), working: s.working}, true
}

func (k *timesKeeper) read(src timesSource) error {
	f, err := os.Open(src.path)
	if errors.Is(err, fs.ErrNotExist) && src.working != nil {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	mt, err := k.meter(src, f)
	if err != nil {
		return err
	}
	b := timesBatch{rows: map[string]turntimes.Row{}, stops: turntimes.NewStopBook(k.store.OpenStop(src.ID))}
	err = k.readOn(f, mt, src, b)
	if err == nil {
		k.addRequests(mt, src, b.keep)
		stops := src.stops(b.stops.Changed(), mt.Model)
		mt.Trim()
		err = k.save(mt, src, b.rows, stops)
	}
	if err != nil {
		delete(k.meters, src.ID)
		return err
	}
	mt.readAt = time.Now()
	return nil
}

func (k *timesKeeper) readOn(f *os.File, mt *timesMeter, src timesSource, b timesBatch) error {
	if err := k.takeLines(f, mt, b); err != nil {
		return err
	}
	open := mt.OpenID()
	if open == "" || src.working != nil && src.working() {
		return nil
	}
	if err := k.takeLines(f, mt, b); err != nil {
		return err
	}
	if mt.OpenID() == open {
		if row, ok := mt.Close(); ok {
			b.keep([]turntimes.Row{row})
		}
	}
	return nil
}

func (k *timesKeeper) meter(src timesSource, f *os.File) (*timesMeter, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if mt := k.meters[src.ID]; mt != nil && info.Size() >= mt.off {
		return mt, nil
	}
	cursor := k.store.Cursor(src.ID)
	last, err := k.store.LastRow(src.ID)
	if err != nil {
		return nil, err
	}
	if !continues(f, info.Size(), cursor) {
		cursor, last = turntimes.Cursor{}, nil
	}
	mt := &timesMeter{Meter: turntimes.NewMeter(src.Agent, callTimes(src.Agent), last), off: cursor.Off, paths: map[string]string{}, read: map[string]int64{}}
	mt.Resume(cursor.Off, cursor.Last)
	k.meters[src.ID] = mt
	return mt, nil
}

// callTimes reads a journal with care when its agent says nothing about it.
func callTimes(agentID string) turntimes.Traits {
	if t, ok := agentByID(agentID).(agent.Timed); ok {
		return t.CallTimes()
	}
	return turntimes.Traits{JoinsCalls: true}
}

func continues(f *os.File, size int64, c turntimes.Cursor) bool {
	if c.Off == 0 || c.Off > size {
		return false
	}
	before := make([]byte, 1)
	if _, err := f.ReadAt(before, c.Off-1); err != nil || before[0] != '\n' {
		return false
	}
	line, err := bufio.NewReaderSize(io.NewSectionReader(f, c.Off, size-c.Off), 64<<10).ReadBytes('\n')
	if err != nil {
		return true
	}
	return turntimes.SeqOf(line) > c.Last
}

func (k *timesKeeper) takeLines(f *os.File, mt *timesMeter, b timesBatch) error {
	return k.eachLine(f, mt.off, math.MaxInt64, func(line []byte, end int64) {
		mt.off = end
		rows, events := mt.Take(line, end)
		b.keep(rows)
		b.stops.Take(events...)
	})
}

func (k *timesKeeper) eachLine(f *os.File, from, to int64, take func(line []byte, end int64)) error {
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		return err
	}
	r := bufio.NewReaderSize(f, 1<<20)
	for n := 1; from < to; n++ {
		line, err := r.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		from += int64(len(line))
		take(line, from)
		if n%timesQuitEvery == 0 && k.a.stopping() {
			return errTimesStopped
		}
	}
	return nil
}

func (b timesBatch) keep(list []turntimes.Row) {
	for _, r := range list {
		b.rows[r.ID] = r
	}
}

func (k *timesKeeper) addRequests(mt *timesMeter, src timesSource, keep func([]turntimes.Row)) {
	for _, id := range mt.ClaudeSessions() {
		path := mt.paths[id]
		if path == "" {
			found, err := claudectx.Find(claudecli.ConfigDir(), id)
			if err != nil {
				continue
			}
			path = found
			mt.paths[id] = path
		}
		subs, err := claudectx.Subagents(path)
		k.tell(src, err)
		var all []claudectx.Request
		for _, p := range append([]string{path}, subs...) {
			info, err := os.Stat(p)
			if err != nil || info.Size() == mt.read[p] {
				continue
			}
			if info.Size() < mt.read[p] {
				mt.read[p] = 0
			}
			reqs, next, err := claudectx.Requests(p, mt.read[p])
			if err != nil {
				k.tell(src, err)
				continue
			}
			mt.read[p] = next
			all = append(all, reqs...)
		}
		keep(mt.AddRequests(id, all))
	}
}

func (k *timesKeeper) save(mt *timesMeter, src timesSource, rows map[string]turntimes.Row, stops []turntimes.Stop) error {
	list := slices.SortedFunc(maps.Values(rows), func(a, b turntimes.Row) int { return cmp.Compare(a.Seq, b.Seq) })
	for i := range list {
		list[i].Workspace, list[i].Hidden = src.Workspace, src.Hidden
	}
	off, seq := mt.End()
	var mark *turntimes.Mark
	if mt.OpenID() == "" && off > k.store.Cursor(src.ID).Off {
		if n := len(list); n > 0 {
			list[n-1].Off, list[n-1].Last = off, seq
		} else {
			mark = &turntimes.Mark{Session: src.ID, Off: off, Last: seq}
		}
	}
	if len(list) == 0 && len(stops) == 0 && mark == nil {
		return nil
	}
	if err := k.store.Append(list, stops, mark); err != nil {
		return err
	}
	k.rows.put(list)
	k.mu.Lock()
	k.cursors[src.ID] = k.store.Cursor(src.ID).Off
	k.mu.Unlock()
	if len(list) > 0 || len(stops) > 0 {
		k.moved(src.ID, src.Workspace)
	}
	return nil
}

func (k *timesKeeper) moved(keys ...string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, key := range keys {
		k.gens[key]++
	}
	for key, c := range k.cache {
		if c.ready && c.gen != k.genLocked(key) {
			k.queueLocked(key, c)
		}
	}
}

func (k *timesKeeper) compute(key reportKey, now time.Time) (turntimes.Report, error) {
	if key.Session == "" {
		return k.period(key, now)
	}
	var live *turntimes.Row
	if src, ok := k.source(key.Session); ok {
		live = k.refresh(src, now)
	}
	var rows []turntimes.Row
	if first := k.store.SessionFirst(key.Session); !first.IsZero() {
		var err error
		if rows, err = k.store.Load(first, key.Session); err != nil {
			return turntimes.Report{}, err
		}
	}
	r := turntimes.Session(rows, key.Turn, live)
	if key.Turn > 0 {
		return r, nil
	}
	spans, _, err := k.endedStops("", key.Session, rows, time.Time{}, now)
	if err != nil {
		return turntimes.Report{}, err
	}
	r.Stops, r.Standing = turntimes.SessionStops(spans), standing(spans)
	if live != nil {
		rows = append(rows, *live)
	}
	r.Strip = turntimes.StripOf(rows, r.Stops)
	return r, nil
}

func standing(spans []turntimes.StopSpan) bool {
	return slices.ContainsFunc(spans, func(s turntimes.StopSpan) bool { return s.Open })
}

func (k *timesKeeper) refresh(src timesSource, now time.Time) *turntimes.Row {
	if mt := k.meters[src.ID]; mt == nil || now.Sub(mt.readAt) >= timesLive || !src.working() {
		k.tell(src, k.read(src))
	}
	if mt := k.meters[src.ID]; mt != nil && src.working() {
		if row, ok := mt.Open(now); ok {
			return &row
		}
	}
	return nil
}

func (k *timesKeeper) period(key reportKey, now time.Time) (turntimes.Report, error) {
	start := key.Filter.From(now)
	from := start.Add(start.Sub(now))
	if err := k.keepRows(from, now); err != nil {
		return turntimes.Report{}, err
	}
	spans, live, err := k.endedStops(key.Workspace, "", k.rows.rows[key.Workspace], start, now)
	if err != nil {
		return turntimes.Report{}, err
	}
	rows := k.rows.rows[key.Workspace]
	clock := turntimes.Clock{Now: now, Since: k.store.Since(), First: k.store.First(key.Workspace), Stops: k.store.StopsSince(), Zone: time.Local}
	r := turntimes.Period(rows, key.Filter, clock)
	r.Stops, r.Standing = turntimes.StopsOf(spans, append(slices.Clip(rows), live...), key.Filter, clock), standing(spans)
	return r, nil
}

func (k *timesKeeper) keepRows(from, now time.Time) error {
	if k.rows.rows == nil || from.Before(k.rows.from) {
		rows, err := k.store.Load(from, "")
		if err != nil {
			return err
		}
		k.rows = newTimesRows(from, rows)
	}
	k.rows.used = now
	return nil
}

func newTimesRows(from time.Time, rows []turntimes.Row) timesRows {
	r := timesRows{from: from, rows: map[string][]turntimes.Row{}, index: map[string]int{}}
	r.put(rows)
	return r
}

func (r *timesRows) put(rows []turntimes.Row) {
	if r.rows == nil {
		return
	}
	for _, row := range rows {
		if i, ok := r.index[row.ID]; ok {
			r.rows[row.Workspace][i] = row
			continue
		}
		r.index[row.ID] = len(r.rows[row.Workspace])
		r.rows[row.Workspace] = append(r.rows[row.Workspace], row)
	}
}

func (k *timesKeeper) dropUnused(now time.Time) {
	if k.rows.rows != nil && now.Sub(k.rows.used) > timesUnused {
		k.rows = timesRows{}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	maps.DeleteFunc(k.cache, func(_ reportKey, c *timesReport) bool { return !c.queued && now.Sub(c.used) > timesUnused })
}

func (k *timesKeeper) dropReportsLocked() {
	for len(k.cache) > timesReports {
		var oldest reportKey
		found := false
		for key, c := range k.cache {
			if c.used.IsZero() {
				continue
			}
			if !found || c.used.Before(k.cache[oldest].used) {
				oldest, found = key, true
			}
		}
		if !found {
			return
		}
		delete(k.cache, oldest)
	}
}

func (k *timesKeeper) genLocked(key reportKey) int {
	return k.gens[cmp.Or(key.Session, key.Workspace)]
}

func removeFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", path, err)
	}
	return nil
}
