package codex

import (
	"cmp"
	"encoding/json"
	"path"
	"strings"

	"clubmate/pkg/texts"
	"clubmate/plugins/agents/harness"
)

const (
	subagentMark = ":subagent:"

	statusRunning   = "in_progress"
	statusCompleted = "completed"
	statusFailed    = "failed"
	statusStarting  = "starting"
	statusCancelled = "cancelled"
)

type body = map[string]any

// event is one update of a thread. Thread is the id that the journal knows.
type event struct {
	thread string
	body   any
}

// journal turns the notifications of one App Server into updates in the format of the journal. The mutex of the server guards it.
type journal struct {
	// names has the journal id of each known thread that is not a session itself.
	names map[string]string
	items map[string]*openItem
	// compactions are the open ones of each thread.
	compactions map[string]string
}

// openItem is what already went out for an item that runs.
type openItem struct {
	called  bool
	text    bool
	part    int
	content bool
	// item is a tool as it started.
	item item
}

func newJournal() *journal {
	return &journal{names: map[string]string{}, items: map[string]*openItem{}, compactions: map[string]string{}}
}

func (j *journal) name(thread string) string { return cmp.Or(j.names[thread], thread) }

// threadOf is the Codex id behind a name of the journal.
func threadOf(name string) string {
	if i := strings.LastIndex(name, subagentMark); i >= 0 {
		return name[i+len(subagentMark):]
	}
	return name
}

type notification struct {
	ThreadID     string          `json:"threadId"`
	TurnID       string          `json:"turnId"`
	ItemID       string          `json:"itemId"`
	Delta        string          `json:"delta"`
	SummaryIndex int             `json:"summaryIndex"`
	Item         json.RawMessage `json:"item"`
	Turn         turn            `json:"turn"`
	TokenUsage   tokenUsage      `json:"tokenUsage"`
	ThreadName   string          `json:"threadName"`
	Plan         []struct {
		Step   string `json:"step"`
		Status string `json:"status"`
	} `json:"plan"`

	Message   string          `json:"message"`
	Summary   string          `json:"summary"`
	Details   string          `json:"details"`
	FromModel string          `json:"fromModel"`
	ToModel   string          `json:"toModel"`
	Name      string          `json:"name"`
	Status    json.RawMessage `json:"status"`
	Error     json.RawMessage `json:"error"`
}

// word is a status of one word. A thread sends an object.
func (n notification) word() string {
	var word string
	_ = json.Unmarshal(n.Status, &word)
	return word
}

// translate gives the updates of one notification, in order.
func (j *journal) translate(method string, params json.RawMessage) []event {
	var n notification
	if json.Unmarshal(params, &n) != nil {
		return nil
	}
	thread := j.name(n.ThreadID)
	switch method {
	case "item/started":
		return j.item(thread, n.Item, false)
	case "item/completed":
		return j.item(thread, n.Item, true)
	case "item/agentMessage/delta":
		j.open(n.ItemID).text = true
		return one(thread, chunk(harness.UpdateAgentMessageChunk, n.ItemID, n.Delta))
	case "item/reasoning/summaryTextDelta", "item/reasoning/textDelta":
		return one(thread, chunk(harness.UpdateAgentThoughtChunk, n.ItemID, j.thought(n)))
	case "item/commandExecution/outputDelta":
		j.open(n.ItemID).content = true
		return one(thread, body{"sessionUpdate": harness.UpdateToolCallUpdate, "toolCallId": n.ItemID, "_meta": body{"terminal_output_delta": body{"data": n.Delta, "terminal_id": n.ItemID}}})
	case "item/autoApprovalReview/started", "item/autoApprovalReview/completed":
		return one(thread, guardian(params, strings.HasSuffix(method, "completed")))
	case "turn/started":
		return j.child(n.ThreadID, body{"state": harness.SubagentState{State: harness.SubagentRunning}}, body{"capabilities": harness.SubagentCapabilities{Cancel: &harness.Capability{}}})
	case "turn/completed":
		return append(j.closeCompaction(thread, n), j.child(n.ThreadID, body{"state": harness.SubagentState{State: harness.SubagentIdle, StopReason: childStop(n.Turn.Status)}})...)
	case "turn/plan/updated":
		entries := make([]body, 0, len(n.Plan))
		for _, p := range n.Plan {
			entries = append(entries, body{"content": p.Step, "status": planStatus(p.Status), "priority": "medium"})
		}
		return one(thread, body{"sessionUpdate": harness.UpdatePlan, "entries": entries})
	case "thread/tokenUsage/updated":
		use, known := contextUse(n.TokenUsage)
		if !known {
			return nil
		}
		return one(thread, body{"sessionUpdate": harness.UpdateUsage, "used": use.Used, "size": use.Size})
	case "thread/name/updated":
		if n.ThreadName == "" {
			return nil
		}
		return one(thread, body{"sessionUpdate": harness.UpdateSessionInfo, "title": n.ThreadName})
	}
	return j.notices(method, thread, n)
}

