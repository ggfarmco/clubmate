// Command fakecodex is an App Server for tests. It plays the events that a real Codex 0.180.0 sent, with the ids and the folders replaced.
//
// A prompt says what to do: PLAY <recording>, SAY, HOLD, USED, DIE, REQUEST, ASK, TOOL or BAD HOOK. A recording with a request goes on when its answer comes. FAKECODEX_DIR keeps the threads between processes.
package main

import (
	"bufio"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

//go:embed recordings/*.jsonl
var recordings embed.FS

const (
	dirEnv = "FAKECODEX_DIR"
	// loginEnv starts signed out.
	loginEnv = "FAKECODEX_LOGIN"
	// signedFile in the folder of the threads is a sign-in.
	signedFile = "signed-in"

	limits = `{"accountId":"account-1","rateLimits":{"limitId":"codex","planType":"plus","primary":{"usedPercent":12,"windowDurationMins":300,"resetsAt":4102444800},"secondary":{"usedPercent":3,"windowDurationMins":10080,"resetsAt":4102444800}},"rateLimitsByLimitId":{"codex":{"limitId":"codex","planType":"plus","primary":{"usedPercent":12,"windowDurationMins":300,"resetsAt":4102444800},"secondary":{"usedPercent":3,"windowDurationMins":10080,"resetsAt":4102444800},"credits":{"hasCredits":true,"unlimited":false,"balance":"5"}},"codex_other":{"limitId":"codex_other","limitName":"Other","primary":{"usedPercent":40,"windowDurationMins":10080,"resetsAt":4102444800},"secondary":null}}}`

	// answerMark begins the prompt that answers a question of a message.
	answerMark = "<send_user_message_question_reply>"

	hookKey = "/<session-flags>/config.toml:pre_tool_use:0:0"

	codeRefused  = -32600
	codeNoMethod = -32601
)

type message struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result any             `json:"result,omitempty"`
	Error  *failure        `json:"error,omitempty"`
}

type failure struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (f *failure) Error() string { return f.Message }

func refuse(format string, args ...any) error {
	return &failure{Code: codeRefused, Message: fmt.Sprintf(format, args...)}
}

type params struct {
	ThreadID          string          `json:"threadId"`
	Model             string          `json:"model"`
	Effort            string          `json:"effort"`
	Config            map[string]any  `json:"config"`
	ApprovalPolicy    string          `json:"approvalPolicy"`
	ApprovalsReviewer string          `json:"approvalsReviewer"`
	Sandbox           string          `json:"sandbox"`
	SandboxPolicy     json.RawMessage `json:"sandboxPolicy"`
	ClientID          string          `json:"clientUserMessageId"`
	ExpectedTurnID    string          `json:"expectedTurnId"`
	TurnID            string          `json:"turnId"`
	Isolated          bool            `json:"isolatedDynamicTools"`
	Base              *string         `json:"baseInstructions"`
	Developer         *string         `json:"developerInstructions"`
	Collaboration     json.RawMessage `json:"collaborationMode"`
	Input             []struct {
		Text string `json:"text"`
	} `json:"input"`
}

type item struct {
	Type     string `json:"type"`
	ID       string `json:"id"`
	ClientID string `json:"clientId"`
}

type turn struct {
	ID     string   `json:"id"`
	Status string   `json:"status"`
	Error  *failure `json:"error"`
	Items  []item   `json:"items"`
}

type thread struct {
	ID       string
	Model    string
	Effort   string
	Approval string
	Reviewer string
	Policy   json.RawMessage
	// Collaboration is the mode of the next turns. Codex names it only in the answer to thread/resume.
	Collaboration json.RawMessage
	Turns         []turn
	// rest is what a recording plays after the answer to its request.
	rest []string
	// isolated is a thread for one short text. It is not on the disk, and its message ends as a whole.
	isolated bool
}

type server struct {
	out     *json.Encoder
	dir     string
	threads map[string]*thread
	locks   map[string]*os.File
	next    int
}

