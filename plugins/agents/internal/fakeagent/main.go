package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"clubmate/pkg/contract"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/agent/claude"
	"clubmate/plugins/agents/harness"
)

type script struct {
	AuthFile              string                     `json:"authFile"`
	Resume                bool                       `json:"resume"`
	Fork                  bool                       `json:"fork"`
	Linger                bool                       `json:"linger"`
	Embedded              bool                       `json:"embedded"`
	Image                 bool                       `json:"image"`
	CloseSleep            int                        `json:"closeSleep"`
	NewSleep              int                        `json:"newSleep"`
	AdditionalDirectories bool                       `json:"additionalDirectories"`
	Steering              bool                       `json:"steering"`
	Steer                 []step                     `json:"steer"`
	Idle                  bool                       `json:"idle"`
	FailSetMode           bool                       `json:"failSetMode"`
	StopOnReject          bool                       `json:"stopOnReject"`
	Modes                 *harness.ModeState         `json:"modes"`
	Configs               []harness.ConfigOption     `json:"configs"`
	Commands              []harness.AvailableCommand `json:"commands"`
	Prompt                []step                     `json:"prompt"`
	After                 []step                     `json:"after"`
	AfterFail             bool                       `json:"afterFail"`
	Profile               string                     `json:"profile"`
	AuthWait              string                     `json:"authWait"`
	Rollouts              string                     `json:"rollouts"`
	HoldStderr            int                        `json:"holdStderr"`
	ResumeDelay           int                        `json:"resumeDelay"`
	ResumeWait            string                     `json:"resumeWait"`
}

type step struct {
	Update     json.RawMessage `json:"update"`
	Burst      int             `json:"burst"`
	Permission json.RawMessage `json:"permission"`
	Async      bool            `json:"async"`
	Withdraw   string          `json:"withdraw"`
	Stderr     string          `json:"stderr"`
	Child      bool            `json:"child"`
	Shell      string          `json:"shell"`
	Run        string          `json:"run"`
	Wait       string          `json:"wait"`
	Await      string          `json:"await"`
	Hangup     bool            `json:"hangup"`
	Exit       *int            `json:"exit"`
	Sleep      int             `json:"sleep"`
	Echo       bool            `json:"echo"`
	Match      string          `json:"match"`
	Prefix     bool            `json:"prefix"`
	Fail       string          `json:"fail"`
	Code       int             `json:"code"`
	ErrorKind  string          `json:"errorKind"`
	Data       json.RawMessage `json:"data"`
	Session    string          `json:"session"`
	Batch      []string        `json:"batch"`

	Elicitation json.RawMessage `json:"elicitation"`
	Complete    string          `json:"complete"`
}

const (
	loginArg     = "--fake-login"
	profileCodex = "codex"
	chatGPT      = "chat-gpt"
)

func login(path string) int {
	if err := os.WriteFile(path, []byte("ok"), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "fakeagent:", err)
		return 1
	}
	return 0
}

