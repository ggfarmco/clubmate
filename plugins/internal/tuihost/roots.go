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
	e, moved, err := o.follow(ctx, h, p)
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
		return o.describe(ctx, p, o.CurrentRoot(p)), nil
	}
	if _, err := editorroot.Want(p, args.Folder); err != nil {
		return editorroot.CodeRoot{}, err
	}
	o.mu.Lock()
	o.roots.Choose(workspaceID, args.Folder)
	o.mu.Unlock()
	e, err := o.Active(ctx, h, workspaceID)
	if e == nil || err != nil {
		return editorroot.CodeRoot{}, err
	}
	return o.describe(ctx, p, e.Root), nil
}

func (o *Host[C, X]) describe(ctx context.Context, p pluginsdk.Workspace, root string) editorroot.CodeRoot {
	d := editorroot.Describe(p, root)
	if d.Folder == "" {
		if i, _ := editorroot.Locate(ctx, p, root); i >= 0 {
			d.Folder = p.Folders[i].Path
		}
	}
	return d
}

func (o *Host[C, X]) CurrentRoot(p pluginsdk.Workspace) string {
	o.mu.Lock()
	root, ok := o.roots.Current(p.ID)
	o.mu.Unlock()
	if ok {
		return root
	}
	root, err := editorroot.Home(p, "")
	if err != nil {
		return ""
	}
	return root
}

func (o *Host[C, X]) Target(ctx context.Context, h *pluginsdk.Host, workspaceID, path string) (*Instance[C, X], error) {
	e, err := o.Active(ctx, h, workspaceID)
	if e == nil || err != nil {
		return e, err
	}
	p, err := h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if _, root := editorroot.Locate(ctx, p, path); root != "" {
		return o.At(workspaceID, root), nil
	}
	return e, nil
}

func (o *Host[C, X]) FocusMain(ctx context.Context, h *pluginsdk.Host, workspaceID, openedFor, root string) {
	if err := h.FocusRoot(ctx, workspaceID, h.PluginID(), o.spec.MainSlot, openedFor, root); err != nil {
		logError(h, "focus", err)
	}
}

func (o *Host[C, X]) WorkspaceUpdated(ctx context.Context, h *pluginsdk.Host, p pluginsdk.Workspace) {
	if !o.Tracked(p.ID) {
		return
	}
	e, moved, err := o.follow(ctx, h, p)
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
		o.showMoved(ctx, h, e)
	}
}

func (o *Host[C, X]) screenChanged(ctx context.Context, h *pluginsdk.Host, screen contract.UIScreen) {
	o.mu.Lock()
	o.roots.Scratch(screen.Workspace, screen.ScratchRoot)
	_, tracked := o.roots.Current(screen.Workspace)
	p := o.roots.Workspace(screen.Workspace)
	o.mu.Unlock()
	if !tracked {
		return
	}
	e, moved, err := o.follow(ctx, h, p)
	if err != nil {
		logError(h, contract.TopicUIScreen, err)
		return
	}
	if e != nil && moved {
		o.showMoved(ctx, h, e)
	}
}

func (o *Host[C, X]) showMoved(ctx context.Context, h *pluginsdk.Host, e *Instance[C, X]) {
	show := func() {
		if err := o.Show(ctx, h, e); err != nil && !o.Quiet(err) {
			logError(h, "show "+e.Root, err)
		}
	}
	if o.spec.OnDemand {
		show()
		return
	}
	go show()
}

func (o *Host[C, X]) follow(ctx context.Context, h *pluginsdk.Host, p pluginsdk.Workspace) (*Instance[C, X], bool, error) {
	if err := o.seed(ctx, h, p.ID); err != nil {
		logError(h, "screen "+p.ID, err)
	}
	o.mu.Lock()
	root, moved, ok, err := o.roots.Follow(p)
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

func (o *Host[C, X]) seed(ctx context.Context, h *pluginsdk.Host, workspaceID string) error {
	o.mu.Lock()
	seeded := o.roots.Seeded(workspaceID)
	o.mu.Unlock()
	if seeded || o.IsDeleted(workspaceID) {
		return nil
	}
	screen, err := h.UIScreen(ctx, workspaceID)
	if err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.roots.Seed(workspaceID, screen.ScratchRoot)
	return nil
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
