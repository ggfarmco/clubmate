// Package acpconn is the harness.Conn of an agent that speaks the Agent Client Protocol.
package acpconn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/harness"
)

const (
	clientName        = "clubmate"
	clientVersion     = "0.1.0"
	codeInvalidParams = -32602
)

// Start is what an adapter puts in agent.SessionParams.Start for a session of this protocol.
type Start struct {
	// Meta is the _meta of the request that opens the session.
	Meta         any
	SystemPrompt *acp.SystemPrompt
}

type conn struct {
	rpc    *acp.Conn
	events harness.Events
	caps   acp.SessionCapabilities
}

var (
	_ harness.SignIner = (*conn)(nil)
)

// New is a harness.Connect.
func New(s harness.Stream, ev harness.Events) harness.Conn {
	c := &conn{events: ev}
	c.rpc = acp.NewConn(s.Out, s.In, handler{ev}, s.BadLine)
	c.rpc.Start()
	return c
}

func (c *conn) Done() <-chan struct{} { return c.rpc.Done() }

func (c *conn) Init(ctx context.Context) (harness.Info, error) {
	can := &harness.Capability{}
	req := acp.InitializeRequest{
		ProtocolVersion: acp.ProtocolVersion,
		ClientCapabilities: acp.ClientCapabilities{
			Session:     acp.ClientSessionCapabilities{Notices: can, Compaction: can, ConfigOptions: &acp.ConfigOptionsCapabilities{Boolean: can}, Cursors: can},
			Auth:        &acp.AuthCapabilities{Terminal: true},
			Subagents:   can,
			Elicitation: &acp.ElicitationCapabilities{Form: can, URL: can},
		},
		ClientInfo: &acp.Implementation{Name: clientName, Version: clientVersion},
	}
	var res acp.InitializeResponse
	if err := c.rpc.Call(ctx, acp.MethodInitialize, req, &res); err != nil {
		return harness.Info{}, fmt.Errorf("initialize: %w", err)
	}
	if res.ProtocolVersion != acp.ProtocolVersion {
		return harness.Info{}, fmt.Errorf("initialize: unsupported ACP protocol version %d", res.ProtocolVersion)
	}
	c.caps = res.AgentCapabilities.SessionCapabilities
	info := harness.Info{Caps: harness.Caps{
		Resume:    c.caps.Resume != nil,
		Fork:      c.caps.Fork != nil,
		Steer:     res.Meta != nil && res.Meta.Steering.Supported,
		ExtraDirs: c.caps.AdditionalDirectories != nil,
		Prompt:    harness.PromptCaps(res.AgentCapabilities.PromptCapabilities),
	}}
	for _, raw := range res.AuthMethods {
		var m harness.AuthMethod
		if json.Unmarshal(raw, &m) == nil && m.ID != "" {
			info.Auth = append(info.Auth, m)
		}
	}
	return info, nil
}

func (c *conn) Open(ctx context.Context, in harness.OpenInput) (harness.Opened, error) {
	start, _ := in.Start.(Start)
	method, params := acp.MethodSessionNew, any(acp.NewSessionRequest{Cwd: in.Cwd, AdditionalDirectories: in.Dirs, McpServers: in.MCP, Meta: start.Meta, SystemPrompt: start.SystemPrompt})
	switch {
	case in.Resume != "":
		method, params = acp.MethodSessionResume, acp.ResumeSessionRequest{SessionID: in.Resume, Cwd: in.Cwd, AdditionalDirectories: in.Dirs, McpServers: in.MCP, Meta: start.Meta, SystemPrompt: start.SystemPrompt}
	case in.Fork != "":
		method, params = acp.MethodSessionFork, acp.ForkSessionRequest{SessionID: in.Fork, Cwd: in.Cwd, AdditionalDirectories: in.Dirs, McpServers: in.MCP, Meta: start.Meta, SystemPrompt: start.SystemPrompt, CursorID: in.Cursor}
	}
	var raw json.RawMessage
	if err := c.rpc.Call(ctx, method, params, &raw); err != nil {
		return harness.Opened{}, sessionFault(method, err)
	}
	opened := harness.Opened{}
	err := json.Unmarshal(raw, &opened)
	opened.Record = raw
	if in.Resume != "" {
		// The thread is open, also when the answer says nothing that Clubmate can read.
		opened.SessionID = in.Resume
		return opened, nil
	}
	if err != nil || opened.SessionID == "" {
		return harness.Opened{}, fmt.Errorf("%s: bad response %s", method, raw)
	}
	return opened, nil
}

func (c *conn) Prompt(ctx context.Context, thread string, p harness.Prompt) (harness.Ended, error) {
	if p.Answered != nil {
		ctx = acp.WithAnswered(ctx, p.Answered)
	}
	var res acp.PromptResponse
	err := c.rpc.Call(ctx, acp.MethodSessionPrompt, acp.PromptRequest{SessionID: thread, Prompt: p.Blocks}, &res)
	ended := harness.Ended{End: turnEnd(ctx, err), StopReason: res.StopReason}
	if u := res.Usage; u != nil {
		ended.Usage = &harness.TurnUsage{Input: u.InputTokens, Output: u.OutputTokens, CacheRead: u.CachedReadTokens, CacheWrite: u.CachedWriteTokens}
	}
	return ended, err
}

