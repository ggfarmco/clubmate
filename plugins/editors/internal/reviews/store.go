package reviews

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/plugins/internal/coalesce"
	"clubmate/plugins/internal/editorapi"
)

const (
	recordPrefix = "review/"
	peoplePrefix = "people/"
	layoutPrefix = "layout/"
	storeWait    = 5 * time.Second
)

type records struct {
	store Store
	now   func() time.Time
	wrote func(id string)
	turns coalesce.Keyed

	mu  sync.Mutex
	all map[string]standing
}

type people struct {
	Opener         string                `json:"opener,omitempty"`
	OpenerTitle    string                `json:"openerTitle,omitempty"`
	Recipient      string                `json:"recipient,omitempty"`
	RecipientTitle string                `json:"recipientTitle,omitempty"`
	Sent           int                   `json:"sent,omitempty"`
	Card           *editorapi.ReviewCard `json:"card,omitempty"`
	Scope          *editorapi.Scope      `json:"scope,omitempty"`
	At             time.Time             `json:"at"`
}

func newRecords(store Store, now func() time.Time, wrote func(id string)) *records {
	return &records{store: store, now: now, wrote: wrote, all: map[string]standing{}}
}

func (r *records) load(ctx context.Context) error {
	keys, err := r.store.StorageList(ctx, recordPrefix)
	if err != nil {
		return err
	}
	for _, key := range keys {
		var rec Record
		if ok, err := r.store.StorageGet(ctx, key, &rec); err != nil || !ok || key != recordPrefix+rec.ID {
			logError("load "+key, err)
			continue
		}
		r.set(standing{rec: rec, state: kept, lost: r.now()})
	}
	return r.prunePeople(ctx)
}

func (r *records) ByID(id string) (Record, bool) {
	s, ok := r.at(id)
	return s.rec, ok
}

func (r *records) ByWorktree(worktree string) []Record {
	var out []Record
	for _, s := range r.list() {
		if s.rec.Worktree == worktree {
			out = append(out, s.rec)
		}
	}
	return out
}

func (r *records) Update(ctx context.Context, id string, change func(*Record) error) (Record, error) {
	_, now, err := r.meet(ctx, id, happening{what: noted}, change)
	if err == nil && now.state == ended {
		err = errUnknownReview
	}
	return now.rec, err
}

func (r *records) at(id string) (standing, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.all[id]
	return s, ok
}

func (r *records) list() []standing {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.SortedFunc(maps.Values(r.all), func(a, b standing) int { return strings.Compare(a.rec.ID, b.rec.ID) })
}

func (r *records) set(s standing) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.all[s.rec.ID] = s
}

func (r *records) edit(id string, change func(*standing)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.all[id]; ok {
		change(&s)
		r.all[id] = s
	}
}

func (r *records) meet(ctx context.Context, id string, h happening, change func(*Record) error) (was, now standing, err error) {
	h.now = r.now()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeWait)
	defer cancel()
	err = r.turns.Alone(id, func() error {
		var known bool
		if was, known = r.at(id); !known {
			was = standing{rec: Record{ID: id, UsedAt: h.now}, lost: h.now}
		}
		now = was
		if now.state = next(was, h); now.state == ended {
			return r.remove(ctx, was, known)
		}
		if !known {
			if err := r.inherit(ctx, &now.rec); err != nil {
				return err
			}
		}
		now.rec = now.rec.heldAfter(h)
		if change != nil {
			if err := change(&now.rec); err != nil {
				return err
			}
		}
		if !known || !reflect.DeepEqual(was.rec, now.rec) {
			if err := r.store.StorageSet(ctx, recordPrefix+id, now.rec); err != nil {
				return err
			}
		}
		r.commit(now)
		if !known {
			logError("forget the people of "+id, r.store.StorageDelete(ctx, peoplePrefix+id))
		}
		return nil
	})
	if err == nil {
		r.wrote(id)
	}
	return was, now, err
}

func (r *records) commit(now standing) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if at, ok := r.all[now.rec.ID]; ok {
		now.showing, now.program, now.lost = at.showing, at.program, at.lost
	}
	r.all[now.rec.ID] = now
}

func (r *records) remove(ctx context.Context, was standing, known bool) error {
	if !known {
		return nil
	}
	if err := r.store.StorageDelete(ctx, recordPrefix+was.rec.ID); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.all, was.rec.ID)
	return nil
}

func (r *records) inherit(ctx context.Context, rec *Record) error {
	var p people
	ok, err := r.store.StorageGet(ctx, peoplePrefix+rec.ID, &p)
	if err != nil || !ok {
		return err
	}
	rec.take(p)
	return nil
}

func (r *records) leave(ctx context.Context, id string, p people) error {
	known := false
	err := r.turns.Alone(id, func() error {
		if _, known = r.at(id); known {
			return nil
		}
		return r.store.StorageSet(ctx, peoplePrefix+id, p)
	})
	if err != nil || !known {
		return err
	}
	_, err = r.Update(ctx, id, func(rec *Record) error {
		rec.take(p)
		return nil
	})
	if errors.Is(err, errUnknownReview) {
		return nil
	}
	return err
}

func (r *records) prunePeople(ctx context.Context) error {
	keys, err := r.store.StorageList(ctx, peoplePrefix)
	if err != nil {
		return err
	}
	var errs []error
	for _, key := range keys {
		var p people
		if ok, err := r.store.StorageGet(ctx, key, &p); err == nil && ok && expired(p.At, r.now()) {
			errs = append(errs, r.store.StorageDelete(ctx, key))
		}
	}
	return errors.Join(errs...)
}

func (r *Record) take(p people) {
	if r.Opener == "" {
		r.Opener, r.OpenerTitle = p.Opener, p.OpenerTitle
	}
	if r.Recipient == "" && r.Sent == 0 {
		r.Recipient, r.RecipientTitle, r.Sent = p.Recipient, p.RecipientTitle, p.Sent
	}
	if r.Card == nil {
		r.Card = p.Card
	}
	if r.Scope == nil {
		r.Scope = p.Scope
	}
}
