package pluginsdk

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"sync"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

type (
	Workspace   = contract.Workspace
	Folder      = contract.Folder
	FolderMeta  = contract.FolderMeta
	Session     = contract.TerminalSession
	ProcessInfo = contract.ProcessInfo
	ProcessNode = contract.ProcessNode
	ProcessRoot = contract.ProcessRoot
	KillRequest = contract.KillRequest
	Event       = contract.Event
	FSChange    = contract.FSChange
)

const (
	busReadLimit   = 1000
	renderCacheCap = 64
)

type Host struct {
	conn     *jsonrpc2.Conn
	pluginID func() string
	screens  *screens

	renderMu   sync.Mutex
	rendered   map[slotRef]renderedTree
	renderTick uint64

	*activityCache
}

type activityCache struct {
	activitiesMu   sync.Mutex
	activitiesSent map[string][]byte
}

func (h *Host) PluginID() string {
	return h.pluginID()
}

func (h *Host) Call(ctx context.Context, method string, params, result any) error {
	return h.conn.Call(ctx, method, params, result)
}

func (h *Host) ListWorkspaces(ctx context.Context) ([]Workspace, error) {
	var out []Workspace
	err := h.Call(ctx, "workspace.list", struct{}{}, &out)
	return out, err
}

func (h *Host) GetWorkspace(ctx context.Context, id string) (Workspace, error) {
	var out Workspace
	err := h.Call(ctx, "workspace.get", contract.IDParams{ID: id}, &out)
	return out, err
}

func (h *Host) CreateWorkspace(ctx context.Context, name string, repos []string) (Workspace, error) {
	var out Workspace
	err := h.Call(ctx, "workspace.create", contract.CreateWorkspaceParams{Name: name, Repos: repos}, &out)
	return out, err
}

func (h *Host) AddFolder(ctx context.Context, workspaceID, path string, meta FolderMeta) (Workspace, error) {
	var out Workspace
	err := h.Call(ctx, "workspace.folder.add", contract.AddFolderParams{ID: workspaceID, Path: path, AddedBy: meta.AddedBy, AddedAfk: meta.AddedAfk}, &out)
	return out, err
}

func (h *Host) RemoveFolder(ctx context.Context, workspaceID, path string) (Workspace, error) {
	var out Workspace
	err := h.Call(ctx, "workspace.folder.remove", contract.FolderParams{ID: workspaceID, Path: path}, &out)
	return out, err
}

func (h *Host) SetWorktree(ctx context.Context, workspaceID, repo, path string) (Workspace, error) {
	var out Workspace
	err := h.Call(ctx, "workspace.worktree.set", contract.SetWorktreeParams{ID: workspaceID, Repo: repo, Path: path}, &out)
	return out, err
}

func (h *Host) CheckWorktrees(ctx context.Context, workspaceID string) (Workspace, error) {
	var out Workspace
	err := h.Call(ctx, "workspace.worktree.check", contract.IDParams{ID: workspaceID}, &out)
	return out, err
}

func (h *Host) DeleteWorkspace(ctx context.Context, id string) error {
	return h.Call(ctx, "workspace.delete", contract.IDParams{ID: id}, nil)
}

func (h *Host) OpenWorkspace(ctx context.Context, id string) error {
	if ViewerFrom(ctx) != "" {
		return nil
	}
	return h.Call(ctx, "workspace.show", contract.IDParams{ID: id}, nil)
}

func (h *Host) Focus(ctx context.Context, workspaceID, section, slot string) error {
	return h.focus(ctx, contract.FocusParams{WorkspaceID: workspaceID, Section: section, Slot: slot})
}

func (h *Host) FocusFor(ctx context.Context, workspaceID, section, slot, openedFor string) error {
	return h.focus(ctx, contract.FocusParams{WorkspaceID: workspaceID, Section: section, Slot: slot, OpenedFor: openedFor})
}

func (h *Host) FocusRoot(ctx context.Context, workspaceID, section, slot, openedFor, root string) error {
	return h.focus(ctx, contract.FocusParams{WorkspaceID: workspaceID, Section: section, Slot: slot, OpenedFor: openedFor, Root: root})
}

func (h *Host) FocusNode(ctx context.Context, workspaceID, section, slot, node string) error {
	return h.focus(ctx, contract.FocusParams{WorkspaceID: workspaceID, Section: section, Slot: slot, Node: node})
}

func (h *Host) FocusField(ctx context.Context, workspaceID, section string) error {
	return h.focus(ctx, contract.FocusParams{WorkspaceID: workspaceID, Section: section, Slot: section + ".sidebar", Field: true})
}

func (h *Host) focus(ctx context.Context, p contract.FocusParams) error {
	p.Viewer = ViewerFrom(ctx)
	return h.Call(ctx, "ui.focus", p, nil)
}