func main() {
	s := &server{out: json.NewEncoder(os.Stdout), dir: os.Getenv(dirEnv), threads: map[string]*thread{}, locks: map[string]*os.File{}}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 16<<20)
	for in.Scan() {
		var m message
		if err := json.Unmarshal(in.Bytes(), &m); err != nil {
			fmt.Fprintln(os.Stderr, "fakecodex:", err)
			os.Exit(1)
		}
		if m.Method == "" {
			s.answered(m)
			continue
		}
		if len(m.ID) == 0 {
			continue
		}
		var p params
		_ = json.Unmarshal(m.Params, &p)
		result, after, err := s.call(m.Method, p)
		reply := message{ID: m.ID, Result: result}
		if err != nil && !errors.As(err, &reply.Error) {
			reply.Error = &failure{Code: codeRefused, Message: err.Error()}
		}
		s.send(reply)
		if after != nil {
			after()
		}
	}
}

// hooksOf finds the hook in the arguments, as Codex does.
func hooksOf(args []string) []any {
	for _, arg := range args {
		_, rest, ok := strings.Cut(arg, `type="command",command=`)
		var command string
		if ok && json.NewDecoder(strings.NewReader(rest)).Decode(&command) == nil {
			return []any{map[string]any{"key": hookKey, "command": command, "source": "sessionFlags", "currentHash": "sha256:1"}}
		}
	}
	return []any{}
}

func (s *server) signedOut() bool {
	_, err := os.Stat(filepath.Join(s.dir, signedFile))
	return os.Getenv(loginEnv) != "" && err != nil
}

func (s *server) send(m message) {
	if err := s.out.Encode(m); err != nil {
		os.Exit(1)
	}
}

func (s *server) note(method string, body any) {
	raw, _ := json.Marshal(body)
	s.send(message{Method: method, Params: raw})
}

func (s *server) id(kind string) string {
	s.next++
	return fmt.Sprintf("%s-%d-%d", kind, os.Getpid(), s.next)
}

// call answers a request. The second result runs after the answer went out.
func (s *server) call(method string, p params) (any, func(), error) {
	if strings.HasPrefix(method, "account/") {
		return s.onAccount(method)
	}
	switch method {
	case "hooks/list":
		return map[string]any{"data": []any{map[string]any{"hooks": hooksOf(os.Args), "warnings": []string{}}}}, nil, nil
	case "initialize", "config/read":
		return map[string]any{"config": map[string]any{}}, nil, nil
	case "model/list":
		efforts := []map[string]string{{"reasoningEffort": "low", "description": "Fast"}, {"reasoningEffort": "high", "description": "Deep"}}
		return map[string]any{"data": []map[string]any{{"id": "gpt-6-luna", "model": "gpt-6-luna", "displayName": "GPT-6-Luna", "supportedReasoningEfforts": efforts, "defaultReasoningEffort": "low"}, {"id": "gpt-6.3-astra", "model": "gpt-6.3-astra", "displayName": "GPT-6.3-Astra", "supportedReasoningEfforts": efforts, "defaultReasoningEffort": "high"}}}, nil, nil
	case "thread/start":
		got, err := s.create(p)
		return got, nil, err
	case "thread/resume":
		t, err := s.load(p.ThreadID)
		if err != nil {
			return nil, nil, err
		}
		if err := s.lock(t.ID); err != nil {
			return nil, nil, err
		}
		out := s.opened(t, p)
		out["collaborationMode"] = t.Collaboration
		return out, nil, nil
	case "thread/fork":
		from, err := s.load(p.ThreadID)
		if err != nil {
			return nil, nil, err
		}
		t := &thread{ID: s.id("thread"), Model: "gpt-6.3-astra", Effort: "high", Approval: from.Approval, Reviewer: from.Reviewer, Policy: from.Policy, Turns: from.Turns}
		return s.opened(t, p), nil, nil
	case "thread/turns/list":
		t, err := s.load(p.ThreadID)
		if err != nil {
			return nil, nil, refuse("thread not loaded: %s", p.ThreadID)
		}
		turns := []turn{}
		for i := len(t.Turns) - 1; i >= 0; i-- {
			turns = append(turns, t.Turns[i])
		}
		return map[string]any{"data": turns}, nil, nil
	}
	t := s.threads[p.ThreadID]
	if t == nil {
		return nil, nil, refuse("thread not found: %s", p.ThreadID)
	}
	return s.onThread(t, method, p)
}

