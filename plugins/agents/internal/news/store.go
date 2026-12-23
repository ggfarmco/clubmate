package news

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

const (
	Keep     = 7 * 24 * time.Hour
	AppKey   = "app"
	HomeOwn  = "agents"
	rowKey   = "news/"
	markKey  = "news-mark/"
	spansKey = "news-spans"
	stateKey = "news-state"

	GroupBroken   = agentsapi.NewsBroken
	GroupDecided  = agentsapi.NewsDecided
	GroupLanded   = agentsapi.NewsLanded
	GroupFinished = agentsapi.NewsFinished
)

type KV interface {
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageDelete(ctx context.Context, key string) error
	StorageList(ctx context.Context, prefix string) ([]string, error)
}

type Open struct {
	Kind      string `json:"kind"`
	Ref       string `json:"ref,omitempty"`
	Workspace string `json:"workspace,omitempty"`
}

type Row struct {
	ID     string              `json:"id"`
	Home   string              `json:"home"`
	Rev    string              `json:"rev"`
	Group  string              `json:"group"`
	Label  string              `json:"label,omitempty"`
	Title  string              `json:"title"`
	Kind   string              `json:"kind,omitempty"`
	Text   string              `json:"text,omitempty"`
	At     time.Time           `json:"at"`
	Seq    int64               `json:"seq"`
	Quiet  bool                `json:"quiet,omitempty"`
	Gone   bool                `json:"gone,omitempty"`
	Things []string            `json:"things,omitempty"`
	Series string              `json:"series,omitempty"`
	Open   Open                `json:"open"`
	Repo   string              `json:"repo,omitempty"`
	Named  string              `json:"named,omitempty"`
	Commit string              `json:"commit,omitempty"`
	Acts   []agentsapi.NewsAct `json:"acts,omitempty"`
}

type Mark struct {
	Read   map[string]int64 `json:"read,omitempty"`
	ReadAt time.Time        `json:"readAt,omitzero"`
}

type Span struct {
	Since     time.Time `json:"since"`
	Until     time.Time `json:"until,omitzero"`
	Workspace string    `json:"workspace,omitempty"`
}

type State struct {
	Cursor int64     `json:"cursor"`
	Began  time.Time `json:"began"`
}

type Away struct {
	On    bool
	Since time.Time
}

type space struct {
	rows  map[string]Row
	mark  Mark
	next  int64
	live  map[string]bool
	away  Away
	notes []string
	stuck int
	page  string
	view  *View
}

type Store struct {
	kv  KV
	now func() time.Time

	write sync.Mutex

	mu     sync.RWMutex
	state  State
	spans  []Span
	spaces map[string]*space
}

func Load(ctx context.Context, kv KV, now func() time.Time) (*Store, error) {
	s := &Store{kv: kv, now: now, spaces: map[string]*space{}}
	if _, err := kv.StorageGet(ctx, stateKey, &s.state); err != nil {
		return nil, fmt.Errorf("read %s: %w", stateKey, err)
	}
	if _, err := kv.StorageGet(ctx, spansKey, &s.spans); err != nil {
		return nil, fmt.Errorf("read %s: %w", spansKey, err)
	}
	marks, err := kv.StorageList(ctx, markKey)
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", markKey, err)
	}
	for _, key := range marks {
		sp := s.space(strings.TrimPrefix(key, markKey))
		if _, err := kv.StorageGet(ctx, key, &sp.mark); err != nil {
			return nil, fmt.Errorf("read %s: %w", key, err)
		}
		for _, seq := range sp.mark.Read {
			sp.next = max(sp.next, seq)
		}
	}
	rows, err := kv.StorageList(ctx, rowKey)
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", rowKey, err)
	}
	for _, key := range rows {
		ws, id, ok := strings.Cut(strings.TrimPrefix(key, rowKey), "/")
		if !ok {
			continue
		}
		var r Row
		if _, err := kv.StorageGet(ctx, key, &r); err != nil {
			return nil, fmt.Errorf("read %s: %w", key, err)
		}
		sp := s.space(ws)
		sp.rows[id] = r
		sp.next = max(sp.next, r.Seq)
	}
	return s, nil
}