func (h *Host) CreateSession(ctx context.Context, req SessionRequest) (Session, error) {
	var out Session
	err := h.Call(ctx, "session.create", req, &out)
	return out, err
}

func (h *Host) Presence(ctx context.Context) ([]string, error) {
	var out []string
	err := h.Call(ctx, "ui.presence", struct{}{}, &out)
	return out, err
}

func (h *Host) SelectedSection(ctx context.Context, workspaceID string) (string, error) {
	var out struct {
		Section string `json:"section"`
	}
	err := h.Call(ctx, "ui.state.section", map[string]string{"workspaceId": workspaceID}, &out)
	return out.Section, err
}

func (h *Host) UIScreen(ctx context.Context, workspaceID string) (contract.UIScreen, error) {
	var out contract.UIScreen
	err := h.Call(ctx, "ui.state.screen", map[string]string{"workspaceId": workspaceID}, &out)
	return out, err
}

func (h *Host) SetNeedsYou(ctx context.Context, workspaceID, section string, count int) error {
	return h.Call(ctx, "ui.needs.set", map[string]any{"workspaceId": workspaceID, "section": section, "count": count}, nil)
}

func (h *Host) RunCommand(ctx context.Context, id, workspaceID string, args any, out any) error {
	return h.Call(ctx, "command.run", runCommandParams{ID: id, WorkspaceID: workspaceID, Args: args, Viewer: ViewerFrom(ctx), By: passedBy(ctx)}, out)
}

func (h *Host) RunCommandFor(ctx context.Context, caller, id, workspaceID string, args any, out any) error {
	return h.Call(ctx, "command.run", runCommandParams{ID: id, WorkspaceID: workspaceID, Args: args, Caller: caller, Viewer: ViewerFrom(ctx), By: passedBy(ctx)}, out)
}

func (h *Host) Broadcast(ctx context.Context, topic, workspaceID string, args any) error {
	return h.Call(ctx, "command.broadcast", broadcastParams{Topic: topic, WorkspaceID: workspaceID, Args: args, By: passedBy(ctx)}, nil)
}

func (h *Host) ListSessions(ctx context.Context, workspaceID string, mine bool) ([]Session, error) {
	params := contract.ListSessionsParams{WorkspaceID: workspaceID}
	if mine {
		params.Owner = h.PluginID()
	}
	var out []Session
	err := h.Call(ctx, "session.list", params, &out)
	return out, err
}

func (h *Host) KillSession(ctx context.Context, id string) error {
	return h.Call(ctx, "session.kill", contract.IDParams{ID: id}, nil)
}

func (h *Host) RemoveSession(ctx context.Context, id string) error {
	return h.Call(ctx, "session.remove", contract.IDParams{ID: id}, nil)
}

func (h *Host) ProcessTree(ctx context.Context, workspaceID, sessionID string) ([]ProcessNode, error) {
	var out []ProcessNode
	err := h.Call(ctx, "process.tree", processTreeParams{WorkspaceID: workspaceID, SessionID: sessionID}, &out)
	return out, err
}

func (h *Host) KillProcesses(ctx context.Context, req KillRequest) ([]int, error) {
	var out contract.KillResult
	err := h.Call(ctx, "process.kill", req, &out)
	return out.Killed, err
}

func (h *Host) RegisterProcess(ctx context.Context, workspaceID string, pid int, label string) (ProcessRoot, error) {
	var out ProcessRoot
	err := h.Call(ctx, "process.register", contract.RegisterProcessParams{WorkspaceID: workspaceID, PID: pid, Label: label}, &out)
	return out, err
}

func (h *Host) RegisterAgentProcess(ctx context.Context, workspaceID string, pid int, label string) (ProcessRoot, error) {
	var out ProcessRoot
	err := h.Call(ctx, "process.register", contract.RegisterProcessParams{WorkspaceID: workspaceID, PID: pid, Label: label, Agent: true}, &out)
	return out, err
}

func (h *Host) SetAgentProcessSessions(ctx context.Context, pid int, sessions []string) error {
	return h.Call(ctx, "process.sessions", contract.ProcessSessionsParams{PID: pid, Sessions: sessions}, nil)
}

func (h *Host) UnregisterProcess(ctx context.Context, pid int) error {
	return h.Call(ctx, "process.unregister", contract.PIDParams{PID: pid}, nil)
}

func (h *Host) ProcessRoots(ctx context.Context, workspaceID string) ([]ProcessRoot, error) {
	var out []ProcessRoot
	err := h.Call(ctx, "process.roots", contract.WorkspaceParams{WorkspaceID: workspaceID}, &out)
	return out, err
}

