package claudehooks

import "slices"

type Source string

const (
	SourceUser     Source = "user"
	SourceProject  Source = "project"
	SourceLocal    Source = "local"
	SourceManaged  Source = "managed"
	SourcePlugin   Source = "plugin"
	SourceClubmate Source = "clubmate"
)

const (
	KindCommand = "command"
	KindPrompt  = "prompt"
	KindHTTP    = "http"
	KindMCPTool = "mcp_tool"
	KindAgent   = "agent"
)

var Events = []string{
	"SessionStart", "Setup", "UserPromptSubmit", "UserPromptExpansion", "PreSkillShellCommand",
	"PreToolUse", "PermissionRequest", "PermissionDenied", "PostToolUse", "PostToolUseFailure",
	"PostToolBatch", "Notification", "MessageDisplay", "SubagentStart", "SubagentStop",
	"TaskCreated", "TaskCompleted", "Stop", "StopFailure", "Interrupt", "TeammateIdle",
	"InstructionsLoaded", "ConfigChange", "CwdChanged", "DirectoryAdded", "FileChanged",
	"WorktreeCreate", "WorktreeRemove", "PreCompact", "PostCompact", "PreModelSwitch",
	"PostModelSwitch", "Elicitation", "ElicitationResult", "SessionEnd",
}

var noMatcher = []string{
	"UserPromptSubmit", "PostToolBatch", "Stop", "TeammateIdle", "TaskCreated", "TaskCompleted",
	"WorktreeCreate", "WorktreeRemove", "MessageDisplay", "CwdChanged",
}

var matcherHints = map[string]string{
	"SessionStart":         "startup · resume · clear · compact · fork",
	"Setup":                "init · maintenance",
	"SessionEnd":           "clear · resume · logout · prompt_input_exit · other",
	"Notification":         "notification type, e.g. permission_prompt · idle_prompt",
	"SubagentStart":        "agent type",
	"SubagentStop":         "agent type",
	"PreCompact":           "manual · auto",
	"PostCompact":          "manual · auto",
	"PreModelSwitch":       "model name",
	"PostModelSwitch":      "model name",
	"ConfigChange":         "user_settings · project_settings · local_settings · policy_settings · skills",
	"DirectoryAdded":       "slash_command · register_repo_root",
	"FileChanged":          "file names, e.g. .envrc|.env",
	"StopFailure":          "rate_limit · authentication_failed · billing_error · server_error · …",
	"Interrupt":            "user · session · system",
	"InstructionsLoaded":   "session_start · nested_traversal · path_glob_match · include · compact",
	"UserPromptExpansion":  "command name",
	"PreSkillShellCommand": "Bash · PowerShell",
	"Elicitation":          "MCP server name",
	"ElicitationResult":    "MCP server name",
}

func TakesMatcher(event string) bool {
	return !slices.Contains(noMatcher, event)
}

func MatcherHint(event string) string {
	if !TakesMatcher(event) {
		return ""
	}
	if hint, ok := matcherHints[event]; ok {
		return hint
	}
	return "tool name"
}

func Editable(kind string) bool {
	return kind == KindCommand || kind == KindPrompt
}
