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

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/editorroot"
	"clubmate/plugins/internal/gitrepo"
)

const (
	RootBudget           = 55 * time.Second
	autoRestartGuard     = 10 * time.Second
	instancesPrefix      = "instances/"
	instancesTopicSuffix = ".instances"
	codeNotFound         = -32004
)

var (
	ErrUnsaved       = errors.New("unsaved buffers")
	ErrDeleted       = errors.New("workspace deleted")
	ErrStopping      = errors.New("the worktree is being removed")
	ErrBusy          = errors.New("busy, try again")
	ErrUnsavedSwitch = errors.New("Save or discard unsaved changes first")
	errStopRoot      = errors.New("stop-root: root must be absolute")
	errCloseRoot     = errors.New("close: root must be absolute")
	errStartRoot     = errors.New("start: root must be an existing absolute directory")
	errStartOutside  = errors.New("start: root is not in a folder or worktree of the workspace")
	errUnsavedRoot   = errors.New("unsaved: root must be absolute")
)

type Spec[C Conn, X any] struct {
	Name        string
	Pane        string
	Title       string
	MainSlot    string
	OnDemand    bool
	Launch      func(ctx context.Context, inst *Instance[C, X]) (Launch, error)
	Owns        func(s pluginsdk.Session, workspaceID, root string) (string, bool)
	Attach      func(ctx context.Context, h *pluginsdk.Host, inst *Instance[C, X], addr string) (C, error)
	OnEnsure    func(ctx context.Context, h *pluginsdk.Host, workspaceID string)
	OnAttach    func(h *pluginsdk.Host, inst *Instance[C, X], c C)
	Refresh     func(h *pluginsdk.Host, inst *Instance[C, X])
	OnReset     func(inst *Instance[C, X])
	OnWorkspace func(ctx context.Context, h *pluginsdk.Host, p pluginsdk.Workspace)
	OnInstances func(ctx context.Context, h *pluginsdk.Host, workspaceID string)
	OnClosed    func(ctx context.Context, h *pluginsdk.Host, inst *Instance[C, X])

	CleanExitCloses bool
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
	publishMu sync.Mutex
}

type RootArgs struct {
	Root  string `json:"root"`
	Force bool   `json:"force"`
	Save  bool   `json:"save"`
}

