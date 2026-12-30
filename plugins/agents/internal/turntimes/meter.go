package turntimes

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/plugins/agents/internal/claudectx"
)

const (
	LimitPrompt = "[Clubmate] Your usage limit has reset"
	LimitNotice = "Stopped by the usage limit"
	SlotRefusal = "[Clubmate slots] no "

	KindCallRan  = "call_ran"
	KindCallWait = "call_wait"
	WaitSlot     = "slot"
	WaitGate     = "gate"

	waitTool    = "agents_wait"
	launchTool  = "Agent"
	advisorTool = "advisor"

	stoppedCall = "Claude stopped this tool call before it ran."
	hookName    = "PreToolUse:"
	hookRefusal = " hook error: "

	updateSubagent = "subagent_update"
	updateReply    = "session_message"

	togetherMs   = 20
	ownWorkGap   = 500
	replyGap     = 500
	keptTurns    = 2
	waitedTurns  = 20
	tokensPer22  = 10
	pixelsPerTok = 750
	imageHead    = 256 << 10
)

var (
	payloadKey  = []byte(`,"payload":`)
	usedUpdates = [][]byte{[]byte(`"sessionUpdate":"tool_call`), []byte(`"sessionUpdate":"agent_`), []byte(`"sessionUpdate":"usage_update"`), []byte(`"sessionUpdate":"notice"`), []byte(`"sessionUpdate":"config_option_update"`), []byte(`"sessionUpdate":"subagent_update"`), []byte(`"sessionUpdate":"session_message"`)}
	cycleKinds  = []string{"agent_message_chunk", "agent_thought_chunk", "tool_call"}
	usedKinds   = []string{"session/prompt", "session/update", "session/new", "session/resume", "session/set_config_option", "session/request_permission", "permission", "elicitation/create", "elicitation", "turn_end", KindCallRan, KindCallWait, KindLimitStop, KindLimitOver, kindClosed}
	brokenStops = []string{"error", "refusal"}
	lostAnswers = []string{"Claude ended the turn without returning a result for this tool.", "Claude Code replaced the response that made this tool call"}
	eventKinds  = []string{"session/prompt", "session/update", "session/request_permission", "permission", "elicitation/create", "elicitation"}
)

// Traits is how the journal of an agent tells its tool calls.
type Traits struct {
	// ClaudeSession says that the journal names the session of Claude Code, whose own log has the tokens.
	ClaudeSession bool
	// LosesCalls says that a call with no result was dropped by the agent when the turn went on.
	LosesCalls bool
	// JoinsCalls says that the start and the result of a call can come together, so a very short call has no known time.
	JoinsCalls bool
}

type Meter struct {
	agent    string
	traits   Traits
	turns    []*turn
	open     *turn
	requests []tagged
	seen     map[string]bool
	exact    bool
	limited  bool
	option   string
	end      int64
	lastSeq  int64
	notes    stopNotes
}

type tagged struct {
	claude string
	claudectx.Request
}

type turn struct {
	row      Row
	stored   bool
	exact    bool
	last     int64
	calls    []*call
	byID     map[string]*call
	asks     []*ask
	lines    []lineWait
	marks    []mark
	launches bool
	asked    int64
	passed   int64
	option   string
	logged   string
	voted    string
}

type call struct {
	id         string
	name       string
	kind       string
	command    string
	inner      bool
	done       bool
	failed     bool
	background bool
	launched   bool
	lost       bool
	fate       shape
	parent     string
	replied    int64
	from       int64
	to         int64
	before     int64
	recorded   bool
	ran        int64
	ranAt      int64
	tokens     int64
}

type mark struct {
	at   int64
	kind markKind
}

type markKind int

const (
	markWork markKind = iota + 1
	markText
	markUsage
	markWake
)

type ask struct {
	id   string
	call string
	span
}

type lineWait struct {
	call string
	kind string
	span
}

type span struct{ from, to int64 }