func (s *server) onAccount(method string) (any, func(), error) {
	switch method {
	case "account/read":
		if s.signedOut() {
			return map[string]any{"account": nil, "requiresOpenaiAuth": true}, nil, nil
		}
		return map[string]any{"account": map[string]string{"type": "chatgpt", "email": "lee@work.example"}, "requiresOpenaiAuth": true}, nil, nil
	case "account/rateLimits/read":
		if s.signedOut() {
			return nil, nil, refuse("codex account authentication required to read rate limits")
		}
		return json.RawMessage(limits), nil, nil
	}
	return nil, nil, &failure{Code: codeNoMethod, Message: "method not found: " + method}
}

func (s *server) onThread(t *thread, method string, p params) (any, func(), error) {
	none := struct{}{}
	switch method {
	case "thread/settings/update":
		t.set(p)
		return none, nil, nil
	case "thread/unsubscribe":
		delete(s.threads, t.ID)
		s.unlock(t.ID)
		return map[string]string{"status": "unsubscribed"}, nil, nil
	case "thread/delete":
		return none, nil, os.Remove(s.path(t.ID))
	case "thread/compact/start":
		return none, func() { s.play(t, s.begin(t, ""), "compacted") }, nil
	case "turn/start":
		t.set(p)
		// The file says that the next prompt gets no answer: Codex has it ("saved") or not.
		if deaf, err := os.ReadFile(filepath.Join(s.dir, "deaf")); err == nil {
			if string(deaf) == "saved" {
				s.begin(t, p.ClientID)
			}
			return none, nil, nil
		}
		id := s.begin(t, p.ClientID)
		return map[string]any{"turn": turn{ID: id, Status: "inProgress", Items: []item{}}}, func() { s.obey(t, id, p) }, nil
	case "turn/steer":
		return s.steer(t, p)
	case "turn/interrupt":
		if t.running() == nil {
			return nil, nil, refuse("no active turn to interrupt")
		}
		return none, func() { s.end(t, "interrupted") }, nil
	}
	return nil, nil, &failure{Code: codeNoMethod, Message: "method not found: " + method}
}

func (s *server) steer(t *thread, p params) (any, func(), error) {
	r := t.running()
	if r == nil {
		return nil, nil, refuse("no active turn to steer")
	}
	if r.ID != p.ExpectedTurnID {
		return nil, nil, refuse("expected active turn id `%s` but found `%s`", p.ExpectedTurnID, r.ID)
	}
	r.Items = append(r.Items, item{Type: "userMessage", ID: s.id("item"), ClientID: p.ClientID})
	s.save(t)
	return map[string]string{"turnId": r.ID}, func() {
		if len(t.rest) > 0 && strings.HasPrefix(p.Input[0].Text, answerMark) {
			s.goOn(t)
		}
	}, nil
}

func (t *thread) running() *turn {
	if n := len(t.Turns); n > 0 && t.Turns[n-1].Status == "inProgress" {
		return &t.Turns[n-1]
	}
	return nil
}