func (s *Store) space(ws string) *space {
	sp := s.spaces[ws]
	if sp == nil {
		sp = &space{rows: map[string]Row{}, live: map[string]bool{HomeOwn: true}}
		s.spaces[ws] = sp
	}
	return sp
}

func (s *Store) Begin(ctx context.Context, head int64) (int64, error) {
	s.write.Lock()
	defer s.write.Unlock()
	s.mu.RLock()
	st := s.state
	s.mu.RUnlock()
	if !st.Began.IsZero() {
		return st.Cursor, nil
	}
	return head, s.saveState(ctx, State{Cursor: head, Began: s.now().UTC()})
}

func (s *Store) Seen(ctx context.Context, cursor int64) error {
	s.write.Lock()
	defer s.write.Unlock()
	s.mu.RLock()
	st := s.state
	s.mu.RUnlock()
	if cursor <= st.Cursor {
		return nil
	}
	st.Cursor = cursor
	return s.saveState(ctx, st)
}

func (s *Store) saveState(ctx context.Context, st State) error {
	if err := s.kv.StorageSet(ctx, stateKey, st); err != nil {
		return err
	}
	s.mu.Lock()
	s.state = st
	s.mu.Unlock()
	return nil
}

func (s *Store) floor() time.Time {
	old := s.now().Add(-Keep)
	if s.state.Began.After(old) {
		return s.state.Began
	}
	return old
}

func (s *Store) Upsert(ctx context.Context, ws string, r Row) (bool, error) {
	s.write.Lock()
	defer s.write.Unlock()
	return s.upsert(ctx, ws, r)
}

func (s *Store) upsert(ctx context.Context, ws string, r Row) (bool, error) {
	r.At = r.At.UTC()
	s.mu.RLock()
	sp := s.spaces[ws]
	var cur Row
	var ok bool
	var next int64
	if sp != nil {
		cur, ok = sp.rows[r.ID]
		next = sp.next
	}
	floor := s.floor()
	s.mu.RUnlock()
	switch {
	case ok && cur.Rev == r.Rev:
		r.Seq, r.At = cur.Seq, cur.At
		if reflect.DeepEqual(cur, r) {
			return false, nil
		}
	case r.At.Before(floor):
		return false, nil
	default:
		r.Seq = next + 1
	}
	if err := s.kv.StorageSet(ctx, rowKey+ws+"/"+r.ID, r); err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sp = s.space(ws)
	sp.rows[r.ID], sp.next = r, max(sp.next, r.Seq)
	s.stale(ws)
	return true, nil
}

func (s *Store) Withdraw(ctx context.Context, ws, id string) (bool, error) {
	s.write.Lock()
	defer s.write.Unlock()
	return s.withdraw(ctx, ws, id)
}

func (s *Store) withdraw(ctx context.Context, ws, id string) (bool, error) {
	s.mu.RLock()
	var cur Row
	if sp := s.spaces[ws]; sp != nil {
		cur = sp.rows[id]
	}
	s.mu.RUnlock()
	if cur.ID == "" || cur.Gone {
		return false, nil
	}
	cur.Gone = true
	if err := s.kv.StorageSet(ctx, rowKey+ws+"/"+id, cur); err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.space(ws).rows[id] = cur
	s.stale(ws)
	return true, nil
}

func (s *Store) Retain(ctx context.Context, ws, home, prefix string, keep map[string]bool) (bool, error) {
	s.write.Lock()
	defer s.write.Unlock()
	return s.retain(ctx, ws, home, prefix, keep)
}

