package tuihost

import (
	"context"
	"slices"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorroot"
)

func (o *Host[C, X]) Active(ctx context.Context, h *pluginsdk.Host, workspaceID string) (*Instance[C, X], error) {
	p, err := h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	e, moved, err := o.SelectRoot(ctx, h, p, "")
	if e == nil || err != nil {
		return e, err
	}
	o.watch(ctx, h, p)
	if !moved {
		return e, nil
	}
	return e, o.Show(ctx, h, e)
}

func (o *Host[C, X]) CodeRoot(ctx context.Context, h *pluginsdk.Host, workspaceID string, args editorroot.CodeRootArgs) (editorroot.CodeRoot, error) {
	p, err := h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return editorroot.CodeRoot{}, err
	}
	if args.Folder == "" {
		return editorroot.Describe(p, o.CurrentRoot(p)), nil
	}
	want, err := editorroot.Want(p, args.Folder)
	if err != nil {
		return editorroot.CodeRoot{}, err
	}
	e, moved, err := o.SelectRoot(ctx, h, p, want)
	if e == nil || err != nil {
		return editorroot.CodeRoot{}, err
	}
	o.watch(ctx, h, p)
	if moved {
		if err := o.Show(ctx, h, e); err != nil {
			return editorroot.CodeRoot{}, err
		}
	}
	return editorroot.Describe(p, e.Root), nil
}

func (o *Host[C, X]) CurrentRoot(p pluginsdk.Workspace) string {
	o.mu.Lock()
	root, ok := o.roots.Current(p.ID)
	o.mu.Unlock()
	if existing := editorroot.Existing(p); !ok && len(existing) > 0 {
		return existing[0]
	}
	return root
}

func (o *Host[C, X]) Target(ctx context.Context, h *pluginsdk.Host, workspaceID, path string) (*Instance[C, X], error) {
	t, err := editorroot.Resolve(ctx, h, workspaceID, path)
	if err != nil {
		return nil, err
	}
	e, moved, err := o.SelectRoot(ctx, h, t.Workspace, t.Want)
	if e == nil || err != nil {
		return e, err
	}
	o.watch(ctx, h, t.Workspace)
	if !moved && !t.Switched {
		return e, nil
	}
	if err := o.Show(ctx, h, e); err != nil {
		return nil, err
	}
	if t.Switched {
		o.FocusMain(ctx, h, workspaceID, contract.OpenedForEdit)
	}
	return e, nil
}

func (o *Host[C, X]) FocusMain(ctx context.Context, h *pluginsdk.Host, workspaceID, openedFor string) {
	if err := h.FocusFor(ctx, workspaceID, h.PluginID(), o.spec.MainSlot, openedFor); err != nil {
		logError(h, "focus", err)
	}
}

func (o *Host[C, X]) WorkspaceUpdated(ctx context.Context, h *pluginsdk.Host, p pluginsdk.Workspace) {
	if !o.Tracked(p.ID) {
		return
	}
	e, moved, err := o.SelectRoot(ctx, h, p, "")
	if err != nil {
		logError(h, "workspace.updated", err)
		return
	}
	if e == nil {
		return
	}
	o.watch(ctx, h, p)
	o.refresh(h, e)
	if moved {
		go func() {
			if err := o.Show(ctx, h, e); err != nil && !o.Quiet(err) {
				logError(h, "switch "+p.ID, err)
			}
		}()
	}
}

func (o *Host[C, X]) SelectRoot(ctx context.Context, h *pluginsdk.Host, p pluginsdk.Workspace, want string) (*Instance[C, X], bool, error) {
	existing := editorroot.Existing(p)
	o.mu.Lock()
	root, moved, ok, err := o.roots.Select(p, existing, want)
	if !ok || err != nil {
		o.mu.Unlock()
		return nil, false, err
	}
	e := o.atLocked(p.ID, root)
	o.mu.Unlock()
	if moved {
		if err := editorroot.PublishMoved(ctx, h, p, root); err != nil {
			logError(h, "publish root", err)
		}
	}
	return e, moved, nil
}

func (o *Host[C, X]) Tracked(workspaceID string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	_, ok := o.roots.Current(workspaceID)
	return ok
}

func (o *Host[C, X]) Folders(workspaceID string) []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	p := o.roots.Workspace(workspaceID)
	return slices.Concat(p.Paths(), p.Roots())
}

func (o *Host[C, X]) watch(ctx context.Context, h *pluginsdk.Host, p pluginsdk.Workspace) {
	if o.spec.OnWorkspace != nil {
		o.spec.OnWorkspace(ctx, h, p)
	}
}
