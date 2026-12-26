package tuihost

import (
	"context"
	"slices"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorroot"
)

func (o *Host[C, X]) track(ctx context.Context, h *pluginsdk.Host, workspaceID string) (string, error) {
	p, err := h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return "", err
	}
	root, err := o.follow(ctx, h, p)
	if root == "" || err != nil {
		return "", err
	}
	o.watch(ctx, h, p)
	return root, nil
}

func (o *Host[C, X]) Given(ctx context.Context, h *pluginsdk.Host, workspaceID, root string) (*Instance[C, X], error) {
	p, err := h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if root, err = editorroot.Given(ctx, p, root); err != nil {
		return nil, err
	}
	if _, err := o.track(ctx, h, workspaceID); err != nil {
		return nil, err
	}
	e := o.At(workspaceID, root)
	if e == nil {
		return nil, ErrDeleted
	}
	return e, nil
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
	root, err := o.track(ctx, h, workspaceID)
	if root == "" || err != nil {
		return editorroot.CodeRoot{}, err
	}
	return o.describe(ctx, p, root), nil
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

func (o *Host[C, X]) WorkspaceUpdated(ctx context.Context, h *pluginsdk.Host, p pluginsdk.Workspace) {
	if !o.Tracked(p.ID) {
		return
	}
	root, err := o.follow(ctx, h, p)
	if err != nil {
		logError(h, "workspace.updated", err)
		return
	}
	if root == "" {
		return
	}
	o.watch(ctx, h, p)
	o.redraw(ctx, h, p.ID)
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
	if _, err := o.follow(ctx, h, p); err != nil {
		logError(h, contract.TopicUIScreen, err)
	}
}

func (o *Host[C, X]) follow(ctx context.Context, h *pluginsdk.Host, p pluginsdk.Workspace) (string, error) {
	if err := o.seed(ctx, h, p.ID); err != nil {
		logError(h, "screen "+p.ID, err)
	}
	o.mu.Lock()
	root, moved, ok, err := o.roots.Follow(p)
	o.mu.Unlock()
	if !ok || err != nil {
		return "", err
	}
	if moved {
		if err := editorroot.PublishMoved(ctx, h, p, root); err != nil {
			logError(h, "publish root", err)
		}
	}
	return root, nil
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
