package contract

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

const (
	TopicPluginChanged    = "plugin.changed"
	TopicWorkspaceCreated = "workspace.created"
	TopicWorkspaceUpdated = "workspace.updated"
	TopicWorkspaceDeleted = "workspace.deleted"
	TopicSessionCreated   = "session.created"
	TopicSessionExited    = "session.exited"
	TopicSessionKilled    = "session.killed"
	TopicSessionRemoved   = "session.removed"
	TopicUIOpened         = "ui.opened"
	TopicUIIdle           = "ui.idle"
	TopicUISection        = "ui.section"
	TopicUIScreen         = "ui.screen"
	TopicUINeeds          = "ui.needs"
	TopicRemoteWatching   = "remote.watching"
	TopicClientState      = "client.state"
	TopicFolderAdded      = "workspace.folder.added"
)

type Event struct {
	Seq       int64           `json:"seq"`
	Topic     string          `json:"topic"`
	Source    string          `json:"source"`
	Time      time.Time       `json:"time"`
	Workspace string          `json:"workspace,omitempty"`
	Payload   json.RawMessage `json:"payload"`
}

type WorkspaceChanged struct {
	Workspace string    `json:"workspace"`
	Info      Workspace `json:"info"`
}

type WorkspaceDeleted struct {
	Workspace string `json:"workspace"`
}

type FolderAdded struct {
	Workspace string `json:"workspace"`
	Path      string `json:"path"`
	AddedBy   string `json:"addedBy,omitempty"`
}

type SessionCreated struct {
	Session TerminalSession `json:"session"`
}

type SessionExited struct {
	ID        string       `json:"id"`
	Workspace string       `json:"workspace"`
	Owner     string       `json:"owner"`
	State     SessionState `json:"state"`
	ExitCode  *int         `json:"exitCode"`
}

type SessionGone struct {
	ID string `json:"id"`
}

type UIPresence struct {
	Workspace string `json:"workspace"`
}

const (
	OpenedForEdit   = "edit"
	OpenedForReview = "review"
)

type UISection struct {
	Workspace string `json:"workspace"`
	Section   string `json:"section"`
	OpenedFor string `json:"openedFor"`
}

type UIScreen struct {
	Workspace      string   `json:"workspace"`
	Section        string   `json:"section"`
	OnScreen       []string `json:"onScreen"`
	Behind         []string `json:"behind,omitempty"`
	Keys           string   `json:"keys,omitempty"`
	Split          string   `json:"split,omitempty"`
	ScratchRoot    string   `json:"scratchRoot,omitempty"`
	ScratchSession string   `json:"scratchSession,omitempty"`
	Typing         bool     `json:"typing,omitempty"`
	Views          []string `json:"views,omitempty"`
	ViewsBehind    []string `json:"viewsBehind,omitempty"`
	ViewsKeys      string   `json:"viewsKeys,omitempty"`
	Launch         string   `json:"launch,omitempty"`
}

const (
	ScreenSession = "session:"
	ScreenPage    = "page:"
	ScreenNvim    = "nvim:"
)

func (s UIScreen) Known() bool {
	return len(s.OnScreen) > 0 || s.Keys != ""
}

func (s UIScreen) Has(item string) bool {
	return slices.Contains(s.OnScreen, item)
}

func (s UIScreen) HasPrefix(prefix string) bool {
	return slices.ContainsFunc(s.OnScreen, func(item string) bool { return strings.HasPrefix(item, prefix) })
}

func (s UIScreen) ShowsPage(plugin string) bool {
	return s.Has(ScreenPage + plugin)
}

func (s UIScreen) KeysIn(session string) bool {
	return session != "" && s.Keys == ScreenSession+session
}

type RemoteWatching struct {
	Workspace string   `json:"workspace"`
	Sections  []string `json:"sections"`
}
