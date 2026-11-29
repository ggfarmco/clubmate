package tuihost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/editorroot"
)

const (
	RootBudget       = 55 * time.Second
	autoRestartGuard = 10 * time.Second
)

var (
	ErrUnsaved       = errors.New("unsaved buffers")
	ErrDeleted       = errors.New("workspace deleted")
	ErrStopping      = errors.New("the worktree is being removed")
	ErrBusy          = errors.New("busy, try again")
	ErrUnsavedSwitch = errors.New("Save or discard unsaved changes first")
	errStopRoot      = errors.New("stop-root: root must be absolute")
	errUnsavedRoot   = errors.New("unsaved: root must be absolute")
)

type Spec[C Conn, X any] struct {
	Name        string
	Title       string
	MainSlot    string
	Launch      func(ctx context.Context, inst *Instance[C, X]) (Launch, error)
	Owns        func(s pluginsdk.Session, workspaceID, root string) (string, bool)
	Attach      func(ctx context.Context, h *pluginsdk.Host, inst *Instance[C, X], addr string) (C, error)
	OnEnsure    func(ctx context.Context, h *pluginsdk.Host, workspaceID string)
	OnAttach    func(h *pluginsdk.Host, inst *Instance[C, X], c C)
	Refresh     func(h *pluginsdk.Host, inst *Instance[C, X])
	OnReset     func(inst *Instance[C, X])
	OnWorkspace func(ctx context.Context, h *pluginsdk.Host, p pluginsdk.Workspace)
}

type Host[C Conn, X any] struct {
	spec      Spec[C, X]
	unknown   error
	busy      error
	slotMu    sync.Mutex
	mu        sync.Mutex
	instances map[key]*Instance[C, X]
	roots     editorroot.Roots
	stopping  map[key]bool
}

type RootArgs struct {
	Root  string `json:"root"`
	Force bool   `json:"force"`
}

type restartArgs struct {
	Force bool `json:"force"`
}

func New[C Conn, X any](spec Spec[C, X]) *Host[C, X] {
	if spec.Owns == nil {
		title := spec.Title
		spec.Owns = func(s pluginsdk.Session, _, root string) (string, bool) {
			return "", s.State == contract.SessionStateRunning && s.Cwd == root && s.Title == title
		}
	}
	return &Host[C, X]{
		spec:      spec,
		unknown:   fmt.Errorf("%w: unknown (%s not responding)", ErrUnsaved, spec.Title),
		busy:      fmt.Errorf("%s is %w", spec.Name, ErrBusy),
		instances: map[key]*Instance[C, X]{},
		roots:     editorroot.NewRoots(),
		stopping:  map[key]bool{},
	}
}

func (o *Host[C, X]) UnsavedUnknown() error {
	return o.unknown
}

func (o *Host[C, X]) Init(ctx context.Context, h *pluginsdk.Host, from int64) error {
	sessions, err := h.ListSessions(ctx, "", true)
	if err != nil {
		return err
	}
	present, err := h.Presence(ctx)
	if err != nil {
		return err
	}
	for _, pattern := range []string{contract.TopicUIOpened, contract.TopicSessionExited, contract.TopicWorkspaceUpdated, contract.TopicWorkspaceDeleted} {
		if _, err := h.Subscribe(ctx, pattern, from); err != nil {
			return err
		}
	}
	workspaces := present
	for _, s := range sessions {
		if s.State == contract.SessionStateRunning && s.Title == o.spec.Title {
			workspaces = append(workspaces, s.WorkspaceID)
		}
	}
	slices.Sort(workspaces)
	for _, id := range slices.Compact(workspaces) {
		go o.EnsureLogged(ctx, h, id)
	}
	return nil
}

