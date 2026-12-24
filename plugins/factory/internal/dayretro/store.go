package dayretro

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"

	"clubmate/pkg/id"
	"clubmate/plugins/factory/internal/council"
)

const (
	dayPrefix      = "day/"
	checkedPrefix  = "daychecked/"
	fromPrefix     = "dayfrom/"
	tidyPrefix     = "daytidy/"
	undoPrefix     = "dayundo/"
	findingsPrefix = "findings/"

	keepTexts = 60 * 24 * time.Hour
)

var (
	ErrNoDay    = errors.New("there is no daily retro with this id")
	ErrTaken    = errors.New("each of these cards is in a daily retro already")
	errNoChange = errors.New("no change")
)

type Module struct {
	h       Storage
	now     func() time.Time
	changed func(ws string, d Day)
	texts   council.Texts
	locks   sync.Map
	mu      sync.RWMutex
	state   map[string]*days
}

type days struct {
	byID    map[string]Day
	checked string
	from    time.Time
}

type At struct {
	Stage string
	Round int
}

func New(h Storage, now func() time.Time, changed func(ws string, d Day)) *Module {
	return &Module{h: h, now: now, changed: changed, texts: council.NewTexts(h), state: map[string]*days{}}
}

func (d Day) Place() At {
	return At{Stage: d.Stage, Round: d.Round()}
}

func (m *Module) Load(ctx context.Context, ws string) error {
	if m.loaded(ws) {
		return nil
	}
	defer m.lock(ws)()
	return m.loadLocked(ctx, ws)
}

func (m *Module) Day(ws, day string) (Day, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := m.state[ws]
	if st == nil {
		return Day{}, false
	}
	d, ok := st.byID[day]
	return d.Clone(), ok
}

func (m *Module) Days(ws string) []Day {
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := m.state[ws]
	if st == nil {
		return nil
	}
	out := make([]Day, 0, len(st.byID))
	for _, d := range st.byID {
		out = append(out, d.Clone())
	}
	slices.SortFunc(out, func(x, y Day) int { return cmp.Or(y.At.Compare(x.At), cmp.Compare(y.ID, x.ID)) })
	return out
}

func (m *Module) Any(ws string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := m.state[ws]
	return st != nil && len(st.byID) > 0
}

func (m *Module) OpenDay(ws string) (Day, bool) {
	return m.find(ws, Day.Open)
}

func (m *Module) JobOfRun(ws, run string) (d Day, job string, ok bool) {
	d, ok = m.find(ws, func(d Day) bool {
		for name, s := range d.Runs {
			if run != "" && s.Run == run {
				job = name
				return true
			}
		}
		return false
	})
	return d, job, ok
}

func (m *Module) SeatOfRun(ws, run string) (d Day, s council.Seat, ok bool) {
	d, ok = m.find(ws, func(d Day) bool {
		if run == "" || d.Council == nil {
			return false
		}
		i := slices.IndexFunc(d.Council.Seats, func(s council.Seat) bool { return s.Run == run })
		if i >= 0 {
			s = d.Council.Seats[i].Clone()
		}
		return i >= 0
	})
	return d, s, ok
}

func (m *Module) Open(ctx context.Context, ws string, cards []string, byUser bool) (d Day, opened bool, err error) {
	d, opened, err = m.open(ctx, ws, cards, byUser)
	if opened {
		m.changed(ws, d.Clone())
	}
	return d, opened, err
}

func (m *Module) Checked(ws string) string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if st := m.state[ws]; st != nil {
		return st.checked
	}
	return ""
}

func (m *Module) SetChecked(ctx context.Context, ws, date string) error {
	return m.setMark(ctx, ws, checkedPrefix+ws, date, func(st *days) { st.checked = date })
}

func (m *Module) From(ws string) time.Time {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if st := m.state[ws]; st != nil {
		return st.from
	}
	return time.Time{}
}

func (m *Module) SetFrom(ctx context.Context, ws string, from time.Time) error {
	return m.setMark(ctx, ws, fromPrefix+ws, from, func(st *days) { st.from = from })
}

func (m *Module) PutPlan(ctx context.Context, ws, day string, part int, items []TidyItem) error {
	return m.h.StorageSet(ctx, tidyKey(ws, day)+strconv.Itoa(part), items)
}

func (m *Module) Plan(ctx context.Context, ws, day string, parts int) ([]TidyItem, error) {
	var out []TidyItem
	for part := range parts {
		var items []TidyItem
		if _, err := m.h.StorageGet(ctx, tidyKey(ws, day)+strconv.Itoa(part), &items); err != nil {
			return nil, err
		}
		out = append(out, items...)
	}
	return out, nil
}

func (m *Module) PutImages(ctx context.Context, ws, day, agent string, images []Image) error {
	return m.h.StorageSet(ctx, undoKey(ws, day)+agent, images)
}

func (m *Module) Images(ctx context.Context, ws, day, agent string) ([]Image, error) {
	var out []Image
	_, err := m.h.StorageGet(ctx, undoKey(ws, day)+agent, &out)
	return out, err
}

func (m *Module) Findings(ctx context.Context, ws, card string) ([]Finding, error) {
	var out []Finding
	_, err := m.h.StorageGet(ctx, findingsKey(ws, card), &out)
	return out, err
}

func (m *Module) AddFindings(ctx context.Context, ws, card string, rows []Finding) error {
	defer m.lock(ws)()
	old, err := m.Findings(ctx, ws, card)
	if err != nil {
		return err
	}
	next := slices.Clone(old)
	for _, row := range rows {
		if !slices.ContainsFunc(next, row.same) {
			next = append(next, row)
		}
	}
	if len(next) == len(old) {
		return nil
	}
	return m.h.StorageSet(ctx, findingsKey(ws, card), next)
}

