package acp

import (
	"encoding/json"

	"clubmate/plugins/agents/harness"
)

const (
	ProtocolVersion = 1

	MethodInitialize        = "initialize"
	MethodAuthenticate      = "authenticate"
	MethodSessionNew        = "session/new"
	MethodSessionResume     = "session/resume"
	MethodSessionFork       = "session/fork"
	MethodSessionPrompt     = "session/prompt"
	MethodSessionCancel     = "session/cancel"
	MethodSessionClose      = "session/close"
	MethodSessionDelete     = "session/delete"
	MethodSessionSetMode    = "session/set_mode"
	MethodSessionSetConfig  = "session/set_config_option"
	MethodSessionUpdate     = "session/update"
	MethodRequestPermission = "session/request_permission"
	MethodCancelRequest     = "$/cancel_request"
	MethodSessionSteering   = "_session/steering"
)

const (
	MethodElicitationCreate   = "elicitation/create"
	MethodElicitationComplete = "elicitation/complete"
)

type Implementation struct {
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Version string `json:"version"`
}

type InitializeRequest struct {
	ProtocolVersion    int                `json:"protocolVersion"`
	ClientCapabilities ClientCapabilities `json:"clientCapabilities"`
	ClientInfo         *Implementation    `json:"clientInfo,omitempty"`
}

type ClientCapabilities struct {
	FS       FileSystemCapabilities    `json:"fs"`
	Terminal bool                      `json:"terminal"`
	Session  ClientSessionCapabilities `json:"session"`
	Auth     *AuthCapabilities         `json:"auth,omitempty"`

	Elicitation *ElicitationCapabilities `json:"elicitation,omitempty"`
	Subagents   *harness.Capability      `json:"subagents,omitempty"`
}

type ElicitationCapabilities struct {
	Form *harness.Capability `json:"form,omitempty"`
	URL  *harness.Capability `json:"url,omitempty"`
}

type AuthCapabilities struct {
	Terminal bool `json:"terminal"`
}

type AuthenticateRequest struct {
	MethodID string `json:"methodId"`
}

type FileSystemCapabilities struct {
	ReadTextFile  bool `json:"readTextFile"`
	WriteTextFile bool `json:"writeTextFile"`
}

type ClientSessionCapabilities struct {
	Notices       *harness.Capability        `json:"notices,omitempty"`
	Compaction    *harness.Capability        `json:"compaction,omitempty"`
	ConfigOptions *ConfigOptionsCapabilities `json:"configOptions,omitempty"`
	Cursors       *harness.Capability        `json:"cursors,omitempty"`
}

type ConfigOptionsCapabilities struct {
	Boolean *harness.Capability `json:"boolean,omitempty"`
}

type InitializeResponse struct {
	ProtocolVersion   int               `json:"protocolVersion"`
	AgentCapabilities AgentCapabilities `json:"agentCapabilities"`
	AuthMethods       []json.RawMessage `json:"authMethods,omitempty"`
	AgentInfo         *Implementation   `json:"agentInfo,omitempty"`
	Meta              *InitializeMeta   `json:"_meta,omitempty"`
}

type InitializeMeta struct {
	Steering SteeringMeta `json:"steering"`
}

type SteeringMeta struct {
	Supported bool `json:"supported"`
}

const (
	SteerInjected       = "injected"
	SteerPromptRequired = "promptRequired"
)

type SteerRequest struct {
	SessionID string                 `json:"sessionId"`
	Prompt    []harness.ContentBlock `json:"prompt"`
	Meta      SteerMeta              `json:"_meta"`
}

type SteerMeta struct {
	Steering SteerBehavior `json:"steering"`
}

type SteerBehavior struct {
	IdleBehavior string `json:"idleBehavior"`
}

type SteerResponse struct {
	Outcome string `json:"outcome"`
	Reason  string `json:"reason,omitempty"`
}

func NewSteerRequest(sessionID string, prompt []harness.ContentBlock) SteerRequest {
	return SteerRequest{SessionID: sessionID, Prompt: prompt, Meta: SteerMeta{Steering: SteerBehavior{IdleBehavior: SteerPromptRequired}}}
}

type AgentCapabilities struct {
	LoadSession         bool                `json:"loadSession,omitempty"`
	PromptCapabilities  PromptCapabilities  `json:"promptCapabilities"`
	SessionCapabilities SessionCapabilities `json:"sessionCapabilities"`
}