func (s *Store) retain(ctx context.Context, ws, home, prefix string, keep map[string]bool) (bool, error) {
	s.mu.RLock()
	var drop []string
	if sp := s.spaces[ws]; sp != nil {
		for id, r := range sp.rows {
			if r.Home == home && !r.Gone && !keep[id] && strings.HasPrefix(id, prefix) {
				drop = append(drop, id)
			}
		}
	}
	s.mu.RUnlock()
	slices.Sort(drop)
	changed := false
	var errs []error
	for _, id := range drop {
		ok, err := s.withdraw(ctx, ws, id)
		changed = changed || ok
		errs = append(errs, err)
	}
	return changed, errors.Join(errs...)
}

type HomeNews struct {
	Rows  []Row
	Away  *Away
	Notes []string
	Stuck int
	Page  string
}

func (s *Store) SetHome(ctx context.Context, ws, home string, in HomeNews) ([]agentsapi.NewsRead, bool, error) {
	s.write.Lock()
	defer s.write.Unlock()
	keep := map[string]bool{}
	changed := false
	var errs []error
	for _, r := range in.Rows {
		r.Home = home
		keep[r.ID] = true
		ok, err := s.upsert(ctx, ws, r)
		changed = changed || ok
		errs = append(errs, err)
	}
	ok, err := s.retain(ctx, ws, home, "", keep)
	changed = changed || ok
	errs = append(errs, err)

	s.mu.Lock()
	defer s.mu.Unlock()
	sp := s.space(ws)
	if !sp.live[home] || !slices.Equal(sp.notes, in.Notes) && in.Away != nil || (sp.stuck != in.Stuck || sp.page != in.Page) && in.Away != nil {
		changed = true
	}
	sp.live[home] = true
	if in.Away != nil {
		changed = changed || sp.away != *in.Away
		sp.away, sp.notes, sp.stuck, sp.page = *in.Away, slices.Clone(in.Notes), in.Stuck, in.Page
	}
	if changed {
		s.stale(ws)
	}
	var read []agentsapi.NewsRead
	for _, r := range in.Rows {
		cur, ok := sp.rows[r.ID]
		if ok && cur.Rev == r.Rev && cur.Seq <= sp.mark.Read[home] {
			read = append(read, agentsapi.NewsRead{ID: cur.ID, Rev: cur.Rev})
		}
	}
	return read, changed, errors.Join(errs...)
}

func (s *Store) DropHome(home string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for ws, sp := range s.spaces {
		if !sp.live[home] {
			continue
		}
		delete(sp.live, home)
		if home == agentsapi.HomeFactory {
			sp.away, sp.notes, sp.stuck = Away{}, nil, 0
		}
		s.stale(ws)
		out = append(out, ws)
	}
	slices.Sort(out)
	return out
}

func (s *Store) Read(ctx context.Context, ws string, seq int64, homes []string) error {
	s.write.Lock()
	defer s.write.Unlock()
	s.mu.RLock()
	var m Mark
	if sp := s.spaces[ws]; sp != nil {
		m = sp.mark
		seq = min(seq, sp.next)
	} else {
		seq = 0
	}
	s.mu.RUnlock()
	read := maps.Clone(m.Read)
	if read == nil {
		read = map[string]int64{}
	}
	for _, home := range homes {
		read[home] = max(read[home], seq)
	}
	m = Mark{Read: read, ReadAt: s.now().UTC()}
	if err := s.kv.StorageSet(ctx, markKey+ws, m); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.space(ws).mark = m
	s.stale(ws)
	return nil
}

func (s *Store) AddSpan(ctx context.Context, sp Span) (bool, error) {
	s.write.Lock()
	defer s.write.Unlock()
	sp.Since, sp.Until = sp.Since.UTC(), sp.Until.UTC()
	s.mu.RLock()
	old := s.spans
	s.mu.RUnlock()
	next := joinSpans(append(slices.Clone(old), sp))
	if reflect.DeepEqual(old, next) {
		return false, nil
	}
	return true, s.saveSpans(ctx, next)
}

func (s *Store) saveSpans(ctx context.Context, next []Span) error {
	if err := s.kv.StorageSet(ctx, spansKey, next); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.spans = next
	s.staleAll()
	return nil
}