type head struct {
	Workspace    string          `json:"workspace"`
	Session      string          `json:"session"`
	Turn         int             `json:"turn"`
	Seq          int64           `json:"seq"`
	TS           time.Time       `json:"ts"`
	Kind         string          `json:"kind"`
	Payload      json.RawMessage `json:"payload"`
	AgentSession string          `json:"agentSession"`
}

type body struct {
	SessionUpdate string          `json:"sessionUpdate"`
	ToolCallID    string          `json:"toolCallId"`
	Status        string          `json:"status"`
	Name          string          `json:"name"`
	Kind          string          `json:"kind"`
	Title         string          `json:"title"`
	RawInput      json.RawMessage `json:"rawInput"`
	RawOutput     json.RawMessage `json:"rawOutput"`
	Content       json.RawMessage `json:"content"`
	SessionID     string          `json:"sessionId"`
	Sender        string          `json:"senderSessionId"`
	State         struct {
		State      string `json:"state"`
		StopReason string `json:"stopReason"`
	} `json:"state"`
	Steered bool            `json:"steered"`
	Prompt  json.RawMessage `json:"prompt"`
	ID      string          `json:"id"`
	Request string          `json:"request"`
	Params  struct {
		SessionID  string `json:"sessionId"`
		ToolCallID string `json:"toolCallId"`
		ToolCall   struct {
			ToolCallID string `json:"toolCallId"`
		} `json:"toolCall"`
	} `json:"params"`
	Cost          json.RawMessage `json:"cost"`
	ConfigOptions []configOption  `json:"configOptions"`
	Meta          struct {
		ClaudeCode struct {
			ToolName        string `json:"toolName"`
			ParentToolUseID string `json:"parentToolUseId"`
		} `json:"claudeCode"`
		Model string `json:"_claude/model"`
	} `json:"_meta"`

	Call string `json:"call"`
	Ms   *int64 `json:"ms"`
}

