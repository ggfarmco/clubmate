package automation

import (
	"context"
	"fmt"
	"time"

	"clubmate/pkg/pluginsdk"
)

const gonePrefix = "gone/"

type gone struct {
	At   time.Time `json:"at"`
	Name string    `json:"name"`
}

type Storage[P any] interface {
	Save(ctx context.Context, p P) error
	Remove(ctx context.Context, p P) error
	Removed(ctx context.Context, workspace, id string) (name string, ok bool, err error)
}

type Keyed interface {
	StorageKey() (workspace, id string)
}

type Store[E any, P interface {
	*E
	Keyed
}] struct {
	Host   *pluginsdk.Host
	Prefix string
	Noun   string
	Log    func(error)
}

func (st *Store[E, P]) Load(ctx context.Context) ([]P, error) {
	st.pruneGone(ctx)
	keys, err := st.Host.StorageList(ctx, st.Prefix)
	if err != nil {
		return nil, fmt.Errorf("list %ss: %w", st.Noun, err)
	}
	items := make([]P, 0, len(keys))
	for _, key := range keys {
		var item E
		found, err := st.Host.StorageGet(ctx, key, &item)
		if err != nil {
			st.Log(fmt.Errorf("skip stored %s %s: %w", st.Noun, key, err))
			continue
		}
		if found {
			items = append(items, &item)
		}
	}
	return items, nil
}

func (st *Store[E, P]) Save(ctx context.Context, p P) error {
	if err := st.Host.StorageSet(ctx, st.key(p), p); err != nil {
		return fmt.Errorf("save %s %s: %w", st.Noun, keyID(p), err)
	}
	return nil
}

func (st *Store[E, P]) Remove(ctx context.Context, p P) error {
	if made, ok := any(p).(interface{ Action() Action }); ok {
		if err := st.Host.StorageSet(ctx, goneKey(p.StorageKey()), gone{At: time.Now(), Name: made.Action().Name}); err != nil {
			return fmt.Errorf("delete %s %s: %w", st.Noun, keyID(p), err)
		}
	}
	if err := st.Host.StorageDelete(ctx, st.key(p)); err != nil {
		return fmt.Errorf("delete %s %s: %w", st.Noun, keyID(p), err)
	}
	return nil
}

// Removed finds a deleted item: its id comes from the request that made it, and a late repeat of that request makes no second one.
func (st *Store[E, P]) Removed(ctx context.Context, workspace, id string) (name string, ok bool, err error) {
	var g gone
	ok, err = st.Host.StorageGet(ctx, goneKey(workspace, id), &g)
	return g.Name, ok, err
}

func (st *Store[E, P]) pruneGone(ctx context.Context) {
	keys, err := st.Host.StorageList(ctx, gonePrefix)
	if err != nil {
		st.Log(fmt.Errorf("list deleted %ss: %w", st.Noun, err))
		return
	}
	for _, key := range keys {
		var g gone
		if found, err := st.Host.StorageGet(ctx, key, &g); err != nil || !found || time.Since(g.At) <= pluginsdk.AppliedLife {
			continue
		}
		if err := st.Host.StorageDelete(ctx, key); err != nil {
			st.Log(fmt.Errorf("drop %s: %w", key, err))
		}
	}
}

func goneKey(workspace, id string) string {
	return gonePrefix + workspace + "/" + id
}

func (st *Store[E, P]) key(p P) string {
	workspace, id := p.StorageKey()
	return st.Prefix + workspace + "/" + id
}

func keyID(k Keyed) string {
	_, id := k.StorageKey()
	return id
}
