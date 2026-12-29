package pluginsdk

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/pkg/contract"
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

func (h *Host) CheckWorktrees(ctx context.Context, workspaceID string) (Workspace, error) {
	var out Workspace
	err := h.Call(ctx, "workspace.worktree.check", contract.IDParams{ID: workspaceID}, &out)
	return out, err
}

func (h *Host) DeleteWorkspace(ctx context.Context, id string) error {
	return h.Call(ctx, "workspace.delete", contract.IDParams{ID: id}, nil)
}

func (h *Host) OpenWorkspace(ctx context.Context, id string) error {
	if RemoteApp(ctx) {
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
	if RemoteApp(ctx) {
		return nil
	}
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

// SetNeedsYou sets how much waits for the owner in a section.
func (h *Host) SetNeedsYou(ctx context.Context, workspaceID, section string, count int) error {
	return h.SetNeedsPerson(ctx, workspaceID, section, "", count)
}

// SetNeedsPerson sets how much waits for one person in a section; an empty person is the owner. A client gets only the count of its person.
func (h *Host) SetNeedsPerson(ctx context.Context, workspaceID, section, person string, count int) error {
	return h.Call(ctx, "ui.needs.set", map[string]any{"workspaceId": workspaceID, "section": section, "to": person, "count": count}, nil)
}

func (h *Host) RunCommand(ctx context.Context, id, workspaceID string, args any, out any) error {
	return h.RunCommandFor(ctx, "", id, workspaceID, args, out)
}

func (h *Host) RunCommandFor(ctx context.Context, caller, id, workspaceID string, args any, out any) error {
	asker, err := askerOf(ctx)
	if err != nil {
		return fmt.Errorf("%s: %w", id, err)
	}
	return h.Call(ctx, "command.run", runCommandParams{ID: id, WorkspaceID: workspaceID, Args: args, Caller: caller, onBehalfOf: asker}, out)
}

func (h *Host) Broadcast(ctx context.Context, topic, workspaceID string, args any) error {
	asker, err := askerOf(ctx)
	if err != nil {
		return fmt.Errorf("%s: %w", topic, err)
	}
	return h.Call(ctx, "command.broadcast", broadcastParams{Topic: topic, WorkspaceID: workspaceID, Args: args, onBehalfOf: asker}, nil)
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
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	Args        any    `json:"args"`
	Caller      string `json:"caller,omitempty"`
	onBehalfOf
}

type broadcastParams struct {
	Topic       string `json:"topic"`
	WorkspaceID string `json:"workspaceId"`
	Args        any    `json:"args"`
	onBehalfOf
}

type publishParams struct {
	Topic   string `json:"topic"`
	Payload any    `json:"payload"`
}

type storageSetParams struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}
