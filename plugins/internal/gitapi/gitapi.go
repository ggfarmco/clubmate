package gitapi

import "time"

const BaseNone = "none"

type WorktreeState struct {
	Path     string   `json:"path"`
	Changes  string   `json:"changes,omitempty"`
	Dirty    int      `json:"dirty"`
	Unpushed int      `json:"unpushed"`
	Ignored  int      `json:"ignored"`
	Secrets  []string `json:"secrets,omitempty"`
	Orphans  int      `json:"orphans"`
	Nested   int      `json:"nested"`
	Tip      string   `json:"tip,omitempty"`
	Merged   bool     `json:"merged"`
	Landed   bool     `json:"landed"`
	Remote   bool     `json:"remote"`
	Locked   bool     `json:"locked,omitempty"`
	LockWhy  string   `json:"lockWhy,omitempty"`
	Error    string   `json:"error,omitempty"`
}

type FoundRepos struct {
	Path    string      `json:"path"`
	Repo    bool        `json:"repo"`
	Repos   []FoundRepo `json:"repos"`
	Partial bool        `json:"partial"`
}

type FoundRepo struct {
	Path       string    `json:"path"`
	Name       string    `json:"name"`
	LastCommit time.Time `json:"lastCommit,omitzero"`
}

type HooksState struct {
	Repo       string       `json:"repo"`
	NeedsTrust bool         `json:"needsTrust"`
	Changed    []string     `json:"changed"`
	Scripts    []HookScript `json:"scripts"`
}

type HookScript struct {
	Event   string   `json:"event"`
	Path    string   `json:"path"`
	Legacy  bool     `json:"legacy"`
	Trusted bool     `json:"trusted"`
	LastRun *HookRun `json:"lastRun"`
}

type HookRun struct {
	At     time.Time `json:"at"`
	Status string    `json:"status"`
	Tail   string    `json:"tail,omitempty"`
}

type LocalHookArgs struct {
	Workspace string            `json:"workspace"`
	Event     string            `json:"event"`
	Dir       string            `json:"dir"`
	Env       map[string]string `json:"env"`
}

type Landed struct {
	Workspace string `json:"workspace"`
	Repo      string `json:"repo"`
	Branch    string `json:"branch"`
	Into      string `json:"into"`
	Commit    string `json:"commit"`
	Session   string `json:"session,omitempty"`
	Subject   string `json:"subject,omitempty"`
	Default   bool   `json:"default,omitempty"`
}

const (
	GitOffline   = "offline"
	GitSignedOut = "signedOut"
	GitOther     = "other"

	PushNoReceipt = "noReceipt"
	PushDirty     = "dirty"
	PushBehind    = "behind"
	PushHook      = "hook"
	PushNoAccess  = "noAccess"
)

type Pushed struct {
	Tip  string `json:"tip,omitempty"`
	Kind string `json:"kind,omitempty"`
	Text string `json:"text,omitempty"`
}