func (j *journal) notices(method, thread string, n notification) []event {
	severity, title, text := "warning", "", ""
	switch method {
	case "warning":
		title = n.Message
	case "configWarning", "deprecationNotice":
		title, text = n.Summary, n.Details
	case "model/rerouted":
		title, text = "Model rerouted", n.FromModel+" → "+n.ToModel
	case noteServer:
		if n.word() != statusFailed {
			return nil
		}
		title = "The MCP server " + n.Name + " did not start"
		_ = json.Unmarshal(n.Error, &text)
	}
	if title == "" || thread == "" {
		return nil
	}
	return one(thread, notice(severity, title, text))
}

func notice(severity, title, text string) body {
	b := body{"sessionUpdate": harness.UpdateNotice, "severity": severity, "title": title}
	if text != "" {
		b["description"] = text
	}
	return b
}

func one(thread string, b any) []event { return []event{{thread: thread, body: b}} }

func chunk(kind, id, text string) body {
	return body{"sessionUpdate": kind, "messageId": id, "content": harness.ContentBlock{Type: "text", Text: text}}
}

func (j *journal) open(id string) *openItem {
	it := j.items[id]
	if it == nil {
		it = &openItem{}
		j.items[id] = it
	}
	return it
}

// thought puts an empty line between the parts of one thought.
func (j *journal) thought(n notification) string {
	it := j.open(n.ItemID)
	gap := it.text && n.SummaryIndex != it.part
	it.text, it.part = true, n.SummaryIndex
	if gap {
		return "\n\n" + n.Delta
	}
	return n.Delta
}

func planStatus(s string) string {
	if s == "inProgress" {
		return statusRunning
	}
	return s
}

func (j *journal) closeCompaction(thread string, n notification) []event {
	id, ok := j.compactions[thread]
	if !ok {
		return nil
	}
	delete(j.compactions, thread)
	up := harness.CompactionUpdate{CompactionID: id, Status: statusFailed}
	if n.Turn.Status == turnInterrupted {
		up.Status = statusCancelled
	} else if n.Turn.Error != nil {
		up.Error = n.Turn.Error.Message
	}
	return one(thread, compaction(up))
}

func compaction(up harness.CompactionUpdate) any {
	return struct {
		harness.UpdateHeader
		harness.CompactionUpdate
	}{harness.UpdateHeader{SessionUpdate: harness.UpdateCompaction}, up}
}

// child tells the thread above about a subagent. A thread that is no subagent has no such update.
func (j *journal) child(thread string, updates ...body) []event {
	name := j.names[thread]
	if name == "" {
		return nil
	}
	root, _, _ := strings.Cut(name, subagentMark)
	out := make([]event, 0, len(updates))
	for _, b := range updates {
		b["sessionUpdate"], b["sessionId"] = harness.UpdateSubagent, name
		out = append(out, event{thread: root, body: b})
	}
	return out
}

func childStop(status string) string {
	switch status {
	case turnInterrupted:
		return harness.StopCancelled
	case turnFailed:
		return "error"
	}
	return harness.StopEndTurn
}

// announce names a subagent before its first event goes out.
func (j *journal) announce(parent, thread, title string) []event {
	root, _, _ := strings.Cut(parent, subagentMark)
	if thread == "" || thread == root || j.names[thread] != "" {
		return nil
	}
	name := root + subagentMark + thread
	j.names[thread] = name
	return one(parent, body{"sessionUpdate": harness.UpdateSubagent, "sessionId": name, "capabilities": body{}, "title": title})
}

// titleOf makes "Cold read" of /root/cold_read.
func titleOf(agentPath string) string {
	words := strings.Fields(strings.NewReplacer("_", " ", "-", " ").Replace(path.Base(agentPath)))
	if len(words) == 0 || agentPath == "" {
		return "Agent"
	}
	words[0] = texts.Upper(words[0])
	return strings.Join(words, " ")
}
