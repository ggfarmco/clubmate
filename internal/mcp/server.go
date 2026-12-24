package mcp

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/internal/rpc"
	"clubmate/internal/schema"
)

const (
	ProtocolVersion = "2025-06-18"

	codeParse          = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternal       = -32603

	workspaceArg = "workspace"

	methodCancelled = "notifications/cancelled"

	pluginChangedTopic = "plugin.changed"
	notifyBusEvent     = "bus.event"
	notifyBusClosed    = "bus.closed"
	relistDelay        = 250 * time.Millisecond
	relistJitter       = 250 * time.Millisecond
	redialDelay        = 5 * time.Second

	baseInstructions = "Tools drive the Clubmate app: workspaces, sessions (terminals), the editor and plugin actions. Destructive tools wait for the user's approval in the app."

	limitedInstructions = "Tools of the Clubmate app. This session has only the tools that are listed here."
)

//go:embed clubmate.md
var guide string

//go:embed clubmate_repos.md
var reposGuide string

var (
	ErrNoCore = errors.New("Clubmate isn't running")

	supportedVersions = []string{ProtocolVersion, "2025-03-26", "2024-11-05"}
	toolName          = strings.NewReplacer(".", "_", "-", "_")
	validName         = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
)

type Core interface {
	Call(ctx context.Context, method string, params, result any) error
	Close() error
}

type events interface {
	Notifications() <-chan rpc.Notification
	Done() <-chan struct{}
	Dropped() int64
}

type Server struct {
	Dial      func(ctx context.Context) (Core, error)
	Version   string
	Workspace string
	Log       io.Writer
	Poll      time.Duration
	Caller    string
	Terminal  string
	NvimGuide string
	Tools     []string
	Limited   bool

	writeMu sync.Mutex
	out     io.Writer

	listMu sync.Mutex
	served []byte

	inflightMu sync.Mutex
	inflight   map[string]*inflightCall

	unsubscribed bool

	homeMu  sync.Mutex
	homeSet bool
	home    bool
}

type listedWorkspace struct {
	ID   string `json:"id"`
	Home bool   `json:"home"`
}

type inflightCall struct {
	cancel context.CancelFunc
}

type cancelledParams struct {
	RequestID json.RawMessage `json:"requestId"`
}

type request struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *protocolError  `json:"error,omitempty"`
}

type notification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
}

