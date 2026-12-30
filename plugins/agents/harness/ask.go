package harness

import "encoding/json"

const (
	QuestionForm = "form"
	QuestionURL  = "url"

	AnswerAccept  = "accept"
	AnswerDecline = "decline"
	AnswerCancel  = "cancel"

	// OwnAnswerSuffix makes the key of the text field for the user's own answer from the key of a choice.
	OwnAnswerSuffix = "_custom"
)

type PermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

// PermissionRequest is a question of the agent about one tool call.
type PermissionRequest struct {
	// ID names the request until Events.Withdrawn takes it back.
	ID string `json:"-"`
	// Record is the request as the agent sent it, for the journal. An adapter of another protocol leaves it empty.
	Record json.RawMessage `json:"-"`

	SessionID string             `json:"sessionId"`
	ToolCall  json.RawMessage    `json:"toolCall"`
	Options   []PermissionOption `json:"options"`
}

// Params is what the journal keeps of the request.
func (r PermissionRequest) Params() json.RawMessage { return recordOf(r.Record, r) }

type PermissionOutcome struct {
	Outcome  string `json:"outcome"`
	OptionID string `json:"optionId,omitempty"`
}

// Question is a form or a link that the user answers. In a form the description of a field is the question and its title a short name for it.
// The user sees the title of a choice only when the form has more than one question.
type Question struct {
	// ID and Record are as in PermissionRequest.
	ID     string          `json:"-"`
	Record json.RawMessage `json:"-"`

	SessionID       string          `json:"sessionId,omitempty"`
	ToolCallID      string          `json:"toolCallId,omitempty"`
	Mode            string          `json:"mode"`
	Message         string          `json:"message"`
	RequestedSchema json.RawMessage `json:"requestedSchema,omitempty"`
	URL             string          `json:"url,omitempty"`
	ElicitationID   string          `json:"elicitationId,omitempty"`
}

// Params is what the journal keeps of the question.
func (q Question) Params() json.RawMessage { return recordOf(q.Record, q) }

type Answer struct {
	Action  string         `json:"action"`
	Content map[string]any `json:"content,omitempty"`
}

func recordOf(record json.RawMessage, v any) json.RawMessage {
	if len(record) > 0 {
		return record
	}
	raw, _ := json.Marshal(v)
	return raw
}
