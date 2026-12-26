package tuihost

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorroot"
	"clubmate/plugins/internal/gitrepo"
)

func (o *Host[C, X]) EnsureLogged(ctx context.Context, h *pluginsdk.Host, workspaceID string) {
	if o.IsDeleted(workspaceID) {
		return
	}
	if o.spec.OnEnsure != nil {
		o.spec.OnEnsure(ctx, h, workspaceID)
	}
	e, err := o.Active(ctx, h, workspaceID)
	if e != nil && err == nil {
		if o.spec.OnDemand {
			err = o.renderState(ctx, h, e)
		} else {
			_, err = o.Ensure(ctx, h, e)
		}
	}
	if err != nil && !o.Quiet(err) {
		logError(h, "start "+workspaceID, err)
	}
}

func (o *Host[C, X]) Ensure(ctx context.Context, h *pluginsdk.Host, e *Instance[C, X]) (C, error) {
	e.Lock()
	defer e.Unlock()
	return o.EnsureLocked(ctx, h, e)
}

func (o *Host[C, X]) EnsureLocked(ctx context.Context, h *pluginsdk.Host, e *Instance[C, X]) (C, error) {
	var zero C
	if o.IsDeleted(e.ID) {
		return zero, ErrDeleted
	}
	if o.IsStopping(e.ID, e.Root) {
		return zero, ErrStopping
	}
	if c, ok := e.Connected(); ok {
		return c, nil
	}
	o.mark(ctx, h, e, PhaseStarting)
	c, err := o.connectLocked(ctx, h, e)
	phase := PhaseRunning
	if e.SessionID() == "" {
		phase = PhaseExited
	}
	o.mark(ctx, h, e, phase)
	return c, err
}

func (o *Host[C, X]) connectLocked(ctx context.Context, h *pluginsdk.Host, e *Instance[C, X]) (C, error) {
	var zero C
	s, addr, err := o.session(ctx, h, e)
	if errors.Is(err, ErrMissing) {
		return zero, errors.Join(err, o.Render(ctx, h, e, o.spec.MainSlot, MissingView(err)))
	}
	if workspaceDeleting(err) {
		return zero, err
	}
	if err != nil {
		return zero, errors.Join(err, o.Render(ctx, h, e, o.spec.MainSlot, FailedView(o.paneName(), err)))
	}
	e.setSession(s)
	o.changed(ctx, h, e.ID)
	if err := o.Render(ctx, h, e, o.spec.MainSlot, RunningView(s)); err != nil {
		return zero, err
	}
	c := zero
	if o.spec.Attach != nil {
		if c, err = o.spec.Attach(ctx, h, e, addr); err != nil {
			return zero, err
		}
	}
	e.setClient(c)
	if o.spec.OnAttach != nil {
		o.spec.OnAttach(h, e, c)
	}
	return c, nil
}

func (o *Host[C, X]) Start(ctx context.Context, h *pluginsdk.Host, workspaceID, root string) (Info, error) {
	if root != "" && (!filepath.IsAbs(root) || !files.IsDir(root)) {
		return Info{}, errStartRoot
	}
	if root != "" {
		p, err := h.GetWorkspace(ctx, workspaceID)
		if err != nil {
			return Info{}, err
		}
		if i, _ := editorroot.Locate(ctx, p, root); i < 0 {
			return Info{}, errStartOutside
		}
	}
	e, err := o.Active(ctx, h, workspaceID)
	if e == nil || err != nil {
		return Info{}, err
	}
	if root != "" {
		if e = o.At(workspaceID, filepath.Clean(root)); e == nil {
			return Info{}, ErrDeleted
		}
	}
	if _, err := o.Ensure(ctx, h, e); err != nil {
		return e.info(), err
	}
	o.refresh(h, e)
	return e.info(), o.renderState(ctx, h, e)
}

