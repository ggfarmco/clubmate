package claude

// SessionMeta is the _meta of a request that opens a session of claude-agent-acp.
type SessionMeta struct {
	ClaudeCode   CodeMeta          `json:"claudeCode"`
	SystemPrompt *SystemPromptMeta `json:"systemPrompt,omitempty"`
}

type SystemPromptMeta struct {
	Append string `json:"append"`
}

type CodeMeta struct {
	Options Options `json:"options"`
}

type Options struct {
	Env             map[string]string  `json:"env,omitempty"`
	Settings        *Settings          `json:"settings,omitempty"`
	DisallowedTools []string           `json:"disallowedTools,omitempty"`
	SettingSources  []string           `json:"settingSources,omitzero"`
	StrictMcpConfig bool               `json:"strictMcpConfig,omitempty"`
	Plugins         []Plugin           `json:"plugins,omitempty"`
	Tools           []string           `json:"tools,omitempty"`
	MaxTurns        int                `json:"maxTurns,omitempty"`
	ExtraArgs       map[string]*string `json:"extraArgs,omitempty"`

	AskWhenAutoModeCannotCheck *bool `json:"askWhenAutoModeCannotCheck,omitempty"`
}

type Plugin struct {
	Type string `json:"type"`
	Path string `json:"path"`
}

type Settings struct {
	Permissions               *Permissions    `json:"permissions,omitempty"`
	DisableAllHooks           *bool           `json:"disableAllHooks,omitempty"`
	EnabledPlugins            map[string]bool `json:"enabledPlugins,omitempty"`
	DisableClaudeAiConnectors bool            `json:"disableClaudeAiConnectors,omitempty"`
}

type Permissions struct {
	Allow []string `json:"allow"`
}