func (h *Host) Publish(ctx context.Context, topic string, payload any) (Event, error) {
	var out Event
	err := h.Call(ctx, "bus.publish", publishParams{Topic: topic, Payload: payload}, &out)
	return out, err
}

func (h *Host) Subscribe(ctx context.Context, pattern string, after int64) (string, error) {
	var out contract.Subscription
	err := h.Call(ctx, "bus.subscribe", contract.SubscribeParams{Pattern: pattern, After: after}, &out)
	return out.Subscription, err
}

func (h *Host) WatchedSections(ctx context.Context, until int64) (map[string][]string, error) {
	events, err := h.ReadBus(ctx, contract.TopicRemoteWatching, 0, until)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, ev := range events {
		var w contract.RemoteWatching
		if json.Unmarshal(ev.Payload, &w) != nil || w.Workspace == "" {
			continue
		}
		if len(w.Sections) == 0 {
			delete(out, w.Workspace)
		} else {
			out[w.Workspace] = w.Sections
		}
	}
	return out, nil
}

func (h *Host) ReadBus(ctx context.Context, pattern string, after, until int64) ([]Event, error) {
	var out []Event
	for {
		var page []Event
		if err := h.Call(ctx, "bus.read", contract.ReadBusParams{Pattern: pattern, After: after, Limit: busReadLimit}, &page); err != nil {
			return nil, err
		}
		for _, ev := range page {
			if ev.Seq > until {
				return out, nil
			}
			out = append(out, ev)
		}
		if len(page) < busReadLimit {
			return out, nil
		}
		after = page[len(page)-1].Seq
	}
}

func (h *Host) WatchFS(ctx context.Context, workspaceID string) (string, error) {
	var out contract.WatchParams
	err := h.Call(ctx, "fs.watch", contract.WorkspaceParams{WorkspaceID: workspaceID}, &out)
	return out.Watch, err
}

func (h *Host) UnwatchFS(ctx context.Context, watch string) error {
	return h.Call(ctx, "fs.unwatch", contract.WatchParams{Watch: watch}, nil)
}

func (h *Host) Render(ctx context.Context, workspaceID, slot string, n sdui.Node) (int64, error) {
	tree, err := json.Marshal(n.ForSlot())
	if err != nil {
		return 0, err
	}
	return h.renderOwned(ctx, workspaceID, slot, tree)
}

func (h *Host) RenderJSON(ctx context.Context, workspaceID, slot string, tree json.RawMessage) (int64, error) {
	return h.renderOwned(ctx, workspaceID, slot, slices.Clone(tree))
}

func (h *Host) renderOwned(ctx context.Context, workspaceID, slot string, tree json.RawMessage) (int64, error) {
	key := slotRef{workspace: workspaceID, slot: slot}
	next, err := sdui.IndexTree(tree)
	if prev, ok := h.lastRender(key); ok && err == nil {
		if delta, ok := next.DeltaFrom(prev.index, sdui.DeltaOptions{Appends: true, Keeps: true}); ok {
			if rev, err := h.render(ctx, contract.RenderParams{WorkspaceID: workspaceID, Slot: slot, Base: prev.rev, Delta: delta}); err == nil {
				h.remember(key, renderedTree{rev: rev, index: next})
				return rev, nil
			}
		}
	}
	rev, err := h.render(ctx, contract.RenderParams{WorkspaceID: workspaceID, Slot: slot, Tree: tree})
	if err == nil && next != nil {
		h.remember(key, renderedTree{rev: rev, index: next})
	}
	return rev, err
}

func (h *Host) DropSlot(ctx context.Context, workspaceID, slot string) error {
	h.renderMu.Lock()
	delete(h.rendered, slotRef{workspace: workspaceID, slot: slot})
	h.renderMu.Unlock()
	return h.Call(ctx, "ui.drop", contract.SlotParams{WorkspaceID: workspaceID, Slot: slot}, nil)
}

func (h *Host) UISections(ctx context.Context) ([]json.RawMessage, error) {
	var out []json.RawMessage
	err := h.Call(ctx, "ui.sections", struct{}{}, &out)
	return out, err
}

func (h *Host) UIGet(ctx context.Context, workspaceID, viewer string, slots ...string) ([]SlotView, error) {
	var out []SlotView
	err := h.Call(ctx, "ui.get", contract.UIGetParams{WorkspaceID: workspaceID, Viewer: viewer, Slots: slots}, &out)
	return out, err
}

func (h *Host) UISubscribe(ctx context.Context, p UISubscribe) (string, error) {
	var out contract.Subscription
	err := h.Call(ctx, "ui.subscribe", p, &out)
	return out.Subscription, err
}