type PromptCapabilities struct {
	Image           bool `json:"image,omitempty"`
	Audio           bool `json:"audio,omitempty"`
	EmbeddedContext bool `json:"embeddedContext,omitempty"`
}

type SessionCapabilities struct {
	List                  *harness.Capability `json:"list,omitempty"`
	Resume                *harness.Capability `json:"resume,omitempty"`
	Close                 *harness.Capability `json:"close,omitempty"`
	Delete                *harness.Capability `json:"delete,omitempty"`
	AdditionalDirectories *harness.Capability `json:"additionalDirectories,omitempty"`
	Fork                  *harness.Capability `json:"fork,omitempty"`
}

type NewSessionRequest struct {
	Cwd                   string              `json:"cwd"`
	AdditionalDirectories []string            `json:"additionalDirectories,omitempty"`
	McpServers            []harness.McpServer `json:"mcpServers"`
	SystemPrompt          *SystemPrompt       `json:"systemPrompt,omitempty"`
	Meta                  any                 `json:"_meta,omitempty"`
}

type SystemPrompt struct {
	Mode    string                 `json:"mode"`
	Content []harness.ContentBlock `json:"content"`
}

func AppendSystemPrompt(text string) *SystemPrompt {
	return &SystemPrompt{Mode: "append", Content: []harness.ContentBlock{{Type: "text", Text: text}}}
}

type NewSessionResponse struct {
	SessionID     string                 `json:"sessionId"`
	Modes         *harness.ModeState     `json:"modes,omitempty"`
	ConfigOptions []harness.ConfigOption `json:"configOptions,omitempty"`
}

type ResumeSessionRequest struct {
	SessionID             string              `json:"sessionId"`
	Cwd                   string              `json:"cwd"`
	AdditionalDirectories []string            `json:"additionalDirectories,omitempty"`
	McpServers            []harness.McpServer `json:"mcpServers"`
	SystemPrompt          *SystemPrompt       `json:"systemPrompt,omitempty"`
	Meta                  any                 `json:"_meta,omitempty"`
}

type ForkSessionRequest struct {
	SessionID             string              `json:"sessionId"`
	Cwd                   string              `json:"cwd"`
	AdditionalDirectories []string            `json:"additionalDirectories,omitempty"`
	McpServers            []harness.McpServer `json:"mcpServers"`
	SystemPrompt          *SystemPrompt       `json:"systemPrompt,omitempty"`
	Meta                  any                 `json:"_meta,omitempty"`
	// CursorID cuts the copy before a session cursor. It is empty for a copy of the whole session.
	CursorID string `json:"cursorId,omitempty"`
}

type ForkSessionResponse = NewSessionResponse

type ResumeSessionResponse struct {
	Modes         *harness.ModeState     `json:"modes,omitempty"`
	ConfigOptions []harness.ConfigOption `json:"configOptions,omitempty"`
}

type SetSessionConfigOptionRequest struct {
	SessionID string `json:"sessionId"`
	ConfigID  string `json:"configId"`
	Type      string `json:"type,omitempty"`
	Value     any    `json:"value"`
}

type SetSessionConfigOptionResponse struct {
	ConfigOptions []harness.ConfigOption `json:"configOptions"`
}

type SessionRequest struct {
	SessionID string `json:"sessionId"`
}

type SetSessionModeRequest struct {
	SessionID string `json:"sessionId"`
	ModeID    string `json:"modeId"`
}

type PromptRequest struct {
	SessionID string                 `json:"sessionId"`
	Prompt    []harness.ContentBlock `json:"prompt"`
}

type PromptResponse struct {
	StopReason string       `json:"stopReason"`
	Usage      *PromptUsage `json:"usage,omitempty"`
}

// PromptUsage is the tokens of the turn that ended, not of the session.
type PromptUsage struct {
	InputTokens       int `json:"inputTokens"`
	OutputTokens      int `json:"outputTokens"`
	CachedReadTokens  int `json:"cachedReadTokens"`
	CachedWriteTokens int `json:"cachedWriteTokens"`
}

type CancelRequestNotification struct {
	RequestID json.RawMessage `json:"requestId"`
}

type RequestPermissionResponse struct {
	Outcome harness.PermissionOutcome `json:"outcome"`
}

type CompleteElicitationNotification struct {
	ElicitationID string `json:"elicitationId"`
}