type CallWait struct {
	Call string    `json:"call"`
	For  string    `json:"for"`
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

type configOption struct {
	ID      string          `json:"id"`
	Current json.RawMessage `json:"currentValue"`
	Options []optionValue   `json:"options"`
}

type optionValue struct {
	Value   string        `json:"value"`
	Name    string        `json:"name"`
	Options []optionValue `json:"options"`
}

func NewMeter(agent string, traits Traits, last *Row) *Meter {
	m := &Meter{agent: agent, traits: traits, seen: map[string]bool{}, notes: stopNotes{agent: agent}}
	if last != nil {
		m.turns = []*turn{{row: *last, stored: true, last: last.To.UnixMilli()}}
		m.end, m.lastSeq = last.Off, last.Last
	}
	return m
}

func (m *Meter) Take(line []byte, end int64) ([]Row, []StopEvent) {
	before := m.end
	m.end = end
	h, ok := parse(line)
	if !ok {
		return nil, nil
	}
	seq := m.lastSeq
	m.lastSeq = h.Seq
	if !slices.Contains(usedKinds, h.Kind) {
		return nil, nil
	}
	var b body
	if json.Unmarshal(h.Payload, &b) != nil {
		return nil, nil
	}
	at := h.TS.UnixMilli()
	events := m.notes.take(h, b.Steered && m.open != nil)
	var out []Row
	switch h.Kind {
	case "session/prompt":
		out = m.prompt(h, b, before, seq)
	case "turn_end":
		if m.open != nil {
			out = append(out, m.close(at, false, end, h.Seq))
		}
	case "session/new", "session/resume":
		if m.open != nil {
			out = append(out, m.close(m.open.last, true, before, seq))
		}
		m.loseLaunches()
		m.takeOption(b.ConfigOptions)
	case "session/set_config_option":
		m.takeOption(b.ConfigOptions)
	case "session/request_permission", "elicitation/create":
		if m.open != nil {
			id := b.Params.ToolCallID
			if id == "" {
				id = b.Params.ToolCall.ToolCallID
			}
			m.open.ask(b.ID, id, b.Params.SessionID, at)
		}
	case "permission", "elicitation":
		m.answered(b.Request, at)
	case KindCallRan:
		out = m.callRan(b, at)
	case KindCallWait:
		out = m.callWait(h.Payload)
	case "session/update":
		out = m.update(h, b, at, end)
	}
	if m.open != nil && slices.Contains(eventKinds, h.Kind) {
		m.open.last = max(m.open.last, at)
	}
	return out, events
}

func (m *Meter) AddRequests(claude string, reqs []claudectx.Request) []Row {
	for _, r := range reqs {
		if !m.seen[r.ID] {
			m.seen[r.ID] = true
			m.requests = append(m.requests, tagged{claude: claude, Request: r})
		}
	}
	var out []Row
	for t, tokens := range m.sums() {
		if tokens.sum == nil || t.row.Tokens != nil && *t.row.Tokens == *tokens.sum && t.voted == tokens.model {
			continue
		}
		t.row.Tokens, t.voted = tokens.sum, tokens.model
		t.row.Model = t.model()
		if t != m.open {
			out = append(out, t.row)
		}
	}
	return out
}

func (m *Meter) Trim() {
	cut := len(m.turns) - keptTurns
	if i := slices.IndexFunc(m.turns, (*turn).awaited); i >= 0 {
		cut = min(cut, max(i, len(m.turns)-waitedTurns))
	}
	cut = max(cut, 0)
	gone := map[*turn]bool{}
	for _, t := range m.turns[:cut] {
		gone[t] = true
	}
	m.requests = slices.DeleteFunc(m.requests, func(r tagged) bool {
		t := m.turnAt(r)
		return t == nil || gone[t]
	})
	m.turns = slices.Clone(m.turns[cut:])
}

func (m *Meter) Open(now time.Time) (Row, bool) {
	if m.open == nil {
		return Row{}, false
	}
	t := *m.open
	t.settle(m.traits, max(now.UnixMilli(), t.last))
	return t.row, true
}

func (m *Meter) OpenID() string {
	if m.open == nil {
		return ""
	}
	return m.open.row.ID
}

func (m *Meter) Model(turn int) string {
	for _, t := range slices.Backward(m.turns) {
		if t.row.Turn == turn && !t.row.Own {
			return t.row.Model
		}
	}
	return ""
}

func (m *Meter) Resume(off, seq int64) {
	m.end, m.lastSeq = off, seq
}

func (m *Meter) Close() (Row, bool) {
	if m.open == nil {
		return Row{}, false
	}
	return m.close(m.open.last, true, m.end, m.lastSeq), true
}

func (m *Meter) ClaudeSessions() []string {
	var ids []string
	for _, t := range m.turns {
		if id := t.row.ClaudeSession; id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

func (m *Meter) Untold() string {
	for _, t := range slices.Backward(m.turns) {
		if t != m.open {
			if t.row.ClaudeSession == "" || t.row.Tokens != nil {
				return ""
			}
			return t.row.ID
		}
	}
	return ""
}

func SeqOf(line []byte) int64 {
	h, ok := parse(line)
	if !ok {
		return 0
	}
	return h.Seq
}

func (m *Meter) End() (off, seq int64) {
	return m.end, m.lastSeq
}

func (m *Meter) prompt(h head, b body, before, seq int64) []Row {
	if b.Steered && m.open != nil {
		m.open.mark(markWake, h.TS.UnixMilli())
		return nil
	}
	var out []Row
	if m.open != nil {
		out = append(out, m.close(m.open.last, true, before, seq))
	}
	if n := len(m.turns); n > 0 && (m.limited || strings.HasPrefix(firstText(b.Prompt), LimitPrompt)) {
		t := m.turns[n-1]
		t.row.Limit = max(0, h.TS.UnixMilli()-t.row.To.UnixMilli())
		out = append(out, t.row)
	}
	m.begin(h, false, b.SessionID)
	return out
}

func (m *Meter) begin(h head, own bool, claude string) {
	from := h.TS.UTC().Truncate(time.Millisecond)
	if n := len(m.turns); claude == "" && n > 0 {
		claude = m.turns[n-1].row.ClaudeSession
	}
	m.limited = false
	m.open = &turn{
		row:    Row{V: Version, ID: h.Session + "." + strconv.FormatInt(h.Seq, 10), Session: h.Session, Workspace: h.Workspace, ClaudeSession: claude, Agent: m.agent, Turn: h.Turn, Seq: h.Seq, From: from, Own: own},
		exact:  m.exact,
		last:   from.UnixMilli(),
		byID:   map[string]*call{},
		option: m.option,
	}
	if !m.traits.ClaudeSession {
		m.open.row.ClaudeSession = ""
	}
	m.turns = append(m.turns, m.open)
}

func (m *Meter) close(at int64, cut bool, off, seq int64) Row {
	t := m.open
	m.open = nil
	t.row.Cut, t.row.Off, t.row.Last = cut, off, seq
	t.settle(m.traits, at)
	return t.row
}

func (m *Meter) update(h head, b body, at, end int64) []Row {
	kind := b.SessionUpdate
	switch {
	case kind == "notice":
		if m.open == nil && strings.HasPrefix(b.Title, LimitNotice) {
			m.limited = true
		}
		return nil
	case kind == "config_option_update":
		m.takeOption(b.ConfigOptions)
		return nil
	case kind == updateSubagent && m.launchTurn(b.SessionID) != nil, kind == updateReply:
		return m.launchUpdate(h, b, at)
	case m.open == nil && b.main(h) && (slices.Contains(cycleKinds, kind) || b.launches()) && len(m.turns) > 0 && at > m.turns[len(m.turns)-1].row.To.UnixMilli()+ownWorkGap:
		m.begin(h, true, "")
	}
	t := m.open
	if in := m.launchTurn(h.AgentSession); in != nil {
		t = in
	}
	if late := m.lateAnswer(t, b, at); late != nil {
		return m.again(late)
	}
	if t == nil {
		return nil
	}
	if b.main(h) {
		t.markUpdate(b, at)
		t.pass(kind, at)
	}
	switch kind {
	case updateSubagent:
		if b.launches() {
			t.launch(h, b, at)
		}
	case "tool_call", "tool_call_update":
		t.toolCall(h, b, at)
	case "usage_update":
		if b.Meta.Model != "" && h.AgentSession == "" {
			t.logged = b.Meta.Model
		}
		if t.row.Own && h.AgentSession == "" && present(b.Cost) {
			return []Row{m.close(at, false, end, h.Seq)}
		}
	}
	return nil
}

func (m *Meter) lateAnswer(now *turn, b body, at int64) *turn {
	if b.SessionUpdate != "tool_call_update" || b.Status != "failed" {
		return nil
	}
	t, c := m.callOf(b.ToolCallID)
	if c == nil || t == now || c.done {
		return nil
	}
	fate := fateOf(resultText(b.RawOutput, b.Content))
	if fate != shapeStopped && fate != shapeLost {
		return nil
	}
	c.done, c.failed, c.to, c.fate = true, true, at, fate
	return t
}

func (m *Meter) loseLaunches() {
	for _, t := range m.turns {
		for _, c := range t.calls {
			c.lost = true
		}
	}
}

func (m *Meter) launchTurn(agentSession string) *turn {
	if t, c := m.callOf(agentSession); c != nil && c.launched {
		return t
	}
	return nil
}

func (m *Meter) launchUpdate(h head, b body, at int64) []Row {
	id := b.SessionID
	if b.SessionUpdate == updateReply {
		id = b.Sender
	}
	t, c := m.callOf(id)
	if c == nil || !c.launched || c.parent != h.AgentSession {
		return nil
	}
	switch {
	case b.SessionUpdate == updateReply:
		if c.replied == 0 {
			c.replied = at
		}
		c.tokens += textTokens(utf8.RuneCountInString(allText(b.Content)))
	case c.done || b.State.State == "" || b.State.State == "running" || b.State.State == "requires_action":
		return nil
	default:
		c.done, c.to, c.failed = true, at, slices.Contains(brokenStops, b.State.StopReason)
		t.mark(markWake, at)
	}
	return m.again(t)
}

func (m *Meter) answered(request string, at int64) {
	if m.open == nil {
		return
	}
	for _, a := range m.open.asks {
		if a.id == request && a.to < 0 {
			a.to = at
		}
	}
}

func (m *Meter) callRan(b body, at int64) []Row {
	m.exact = true
	t, c := m.callOf(b.Call)
	if c == nil || b.Ms == nil || c.recorded {
		return nil
	}
	t.exact = true
	c.recorded, c.ran, c.ranAt = true, *b.Ms, at
	return m.again(t)
}

func (m *Meter) callWait(payload json.RawMessage) []Row {
	var w CallWait
	if json.Unmarshal(payload, &w) != nil {
		return nil
	}
	t, c := m.callOf(w.Call)
	if c == nil {
		return nil
	}
	t.lines = append(t.lines, lineWait{call: w.Call, kind: w.For, span: span{from: w.From.UnixMilli(), to: w.To.UnixMilli()}})
	return m.again(t)
}

func (m *Meter) callOf(id string) (*turn, *call) {
	if id == "" {
		return nil, nil
	}
	for _, t := range slices.Backward(m.turns) {
		if c := t.byID[id]; c != nil {
			return t, c
		}
	}
	return nil, nil
}

func (m *Meter) again(t *turn) []Row {
	if t == m.open {
		return nil
	}
	t.settle(m.traits, t.row.To.UnixMilli())
	return []Row{t.row}
}

func (m *Meter) takeOption(options []configOption) {
	for _, o := range options {
		var current string
		if o.ID != "model" || json.Unmarshal(o.Current, &current) != nil {
			continue
		}
		if name := labelOf(o.Options, current); name != "" {
			m.option = name
		}
	}
}

func labelOf(options []optionValue, value string) string {
	for _, o := range options {
		if name := labelOf(o.Options, value); name != "" {
			return name
		}
		if o.Value == value {
			return o.Name
		}
	}
	return ""
}

type tokenSum struct {
	sum   *Tokens
	model string
	votes map[string]int64
}

func (m *Meter) sums() map[*turn]*tokenSum {
	out := make(map[*turn]*tokenSum, len(m.turns))
	for _, t := range m.turns {
		out[t] = &tokenSum{model: t.voted, votes: map[string]int64{}}
	}
	for _, r := range m.requests {
		t := m.turnAt(r)
		if t == nil {
			continue
		}
		s := out[t]
		if s.sum == nil {
			s.sum = &Tokens{}
		}
		if r.Sub {
			s.sum.SubFresh += r.Out + r.Fresh
			s.sum.SubReread += r.Reread
			continue
		}
		s.sum.add(Tokens{Requests: 1, Out: r.Out, Fresh: r.Fresh, Reread: r.Reread, Advisor: r.Advisor})
		s.votes[r.Model] += r.Out
	}
	for _, s := range out {
		best := int64(0)
		for id, n := range s.votes {
			if n > best || n == best && n > 0 && id < s.model {
				s.model, best = id, n
			}
		}
	}
	return out
}

func (m *Meter) turnAt(r tagged) *turn {
	at := r.At.UTC().Truncate(time.Millisecond)
	for _, t := range slices.Backward(m.turns) {
		if t.row.ClaudeSession == r.claude && !t.row.From.After(at) {
			return t
		}
	}
	return nil
}

func (t *turn) model() string {
	switch {
	case t.voted != "":
		return ModelLabel(t.voted)
	case t.logged != "":
		return ModelLabel(t.logged)
	case t.option != "":
		return t.option
	}
	return t.row.Model
}

func (t *turn) awaited() bool {
	return slices.ContainsFunc(t.calls, func(c *call) bool { return c.launched && !c.done && !c.lost })
}

func (t *turn) launch(h head, b body, at int64) {
	if b.SessionID == "" || t.byID[b.SessionID] != nil {
		return
	}
	c := &call{id: b.SessionID, name: launchTool, launched: true, parent: h.AgentSession, inner: h.AgentSession != "", from: at, to: at, before: t.last}
	t.byID[c.id] = c
	t.calls = append(t.calls, c)
	t.launches = t.launches || !c.inner
}

func (t *turn) ask(id, call, session string, at int64) {
	t.asks = append(t.asks, &ask{id: id, call: call, span: span{from: at, to: -1}})
	for c := t.byID[session]; c != nil && c.launched; c = t.byID[c.parent] {
		t.asks = append(t.asks, &ask{id: id, call: c.id, span: span{from: at, to: -1}})
	}
}

func (t *turn) mark(kind markKind, at int64) {
	if t.launches {
		t.marks = append(t.marks, mark{at: at, kind: kind})
	}
}

func (t *turn) markUpdate(b body, at int64) {
	switch b.SessionUpdate {
	case "agent_message_chunk":
		t.mark(markText, at)
	case "agent_thought_chunk", "tool_call":
		t.mark(markWork, at)
	case "usage_update":
		t.mark(markUsage, at)
	case "tool_call_update":
		if b.Status == "completed" || b.Status == "failed" {
			t.mark(markWake, at)
		}
	}
}

func (t *turn) pass(kind string, at int64) {
	switch {
	case kind == "usage_update":
		t.asked = at
	case slices.Contains(cycleKinds, kind):
		t.passed = t.asked
	}
}

func (b body) launches() bool {
	return b.SessionUpdate == updateSubagent && b.State.State == "running"
}

func (b body) main(h head) bool {
	return h.AgentSession == "" && b.Meta.ClaudeCode.ParentToolUseID == ""
}

func (t *turn) toolCall(h head, b body, at int64) {
	c := t.byID[b.ToolCallID]
	if c == nil {
		if b.SessionUpdate != "tool_call" || b.ToolCallID == "" {
			return
		}
		c = &call{id: b.ToolCallID, from: at, to: at, before: t.last, kind: b.Kind, name: b.Name}
		c.inner = h.AgentSession != "" || b.Meta.ClaudeCode.ParentToolUseID != ""
		t.byID[c.id] = c
		t.calls = append(t.calls, c)
	}
	if n := b.Meta.ClaudeCode.ToolName; n != "" {
		c.name = n
	}
	if c.done {
		return
	}
	if present(b.RawInput) {
		c.from = at
		c.input(b.RawInput)
	}
	if b.Status == "completed" || b.Status == "failed" {
		c.done, c.to, c.failed = true, at, b.Status == "failed"
		c.tokens = resultTokens(b.RawOutput, b.Content)
		if c.failed {
			t.judge(c, resultText(b.RawOutput, b.Content))
		}
	}
}

func (t *turn) judge(c *call, text string) {
	c.fate = fateOf(text)
	if _, why, ok := strings.Cut(text, hookRefusal); ok && c.fate == shapeNever && strings.HasPrefix(why, SlotRefusal) {
		t.lines = append(t.lines, lineWait{call: c.id, kind: WaitSlot, span: span{from: c.from, to: c.to}})
	}
}

func fateOf(text string) shape {
	switch {
	case strings.HasPrefix(text, stoppedCall):
		return shapeStopped
	case slices.ContainsFunc(lostAnswers, func(lost string) bool { return strings.HasPrefix(text, lost) }):
		return shapeLost
	case strings.HasPrefix(text, hookName) && strings.Contains(text, hookRefusal):
		return shapeNever
	}
	return 0
}

func (c *call) input(raw json.RawMessage) {
	var in struct {
		Command    json.RawMessage `json:"command"`
		Server     string          `json:"server"`
		Tool       string          `json:"tool"`
		Background bool            `json:"run_in_background"`
	}
	if json.Unmarshal(raw, &in) != nil {
		return
	}
	var line string
	var words []string
	if json.Unmarshal(in.Command, &line) != nil && json.Unmarshal(in.Command, &words) == nil && len(words) > 0 {
		line = words[len(words)-1]
	}
	if line != "" {
		c.command = line
	}
	if c.name == "" && in.Server != "" && in.Tool != "" {
		c.name = "mcp__" + in.Server + "__" + in.Tool
	}
	c.background = c.background || in.Background
}

func (c *call) label() string {
	if c.command != "" && (slices.Contains(shellTools, c.name) || c.name == "" && slices.Contains(shellTools, c.kind)) {
		return CommandName(c.command)
	}
	return ToolName("", c.name, c.kind)
}

func parse(line []byte) (head, bool) {
	var h head
	i := bytes.Index(line, payloadKey)
	if i < 0 {
		return h, false
	}
	if json.Unmarshal(append(slices.Clone(line[:i]), '}'), &h) != nil {
		return h, false
	}
	rest := line[i+len(payloadKey):]
	if h.Kind == "session/update" && !worthReading(rest) || !slices.Contains(usedKinds, h.Kind) {
		h.Payload = []byte("{}")
		return h, true
	}
	var tail head
	if json.Unmarshal(append([]byte(`{"payload":`), rest...), &tail) != nil {
		return h, false
	}
	h.Payload, h.AgentSession = tail.Payload, tail.AgentSession
	return h, true
}

func worthReading(rest []byte) bool {
	if !slices.ContainsFunc(usedUpdates, func(mark []byte) bool { return bytes.Contains(rest, mark) }) {
		return false
	}
	return !bytes.Contains(rest, []byte(`"toolResponse":`)) || bytes.Contains(rest, []byte(`"status":"`)) || bytes.Contains(rest, []byte(`"rawInput":`))
}

func present(raw json.RawMessage) bool {
	return len(raw) > 2 && string(raw) != "null"
}

type textBlock struct {
	Text string `json:"text"`
}

func firstText(prompt json.RawMessage) string {
	var blocks []textBlock
	if json.Unmarshal(prompt, &blocks) != nil || len(blocks) == 0 {
		return ""
	}
	return blocks[0].Text
}

func allText(content json.RawMessage) string {
	var blocks []textBlock
	if json.Unmarshal(content, &blocks) != nil {
		return ""
	}
	var b strings.Builder
	for _, x := range blocks {
		b.WriteString(x.Text)
	}
	return b.String()
}

func resultText(raw, content json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil && text != "" {
		return text
	}
	var blocks []struct {
		Content textBlock `json:"content"`
	}
	if json.Unmarshal(content, &blocks) != nil || len(blocks) == 0 {
		return ""
	}
	return blocks[0].Content.Text
}

func resultTokens(raw, content json.RawMessage) int64 {
	var text string
	if json.Unmarshal(raw, &text) == nil && text != "" {
		return textTokens(utf8.RuneCountInString(text))
	}
	var blocks []struct {
		Content struct {
			Text string `json:"text"`
			Data string `json:"data"`
		} `json:"content"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return 0
	}
	chars, pixels := 0, int64(0)
	for _, b := range blocks {
		chars += utf8.RuneCountInString(b.Content.Text)
		pixels += imagePixels(b.Content.Data)
	}
	return textTokens(chars) + pixels/pixelsPerTok
}

func textTokens(chars int) int64 {
	return int64(chars) * tokensPer22 / 22
}

func imagePixels(data string) int64 {
	if data == "" {
		return 0
	}
	data = data[:min(len(data), imageHead)]
	c, _, err := image.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
	if err != nil {
		return 0
	}
	return int64(c.Width) * int64(c.Height)
}