type record struct {
	PID    int             `json:"pid"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type agent struct {
	script    script
	conn      *acp.Conn
	logMu     sync.Mutex
	log       *os.File
	sessions  atomic.Int64
	cancelled sync.Map
	turns     atomic.Int64
	placesMu  sync.Mutex
	places    map[string]place
	withdrawn sync.Map
}

type place struct {
	cwd     string
	env     map[string]string
	plugins []string
}

func main() {
	a := &agent{}
	if path := os.Getenv("FAKEAGENT_SCRIPT"); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, "fakeagent:", err)
			os.Exit(2)
		}
		if err := json.Unmarshal(raw, &a.script); err != nil {
			fmt.Fprintln(os.Stderr, "fakeagent:", err)
			os.Exit(2)
		}
	}
	if slices.Contains(os.Args[1:], probeArg) {
		a.script = script{}
		if err := json.Unmarshal([]byte(probeScript), &a.script); err != nil {
			fmt.Fprintln(os.Stderr, "fakeagent:", err)
			os.Exit(2)
		}
	}
	if path := os.Getenv("FAKEAGENT_LOG"); path != "" {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			fmt.Fprintln(os.Stderr, "fakeagent:", err)
			os.Exit(2)
		}
		a.log = f
	}
	if slices.Contains(os.Args[1:], loginArg) {
		os.Exit(login(a.script.AuthFile))
	}
	a.record("start", map[string]string{"workspace": contract.WorkspaceFromEnv(), "ppid": strconv.Itoa(os.Getppid())})
	if a.script.Profile == profileCodex {
		a.record("env", ownEnv())
	}
	if a.script.HoldStderr > 0 {
		holdStderr(a.script.HoldStderr)
	}
	fmt.Fprintln(os.Stdout, "fakeagent: not a JSON line")
	a.conn = acp.NewConn(os.Stdin, os.Stdout, a, nil)
	a.conn.Start()
	<-a.conn.Done()
	if a.script.Linger {
		time.Sleep(time.Minute)
	}
}

func holdStderr(seconds int) {
	cmd := exec.Command("sleep", strconv.Itoa(seconds))
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "fakeagent:", err)
		return
	}
	go cmd.Wait()
}

func (a *agent) record(method string, params any) {
	if a.log == nil {
		return
	}
	raw, _ := json.Marshal(params)
	line, _ := json.Marshal(record{PID: os.Getpid(), Method: method, Params: raw})
	a.logMu.Lock()
	defer a.logMu.Unlock()
	_, _ = a.log.Write(append(line, '\n'))
}

func ownEnv() map[string]string {
	out := map[string]string{}
	for _, kv := range os.Environ() {
		name, value, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "CLUBMATE_") || strings.HasPrefix(name, "GIT_CONFIG_") || name == "CODEX_CONFIG" {
			out[name] = value
		}
	}
	return out
}

func (a *agent) Notify(method string, params json.RawMessage) {
	a.record(method, params)
	if method == acp.MethodCancelRequest {
		var n acp.CancelRequestNotification
		if json.Unmarshal(params, &n) == nil {
			a.withdrawn.Store(acp.RequestKey(n.RequestID), true)
		}
	}
	if method == acp.MethodSessionCancel {
		var req acp.SessionRequest
		_ = json.Unmarshal(params, &req)
		a.cancelled.Store(req.SessionID, true)
	}
}

func (a *agent) initialize() acp.InitializeResponse {
	caps := acp.AgentCapabilities{PromptCapabilities: acp.PromptCapabilities{EmbeddedContext: a.script.Embedded, Image: a.script.Image}, SessionCapabilities: acp.SessionCapabilities{Close: &harness.Capability{}, Delete: &harness.Capability{}}}
	if a.script.Resume {
		caps.SessionCapabilities.Resume = &harness.Capability{}
	}
	if a.script.Fork {
		caps.SessionCapabilities.Fork = &harness.Capability{}
	}
	if a.script.AdditionalDirectories {
		caps.SessionCapabilities.AdditionalDirectories = &harness.Capability{}
	}
	res := acp.InitializeResponse{ProtocolVersion: acp.ProtocolVersion, AgentCapabilities: caps, AgentInfo: &acp.Implementation{Name: "fakeagent", Version: "0"}}
	if a.script.Steering {
		res.Meta = &acp.InitializeMeta{Steering: acp.SteeringMeta{Supported: true}}
	}
	if a.script.Profile == profileCodex {
		res.AuthMethods = []json.RawMessage{json.RawMessage(`{"id":"api-key","name":"API Key"}`), json.RawMessage(`{"id":"` + chatGPT + `","name":"ChatGPT"}`)}
	} else if a.script.AuthFile != "" {
		res.AuthMethods = []json.RawMessage{json.RawMessage(`{"id":"login","name":"Fake login","type":"terminal","args":["` + loginArg + `"],"env":{"FAKEAGENT_SCRIPT":` + strconv.Quote(os.Getenv("FAKEAGENT_SCRIPT")) + `}}`)}
	}
	return res
}

func (a *agent) Request(ctx context.Context, id, method string, params json.RawMessage) (any, error) {
	a.record(method, params)
	var req acp.SessionRequest
	_ = json.Unmarshal(params, &req)
	if a.lacks(method) {
		return nil, acp.MethodNotFound(method)
	}
	switch method {
	case acp.MethodInitialize:
		return a.initialize(), nil
	case acp.MethodAuthenticate:
		return a.authenticate(id, params)
	case acp.MethodSessionNew:
		if a.script.AuthFile != "" {
			if _, err := os.Stat(a.script.AuthFile); err != nil {
				return nil, &harness.Error{Code: harness.CodeAuthRequired, Message: "Authentication required"}
			}
		}
		time.Sleep(time.Duration(a.script.NewSleep) * time.Millisecond)
		id := cmp.Or(os.Getenv("FAKEAGENT_SESSION_ID"), "fake-"+strconv.Itoa(os.Getpid())+"-"+strconv.FormatInt(a.sessions.Add(1), 10))
		a.remember(id, params)
		go a.announce(id)
		return acp.NewSessionResponse{SessionID: id, Modes: a.script.Modes, ConfigOptions: a.script.Configs}, nil
	case acp.MethodSessionFork:
		var fork acp.ForkSessionRequest
		_ = json.Unmarshal(params, &fork)
		id := "fork-" + fork.SessionID + "-" + strconv.FormatInt(a.sessions.Add(1), 10)
		a.remember(id, params)
		go a.announce(id)
		return acp.ForkSessionResponse{SessionID: id, Modes: a.script.Modes, ConfigOptions: a.script.Configs}, nil
	case acp.MethodSessionResume:
		if a.script.Rollouts != "" {
			if _, err := os.Stat(filepath.Join(a.script.Rollouts, req.SessionID)); err != nil {
				return nil, &harness.Error{Code: harness.CodeInternal, Message: "no rollout found for thread id " + req.SessionID}
			}
		}
		time.Sleep(time.Duration(a.script.ResumeDelay) * time.Millisecond)
		if a.script.ResumeWait != "" {
			awaitFile(a.script.ResumeWait)
		}
		a.remember(req.SessionID, params)
		go a.announce(req.SessionID)
		return acp.ResumeSessionResponse{Modes: a.script.Modes, ConfigOptions: a.script.Configs}, nil
	case acp.MethodSessionPrompt:
		var prompt acp.PromptRequest
		_ = json.Unmarshal(params, &prompt)
		a.cancelled.Delete(prompt.SessionID)
		if a.script.Rollouts != "" {
			_ = os.WriteFile(filepath.Join(a.script.Rollouts, prompt.SessionID), nil, 0o600)
		}
		a.turns.Add(1)
		defer a.turns.Add(-1)
		if err := a.run(ctx, prompt, a.script.Prompt); err != nil {
			a.record("prompt_error", err.Error())
			if a.script.AfterFail {
				go a.run(context.Background(), prompt, a.script.After)
			}
			return nil, err
		}
		go a.run(context.Background(), prompt, a.script.After)
		res := acp.PromptResponse{StopReason: harness.StopEndTurn}
		if a.isCancelled(prompt.SessionID) {
			res.StopReason = harness.StopCancelled
		}
		a.record("prompt_end", res)
		return res, nil
	case acp.MethodSessionSteering:
		var steer acp.SteerRequest
		_ = json.Unmarshal(params, &steer)
		if steer.Meta.Steering.IdleBehavior != acp.SteerPromptRequired {
			return nil, &harness.Error{Code: -32602, Message: "steering without promptRequired"}
		}
		if a.script.Idle || a.turns.Load() == 0 {
			return acp.SteerResponse{Outcome: acp.SteerPromptRequired}, nil
		}
		if err := a.run(ctx, acp.PromptRequest{SessionID: steer.SessionID, Prompt: steer.Prompt}, a.script.Steer); err != nil {
			return nil, err
		}
		return acp.SteerResponse{Outcome: acp.SteerInjected}, nil
	case acp.MethodSessionSetMode:
		if a.script.FailSetMode {
			return nil, &harness.Error{Code: harness.CodeInternal, Message: "set_mode failed"}
		}
		var set acp.SetSessionModeRequest
		_ = json.Unmarshal(params, &set)
		a.update(set.SessionID, map[string]any{"sessionUpdate": harness.UpdateCurrentMode, "currentModeId": set.ModeID})
		return struct{}{}, nil
	case acp.MethodSessionSetConfig:
		var set acp.SetSessionConfigOptionRequest
		_ = json.Unmarshal(params, &set)
		return acp.SetSessionConfigOptionResponse{ConfigOptions: a.setConfig(set.ConfigID, set.Value)}, nil
	case acp.MethodSessionRewind:
		var rewind acp.RewindRequest
		_ = json.Unmarshal(params, &rewind)
		a.update(rewind.SessionID, map[string]any{"sessionUpdate": harness.UpdateSessionRewound, "cursorId": rewind.CursorID})
		return struct{}{}, nil
	case acp.MethodSessionClose, acp.MethodSessionDelete:
		time.Sleep(time.Duration(a.script.CloseSleep) * time.Millisecond)
		return struct{}{}, nil
	}
	return nil, acp.MethodNotFound(method)
}

func (a *agent) lacks(method string) bool {
	has, optional := map[string]bool{acp.MethodSessionFork: a.script.Fork, acp.MethodSessionResume: a.script.Resume, acp.MethodSessionSteering: a.script.Steering}[method]
	return optional && !has
}

func (a *agent) permission(ctx context.Context, target string, s step) {
	var p struct {
		ToolCall json.RawMessage            `json:"toolCall"`
		Options  []harness.PermissionOption `json:"options"`
	}
	_ = json.Unmarshal(s.Permission, &p)
	if s.Withdraw != "" {
		ctx = acp.WithCallID(ctx, func(id json.RawMessage) {
			go func() {
				awaitFile(s.Withdraw)
				_ = a.conn.Notify(acp.MethodCancelRequest, acp.CancelRequestNotification{RequestID: id})
			}()
		})
	}
	var res json.RawMessage
	if err := a.conn.Call(ctx, acp.MethodRequestPermission, harness.PermissionRequest{SessionID: target, ToolCall: p.ToolCall, Options: p.Options}, &res); err != nil {
		a.record("permission_error", err.Error())
		return
	}
	a.record("permission_response", res)
	if a.script.StopOnReject && rejected(p.Options, res) {
		a.cancelled.Store(target, true)
	}
}

func rejected(options []harness.PermissionOption, res json.RawMessage) bool {
	var out acp.RequestPermissionResponse
	return json.Unmarshal(res, &out) == nil && slices.ContainsFunc(options, func(o harness.PermissionOption) bool {
		return o.OptionID == out.Outcome.OptionID && strings.HasPrefix(o.Kind, "reject")
	})
}

func awaitFile(path string) {
	for _, err := os.Stat(path); err != nil; _, err = os.Stat(path) {
		time.Sleep(10 * time.Millisecond)
	}
}

func (a *agent) setConfig(id string, value any) []harness.ConfigOption {
	out := slices.Clone(a.script.Configs)
	raw, _ := json.Marshal(value)
	for i, o := range out {
		if o.ID == id {
			out[i].CurrentValue = raw
		}
	}
	return out
}

func (a *agent) remember(session string, params json.RawMessage) {
	var req struct {
		Cwd  string              `json:"cwd"`
		Meta *claude.SessionMeta `json:"_meta"`
	}
	_ = json.Unmarshal(params, &req)
	p := place{cwd: req.Cwd}
	if meta := req.Meta; meta != nil {
		p.env = meta.ClaudeCode.Options.Env
		for _, pl := range meta.ClaudeCode.Options.Plugins {
			p.plugins = append(p.plugins, pl.Path)
		}
	}
	a.placesMu.Lock()
	defer a.placesMu.Unlock()
	if a.places == nil {
		a.places = map[string]place{}
	}
	a.places[session] = p
}

func (a *agent) runIn(session, script string) {
	a.placesMu.Lock()
	p := a.places[session]
	a.placesMu.Unlock()
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.Dir = p.cwd
	cmd.Env = os.Environ()
	for k, v := range p.env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	out, err := cmd.CombinedOutput()
	a.record("run", map[string]any{"output": string(out), "error": fmt.Sprint(err)})
}

func (a *agent) batchHook(session string, ids []string) {
	a.placesMu.Lock()
	p := a.places[session]
	a.placesMu.Unlock()
	calls := make([]map[string]string, 0, len(ids))
	for _, id := range ids {
		calls = append(calls, map[string]string{"tool_name": "Bash", "tool_use_id": id})
	}
	stdin, _ := json.Marshal(map[string]any{"hook_event_name": "PostToolBatch", "tool_calls": calls})
	var hooks struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	var out strings.Builder
	for _, dir := range p.plugins {
		raw, err := os.ReadFile(filepath.Join(dir, "hooks", "hooks.json"))
		if err != nil || json.Unmarshal(raw, &hooks) != nil {
			continue
		}
		for _, m := range hooks.Hooks["PostToolBatch"] {
			for _, h := range m.Hooks {
				cmd := exec.Command("/bin/sh", "-c", h.Command)
				cmd.Stdin = strings.NewReader(string(stdin))
				got, _ := cmd.Output()
				out.Write(got)
			}
		}
	}
	a.record("batch_hook", out.String())
}

func (a *agent) announce(session string) {
	if len(a.script.Commands) > 0 {
		a.update(session, map[string]any{"sessionUpdate": harness.UpdateAvailableCommands, "availableCommands": a.script.Commands})
	}
}

func (a *agent) update(session string, update any) {
	_ = a.conn.Notify(acp.MethodSessionUpdate, map[string]any{"sessionId": session, "update": update})
}

func (s step) matches(text string) bool {
	if s.Prefix {
		return strings.HasPrefix(text, s.Match)
	}
	return strings.Contains(text, s.Match)
}

func (a *agent) isCancelled(session string) bool {
	_, ok := a.cancelled.Load(session)
	return ok
}

func (a *agent) waitFile(session, path string) {
	for !a.isCancelled(session) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (a *agent) run(ctx context.Context, prompt acp.PromptRequest, steps []step) error {
	session := prompt.SessionID
	for _, s := range steps {
		if s.Match != "" && (len(prompt.Prompt) == 0 || !s.matches(prompt.Prompt[0].Text)) {
			continue
		}
		target := cmp.Or(s.Session, session)
		switch {
		case s.Update != nil:
			a.update(target, s.Update)
		case s.Burst > 0:
			for i := range s.Burst {
				a.update(session, map[string]any{"sessionUpdate": harness.UpdateToolCall, "toolCallId": "b" + strconv.Itoa(i), "title": "step " + strconv.Itoa(i), "kind": "read", "status": "completed"})
			}
		case s.Permission != nil && s.Async:
			go a.permission(ctx, target, s)
		case s.Permission != nil:
			a.permission(ctx, target, s)
		case s.Elicitation != nil:
			var req map[string]any
			_ = json.Unmarshal(s.Elicitation, &req)
			req["sessionId"] = session
			if s.Complete != "" {
				time.AfterFunc(200*time.Millisecond, func() {
					_ = a.conn.Notify(acp.MethodElicitationComplete, acp.CompleteElicitationNotification{ElicitationID: s.Complete})
				})
			}
			var res json.RawMessage
			if err := a.conn.Call(ctx, acp.MethodElicitationCreate, req, &res); err != nil {
				a.record("elicitation_error", err.Error())
				continue
			}
			a.record("elicitation_response", res)
		case s.Stderr != "":
			fmt.Fprintln(os.Stderr, s.Stderr)
		case s.Child:
			cmd := exec.Command("sleep", "60")
			if err := cmd.Start(); err == nil {
				a.record("child", cmd.Process.Pid)
			}
		case s.Shell != "":
			cmd := exec.Command("/bin/sh", "-c", s.Shell)
			if err := cmd.Start(); err == nil {
				a.record("shell", cmd.Process.Pid)
				go cmd.Wait()
			}
		case s.Run != "":
			a.runIn(session, s.Run)
		case s.Batch != nil:
			a.batchHook(session, s.Batch)
		case s.Wait != "":
			a.waitFile(session, s.Wait)
		case s.Await != "":
			awaitFile(s.Await)
		case s.Hangup:
			a.record("hangup", nil)
			os.Stdout.Close()
			select {}
		case s.Exit != nil:
			os.Exit(*s.Exit)
		case s.Echo && len(prompt.Prompt) > 0:
			a.update(session, map[string]any{"sessionUpdate": harness.UpdateAgentMessageChunk, "content": prompt.Prompt[0]})
		case s.Sleep > 0:
			time.Sleep(time.Duration(s.Sleep) * time.Millisecond)
		case s.Fail != "":
			rpcErr := &harness.Error{Code: cmp.Or(s.Code, harness.CodeInternal), Message: s.Fail, Data: s.Data}
			if s.ErrorKind != "" {
				rpcErr.Data, _ = json.Marshal(harness.ErrorData{ErrorKind: s.ErrorKind})
			}
			return rpcErr
		}
	}
	return nil
}

func (a *agent) authenticate(id string, params json.RawMessage) (any, error) {
	var req acp.AuthenticateRequest
	_ = json.Unmarshal(params, &req)
	if a.script.Profile != profileCodex || req.MethodID != chatGPT {
		return nil, &harness.Error{Code: -32602, Message: "unknown auth method " + req.MethodID}
	}
	if a.script.AuthWait != "" {
		for _, err := os.Stat(a.script.AuthWait); err != nil; _, err = os.Stat(a.script.AuthWait) {
			if _, gone := a.withdrawn.Load(id); gone {
				return nil, &harness.Error{Code: harness.CodeInternal, Message: "Account login has ended"}
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	if err := os.WriteFile(a.script.AuthFile, []byte("ok"), 0o600); err != nil {
		return nil, &harness.Error{Code: harness.CodeInternal, Message: err.Error()}
	}
	return struct{}{}, nil
}