func (o *Host[C, X]) BusEvent(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.Event) bool {
	switch ev.Topic {
	case contract.TopicUIOpened:
		var opened contract.UIPresence
		if err := json.Unmarshal(ev.Payload, &opened); err != nil {
			logError(h, ev.Topic, err)
			return true
		}
		go o.EnsureLogged(ctx, h, opened.Workspace)
	case contract.TopicSessionExited:
		var exited contract.SessionExited
		if err := json.Unmarshal(ev.Payload, &exited); err != nil {
			logError(h, ev.Topic, err)
			return true
		}
		if exited.Owner == h.PluginID() {
			o.Exited(ctx, h, exited)
		}
	case contract.TopicWorkspaceUpdated:
		var p contract.WorkspaceChanged
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			logError(h, ev.Topic, err)
			return true
		}
		o.WorkspaceUpdated(ctx, h, p.Info)
	case contract.TopicWorkspaceDeleted:
		var p contract.WorkspaceDeleted
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			logError(h, ev.Topic, err)
			return true
		}
		o.Drop(p.Workspace)
	default:
		return false
	}
	return true
}

func (o *Host[C, X]) UIEvent(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) (bool, error) {
	if ev.Action != RestartAction {
		return false, nil
	}
	e, err := o.Active(ctx, h, ev.WorkspaceID)
	if e == nil || err != nil {
		return true, err
	}
	return true, o.Restart(ctx, h, e, false, false)
}

func (o *Host[C, X]) Command(ctx context.Context, h *pluginsdk.Host, name string, cmd pluginsdk.CommandRun) (any, bool, error) {
	switch name {
	case "code-root":
		var args editorroot.CodeRootArgs
		if err := json.Unmarshal(cmd.Args, &args); err != nil {
			return nil, true, fmt.Errorf("code-root args: %w", err)
		}
		r, err := o.CodeRoot(ctx, h, cmd.WorkspaceID, args)
		return r, true, err
	case "stop-root":
		args, err := DecodeRoot(name, cmd.Args, errStopRoot)
		if err != nil {
			return nil, true, err
		}
		ctx, cancel := context.WithTimeout(ctx, RootBudget)
		defer cancel()
		return nil, true, o.StopRoot(ctx, h, cmd.WorkspaceID, args.Root, args.Force)
	case "unsaved":
		args, err := DecodeRoot(name, cmd.Args, errUnsavedRoot)
		if err != nil {
			return nil, true, err
		}
		names, err := o.Unsaved(cmd.WorkspaceID, args.Root)
		return names, true, err
	case "guard-switch":
		args, err := DecodeRoot(name, cmd.Args, errUnsavedRoot)
		if err != nil {
			return nil, true, err
		}
		return nil, true, o.GuardSwitch(cmd.WorkspaceID, args.Root)
	case "release-root":
		args, err := DecodeRoot(name, cmd.Args, errStopRoot)
		if err != nil {
			return nil, true, err
		}
		ctx, cancel := context.WithTimeout(ctx, RootBudget)
		defer cancel()
		return nil, true, o.ReleaseRoot(ctx, h, cmd.WorkspaceID, args.Root)
	case "restart":
		var args restartArgs
		if len(cmd.Args) > 0 {
			if err := json.Unmarshal(cmd.Args, &args); err != nil {
				return nil, true, fmt.Errorf("restart args: %w", err)
			}
		}
		e, err := o.Active(ctx, h, cmd.WorkspaceID)
		if e == nil || err != nil {
			return nil, true, err
		}
		return nil, true, o.Restart(ctx, h, e, true, args.Force)
	}
	return nil, false, nil
}

func DecodeRoot(name string, raw json.RawMessage, errRelative error) (RootArgs, error) {
	var args RootArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return RootArgs{}, fmt.Errorf("%s args: %w", name, err)
	}
	if !filepath.IsAbs(args.Root) {
		return RootArgs{}, errRelative
	}
	args.Root = filepath.Clean(args.Root)
	return args, nil
}