func (h *Host) UIUnsubscribe(ctx context.Context, subscription string) error {
	return h.Call(ctx, "ui.unsubscribe", contract.Subscription{Subscription: subscription}, nil)
}

func (h *Host) UIEvent(ctx context.Context, ev UIEvent) (json.RawMessage, error) {
	ev.Viewer = cmp.Or(ev.Viewer, ViewerFrom(ctx))
	if by, ok := SubjectFrom(ctx); ok {
		ev.By = by
	}
	var out json.RawMessage
	err := h.Call(ctx, "ui.event", ev, &out)
	return out, err
}

func (h *Host) Approve(ctx context.Context, workspaceID, title, command string, args map[string]string, body string) error {
	return h.Call(ctx, "ui.approve", contract.ApproveParams{WorkspaceID: workspaceID, Title: title, Command: command, Args: args, Body: body}, nil)
}

func (h *Host) StorageGet(ctx context.Context, key string, out any) (bool, error) {
	var res contract.StorageValue
	if err := h.Call(ctx, "storage.get", contract.StorageKeyParams{Key: key}, &res); err != nil {
		return false, err
	}
	if !res.Found {
		return false, nil
	}
	return true, json.Unmarshal(res.Value, out)
}

func (h *Host) StorageSet(ctx context.Context, key string, v any) error {
	return h.Call(ctx, "storage.set", storageSetParams{Key: key, Value: v}, nil)
}

func (h *Host) StorageDelete(ctx context.Context, key string) error {
	return h.Call(ctx, "storage.delete", contract.StorageKeyParams{Key: key}, nil)
}

func (h *Host) StorageDeletePrefix(ctx context.Context, prefix string) error {
	return h.Call(ctx, "storage.deletePrefix", contract.StorageListParams{Prefix: prefix}, nil)
}

func (h *Host) StorageList(ctx context.Context, prefix string) ([]string, error) {
	var res contract.StorageKeys
	err := h.Call(ctx, "storage.list", contract.StorageListParams{Prefix: prefix}, &res)
	return res.Keys, err
}

type processTreeParams struct {
	WorkspaceID string `json:"workspaceId"`
	SessionID   string `json:"sessionId"`
}

type UISubscribe struct {
	WorkspaceID string `json:"workspaceId"`
	Viewer      string `json:"viewer,omitempty"`
	Presence    bool   `json:"presence"`
}

type SessionRequest struct {
	WorkspaceID string   `json:"workspaceId"`
	Title       string   `json:"title"`
	Command     []string `json:"command"`
	Cwd         string   `json:"cwd"`
	Env         []string `json:"env"`
	UnsetEnv    []string `json:"unsetEnv"`
	PathAppend  []string `json:"pathAppend"`
}

type runCommandParams struct {
	ID          string   `json:"id"`
	WorkspaceID string   `json:"workspaceId"`
	Args        any      `json:"args"`
	Caller      string   `json:"caller,omitempty"`
	Viewer      string   `json:"viewer,omitempty"`
	By          *Subject `json:"by,omitempty"`
}

type broadcastParams struct {
	Topic       string   `json:"topic"`
	WorkspaceID string   `json:"workspaceId"`
	Args        any      `json:"args"`
	By          *Subject `json:"by,omitempty"`
}

type publishParams struct {
	Topic   string `json:"topic"`
	Payload any    `json:"payload"`
}

type slotRef struct {
	workspace, slot string
}

type renderedTree struct {
	rev   int64
	index *sdui.TreeIndex
	used  uint64
}

type renderResult struct {
	Rev int64 `json:"rev"`
}

type storageSetParams struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

func (h *Host) render(ctx context.Context, p contract.RenderParams) (int64, error) {
	var out renderResult
	err := h.Call(ctx, "ui.render", p, &out)
	return out.Rev, err
}

func (h *Host) lastRender(key slotRef) (renderedTree, bool) {
	h.renderMu.Lock()
	defer h.renderMu.Unlock()
	r, ok := h.rendered[key]
	if ok {
		h.renderTick++
		r.used = h.renderTick
		h.rendered[key] = r
	}
	return r, ok
}

func (h *Host) remember(key slotRef, r renderedTree) {
	h.renderMu.Lock()
	defer h.renderMu.Unlock()
	if h.rendered == nil {
		h.rendered = map[slotRef]renderedTree{}
	}
	if r.rev <= h.rendered[key].rev {
		return
	}
	h.renderTick++
	r.used = h.renderTick
	h.rendered[key] = r
	if len(h.rendered) <= renderCacheCap {
		return
	}
	oldest := key
	for k, v := range h.rendered {
		if v.used < h.rendered[oldest].used {
			oldest = k
		}
	}
	delete(h.rendered, oldest)
}