func (o *Host[C, X]) restore(ctx context.Context, h *pluginsdk.Host, workspaceID string, sessions []pluginsdk.Session) error {
	if _, err := h.GetWorkspace(ctx, workspaceID); WorkspaceGone(err) {
		return h.StorageDelete(ctx, instancesPrefix+workspaceID)
	} else if err != nil {
		return err
	}
	var roots []string
	if _, err := h.StorageGet(ctx, instancesPrefix+workspaceID, &roots); err != nil {
		return err
	}
	type live struct {
		e       *Instance[C, X]
		session string
	}
	var adopted []live
	for _, root := range roots {
		if !files.IsDir(root) {
			continue
		}
		if e := o.At(workspaceID, root); e != nil {
			e.setPhase(PhaseExited)
		}
	}
	for _, s := range sessions {
		if s.WorkspaceID != workspaceID || s.State != contract.SessionStateRunning {
			continue
		}
		if _, ok := o.spec.Owns(s, workspaceID, s.Cwd); !ok {
			continue
		}
		if e := o.At(workspaceID, s.Cwd); e != nil {
			e.setSession(s.ID)
			e.setPhase(PhaseStarting)
			adopted = append(adopted, live{e: e, session: s.ID})
		}
	}
	if _, err := o.Active(ctx, h, workspaceID); err != nil {
		return err
	}
	o.changed(ctx, h, workspaceID)
	for _, a := range adopted {
		go func() {
			a.e.Lock()
			defer a.e.Unlock()
			if a.e.SessionID() != a.session {
				return
			}
			if _, err := o.EnsureLocked(ctx, h, a.e); err != nil && !o.Quiet(err) {
				logError(h, "adopt "+a.e.Root, err)
			}
		}()
	}
	return nil
}

func (o *Host[C, X]) Show(ctx context.Context, h *pluginsdk.Host, e *Instance[C, X]) error {
	if o.spec.OnDemand {
		if !o.IsCurrent(e) {
			return nil
		}
		o.refresh(h, e)
		return o.renderState(ctx, h, e)
	}
	if err := e.LockCtx(ctx); err != nil {
		return err
	}
	defer e.Unlock()
	if !o.IsCurrent(e) {
		return nil
	}
	if _, err := o.EnsureLocked(ctx, h, e); err != nil {
		return err
	}
	o.refresh(h, e)
	return o.Render(ctx, h, e, o.spec.MainSlot, RunningView(e.SessionID()))
}

