package pluginsdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/pkg/contract"
	"clubmate/pkg/pprofdump"
	"clubmate/pkg/sdui"
)

const ProtocolVersion = 1

const (
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
)

type UIEvent struct {
	WorkspaceID string          `json:"workspaceId"`
	Slot        string          `json:"slot"`
	NodeID      string          `json:"nodeId"`
	Action      string          `json:"action"`
	Value       json.RawMessage `json:"value"`
	Agent       bool            `json:"agent,omitempty"`
	Caller      string          `json:"caller,omitempty"`
	Modifiers   []string        `json:"modifiers,omitempty"`
	Front       string          `json:"front,omitempty"`
	Route       string          `json:"route,omitempty"`
	Params      sdui.Params     `json:"params,omitempty"`
	RequestID   string          `json:"requestId,omitempty"`
	Device      string          `json:"device,omitempty"`
	Via         string          `json:"via,omitempty"`
	Viewer      string          `json:"viewer,omitempty"`
	Pairing     int64           `json:"pairing,omitempty"`
	Item        string          `json:"item,omitempty"`
	State       json.RawMessage `json:"state,omitempty"`
	Seen        string          `json:"seen,omitempty"`
	By          Subject         `json:"by,omitzero"`
	Through     string          `json:"through,omitempty"`
}

func (e UIEvent) Held(key string) bool {
	return slices.Contains(e.Modifiers, key)
}

type SlotView struct {
	WorkspaceID string          `json:"workspaceId"`
	Slot        string          `json:"slot"`
	Owner       string          `json:"owner"`
	Rev         int64           `json:"rev"`
	Tree        json.RawMessage `json:"tree"`
}

type UIUpdate struct {
	Subscription string   `json:"subscription"`
	View         SlotView `json:"view"`
}

type CommandRun struct {
	ID          string          `json:"id"`
	WorkspaceID string          `json:"workspaceId"`
	Args        json.RawMessage `json:"args"`
	Agent       bool            `json:"agent,omitempty"`
	Caller      string          `json:"caller,omitempty"`
	Via         string          `json:"via,omitempty"`
	Viewer      string          `json:"viewer,omitempty"`
	RequestID   string          `json:"requestId,omitempty"`
	By          Subject         `json:"by,omitzero"`
	Through     string          `json:"through,omitempty"`
}

type Plugin struct {
	Init      func(ctx context.Context, h *Host) error
	UIEvent   func(ctx context.Context, h *Host, ev UIEvent) (any, error)
	Command   func(ctx context.Context, h *Host, cmd CommandRun) (any, error)
	BusEvent  func(ctx context.Context, h *Host, sub string, ev Event)
	BusClosed func(ctx context.Context, h *Host, sub string, err error)
	FSChanged func(ctx context.Context, h *Host, ev contract.FSChange)
	UIUpdated func(ctx context.Context, h *Host, ev UIUpdate)
	UIFrame   func(ctx context.Context, h *Host, f UIFrame)
	Shutdown  func(ctx context.Context, h *Host)
}

type stdio struct {
	io.Reader
	io.Writer
}

func (stdio) Close() error {
	return os.Stdin.Close()
}

func Run(p Plugin) error {
	err := RunConn(context.Background(), stdio{Reader: os.Stdin, Writer: os.Stdout}, p)
	if err != nil {
		fmt.Fprintln(os.Stderr, "plugin:", err)
	}
	return err
}

func RuntimeDir() string {
	return os.Getenv("CLUBMATE_PLUGIN_RUNTIME_DIR")
}

func StateDir() string {
	return os.Getenv("CLUBMATE_PLUGIN_STATE_DIR")
}

func ResourcesDir() string {
	return os.Getenv("CLUBMATE_RESOURCES")
}

func ToolsDir() string {
	dir := ResourcesDir()
	if dir == "" {
		return ""
	}
	tools := filepath.Join(dir, "tools")
	if info, err := os.Stat(tools); err != nil || !info.IsDir() {
		return ""
	}
	return tools
}

func Flavor() string {
	return os.Getenv("CLUBMATE_FLAVOR")
}

func Main(p Plugin) {
	if Run(p) != nil {
		os.Exit(1)
	}
}

func RunConn(ctx context.Context, rwc io.ReadWriteCloser, p Plugin) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	rt := &runtime{plugin: p, stop: make(chan struct{}), initErr: make(chan error, 1), wake: make(chan struct{}, 1)}
	rt.screens.ctx, rt.screens.live, rt.screens.ready = ctx, newLive(), make(chan struct{})
	conn := jsonrpc2.NewConn(ctx, jsonrpc2.NewPlainObjectStream(rwc), rt)
	go rt.drain(ctx)
	var err error
	select {
	case <-conn.DisconnectNotify():
	case <-rt.stop:
	case err = <-rt.initErr:
	}
	cancel()
	_ = conn.Close()
	return err
}