type startArgs struct {
	Root string `json:"root"`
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

func (o *Host[C, X]) Init(ctx context.Context, h *pluginsdk.Host, from int64) error {
	sessions, err := h.ListSessions(ctx, "", true)
	if err != nil {
		return err
	}
	present, err := h.Presence(ctx)
	if err != nil {
		return err
	}
	for _, pattern := range []string{contract.TopicUIOpened, contract.TopicUIScreen, contract.TopicSessionExited, contract.TopicWorkspaceUpdated, contract.TopicWorkspaceDeleted} {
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
	if o.spec.OnDemand {
		stored, err := h.StorageList(ctx, instancesPrefix)
		if err != nil {
			return err
		}
		for _, k := range stored {
			workspaces = append(workspaces, strings.TrimPrefix(k, instancesPrefix))
		}
	}
	slices.Sort(workspaces)
	for _, id := range slices.Compact(workspaces) {
		if o.spec.OnDemand {
			if err := o.restore(ctx, h, id, sessions); err != nil && !o.Quiet(err) {
				logError(h, "restore "+id, err)
			}
		}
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
	case contract.TopicUIScreen:
		var screen contract.UIScreen
		if err := json.Unmarshal(ev.Payload, &screen); err != nil {
			logError(h, ev.Topic, err)
			return true
		}
		o.screenChanged(ctx, h, screen)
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
		if o.spec.OnDemand {
			if err := h.StorageDelete(ctx, instancesPrefix+p.Workspace); err != nil {
				logError(h, ev.Topic, err)
			}
		}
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
	case "instances":
		return o.Instances(cmd.WorkspaceID), true, nil
	case "start":
		var args startArgs
		if len(cmd.Args) > 0 {
			if err := json.Unmarshal(cmd.Args, &args); err != nil {
				return nil, true, fmt.Errorf("start args: %w", err)
			}
		}
		info, err := o.Start(ctx, h, cmd.WorkspaceID, args.Root)
		return info, true, err
	case "stop-root":
		args, err := DecodeRoot(name, cmd.Args, errStopRoot)
		if err != nil {
			return nil, true, err
		}
		ctx, cancel := context.WithTimeout(ctx, RootBudget)
		defer cancel()
		return nil, true, o.StopRoot(ctx, h, cmd.WorkspaceID, args.Root, args.Force)
	case "close":
		args, err := DecodeRoot(name, cmd.Args, errCloseRoot)
		if err != nil {
			return nil, true, err
		}
		ctx, cancel := context.WithTimeout(ctx, RootBudget)
		defer cancel()
		return nil, true, o.CloseRoot(ctx, h, cmd.WorkspaceID, args.Root, args.Force, args.Save)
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

func (o *Host[C, X]) renderState(ctx context.Context, h *pluginsdk.Host, e *Instance[C, X]) error {
	o.slotMu.Lock()
	defer o.slotMu.Unlock()
	if !o.IsCurrent(e) {
		return nil
	}
	info := e.info()
	n := IdleView(o.paneName())
	switch {
	case info.Session != "":
		n = RunningView(info.Session)
	case info.State == PhaseExited:
		n = ExitedView(o.paneName(), e.exitCode())
	}
	_, err := h.Render(ctx, e.ID, o.spec.MainSlot, n)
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
	e := o.findLocked(workspaceID, root)
	if e == nil {
		e = &Instance[C, X]{ID: workspaceID, Root: root, life: make(lifeLock, 1), onReset: o.spec.OnReset}
		o.instances[key{workspace: workspaceID, root: root}] = e
	}
	return e
}

func (o *Host[C, X]) findLocked(workspaceID, root string) *Instance[C, X] {
	if e, ok := o.instances[key{workspace: workspaceID, root: root}]; ok {
		return e
	}
	dir := gitrepo.Canonical(root)
	for k, e := range o.instances {
		if k.workspace == workspaceID && gitrepo.Canonical(k.root) == dir {
			return e
		}
	}
	return nil
}

func (o *Host[C, X]) Lookup(workspaceID, root string) *Instance[C, X] {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.findLocked(workspaceID, root)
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
	return ok && o.findLocked(e.ID, root) == e
}

func (o *Host[C, X]) Instances(workspaceID string) []Info {
	list := []Info{}
	for _, e := range o.Workspace(workspaceID) {
		info := e.info()
		if info.State == "" || info.State == PhaseExited && !isDir(info.Root) {
			continue
		}
		list = append(list, info)
	}
	slices.SortFunc(list, func(x, y Info) int { return strings.Compare(x.Root, y.Root) })
	return list
}

func (o *Host[C, X]) mark(ctx context.Context, h *pluginsdk.Host, e *Instance[C, X], phase string) {
	e.setPhase(phase)
	o.changed(ctx, h, e.ID)
}

func (o *Host[C, X]) changed(ctx context.Context, h *pluginsdk.Host, workspaceID string) {
	if !o.spec.OnDemand {
		return
	}
	ctx = context.WithoutCancel(ctx)
	o.publishMu.Lock()
	defer o.publishMu.Unlock()
	if o.IsDeleted(workspaceID) {
		return
	}
	list := o.Instances(workspaceID)
	roots := make([]string, len(list))
	for i, info := range list {
		roots[i] = info.Root
	}
	if err := h.StorageSet(ctx, instancesPrefix+workspaceID, roots); err != nil {
		logError(h, "store instances", err)
	}
	if _, err := h.Publish(ctx, h.PluginID()+instancesTopicSuffix, InstancesEvent{Workspace: workspaceID, Instances: list}); err != nil {
		logError(h, "publish instances", err)
	}
	if o.spec.OnInstances != nil {
		go o.spec.OnInstances(ctx, h, workspaceID)
	}
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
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

func (o *Host[C, X]) setStopping(workspaceID, root string, ran bool) {
	k := key{workspace: workspaceID, root: gitrepo.Canonical(root)}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.stopping[k] = o.stopping[k] || ran
}

func (o *Host[C, X]) clearStopping(workspaceID, root string) bool {
	k := key{workspace: workspaceID, root: gitrepo.Canonical(root)}
	o.mu.Lock()
	defer o.mu.Unlock()
	ran := o.stopping[k]
	delete(o.stopping, k)
	return ran
}

func (o *Host[C, X]) IsStopping(workspaceID, root string) bool {
	k := key{workspace: workspaceID, root: gitrepo.Canonical(root)}
	o.mu.Lock()
	defer o.mu.Unlock()
	_, ok := o.stopping[k]
	return ok
}

func (o *Host[C, X]) Quiet(err error) bool {
	return errors.Is(err, ErrMissing) || errors.Is(err, ErrDeleted) || errors.Is(err, ErrStopping) || workspaceDeleting(err)
}

func workspaceGone(err error) bool {
	rpcErr, ok := errors.AsType[*jsonrpc2.Error](err)
	return ok && rpcErr.Code == codeNotFound && contract.ReasonIn(rpcErr.Data) == contract.ReasonStale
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
