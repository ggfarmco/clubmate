package tuihost

import (
	"context"
	"fmt"
	"slices"

	"clubmate/pkg/contract"
	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
)

func (o *Host[C, X]) trackLogged(ctx context.Context, h *pluginsdk.Host, workspaceID string) {
	if o.IsDeleted(workspaceID) {
		return
	}
	if _, err := o.track(ctx, h, workspaceID); err != nil && !o.Quiet(err) {
		logError(h, "read "+workspaceID, err)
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
	o.mark(ctx, h, e, PhaseStarting, nil)
	c, err := o.connectLocked(ctx, h, e)
	phase, failed := PhaseRunning, error(nil)
	if e.SessionID() == "" {
		phase, failed = PhaseExited, err
	}
	o.mark(ctx, h, e, phase, failed)
	return c, err
}

func (o *Host[C, X]) connectLocked(ctx context.Context, h *pluginsdk.Host, e *Instance[C, X]) (C, error) {
	var zero C
	s, addr, err := o.session(ctx, h, e)
	if err != nil {
		return zero, err
	}
	e.setSession(s)
	o.changed(ctx, h, e.ID)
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
	e, err := o.Given(ctx, h, workspaceID, root)
	if err != nil {
		return Info{}, err
	}
	if _, err := o.Ensure(ctx, h, e); err != nil {
		return e.info(), err
	}
	o.refresh(h, e)
	return e.info(), nil
}

func (o *Host[C, X]) StartSoon(ctx context.Context, h *pluginsdk.Host, workspaceID, root string) error {
	e, err := o.Given(ctx, h, workspaceID, root)
	if err != nil {
		return err
	}
	if !e.life.TryLock() {
		return nil
	}
	if o.IsStopping(workspaceID, e.Root) {
		e.Unlock()
		return ErrStopping
	}
	if _, ok := e.Connected(); ok {
		e.Unlock()
		return nil
	}
	e.setPhase(PhaseStarting, nil)
	go func() {
		defer e.Unlock()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), RootBudget)
		defer cancel()
		if _, err := o.EnsureLocked(ctx, h, e); err != nil {
			logError(h, "start "+e.Root, err)
			return
		}
		o.refresh(h, e)
	}()
	return nil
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
			e.setPhase(PhaseExited, nil)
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
			e.setPhase(PhaseStarting, nil)
			adopted = append(adopted, live{e: e, session: s.ID})
		}
	}
	if _, err := o.track(ctx, h, workspaceID); err != nil {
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

func (o *Host[C, X]) Restart(ctx context.Context, h *pluginsdk.Host, workspaceID, root string, force bool) error {
	e, err := o.Given(ctx, h, workspaceID, root)
	if err != nil {
		return err
	}
	if err := e.LockCtx(ctx); err != nil {
		return fmt.Errorf("%w: %w", o.busy, err)
	}
	defer e.Unlock()
	sessions, err := h.ListSessions(ctx, e.ID, true)
	if err != nil {
		return err
	}
	kill := o.owned(sessions, e.ID, e.Root)
	if !force {
		if err := o.checkUnsaved(ctx, h, e, len(kill) > 0); err != nil {
			return err
		}
	}
	e.closeClient()
	o.refresh(h, e)
	for _, id := range kill {
		if err := h.KillSession(ctx, id); err != nil {
			return err
		}
	}
	_, err = o.EnsureLocked(ctx, h, e)
	return err
}

func (o *Host[C, X]) owned(sessions []pluginsdk.Session, workspaceID, root string) []string {
	var ids []string
	for _, s := range sessions {
		if _, ok := o.spec.Owns(s, workspaceID, root); ok {
			ids = append(ids, s.ID)
		}
	}
	return ids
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
	kill := o.owned(sessions, workspaceID, root)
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
		if err := o.checkUnsaved(ctx, h, e, len(kill) > 0); err != nil {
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
	kill := o.owned(sessions, workspaceID, root)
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
	if save {
		if err := o.saveAll(ctx, h, e, len(kill) > 0); err != nil {
			return err
		}
	}
	if !force {
		if err := o.checkUnsaved(ctx, h, e, len(kill) > 0); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%w: %w", o.busy, err)
	}
	ran := len(kill) > 0 || e.SessionID() != ""
	e.closeClient()
	e.setPhase("", nil)
	defer o.changed(ctx, h, e.ID)
	for _, id := range kill {
		if err := h.KillSession(ctx, id); err != nil {
			return err
		}
	}
	o.refresh(h, e)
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
	if !o.clearStopping(workspaceID, root) || !files.IsDir(root) {
		return nil
	}
	e := o.At(workspaceID, root)
	if e == nil {
		return nil
	}
	_, err := o.Ensure(ctx, h, e)
	return err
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
		closed := o.spec.CleanExitCloses && ev.ExitCode != nil && *ev.ExitCode == 0
		if closed {
			e.setPhase("", nil)
		}
		o.changed(ctx, h, e.ID)
		if closed && o.spec.OnClosed != nil {
			o.spec.OnClosed(ctx, h, e)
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

func (o *Host[C, X]) checkUnsaved(ctx context.Context, h *pluginsdk.Host, e *Instance[C, X], running bool) error {
	c, ok := e.Connected()
	if !ok {
		if !running {
			return nil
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
	if len(modified) > 0 {
		return joinNames(ErrUnsaved, RelativeNames(modified, o.Folders(e.ID)))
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