func (o *Host[C, X]) Restart(ctx context.Context, h *pluginsdk.Host, cur *Instance[C, X], all, force bool) error {
	sessions, err := h.ListSessions(ctx, cur.ID, true)
	if err != nil {
		return err
	}
	running := map[*Instance[C, X]]bool{}
	var kill []string
	for _, s := range sessions {
		if s.State != contract.SessionStateRunning {
			continue
		}
		_, owned := o.spec.Owns(s, cur.ID, s.Cwd)
		if !all && (!owned || s.Cwd != cur.Root) {
			continue
		}
		kill = append(kill, s.ID)
		if !owned {
			continue
		}
		e := o.At(cur.ID, s.Cwd)
		if e == nil {
			return ErrDeleted
		}
		running[e] = true
	}
	instances := slices.Collect(maps.Keys(running))
	if !running[cur] {
		instances = append(instances, cur)
	}
	defer lockAll(instances)()
	if !force {
		if err := o.checkUnsaved(ctx, h, instances, running); err != nil {
			return err
		}
	}
	for _, e := range instances {
		e.closeClient()
	}
	o.refresh(h, cur)
	for _, id := range kill {
		if err := h.KillSession(ctx, id); err != nil {
			return err
		}
	}
	var errs []error
	for _, e := range instances {
		if e == cur || running[e] {
			_, err := o.EnsureLocked(ctx, h, e)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (o *Host[C, X]) StopRoot(ctx context.Context, h *pluginsdk.Host, workspaceID, root string, force bool) error {
	if !force {
		names, err := o.Unsaved(workspaceID, root)
		if err != nil {
			return err
		}
		if len(names) > 0 {
			return joinNames(ErrUnsaved, names)
		}
	}
	sessions, err := h.ListSessions(ctx, workspaceID, true)
	if err != nil {
		return err
	}
	var kill []string
	for _, s := range sessions {
		if _, ok := o.spec.Owns(s, workspaceID, root); ok {
			kill = append(kill, s.ID)
		}
	}
	e := o.Lookup(workspaceID, root)
	if e == nil && len(kill) == 0 {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("%w: %w", o.busy, err)
		}
		o.setStopping(workspaceID, root, false)
		return nil
	}
	if e == nil {
		if e = o.At(workspaceID, root); e == nil {
			return nil
		}
	}
	return o.stop(ctx, h, e, kill, force)
}

func (o *Host[C, X]) stop(ctx context.Context, h *pluginsdk.Host, e *Instance[C, X], kill []string, force bool) error {
	if err := e.LockCtx(ctx); err != nil {
		return fmt.Errorf("%w: %w", o.busy, err)
	}
	defer e.Unlock()
	if !force {
		if err := o.checkUnsaved(ctx, h, []*Instance[C, X]{e}, map[*Instance[C, X]]bool{e: len(kill) > 0}); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%w: %w", o.busy, err)
	}
	o.setStopping(e.ID, e.Root, len(kill) > 0)
	e.closeClient()
	o.forget(e)
	defer o.changed(ctx, h, e.ID)
	for _, id := range kill {
		if err := h.KillSession(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

func (o *Host[C, X]) CloseRoot(ctx context.Context, h *pluginsdk.Host, workspaceID, root string, force, save bool) error {
	sessions, err := h.ListSessions(ctx, workspaceID, true)
	if err != nil {
		return err
	}
	var kill []string
	for _, s := range sessions {
		if _, ok := o.spec.Owns(s, workspaceID, root); ok {
			kill = append(kill, s.ID)
		}
	}
	e := o.Lookup(workspaceID, root)
	if e == nil && len(kill) == 0 {
		return nil
	}
	if e == nil {
		if e = o.At(workspaceID, root); e == nil {
			return nil
		}
	}
	if err := e.LockCtx(ctx); err != nil {
		return fmt.Errorf("%w: %w", o.busy, err)
	}
	defer e.Unlock()
	running := map[*Instance[C, X]]bool{e: len(kill) > 0}
	if save {
		if err := o.saveAll(ctx, h, e, running[e]); err != nil {
			return err
		}
	}
	if !force {
		if err := o.checkUnsaved(ctx, h, []*Instance[C, X]{e}, running); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%w: %w", o.busy, err)
	}
	ran := len(kill) > 0 || e.SessionID() != ""
	e.closeClient()
	e.setPhase("")
	defer o.changed(ctx, h, e.ID)
	for _, id := range kill {
		if err := h.KillSession(ctx, id); err != nil {
			return err
		}
	}
	o.refresh(h, e)
	if err := o.renderState(ctx, h, e); err != nil {
		logError(h, "render", err)
	}
	if ran && o.spec.OnClosed != nil {
		o.spec.OnClosed(ctx, h, e)
	}
	return nil
}

func (o *Host[C, X]) saveAll(ctx context.Context, h *pluginsdk.Host, e *Instance[C, X], running bool) error {
	c, ok := e.Connected()
	if !ok {
		if !running {
			return nil
		}
		var err error
		if c, err = o.EnsureLocked(ctx, h, e); err != nil {
			return err
		}
	}
	s, ok := any(c).(Saver)
	if !ok {
		return nil
	}
	if err := s.SaveAll(); err != nil {
		return fmt.Errorf("save all: %w", err)
	}
	return nil
}

func (o *Host[C, X]) ReleaseRoot(ctx context.Context, h *pluginsdk.Host, workspaceID, root string) error {
	ran := o.clearStopping(workspaceID, root)
	if o.spec.OnDemand {
		if !ran || !files.IsDir(root) {
			return nil
		}
		e := o.At(workspaceID, root)
		if e == nil {
			return nil
		}
		_, err := o.Ensure(ctx, h, e)
		return err
	}
	e, err := o.Active(ctx, h, workspaceID)
	if e == nil || err != nil || gitrepo.Canonical(e.Root) != gitrepo.Canonical(root) {
		return err
	}
	return o.Show(ctx, h, e)
}

func (o *Host[C, X]) GuardSwitch(workspaceID, root string) error {
	names, err := o.Unsaved(workspaceID, root)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnsavedSwitch, err)
	}
	if len(names) > 0 {
		return joinNames(ErrUnsavedSwitch, names)
	}
	return nil
}

func (o *Host[C, X]) Unsaved(workspaceID, root string) ([]string, error) {
	dir := gitrepo.Canonical(root)
	var inside []string
	for _, e := range o.Workspace(workspaceID) {
		c, ok := e.Connected()
		if !ok {
			continue
		}
		modified, err := o.modified(c)
		if err != nil {
			return nil, o.unknown
		}
		own := gitrepo.Canonical(e.Root)
		for _, name := range modified {
			if name == "" {
				continue
			}
			file := gitrepo.Canonical(name)
			if gitrepo.Within(file, dir) && (own == dir || !gitrepo.Within(file, own) || !gitrepo.Within(own, dir)) {
				inside = append(inside, name)
			}
		}
	}
	slices.Sort(inside)
	return RelativeNames(slices.Compact(inside), o.Folders(workspaceID)), nil
}

func (o *Host[C, X]) Exited(ctx context.Context, h *pluginsdk.Host, ev contract.SessionExited) {
	for _, e := range o.Workspace(ev.Workspace) {
		c, ok, mine := e.exited(ev.ID, ev.ExitCode)
		if !mine {
			continue
		}
		if ok {
			go c.Close()
		}
		o.refresh(h, e)
		if o.spec.CleanExitCloses && ev.ExitCode != nil && *ev.ExitCode == 0 {
			e.setPhase("")
			o.changed(ctx, h, e.ID)
			if err := o.renderState(ctx, h, e); err != nil {
				logError(h, "render", err)
			}
			if o.spec.OnClosed != nil {
				o.spec.OnClosed(ctx, h, e)
			}
			return
		}
		if o.spec.OnDemand {
			o.changed(ctx, h, e.ID)
			if err := o.renderState(ctx, h, e); err != nil {
				logError(h, "render", err)
			}
			return
		}
		if !o.IsCurrent(e) {
			return
		}
		if e.autoRestart(time.Now(), autoRestartGuard) {
			if err := o.Show(ctx, h, e); err != nil && !o.Quiet(err) {
				logError(h, "restart", err)
			}
			return
		}
		if err := o.Render(ctx, h, e, o.spec.MainSlot, ExitedView(o.paneName(), ev.ExitCode)); err != nil {
			logError(h, "render", err)
		}
		return
	}
}

func (o *Host[C, X]) session(ctx context.Context, h *pluginsdk.Host, e *Instance[C, X]) (string, string, error) {
	sessions, err := h.ListSessions(ctx, e.ID, true)
	if err != nil {
		return "", "", err
	}
	for _, s := range sessions {
		if addr, ok := o.spec.Owns(s, e.ID, e.Root); ok {
			return s.ID, addr, nil
		}
	}
	l, err := o.spec.Launch(ctx, e)
	if err != nil {
		return "", "", err
	}
	if err := o.Render(ctx, h, e, o.spec.MainSlot, StartingView(o.paneName())); err != nil {
		return "", "", err
	}
	for _, s := range sessions {
		if s.State != contract.SessionStateRunning {
			if err := h.RemoveSession(ctx, s.ID); err != nil {
				return "", "", err
			}
		}
	}
	if l.Prepare != nil {
		if err := l.Prepare(); err != nil {
			return "", "", err
		}
	}
	s, err := h.CreateSession(ctx, pluginsdk.SessionRequest{
		WorkspaceID: e.ID,
		Title:       o.spec.Title,
		Command:     append([]string{l.Path}, l.Args...),
		Cwd:         e.Root,
		Env:         l.Env,
		UnsetEnv:    l.Unset,
		PathAppend:  l.PathAppend,
	})
	return s.ID, l.Addr, err
}

func (o *Host[C, X]) checkUnsaved(ctx context.Context, h *pluginsdk.Host, instances []*Instance[C, X], running map[*Instance[C, X]]bool) error {
	var names []string
	for _, e := range instances {
		c, ok := e.Connected()
		if !ok {
			if !running[e] {
				continue
			}
			var err error
			if c, err = o.EnsureLocked(ctx, h, e); err != nil {
				return o.unknown
			}
		}
		modified, err := o.modified(c)
		if err != nil {
			return o.unknown
		}
		names = append(names, RelativeNames(modified, o.Folders(e.ID))...)
	}
	if len(names) > 0 {
		return joinNames(ErrUnsaved, names)
	}
	return nil
}

func (o *Host[C, X]) modified(c C) ([]string, error) {
	u, ok := any(c).(Unsaved)
	if !ok {
		return nil, nil
	}
	return u.Modified()
}

func (o *Host[C, X]) refresh(h *pluginsdk.Host, e *Instance[C, X]) {
	if o.spec.Refresh != nil {
		o.spec.Refresh(h, e)
	}
}