func (o *Host[C, X]) Render(ctx context.Context, h *pluginsdk.Host, e *Instance[C, X], slot string, n sdui.Node) error {
	o.slotMu.Lock()
	defer o.slotMu.Unlock()
	if !o.IsCurrent(e) {
		return nil
	}
	_, err := h.Render(ctx, e.ID, slot, n)
	return err
}

func (o *Host[C, X]) At(workspaceID, root string) *Instance[C, X] {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.roots.Deleted(workspaceID) {
		return nil
	}
	return o.atLocked(workspaceID, root)
}

func (o *Host[C, X]) atLocked(workspaceID, root string) *Instance[C, X] {
	k := key{workspace: workspaceID, root: root}
	e, ok := o.instances[k]
	if !ok {
		e = &Instance[C, X]{ID: workspaceID, Root: root, life: make(lifeLock, 1), onReset: o.spec.OnReset}
		o.instances[k] = e
	}
	return e
}

func (o *Host[C, X]) Lookup(workspaceID, root string) *Instance[C, X] {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.instances[key{workspace: workspaceID, root: root}]
}

func (o *Host[C, X]) forget(e *Instance[C, X]) {
	o.mu.Lock()
	defer o.mu.Unlock()
	k := key{workspace: e.ID, root: e.Root}
	if o.instances[k] == e {
		delete(o.instances, k)
	}
}

func (o *Host[C, X]) Workspace(workspaceID string) []*Instance[C, X] {
	o.mu.Lock()
	defer o.mu.Unlock()
	var out []*Instance[C, X]
	for k, e := range o.instances {
		if k.workspace == workspaceID {
			out = append(out, e)
		}
	}
	return out
}

func (o *Host[C, X]) Clients() []C {
	o.mu.Lock()
	instances := slices.Collect(maps.Values(o.instances))
	o.mu.Unlock()
	var clients []C
	for _, e := range instances {
		if c, ok := e.Connected(); ok {
			clients = append(clients, c)
		}
	}
	return clients
}

func (o *Host[C, X]) IsCurrent(e *Instance[C, X]) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	root, ok := o.roots.Current(e.ID)
	return ok && root == e.Root && o.instances[key{workspace: e.ID, root: e.Root}] == e
}

func (o *Host[C, X]) Drop(workspaceID string) {
	o.mu.Lock()
	var instances []*Instance[C, X]
	for k, e := range o.instances {
		if k.workspace == workspaceID {
			instances = append(instances, e)
			delete(o.instances, k)
		}
	}
	for k := range o.stopping {
		if k.workspace == workspaceID {
			delete(o.stopping, k)
		}
	}
	o.roots.Drop(workspaceID)
	o.mu.Unlock()
	for _, e := range instances {
		go func() {
			e.Lock()
			defer e.Unlock()
			e.closeClient()
		}()
	}
}

func (o *Host[C, X]) IsDeleted(workspaceID string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.roots.Deleted(workspaceID)
}

func (o *Host[C, X]) setStopping(workspaceID, root string, on bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	k := key{workspace: workspaceID, root: root}
	if on {
		o.stopping[k] = true
	} else {
		delete(o.stopping, k)
	}
}

func (o *Host[C, X]) IsStopping(workspaceID, root string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.stopping[key{workspace: workspaceID, root: root}]
}

func (o *Host[C, X]) Quiet(err error) bool {
	return errors.Is(err, ErrMissing) || errors.Is(err, ErrDeleted) || errors.Is(err, ErrStopping) || workspaceDeleting(err)
}

func workspaceDeleting(err error) bool {
	return err != nil && strings.Contains(err.Error(), contract.ErrWorkspaceDeleting.Error())
}

func logError(h *pluginsdk.Host, what string, err error) {
	fmt.Fprintln(os.Stderr, h.PluginID()+":", what+":", err)
}

func joinNames(err error, names []string) error {
	return fmt.Errorf("%w: %s", err, strings.Join(names, ", "))
}