type runtime struct {
	plugin     Plugin
	pluginID   atomic.Value
	stop       chan struct{}
	stopOnce   sync.Once
	initErr    chan error
	inited     atomic.Bool
	mu         sync.Mutex
	queue      []func()
	wake       chan struct{}
	screens    screens
	activities activityCache
}

type initializeParams struct {
	Protocol int    `json:"protocol"`
	PluginID string `json:"pluginId"`
}

type initializeResult struct {
	Protocol int `json:"protocol"`
}

type busEventParams struct {
	Subscription string `json:"subscription"`
	Event        Event  `json:"event"`
}

type busClosedParams struct {
	Subscription string `json:"subscription"`
	Error        string `json:"error"`
}

func (rt *runtime) Handle(ctx context.Context, conn *jsonrpc2.Conn, req *jsonrpc2.Request) {
	h := &Host{conn: conn, pluginID: rt.currentID, screens: &rt.screens, activityCache: &rt.activities}
	if req.Notif {
		rt.enqueue(func() { rt.notify(ctx, h, req) })
		return
	}
	if req.Method == sdui.MethodViewOpen {
		var p sdui.ViewOpen
		if decode(req, &p) == nil {
			rt.screens.live.join(p)
		}
	}
	go rt.serve(ctx, h, req)
}

func (rt *runtime) serve(ctx context.Context, h *Host, req *jsonrpc2.Request) {
	result, after, err := rt.dispatch(ctx, h, req)
	reply(ctx, h.conn, req, result, err)
	if after != nil {
		after()
	}
}

func (rt *runtime) enqueue(fn func()) {
	rt.mu.Lock()
	rt.queue = append(rt.queue, fn)
	rt.mu.Unlock()
	select {
	case rt.wake <- struct{}{}:
	default:
	}
}

func (rt *runtime) drain(ctx context.Context) {
	for {
		rt.mu.Lock()
		var fn func()
		if len(rt.queue) > 0 {
			fn = rt.queue[0]
			rt.queue[0] = nil
			rt.queue = rt.queue[1:]
		}
		rt.mu.Unlock()
		if fn != nil {
			fn()
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-rt.wake:
		}
	}
}

func (rt *runtime) notify(ctx context.Context, h *Host, req *jsonrpc2.Request) {
	switch req.Method {
	case "bus.event":
		rt.busEvent(ctx, h, req)
	case "bus.closed":
		rt.busClosed(ctx, h, req)
	case "fs.changed":
		rt.fsChanged(ctx, h, req)
	case "ui.updated":
		rt.uiUpdated(ctx, h, req)
	case "ui.frame":
		rt.uiFrame(ctx, h, req)
	case "ui.screen.opened":
		rt.screenOpened(ctx, h, req)
	case "ui.screen.closed":
		rt.screenClosed(ctx, req)
	case sdui.MethodViewClose:
		rt.leaveView(ctx, req)
	}
}

func (rt *runtime) dispatch(ctx context.Context, h *Host, req *jsonrpc2.Request) (any, func(), error) {
	switch req.Method {
	case "plugin.initialize":
		return rt.initialize(ctx, h, req)
	case "plugin.ping":
		return "pong", nil, nil
	case "plugin.shutdown":
		if rt.plugin.Shutdown != nil {
			rt.plugin.Shutdown(ctx, h)
		}
		return struct{}{}, func() { rt.stopOnce.Do(func() { close(rt.stop) }) }, nil
	case "ui.event":
		var ev UIEvent
		if err := decode(req, &ev); err != nil {
			return nil, nil, err
		}
		ev.By = fromWire(ev.By)
		ctx = WithSubject(WithViewer(ctx, ev.Viewer), ev.By)
		if ev.Route != "" {
			result, err := rt.act(ctx, h, ev)
			return result, nil, err
		}
		if rt.plugin.UIEvent == nil {
			return nil, nil, methodNotFound(req.Method)
		}
		result, err := rt.plugin.UIEvent(ctx, h, ev)
		return result, nil, err
	case pprofdump.Method:
		var p pprofdump.Params
		if err := decode(req, &p); err != nil {
			return nil, nil, err
		}
		result, err := pprofdump.Write(ctx, p)
		return result, nil, err
	case "command.run":
		if rt.plugin.Command == nil {
			return nil, nil, methodNotFound(req.Method)
		}
		var cmd CommandRun
		if err := decode(req, &cmd); err != nil {
			return nil, nil, err
		}
		cmd.By = fromWire(cmd.By)
		result, err := rt.plugin.Command(WithSubject(WithViewer(ctx, cmd.Viewer), cmd.By), h, cmd)
		return result, nil, err
	}
	result, err := rt.liveRequest(ctx, h, req)
	return result, nil, err
}