func (m *Module) HasOld(ws string) bool {
	_, ok := m.find(ws, m.old)
	return ok
}

func (m *Module) DropOld(ctx context.Context, ws string) error {
	for _, d := range m.Days(ws) {
		if !m.old(d) {
			continue
		}
		if err := m.dropTexts(ctx, ws, d); err != nil {
			return err
		}
		if _, err := m.change(ctx, ws, d.ID, d.Place(), func(d *Day) error {
			d.Dropped = true
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) old(d Day) bool {
	return !d.Open() && !d.Dropped && m.now().Sub(d.At) >= keepTexts
}

func (m *Module) dropTexts(ctx context.Context, ws string, d Day) error {
	if d.Council != nil {
		if err := m.texts.Drop(ctx, ws, d.Council.ID); err != nil {
			return err
		}
	}
	for _, prefix := range []string{tidyKey(ws, d.ID), undoKey(ws, d.ID)} {
		if err := m.h.StorageDeletePrefix(ctx, prefix); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) open(ctx context.Context, ws string, cards []string, byUser bool) (Day, bool, error) {
	defer m.lock(ws)()
	if err := m.loadLocked(ctx, ws); err != nil {
		return Day{}, false, err
	}
	if d, ok := m.OpenDay(ws); ok {
		return d, false, nil
	}
	taken := takenCards(m.Days(ws))
	free := slices.DeleteFunc(slices.Clone(cards), func(card string) bool { return taken[card] })
	if len(cards) > 0 && len(free) == 0 {
		return Day{}, false, ErrTaken
	}
	now := m.now()
	d := Day{ID: id.New(IDPrefix), Date: now.Local().Format(DateLayout), At: now, ByUser: byUser, Cards: free}
	if len(free) > 0 {
		d.enter(StageAlone, now)
	} else {
		d.enter(StageTidy, now)
	}
	if err := m.putLocked(ctx, ws, d); err != nil {
		return Day{}, false, err
	}
	return d.Clone(), true, nil
}

func (m *Module) change(ctx context.Context, ws, day string, at At, fn func(d *Day) error) (Day, error) {
	d, err := m.changeLocked(ctx, ws, day, at, fn)
	switch {
	case errors.Is(err, errNoChange):
		return d, nil
	case err != nil:
		return Day{}, err
	}
	m.changed(ws, d.Clone())
	return d, nil
}

func (m *Module) changeLocked(ctx context.Context, ws, day string, at At, fn func(d *Day) error) (Day, error) {
	defer m.lock(ws)()
	if err := m.loadLocked(ctx, ws); err != nil {
		return Day{}, err
	}
	d, ok := m.Day(ws, day)
	if !ok {
		return Day{}, ErrNoDay
	}
	if d.Place() != at {
		return d, errNoChange
	}
	next := d.Clone()
	if err := fn(&next); err != nil {
		return d, err
	}
	if err := m.putLocked(ctx, ws, next); err != nil {
		return Day{}, err
	}
	return next.Clone(), nil
}

func (m *Module) putLocked(ctx context.Context, ws string, d Day) error {
	if err := m.h.StorageSet(ctx, dayPrefix+ws+"/"+d.ID, d); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state[ws].byID[d.ID] = d.Clone()
	return nil
}

func (m *Module) setMark(ctx context.Context, ws, key string, v any, keep func(st *days)) error {
	defer m.lock(ws)()
	if err := m.loadLocked(ctx, ws); err != nil {
		return err
	}
	if err := m.h.StorageSet(ctx, key, v); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	keep(m.state[ws])
	return nil
}

func (m *Module) loadLocked(ctx context.Context, ws string) error {
	if m.loaded(ws) {
		return nil
	}
	st := &days{byID: map[string]Day{}}
	keys, err := m.h.StorageList(ctx, dayPrefix+ws+"/")
	if err != nil {
		return err
	}
	for _, key := range keys {
		var d Day
		ok, err := m.h.StorageGet(ctx, key, &d)
		if err != nil {
			return err
		}
		if ok {
			st.byID[d.ID] = d
		}
	}
	if _, err := m.h.StorageGet(ctx, checkedPrefix+ws, &st.checked); err != nil {
		return err
	}
	if _, err := m.h.StorageGet(ctx, fromPrefix+ws, &st.from); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state[ws] = st
	return nil
}

func (m *Module) loaded(ws string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.state[ws] != nil
}

func (m *Module) lock(ws string) func() {
	l, _ := m.locks.LoadOrStore(ws, &sync.Mutex{})
	mu := l.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func (f Finding) same(o Finding) bool {
	if f.Run != o.Run || (f.Verdict == nil) != (o.Verdict == nil) {
		return false
	}
	return f.Verdict == nil && f.At.Equal(o.At) || f.Verdict != nil && f.Verdict.Gate == o.Verdict.Gate && f.Verdict.At.Equal(o.Verdict.At)
}

func (m *Module) find(ws string, is func(Day) bool) (Day, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := m.state[ws]
	if st == nil {
		return Day{}, false
	}
	for _, d := range st.byID {
		if is(d) {
			return d.Clone(), true
		}
	}
	return Day{}, false
}

func takenCards(all []Day) map[string]bool {
	taken := map[string]bool{}
	for _, d := range all {
		for _, card := range d.Cards {
			taken[card] = true
		}
	}
	return taken
}

func tidyKey(ws, day string) string { return tidyPrefix + ws + "/" + day + "/" }

func undoKey(ws, day string) string { return undoPrefix + ws + "/" + day + "/" }

func findingsKey(ws, card string) string { return findingsPrefix + ws + "/" + card }
