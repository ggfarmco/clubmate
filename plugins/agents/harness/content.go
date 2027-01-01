package harness

import (
	"encoding/json"
	"strconv"
)

// The types of this file are the format of the session journal. The logs on disk and the phones from the App Store read these JSON names, so a name or a type never changes; an adapter turns the events of its protocol into them.

const (
	UpdateUserMessageChunk  = "user_message_chunk"
	UpdateAgentMessageChunk = "agent_message_chunk"
	UpdateAgentThoughtChunk = "agent_thought_chunk"
	UpdateToolCall          = "tool_call"
	UpdateToolCallUpdate    = "tool_call_update"
	UpdatePlan              = "plan"
	UpdateAvailableCommands = "available_commands_update"
	UpdateCurrentMode       = "current_mode_update"
	UpdateConfigOption      = "config_option_update"
	UpdateSessionInfo       = "session_info_update"
	UpdateNotice            = "notice"
	UpdateUsage             = "usage_update"
	UpdateCompaction        = "compaction_update"
	UpdateCompactionChunk   = "compaction_summary_chunk"
	UpdateSubagent          = "subagent_update"
	UpdateSessionMessage    = "session_message"
	UpdateCursor            = "cursor_update"
	UpdateSessionRewound    = "session_rewound"

	SubagentRunning        = "running"
	SubagentRequiresAction = "requires_action"
	SubagentIdle           = "idle"
	SubagentUnknown        = "unknown"

	ConfigSelect         = "select"
	ConfigBoolean        = "boolean"
	CategoryMode         = "mode"
	CategoryModel        = "model"
	CategoryThoughtLevel = "thought_level"

	StopEndTurn   = "end_turn"
	StopCancelled = "cancelled"

	OutcomeSelected  = "selected"
	OutcomeCancelled = "cancelled"
)

// SessionRef is the journal's payload of a stop and of a close.
type SessionRef struct {
	SessionID string `json:"sessionId"`
}

// ModeSet is the journal's payload of a change of the permission mode.
type ModeSet struct {
	SessionID string `json:"sessionId"`
	ModeID    string `json:"modeId"`
}

// SentPrompt is the journal's payload of a prompt.
type SentPrompt struct {
	SessionID string         `json:"sessionId"`
	Prompt    []ContentBlock `json:"prompt"`
}

// UpdateRecord is the journal's payload of an update.
type UpdateRecord struct {
	SessionID string          `json:"sessionId"`
	Update    json.RawMessage `json:"update"`
}

type Capability struct{}

type ModeState struct {
	CurrentModeID  string `json:"currentModeId"`
	AvailableModes []Mode `json:"availableModes"`
}

type Mode struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type ConfigOption struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Description  string          `json:"description,omitempty"`
	Category     string          `json:"category,omitempty"`
	Type         string          `json:"type"`
	CurrentValue json.RawMessage `json:"currentValue"`
	Options      []ConfigChoice  `json:"options,omitempty"`
}

