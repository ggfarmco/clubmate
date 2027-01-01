package codex

import "encoding/json"

// The parts of the App Server protocol that the adapter reads and writes. TestSchema checks the names against the schema of a Codex.

const (
	methodInitialize    = "initialize"
	methodInitialized   = "initialized"
	methodConfigRead    = "config/read"
	methodModels        = "model/list"
	methodThreadStart   = "thread/start"
	methodThreadResume  = "thread/resume"
	methodThreadFork    = "thread/fork"
	methodThreadSet     = "thread/settings/update"
	methodThreadTurns   = "thread/turns/list"
	methodThreadCompact = "thread/compact/start"
	methodThreadLeave   = "thread/unsubscribe"
	methodThreadDelete  = "thread/delete"
	methodTurnStart     = "turn/start"
	methodTurnSteer     = "turn/steer"
	methodTurnInterrupt = "turn/interrupt"
	methodAccount       = "account/read"
	methodHooks         = "hooks/list"
	methodLimits        = "account/rateLimits/read"
	methodLogin         = "account/login/start"
	methodLoginCancel   = "account/login/cancel"

	noteHookEnd     = "hook/completed"
	noteItemStarted = "item/started"
	noteItemEnd     = "item/completed"

	noteResolved = "serverRequest/resolved"
	noteServer   = "mcpServer/startupStatus/updated"
	noteLimits   = "account/rateLimits/updated"
	noteLogin    = "account/login/completed"
	noteAccount  = "account/updated"

	turnCompleted   = "completed"
	turnInterrupted = "interrupted"
	turnFailed      = "failed"
)

type initializeParams struct {
	ClientInfo   clientInfo         `json:"clientInfo"`
	Capabilities clientCapabilities `json:"capabilities"`
}

type clientInfo struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Version string `json:"version"`
}

type clientCapabilities struct {
	ExperimentalAPI    bool `json:"experimentalApi"`
	RequestAttestation bool `json:"requestAttestation"`
}

// access is the three fields that make a permission mode. They always go together.
type access struct {
	ApprovalPolicy    any    `json:"approvalPolicy,omitempty"`
	ApprovalsReviewer string `json:"approvalsReviewer,omitempty"`
	// Sandbox is for a thread that opens, SandboxPolicy for an open one.
	Sandbox       string         `json:"sandbox,omitempty"`
	SandboxPolicy *sandboxPolicy `json:"sandboxPolicy,omitempty"`
}

type sandboxPolicy struct {
	Type          string   `json:"type"`
	WritableRoots []string `json:"writableRoots,omitempty"`
	NetworkAccess *bool    `json:"networkAccess,omitempty"`
	ExcludeTmpdir *bool    `json:"excludeTmpdirEnvVar,omitempty"`
	ExcludeTmp    *bool    `json:"excludeSlashTmp,omitempty"`
}

// openParams are of thread/start, thread/resume and thread/fork.
type openParams struct {
	access
	ThreadID              string         `json:"threadId,omitempty"`
	Cwd                   string         `json:"cwd"`
	Model                 string         `json:"model,omitempty"`
	Config                map[string]any `json:"config"`
	DeveloperInstructions string         `json:"developerInstructions,omitempty"`
	ExcludeTurns          bool           `json:"excludeTurns,omitempty"`
}

type openResult struct {
	Thread struct {
		ID string `json:"id"`
	} `json:"thread"`
	Model             string          `json:"model"`
	ReasoningEffort   string          `json:"reasoningEffort"`
	ApprovalPolicy    json.RawMessage `json:"approvalPolicy"`
	ApprovalsReviewer string          `json:"approvalsReviewer"`
	Sandbox           sandboxPolicy   `json:"sandbox"`
	// Collaboration comes only with thread/resume.
	Collaboration collaboration `json:"collaborationMode"`
}

// collaboration is how Codex works in the next turns: it plans, or it does the work.
type collaboration struct {
	Mode     string                `json:"mode"`
	Settings collaborationSettings `json:"settings"`
}

type collaborationSettings struct {
	Model  string  `json:"model"`
	Effort *string `json:"reasoning_effort"`
	// Instructions are always null: Codex then takes its own text for the mode.
	Instructions *string `json:"developer_instructions"`
}

type settingsParams struct {
	access
	ThreadID      string         `json:"threadId"`
	Model         string         `json:"model,omitempty"`
	Effort        string         `json:"effort,omitempty"`
	Collaboration *collaboration `json:"collaborationMode,omitempty"`
}

type turnStartParams struct {
	access
	ThreadID string      `json:"threadId"`
	ClientID string      `json:"clientUserMessageId,omitempty"`
	Input    []userInput `json:"input"`
	Model    string      `json:"model,omitempty"`
	Effort   string      `json:"effort,omitempty"`
	Summary  string      `json:"summary,omitempty"`
}

type turnSteerParams struct {
	ThreadID string      `json:"threadId"`
	ClientID string      `json:"clientUserMessageId,omitempty"`
	Input    []userInput `json:"input"`
	Expected string      `json:"expectedTurnId"`
}

type hooksParams struct {
	Cwds []string `json:"cwds"`
}

type hooksResult struct {
	Data []struct {
		Hooks    []hookEntry `json:"hooks"`
		Warnings []string    `json:"warnings"`
	} `json:"data"`
}

// hookEntry is one hook that Codex found. Source is the config that names it.
type hookEntry struct {
	Key     string `json:"key"`
	Command string `json:"command"`
	Source  string `json:"source"`
	Hash    string `json:"currentHash"`
}

type hookEnd struct {
	Run struct {
		ID     string `json:"id"`
		Source string `json:"source"`
		Status string `json:"status"`
	} `json:"run"`
}

type turnRef struct {
	ThreadID string `json:"threadId"`
	TurnID   string `json:"turnId"`
}

type threadRef struct {
	ThreadID string `json:"threadId"`
}

type turnsListParams struct {
	ThreadID  string `json:"threadId"`
	Limit     int    `json:"limit"`
	ItemsView string `json:"itemsView"`
}

type turnsList struct {
	Data []turn `json:"data"`
}

type userInput struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	URL  string `json:"url,omitempty"`
}

type turn struct {
	ID     string     `json:"id"`
	Status string     `json:"status"`
	Error  *turnError `json:"error"`
	Items  []turnItem `json:"items"`
}

type turnItem struct {
	Type     string `json:"type"`
	ClientID string `json:"clientId"`
}

type turnError struct {
	Message           string          `json:"message"`
	CodexErrorInfo    json.RawMessage `json:"codexErrorInfo"`
	AdditionalDetails string          `json:"additionalDetails,omitempty"`
}

type model struct {
	ID            string   `json:"id"`
	Model         string   `json:"model"`
	DisplayName   string   `json:"displayName"`
	Description   string   `json:"description"`
	Hidden        bool     `json:"hidden"`
	Efforts       []effort `json:"supportedReasoningEfforts"`
	DefaultEffort string   `json:"defaultReasoningEffort"`
	Default       bool     `json:"isDefault"`
}

type effort struct {
	Effort      string `json:"reasoningEffort"`
	Description string `json:"description"`
}