func (t *thread) set(p params) {
	policies := map[string]string{"read-only": `{"type":"readOnly","networkAccess":false}`, "workspace-write": `{"type":"workspaceWrite","networkAccess":false}`, "danger-full-access": `{"type":"dangerFullAccess"}`}
	for to, v := range map[*string]string{&t.Model: p.Model, &t.Effort: p.Effort, &t.Approval: p.ApprovalPolicy, &t.Reviewer: p.ApprovalsReviewer} {
		if v != "" {
			*to = v
		}
	}
	if e, ok := p.Config["model_reasoning_effort"].(string); ok {
		t.Effort = e
	}
	if raw := policies[p.Sandbox]; raw != "" {
		t.Policy = json.RawMessage(raw)
	}
	if len(p.Collaboration) > 0 {
		t.Collaboration = p.Collaboration
	}
	if len(p.SandboxPolicy) > 0 {
		t.Policy = p.SandboxPolicy
	}
}

func (s *server) create(p params) (any, error) {
	if p.Isolated && (p.Base == nil || p.Developer == nil) {
		return nil, refuse("isolated dynamic tools require explicit baseInstructions and developerInstructions")
	}
	return s.opened(&thread{ID: s.id("thread"), Model: "gpt-6.3-astra", Effort: "high", isolated: p.Isolated}, p), nil
}

func (s *server) opened(t *thread, p params) map[string]any {
	t.set(p)
	s.threads[t.ID] = t
	return map[string]any{"thread": map[string]string{"id": t.ID}, "model": t.Model, "reasoningEffort": t.Effort, "approvalPolicy": t.Approval, "approvalsReviewer": t.Reviewer, "sandbox": t.Policy}
}

func (s *server) begin(t *thread, client string) string {
	_ = s.lock(t.ID)
	id := s.id("turn")
	t.Turns = append(t.Turns, turn{ID: id, Status: "inProgress", Items: []item{{Type: "userMessage", ID: s.id("item"), ClientID: client}}})
	s.save(t)
	return id
}

// order finds the words of the test between the blocks that Clubmate adds.
func (p params) order() string {
	for _, in := range p.Input {
		if strings.HasPrefix(in.Text, "PLAY ") || slices.Contains([]string{"SAY", "HOLD", "USED", "DIE", "REQUEST", "ASK", "TOOL", "BAD HOOK"}, in.Text) {
			return in.Text
		}
	}
	return p.Input[0].Text
}

func (s *server) obey(t *thread, id string, p params) {
	text := p.order()
	if name := map[string]string{"ASK": "PLAY asked", "TOOL": "PLAY commandRefused"}[text]; name != "" {
		text = name
	}
	if name, ok := strings.CutPrefix(text, "PLAY "); ok {
		s.play(t, id, name)
		return
	}
	s.note("turn/started", map[string]any{"threadId": t.ID, "turn": map[string]string{"id": id, "status": "inProgress"}})
	switch text {
	case "DIE":
		os.Exit(1)
	case "REQUEST":
		s.send(message{ID: json.RawMessage(`"ask-1"`), Method: "future/request", Params: json.RawMessage(`{"threadId":"` + t.ID + `"}`)})
		return
	case "BAD HOOK":
		s.note("item/started", map[string]any{"threadId": t.ID, "turnId": id, "item": map[string]any{"type": "commandExecution", "id": s.id("item"), "command": "true"}})
		return
	case "USED":
		s.note("thread/tokenUsage/updated", map[string]any{"threadId": t.ID, "turnId": id, "tokenUsage": map[string]any{"last": map[string]int{"totalTokens": 1000}, "modelContextWindow": 258400}})
	default:
		message := s.id("item")
		s.note("item/agentMessage/delta", map[string]any{"threadId": t.ID, "turnId": id, "itemId": message, "delta": text})
		if t.isolated && text != "HOLD" {
			s.note("item/completed", map[string]any{"threadId": t.ID, "turnId": id, "item": map[string]any{"type": "agentMessage", "id": message, "text": text, "phase": "final_answer"}})
		}
	}
	if text != "HOLD" {
		s.end(t, "completed")
	}
}