type ConfigChoice struct {
	Value       string         `json:"value,omitempty"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Group       string         `json:"group,omitempty"`
	Options     []ConfigChoice `json:"options,omitempty"`
}

type ConfigOptionUpdate struct {
	ConfigOptions []ConfigOption `json:"configOptions"`
}

type UsageUpdate struct {
	Used int   `json:"used"`
	Size int   `json:"size"`
	Cost *Cost `json:"cost,omitempty"`
}

type Cost struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
}

// Since is what a session spent after it reported last. The reports are running totals; a smaller one says that the count began again.
func (c Cost) Since(last float64) float64 {
	if c.Amount < last {
		return c.Amount
	}
	return c.Amount - last
}

type CompactionUpdate struct {
	CompactionID string         `json:"compactionId"`
	Status       string         `json:"status"`
	Summary      []ContentBlock `json:"summary,omitempty"`
	Error        string         `json:"error,omitempty"`
}

type CompactionSummaryChunk struct {
	CompactionID string       `json:"compactionId"`
	Content      ContentBlock `json:"content"`
}

type ContentBlock struct {
	Type     string                `json:"type"`
	Text     string                `json:"text,omitempty"`
	URI      string                `json:"uri,omitempty"`
	Name     string                `json:"name,omitempty"`
	Data     string                `json:"data,omitempty"`
	MimeType string                `json:"mimeType,omitempty"`
	Resource *TextResourceContents `json:"resource,omitempty"`
}

type TextResourceContents struct {
	URI      string `json:"uri"`
	Text     string `json:"text"`
	MimeType string `json:"mimeType,omitempty"`
}

type UpdateHeader struct {
	SessionUpdate string `json:"sessionUpdate"`
}

type ContentChunk struct {
	Content   ContentBlock `json:"content"`
	MessageID string       `json:"messageId,omitempty"`
}

type CursorUpdate struct {
	CursorID     string              `json:"cursorId"`
	Capabilities *CursorCapabilities `json:"capabilities"`
}

type CursorCapabilities struct {
	Fork *Capability `json:"fork,omitempty"`
}

type SessionRewound struct {
	SessionUpdate string `json:"sessionUpdate"`
	CursorID      string `json:"cursorId"`
	// Thread is the agent thread that the session left. The older cursors belong to it.
	Thread string `json:"thread,omitempty"`
}

type SubagentUpdate struct {
	SessionID   string         `json:"sessionId"`
	Title       *string        `json:"title,omitempty"`
	Description *string        `json:"description,omitempty"`
	State       *SubagentState `json:"state,omitempty"`

	Capabilities *SubagentCapabilities `json:"capabilities,omitempty"`
}

type SubagentCapabilities struct {
	Cancel *Capability `json:"cancel,omitempty"`
}

type SubagentState struct {
	State      string `json:"state"`
	StopReason string `json:"stopReason,omitempty"`
	Error      *Error `json:"error,omitempty"`
}

type SessionMessage struct {
	MessageID          string         `json:"messageId"`
	SenderSessionID    string         `json:"senderSessionId,omitempty"`
	RecipientSessionID string         `json:"recipientSessionId,omitempty"`
	Content            []ContentBlock `json:"content"`
}

type ToolCallHeader struct {
	ToolCallID string `json:"toolCallId"`
	Kind       string `json:"kind,omitempty"`
	Status     string `json:"status,omitempty"`
}

type AvailableCommand struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Input       json.RawMessage `json:"input,omitempty"`
}

type AvailableCommandsUpdate struct {
	AvailableCommands []AvailableCommand `json:"availableCommands"`
}

type CurrentModeUpdate struct {
	CurrentModeID string `json:"currentModeId"`
}

type SessionInfoUpdate struct {
	Title *string `json:"title"`
}

func (o ConfigOption) Current() string {
	if o.Type == ConfigBoolean {
		var on bool
		_ = json.Unmarshal(o.CurrentValue, &on)
		return strconv.FormatBool(on)
	}
	var v string
	_ = json.Unmarshal(o.CurrentValue, &v)
	return v
}

func (o ConfigOption) Valid(value string) bool {
	if o.Type == ConfigBoolean {
		return value == "true" || value == "false"
	}
	_, ok := o.Choice(value)
	return ok
}

func (o ConfigOption) Encode(value string) json.RawMessage {
	raw, _ := json.Marshal(o.wireValue(value))
	return raw
}

func (o ConfigOption) wireValue(value string) any {
	if o.Type == ConfigBoolean {
		return value == "true"
	}
	return value
}

func (o ConfigOption) Choices() []ConfigChoice {
	var out []ConfigChoice
	for _, c := range o.Options {
		if len(c.Options) > 0 {
			out = append(out, c.Options...)
			continue
		}
		out = append(out, c)
	}
	return out
}

func (o ConfigOption) Choice(value string) (ConfigChoice, bool) {
	for _, c := range o.Choices() {
		if c.Value == value {
			return c, true
		}
	}
	return ConfigChoice{}, false
}