func (rt *runtime) initialize(ctx context.Context, h *Host, req *jsonrpc2.Request) (any, func(), error) {
	var p initializeParams
	if err := decode(req, &p); err != nil {
		return nil, nil, err
	}
	if !rt.inited.CompareAndSwap(false, true) {
		return nil, nil, &jsonrpc2.Error{Code: codeInvalidParams, Message: "already initialized"}
	}
	if p.Protocol != ProtocolVersion {
		rt.inited.Store(false)
		return nil, nil, &jsonrpc2.Error{Code: codeInvalidParams, Message: fmt.Sprintf("unsupported protocol %d, want %d", p.Protocol, ProtocolVersion)}
	}
	rt.pluginID.Store(p.PluginID)
	return initializeResult{Protocol: ProtocolVersion}, func() { rt.runInit(ctx, h) }, nil
}

func (rt *runtime) runInit(ctx context.Context, h *Host) {
	defer close(rt.screens.ready)
	if rt.plugin.Init == nil {
		return
	}
	if err := rt.plugin.Init(ctx, h); err != nil {
		rt.initErr <- fmt.Errorf("init: %w", err)
	}
}

func (rt *runtime) busEvent(ctx context.Context, h *Host, req *jsonrpc2.Request) {
	if rt.plugin.BusEvent == nil {
		return
	}
	var p busEventParams
	if err := decode(req, &p); err != nil {
		fmt.Fprintln(os.Stderr, "plugin: bad bus.event:", err)
		return
	}
	rt.plugin.BusEvent(ctx, h, p.Subscription, p.Event)
}

func (rt *runtime) busClosed(ctx context.Context, h *Host, req *jsonrpc2.Request) {
	var p busClosedParams
	if err := decode(req, &p); err != nil {
		fmt.Fprintln(os.Stderr, "plugin: bad bus.closed:", err)
		return
	}
	cause := errors.New(p.Error)
	if rt.plugin.BusClosed == nil {
		fmt.Fprintf(os.Stderr, "plugin: bus subscription %s closed: %v\n", p.Subscription, cause)
		return
	}
	rt.plugin.BusClosed(ctx, h, p.Subscription, cause)
}

func (rt *runtime) fsChanged(ctx context.Context, h *Host, req *jsonrpc2.Request) {
	if rt.plugin.FSChanged == nil {
		return
	}
	var ev contract.FSChange
	if err := decode(req, &ev); err != nil {
		fmt.Fprintln(os.Stderr, "plugin: bad fs.changed:", err)
		return
	}
	rt.plugin.FSChanged(ctx, h, ev)
}

func (rt *runtime) uiUpdated(ctx context.Context, h *Host, req *jsonrpc2.Request) {
	if rt.plugin.UIUpdated == nil {
		return
	}
	var ev UIUpdate
	if err := decode(req, &ev); err != nil {
		fmt.Fprintln(os.Stderr, "plugin: bad ui.updated:", err)
		return
	}
	rt.plugin.UIUpdated(ctx, h, ev)
}

func (rt *runtime) currentID() string {
	id, _ := rt.pluginID.Load().(string)
	return id
}

func reply(ctx context.Context, conn *jsonrpc2.Conn, req *jsonrpc2.Request, result any, err error) {
	if err == nil {
		_ = conn.Reply(ctx, req.ID, result)
		return
	}
	var rpcErr *jsonrpc2.Error
	var reasoned *reasonError
	switch {
	case errors.As(err, &reasoned):
		rpcErr = &jsonrpc2.Error{Code: jsonrpc2.CodeInternalError, Message: err.Error()}
		rpcErr.SetError(contract.ErrorReason{Reason: reasoned.reason, Current: reasoned.current})
	case !errors.As(err, &rpcErr):
		rpcErr = &jsonrpc2.Error{Code: jsonrpc2.CodeInternalError, Message: err.Error()}
	case err != error(rpcErr):
		rpcErr = &jsonrpc2.Error{Code: rpcErr.Code, Message: strings.Replace(err.Error(), rpcErr.Error(), rpcErr.Message, 1), Data: rpcErr.Data}
	}
	_ = conn.ReplyWithError(ctx, req.ID, rpcErr)
}

func decode(req *jsonrpc2.Request, v any) error {
	if req.Params == nil {
		return nil
	}
	if err := json.Unmarshal(*req.Params, v); err != nil {
		return &jsonrpc2.Error{Code: codeInvalidParams, Message: err.Error()}
	}
	return nil
}

func methodNotFound(method string) error {
	return &jsonrpc2.Error{Code: codeMethodNotFound, Message: "method not found: " + method}
}