// answered goes on with a recording, or ends the turn that waited for the answer to REQUEST. The refusal is its last words.
func (s *server) answered(m message) {
	for _, t := range s.threads {
		if len(t.rest) > 0 {
			s.goOn(t)
			continue
		}
		if r := t.running(); r != nil && m.Error != nil {
			s.note("item/agentMessage/delta", map[string]any{"threadId": t.ID, "turnId": r.ID, "itemId": s.id("item"), "delta": m.Error.Message})
			s.end(t, "completed")
		}
	}
}

func (s *server) end(t *thread, status string) {
	r := t.running()
	r.Status = status
	s.save(t)
	s.note("turn/completed", map[string]any{"threadId": t.ID, "turn": r})
}

// play sends a recorded turn.
func (s *server) play(t *thread, id, name string) {
	raw, err := recordings.ReadFile("recordings/" + name + ".jsonl")
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakecodex:", err)
		os.Exit(1)
	}
	lines := strings.NewReplacer(`"THREAD"`, `"`+t.ID+`"`, `"TURN"`, `"`+id+`"`).Replace(string(raw))
	t.rest = slices.Collect(strings.Lines(lines))
	s.goOn(t)
}

// goOn plays a recording to its end or to the next question.
func (s *server) goOn(t *thread) {
	for len(t.rest) > 0 {
		line := t.rest[0]
		t.rest = t.rest[1:]
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				ThreadID string `json:"threadId"`
				Turn     turn   `json:"turn"`
				Item     struct {
					Type     string `json:"type"`
					ID       string `json:"id"`
					Delivery string `json:"delivery"`
				} `json:"item"`
			} `json:"params"`
		}
		_ = json.Unmarshal([]byte(line), &m)
		if m.Method == "turn/completed" && m.Params.ThreadID == t.ID {
			t.running().Status = m.Params.Turn.Status
			s.save(t)
		}
		if m.Method == "item/started" && len(hooksOf(os.Args)) > 0 && slices.Contains([]string{"commandExecution", "fileChange", "mcpToolCall"}, m.Params.Item.Type) {
			s.note("hook/completed", map[string]any{"threadId": m.Params.ThreadID, "run": map[string]string{"id": "pre-tool-use:0:/<session-flags>/config.toml:" + m.Params.Item.ID, "source": "sessionFlags", "status": "completed"}})
		}
		if _, err := os.Stdout.WriteString(line); err != nil {
			os.Exit(1)
		}
		if len(m.ID) > 0 || m.Method == "item/completed" && m.Params.Item.Delivery == "async" {
			return
		}
	}
}

func (s *server) path(id string) string { return filepath.Join(s.dir, id+".json") }

func (s *server) save(t *thread) {
	raw, _ := json.Marshal(t)
	if s.dir != "" && !t.isolated {
		_ = os.WriteFile(s.path(t.ID), raw, 0o600)
	}
}

// load reads a thread as Codex does: only a thread with a turn is on the disk, and a turn of a dead process is interrupted.
func (s *server) load(id string) (*thread, error) {
	if t := s.threads[id]; t != nil && len(t.Turns) > 0 {
		return t, nil
	}
	raw, err := os.ReadFile(s.path(id))
	if err != nil {
		return nil, refuse("no rollout found for thread id %s", id)
	}
	t := &thread{}
	if err := json.Unmarshal(raw, t); err != nil {
		return nil, err
	}
	if r := t.running(); r != nil {
		r.Status = "interrupted"
	}
	return t, nil
}

// lock makes this process the only writer of a thread.
func (s *server) lock(id string) error {
	if s.locks[id] != nil || s.dir == "" {
		return nil
	}
	f, err := os.OpenFile(filepath.Join(s.dir, id+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		_ = f.Close()
		return refuse("thread %s already has an active writer", id)
	}
	s.locks[id] = f
	return nil
}

func (s *server) unlock(id string) {
	if f := s.locks[id]; f != nil {
		_ = f.Close()
		delete(s.locks, id)
	}
}