// sessionFault keeps the words of the agent and says apart if the history is gone.
func sessionFault(method string, err error) error {
	var fault *harness.Error
	if errors.As(err, &fault) && fault.Code == harness.CodeNoSession {
		return fmt.Errorf("%s: %w: %w", method, harness.ErrNoSession, err)
	}
	return fmt.Errorf("%s: %w", method, err)
}

func turnEnd(ctx context.Context, err error) harness.TurnEnd {
	switch {
	case errors.Is(err, acp.ErrNotSent):
		return harness.TurnNotSent
	case errors.Is(err, acp.ErrClosed):
		return harness.TurnInterrupted
	case err != nil && ctx.Err() != nil:
		return harness.TurnUnknown
	}
	return harness.TurnEnded
}

func (c *conn) Steer(ctx context.Context, thread string, p harness.Prompt) (harness.SteerEnd, error) {
	var res acp.SteerResponse
	err := c.rpc.Call(ctx, acp.MethodSessionSteering, acp.NewSteerRequest(thread, p.Blocks), &res)
	return steerEnd(res.Outcome, err), err
}

// steerEnd calls a prompt refused only on the word of the agent.
func steerEnd(outcome string, err error) harness.SteerEnd {
	var refused *harness.Error
	switch {
	case err == nil && outcome == acp.SteerInjected:
		return harness.SteerSent
	case err == nil, errors.As(err, &refused):
		return harness.SteerRefused
	}
	return harness.SteerUnknown
}

func (c *conn) Cancel(_ context.Context, thread string) error {
	return c.rpc.Notify(acp.MethodSessionCancel, acp.SessionRequest{SessionID: thread})
}

func (c *conn) Set(ctx context.Context, thread string, o harness.Option) ([]harness.ConfigOption, error) {
	if o.Config == nil {
		if err := c.rpc.Call(ctx, acp.MethodSessionSetMode, acp.SetSessionModeRequest{SessionID: thread, ModeID: o.Value}, nil); err != nil {
			return nil, fmt.Errorf("%s: %w", acp.MethodSessionSetMode, err)
		}
		return nil, nil
	}
	req := acp.SetSessionConfigOptionRequest{SessionID: thread, ConfigID: o.Config.ID, Value: o.Config.Encode(o.Value)}
	if o.Config.Type == harness.ConfigBoolean {
		req.Type = harness.ConfigBoolean
	}
	var res acp.SetSessionConfigOptionResponse
	if err := c.rpc.Call(ctx, acp.MethodSessionSetConfig, req, &res); err != nil {
		return nil, fmt.Errorf("%s: %w", acp.MethodSessionSetConfig, err)
	}
	return res.ConfigOptions, nil
}

func (c *conn) Close(ctx context.Context, thread string, forget bool) error {
	var errs []error
	req := acp.SessionRequest{SessionID: thread}
	if c.caps.Close != nil {
		errs = append(errs, c.rpc.Call(ctx, acp.MethodSessionClose, req, nil))
	}
	if forget && c.caps.Delete != nil {
		err := c.rpc.Call(ctx, acp.MethodSessionDelete, req, nil)
		if err != nil {
			err = sessionFault(acp.MethodSessionDelete, err)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (c *conn) SignIn(ctx context.Context, method string, _ func(harness.SignInStep) error) error {
	return c.rpc.Call(acp.WithCancelRequest(ctx), acp.MethodAuthenticate, acp.AuthenticateRequest{MethodID: method}, nil)
}

// handler turns what the agent sends into harness.Events.
type handler struct{ events harness.Events }

func (h handler) Notify(method string, params json.RawMessage) {
	switch method {
	case acp.MethodCancelRequest:
		var n acp.CancelRequestNotification
		if json.Unmarshal(params, &n) == nil {
			h.events.Withdrawn(acp.RequestKey(n.RequestID))
		}
	case acp.MethodElicitationComplete:
		var n acp.CompleteElicitationNotification
		if json.Unmarshal(params, &n) == nil {
			h.events.Answered(n.ElicitationID)
		}
	case acp.MethodSessionUpdate:
		var n harness.UpdateRecord
		if json.Unmarshal(params, &n) == nil {
			h.events.Update(n.SessionID, harness.Update{Body: n.Update, Record: params})
		}
	}
}

func (h handler) Request(ctx context.Context, id, method string, params json.RawMessage) (any, error) {
	switch method {
	case acp.MethodElicitationCreate:
		q := harness.Question{ID: id, Record: params}
		if json.Unmarshal(params, &q) != nil || q.SessionID == "" {
			return harness.Answer{Action: harness.AnswerCancel}, nil
		}
		return h.events.Ask(ctx, q.SessionID, q), nil
	case acp.MethodRequestPermission:
		r := harness.PermissionRequest{ID: id, Record: params}
		if err := json.Unmarshal(params, &r); err != nil {
			return nil, &harness.Error{Code: codeInvalidParams, Message: err.Error()}
		}
		return acp.RequestPermissionResponse{Outcome: h.events.Permission(ctx, r.SessionID, r)}, nil
	}
	return nil, acp.MethodNotFound(method)
}
