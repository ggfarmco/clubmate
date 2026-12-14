package graphs

import (
	"context"
	"errors"
)

type unsavedRun struct {
	run  *Run
	gone bool
}

func (a *app) save(r *Run) {
	a.unsaved[r.ID] = unsavedRun{run: r}
}

func (a *app) unstore(r *Run) {
	a.unsaved[r.ID] = unsavedRun{run: cloneRun(r), gone: true}
}

func (a *app) persist(ctx context.Context) error {
	a.mu.Lock()
	idle := len(a.unsaved) == 0
	a.mu.Unlock()
	if idle {
		return nil
	}
	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	a.mu.Lock()
	if len(a.unsaved) == 0 {
		a.mu.Unlock()
		return nil
	}
	writes := make([]unsavedRun, 0, len(a.unsaved))
	for _, u := range a.unsaved {
		if !u.gone {
			u.run = cloneRun(u.run)
		}
		writes = append(writes, u)
	}
	clear(a.unsaved)
	a.mu.Unlock()
	var errs []error
	for _, u := range writes {
		if u.gone {
			errs = append(errs, a.store.Remove(ctx, u.run))
		} else {
			errs = append(errs, a.store.Save(ctx, u.run))
		}
	}
	return errors.Join(errs...)
}

func (a *app) persistLogged(ctx context.Context) {
	logError(a.persist(ctx))
}