type protocolError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type tool struct {
	Name        string         `json:"name"`
	Title       string         `json:"title,omitempty"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations annotations    `json:"annotations"`
	target      string
	alias       bool
}

type annotations struct {
	Title           string `json:"title,omitempty"`
	ReadOnlyHint    bool   `json:"readOnlyHint"`
	DestructiveHint bool   `json:"destructiveHint"`
}

type callParams struct {
	Name      string                     `json:"name"`
	Arguments map[string]json.RawMessage `json:"arguments"`
}

type content struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type callResult struct {
	Content []content `json:"content"`
	IsError bool      `json:"isError"`
}

type initializeParams struct {
	ProtocolVersion string `json:"protocolVersion"`
}

func (e *protocolError) Error() string {
	return e.Message
}

func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	s.out = out
	watchCtx, stopWatch := context.WithCancel(ctx)
	var watcher sync.WaitGroup
	if s.Poll > 0 {
		watcher.Go(func() { s.watch(watchCtx) })
	}
	defer watcher.Wait()
	defer stopWatch()
	reqCtx, cancelAll := context.WithCancel(ctx)
	var handlers sync.WaitGroup
	defer handlers.Wait()
	defer cancelAll()
	r := bufio.NewReader(in)
	for {
		line, err := r.ReadBytes('\n')
		if line = bytes.TrimSpace(line); len(line) > 0 {
			s.accept(reqCtx, &handlers, line)
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (s *Server) accept(ctx context.Context, handlers *sync.WaitGroup, line []byte) {
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		s.reply(json.RawMessage("null"), nil, &protocolError{Code: codeParse, Message: "parse error"})
		return
	}
	if req.Method == methodCancelled {
		var p cancelledParams
		if json.Unmarshal(req.Params, &p) == nil {
			s.cancelRequest(p.RequestID)
		}
		return
	}
	if len(req.ID) == 0 || string(req.ID) == "null" {
		return
	}
	key := requestKey(req.ID)
	ctx, cancel := context.WithCancel(ctx)
	c := s.track(key, cancel)
	handlers.Go(func() {
		defer s.untrack(key, c)
		defer cancel()
		s.handle(ctx, req)
	})
}

func (s *Server) track(key string, cancel context.CancelFunc) *inflightCall {
	c := &inflightCall{cancel: cancel}
	s.inflightMu.Lock()
	defer s.inflightMu.Unlock()
	if s.inflight == nil {
		s.inflight = map[string]*inflightCall{}
	}
	s.inflight[key] = c
	return c
}

func (s *Server) untrack(key string, c *inflightCall) {
	s.inflightMu.Lock()
	defer s.inflightMu.Unlock()
	if s.inflight[key] == c {
		delete(s.inflight, key)
	}
}

func (s *Server) cancelRequest(id json.RawMessage) {
	s.inflightMu.Lock()
	c := s.inflight[requestKey(id)]
	s.inflightMu.Unlock()
	if c != nil {
		c.cancel()
	}
}

func requestKey(id json.RawMessage) string {
	var buf bytes.Buffer
	if json.Compact(&buf, id) != nil {
		return string(id)
	}
	return buf.String()
}

func (s *Server) handle(ctx context.Context, req request) {
	if req.Method == "" && (req.Result != nil || req.Error != nil) {
		return
	}
	if req.Method == "" {
		s.reply(req.ID, nil, &protocolError{Code: codeInvalidRequest, Message: "missing method"})
		return
	}
	result, err := s.dispatch(ctx, req)
	if ctx.Err() != nil {
		return
	}
	var perr *protocolError
	if errors.As(err, &perr) {
		s.reply(req.ID, nil, perr)
		return
	}
	if err != nil {
		s.reply(req.ID, nil, &protocolError{Code: codeInternal, Message: err.Error()})
		return
	}
	s.reply(req.ID, result, nil)
}

func (s *Server) instructions() string {
	if s.Limited {
		return limitedInstructions
	}
	text := baseInstructions
	if _, err := os.Stat(s.NvimGuide); s.NvimGuide != "" && err == nil {
		text += " To customise Clubmate's Neovim, read " + s.NvimGuide + " first."
	}
	return text + "\n\n" + guide + "\n" + reposGuide
}

func (s *Server) dispatch(ctx context.Context, req request) (any, error) {
	switch req.Method {
	case "initialize":
		var p initializeParams
		_ = json.Unmarshal(req.Params, &p)
		version := ProtocolVersion
		if slices.Contains(supportedVersions, p.ProtocolVersion) {
			version = p.ProtocolVersion
		}
		return map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": true}},
			"serverInfo":      map[string]any{"name": "clubmate", "version": s.Version},
			"instructions":    s.instructions(),
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		tools, err := s.tools(ctx)
		if err != nil {
			return nil, err
		}
		s.remember(tools)
		return map[string]any{"tools": tools}, nil
	case "tools/call":
		var p callParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &protocolError{Code: codeInvalidParams, Message: fmt.Sprintf("decode params: %v", err)}
		}
		return s.call(ctx, p)
	}
	return nil, &protocolError{Code: codeMethodNotFound, Message: "method not found: " + req.Method}
}

func (s *Server) call(ctx context.Context, p callParams) (any, error) {
	core, err := s.Dial(ctx)
	if err != nil {
		return failure(err), nil
	}
	defer core.Close()
	tools, err := list(ctx, core, s.logf)
	if err != nil {
		return failure(err), nil
	}
	tools = s.offered(tools)
	i := slices.IndexFunc(tools, func(t tool) bool { return t.Name == p.Name })
	if i < 0 {
		return nil, &protocolError{Code: codeInvalidParams, Message: "unknown tool: " + p.Name}
	}
	workspace := ""
	if raw, ok := p.Arguments[workspaceArg]; ok {
		if err := json.Unmarshal(raw, &workspace); err != nil {
			return failure(fmt.Errorf("%s must be a string", workspaceArg)), nil
		}
		delete(p.Arguments, workspaceArg)
	}
	if s.Workspace != "" && workspace != "" && workspace != s.Workspace {
		if err := s.reach(ctx, core, tools[i], workspace); err != nil {
			return failure(err), nil
		}
	}
	if workspace == "" {
		workspace = s.Workspace
	}
	if workspace == "" {
		workspace = mostRecent(ctx, core)
	}
	args := p.Arguments
	if args == nil {
		args = map[string]json.RawMessage{}
	}
	var out json.RawMessage
	params := map[string]any{"id": tools[i].target, "workspaceId": workspace, "args": args, "agent": true}
	if s.Caller != "" {
		params["caller"] = s.Caller
	}
	if s.Terminal != "" {
		params["terminal"] = s.Terminal
	}
	if err := core.Call(ctx, "command.run", params, &out); err != nil {
		if workspace == "" {
			err = fmt.Errorf("%w (no workspace: pass %q or open one in Clubmate)", err, workspaceArg)
		}
		return failure(err), nil
	}
	if len(out) == 0 {
		out = json.RawMessage("null")
	}
	return callResult{Content: []content{{Type: "text", Text: string(out)}}}, nil
}

func (s *Server) reach(ctx context.Context, core Core, t tool, workspace string) error {
	home, err := s.inHome(ctx, core)
	switch {
	case err != nil:
		return err
	case home && t.Annotations.ReadOnlyHint:
		return nil
	case home:
		return fmt.Errorf("workspace %s is not this session's workspace (%s); from Home only read tools reach other workspaces", workspace, s.Workspace)
	}
	return fmt.Errorf("workspace %s is not this session's workspace (%s); agents act only in their own workspace", workspace, s.Workspace)
}

func (s *Server) inHome(ctx context.Context, core Core) (bool, error) {
	s.homeMu.Lock()
	defer s.homeMu.Unlock()
	if s.homeSet {
		return s.home, nil
	}
	var workspaces []listedWorkspace
	if err := core.Call(ctx, "workspace.list", struct{}{}, &workspaces); err != nil {
		return false, err
	}
	s.homeSet = true
	s.home = slices.ContainsFunc(workspaces, func(w listedWorkspace) bool { return w.Home && w.ID == s.Workspace })
	return s.home, nil
}

func (s *Server) tools(ctx context.Context) ([]tool, error) {
	core, err := s.Dial(ctx)
	if errors.Is(err, ErrNoCore) {
		return listed(s.offered(build(rpc.PrimitiveCommands(), nil, s.logf))), nil
	}
	if err != nil {
		return nil, err
	}
	defer core.Close()
	tools, err := list(ctx, core, s.logf)
	return listed(s.offered(tools)), err
}

func (s *Server) offered(tools []tool) []tool {
	if !s.Limited {
		return tools
	}
	return slices.DeleteFunc(tools, func(t tool) bool { return !slices.Contains(s.Tools, t.Name) })
}

func listed(tools []tool) []tool {
	return slices.DeleteFunc(tools, func(t tool) bool { return t.alias })
}

func (s *Server) remember(tools []tool) {
	sig, _ := json.Marshal(tools)
	s.listMu.Lock()
	defer s.listMu.Unlock()
	s.served = sig
}

func (s *Server) watch(ctx context.Context) {
	tick := time.NewTicker(s.Poll)
	defer tick.Stop()
	for {
		if !s.follow(ctx, tick.C) && ctx.Err() == nil {
			s.check(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(redialDelay):
		}
	}
}

func (s *Server) follow(ctx context.Context, tick <-chan time.Time) bool {
	core, err := s.Dial(ctx)
	if err != nil {
		return false
	}
	defer core.Close()
	var (
		notes   <-chan rpc.Notification
		done    <-chan struct{}
		dropped func() int64
	)
	if ev, ok := core.(events); ok {
		if err := subscribe(ctx, core); err != nil {
			if !s.unsubscribed && ctx.Err() == nil {
				s.logf("follow %s: %v; checking the tools every %s", pluginChangedTopic, err, redialDelay)
			}
			s.unsubscribed = true
			return false
		}
		s.unsubscribed = false
		notes, done, dropped = ev.Notifications(), ev.Done(), ev.Dropped
	}
	s.check(ctx)
	var relist <-chan time.Time
	var lost int64
	for {
		select {
		case <-ctx.Done():
			return true
		case <-done:
			return true
		case n := <-notes:
			switch {
			case n.Method == notifyBusClosed:
				return true
			case n.Method == notifyBusEvent && relist == nil:
				relist = relistAfter()
			}
		case <-relist:
			relist = nil
			s.check(ctx)
		case <-tick:
			s.check(ctx)
		}
		if dropped != nil && dropped() != lost {
			lost = dropped()
			if relist == nil {
				relist = relistAfter()
			}
		}
	}
}

func relistAfter() <-chan time.Time {
	return time.After(relistDelay + rand.N(relistJitter))
}

func subscribe(ctx context.Context, core Core) error {
	var head struct {
		Seq int64 `json:"seq"`
	}
	if err := core.Call(ctx, "bus.head", struct{}{}, &head); err != nil {
		return err
	}
	return core.Call(ctx, "bus.subscribe", map[string]any{"pattern": pluginChangedTopic, "after": head.Seq}, nil)
}

func (s *Server) check(ctx context.Context) {
	s.listMu.Lock()
	served := s.served
	s.listMu.Unlock()
	if served == nil {
		return
	}
	tools, err := s.tools(ctx)
	if err != nil {
		return
	}
	if sig, _ := json.Marshal(tools); !bytes.Equal(sig, served) {
		s.remember(tools)
		s.write(notification{JSONRPC: "2.0", Method: "notifications/tools/list_changed"})
	}
}

func list(ctx context.Context, core Core, logf func(string, ...any)) ([]tool, error) {
	var cmds []rpc.Command
	if err := core.Call(ctx, "command.list", struct{}{}, &cmds); err != nil {
		return nil, err
	}
	var caps struct {
		Capabilities map[string]string `json:"capabilities"`
	}
	if err := core.Call(ctx, "command.capabilities", struct{}{}, &caps); err != nil {
		return nil, err
	}
	return build(cmds, caps.Capabilities, logf), nil
}

func build(cmds []rpc.Command, caps map[string]string, logf func(string, ...any)) []tool {
	byID := map[string]rpc.Command{}
	for _, c := range cmds {
		byID[c.ID] = c
	}
	covered := map[string]bool{}
	for _, id := range caps {
		covered[id] = true
	}
	var out []tool
	seen := map[string]string{}
	add := func(target string, c rpc.Command) {
		t := newTool(target, c)
		if !validName.MatchString(t.Name) {
			logf("tool %s skipped: invalid MCP tool name %q", target, t.Name)
			return
		}
		if c.Args != nil {
			if _, ok := c.Args.Properties[workspaceArg]; ok {
				logf("tool %s skipped: it declares an arg named %q, which MCP calls reserve", target, workspaceArg)
				return
			}
		}
		if first, ok := seen[t.Name]; ok {
			logf("tool %s: %s and %s map to the same name; using %s", t.Name, first, target, first)
			return
		}
		seen[t.Name] = target
		out = append(out, t)
	}
	for _, c := range cmds {
		if c.Agent && !covered[c.ID] {
			add(c.ID, c)
		}
	}
	names := make([]string, 0, len(caps))
	for name := range caps {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if c, ok := byID[caps[name]]; ok && c.Agent {
			add(name, c)
		}
	}
	for _, c := range cmds {
		if !c.Agent {
			continue
		}
		for _, alias := range c.Aliases {
			name := toolName.Replace(alias)
			if _, ok := seen[name]; ok || !validName.MatchString(name) {
				continue
			}
			seen[name] = alias
			t := newTool(c.ID, c)
			t.Name, t.alias = name, true
			out = append(out, t)
		}
	}
	return out
}

func newTool(target string, c rpc.Command) tool {
	description := c.Title
	if c.Description != "" {
		description += ". " + c.Description
	}
	return tool{
		Name:        toolName.Replace(target),
		Title:       c.Title,
		Description: description,
		InputSchema: inputSchema(c.Args),
		Annotations: annotations{Title: c.Title, ReadOnlyHint: c.ReadOnly, DestructiveHint: c.Destructive},
		target:      target,
	}
}

func inputSchema(args *schema.Object) map[string]any {
	props := map[string]any{}
	var required []string
	if args != nil {
		for name, p := range args.Properties {
			if !p.AgentHidden {
				props[name] = p
			}
		}
		required = args.Required
	}
	props[workspaceArg] = schema.Prop{Type: "string", Description: "Workspace id; default $CLUBMATE_WORKSPACE_ID. Agents act only in their own; from Home, read-only tools take another (workspace_list)."}
	out := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func mostRecent(ctx context.Context, core Core) string {
	var workspaces []struct {
		ID string `json:"id"`
	}
	if err := core.Call(ctx, "workspace.list", struct{}{}, &workspaces); err != nil || len(workspaces) == 0 {
		return ""
	}
	return workspaces[0].ID
}

func failure(err error) callResult {
	return callResult{Content: []content{{Type: "text", Text: err.Error()}}, IsError: true}
}

func (s *Server) reply(id json.RawMessage, result any, perr *protocolError) {
	if perr == nil && result == nil {
		result = map[string]any{}
	}
	s.write(response{JSONRPC: "2.0", ID: id, Result: result, Error: perr})
}

func (s *Server) write(v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		s.logf("encode message: %v", err)
		return
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, err := s.out.Write(append(raw, '\n')); err != nil {
		s.logf("write message: %v", err)
	}
}

func (s *Server) logf(format string, args ...any) {
	if s.Log != nil {
		fmt.Fprintf(s.Log, "clubmate mcp: "+format+"\n", args...)
	}
}