func joinSpans(in []Span) []Span {
	slices.SortStableFunc(in, func(x, y Span) int {
		return cmp.Or(strings.Compare(x.Workspace, y.Workspace), x.Since.Compare(y.Since), x.Until.Compare(y.Until))
	})
	var out []Span
	for _, sp := range in {
		if n := len(out); n > 0 && out[n-1].Workspace == sp.Workspace && !sp.Since.After(out[n-1].Until) {
			if sp.Until.After(out[n-1].Until) {
				out[n-1].Until = sp.Until
			}
			continue
		}
		out = append(out, sp)
	}
	return out
}

func (s *Store) Sweep(ctx context.Context) error {
	s.write.Lock()
	defer s.write.Unlock()
	old := s.now().Add(-Keep)
	type ref struct{ ws, id string }
	var drop []ref
	s.mu.RLock()
	for ws, sp := range s.spaces {
		for id, r := range sp.rows {
			if r.At.Before(old) {
				drop = append(drop, ref{ws, id})
			}
		}
	}
	spans := slices.DeleteFunc(slices.Clone(s.spans), func(sp Span) bool { return sp.Until.Before(old) })
	stale := len(spans) != len(s.spans)
	s.mu.RUnlock()
	var errs []error
	for _, d := range drop {
		if err := s.kv.StorageDelete(ctx, rowKey+d.ws+"/"+d.id); err != nil {
			errs = append(errs, err)
			continue
		}
		s.mu.Lock()
		delete(s.space(d.ws).rows, d.id)
		s.stale(d.ws)
		s.mu.Unlock()
	}
	if stale {
		errs = append(errs, s.saveSpans(ctx, spans))
	}
	return errors.Join(errs...)
}

func (s *Store) Forget(ctx context.Context, ws string) error {
	s.write.Lock()
	defer s.write.Unlock()
	keys, err := s.kv.StorageList(ctx, rowKey+ws+"/")
	if err != nil {
		return err
	}
	var errs []error
	for _, key := range append(keys, markKey+ws) {
		errs = append(errs, s.kv.StorageDelete(ctx, key))
	}
	s.mu.RLock()
	spans := slices.DeleteFunc(slices.Clone(s.spans), func(sp Span) bool { return sp.Workspace == ws })
	stale := len(spans) != len(s.spans)
	s.mu.RUnlock()
	if stale {
		errs = append(errs, s.saveSpans(ctx, spans))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.spaces, ws)
	return errors.Join(errs...)
}

func (s *Store) Row(ws, id string) (Row, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sp := s.spaces[ws]
	if sp == nil {
		return Row{}, false
	}
	r, ok := sp.rows[id]
	return r, ok
}

func (s *Store) Workspaces() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.spaces))
	for ws := range s.spaces {
		if ws != AppKey {
			out = append(out, ws)
		}
	}
	slices.Sort(out)
	return out
}

func (s *Store) stale(ws string) {
	if ws == AppKey {
		s.staleAll()
		return
	}
	if sp := s.spaces[ws]; sp != nil {
		sp.view = nil
	}
}

func (s *Store) staleAll() {
	for _, sp := range s.spaces {
		sp.view = nil
	}
}

func (s *Store) View(ws string) *View {
	s.mu.RLock()
	if sp := s.spaces[ws]; sp != nil && sp.view != nil {
		defer s.mu.RUnlock()
		return sp.view
	}
	s.mu.RUnlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	sp := s.space(ws)
	if sp.view != nil {
		return sp.view
	}
	in := foldInput{rows: sp.rows, live: sp.live, mark: sp.mark, away: sp.away, spans: s.spans, workspace: ws}
	if app := s.spaces[AppKey]; app != nil {
		in.app, in.appMark = app.rows, app.mark
	}
	v := fold(in)
	v.Notes, v.Stuck, v.StuckPage = sp.notes, sp.stuck, sp.page
	sp.view = v
	return v
}
