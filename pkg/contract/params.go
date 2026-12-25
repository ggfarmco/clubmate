package contract

import "encoding/json"

type IDParams struct {
	ID string `json:"id"`
}

type WorkspaceParams struct {
	WorkspaceID string `json:"workspaceId"`
}

type UIGetParams struct {
	WorkspaceID string   `json:"workspaceId"`
	Viewer      string   `json:"viewer,omitempty"`
	Slots       []string `json:"slots,omitempty"`
}

type ViewerPairParams struct {
	Viewer  string `json:"viewer"`
	Pairing int64  `json:"pairing"`
}

type CreateWorkspaceParams struct {
	Name  string   `json:"name"`
	Repos []string `json:"repos"`
}

type AddFolderParams struct {
	ID       string `json:"id"`
	Path     string `json:"path"`
	AddedBy  string `json:"addedBy,omitempty"`
	AddedAfk bool   `json:"addedAfk,omitempty"`
}

type FolderParams struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

type SetWorktreeParams struct {
	ID   string `json:"id"`
	Repo string `json:"repo"`
	Path string `json:"path"`
}

type ListSessionsParams struct {
	WorkspaceID string `json:"workspaceId"`
	Owner       string `json:"owner"`
}

type KillResult struct {
	Killed []int `json:"killed"`
}

type RegisterProcessParams struct {
	WorkspaceID string `json:"workspaceId"`
	PID         int    `json:"pid"`
	Label       string `json:"label"`
	Agent       bool   `json:"agent,omitempty"`
}

type ProcessSessionsParams struct {
	PID      int      `json:"pid"`
	Sessions []string `json:"sessions"`
}

type PIDParams struct {
	PID int `json:"pid"`
}

type SubscribeParams struct {
	Pattern string `json:"pattern"`
	After   int64  `json:"after"`
}

type Subscription struct {
	Subscription string `json:"subscription"`
}

type ReadBusParams struct {
	Pattern string `json:"pattern"`
	After   int64  `json:"after"`
	Limit   int    `json:"limit"`
}

type WatchParams struct {
	Watch string `json:"watch"`
}

type FSChange struct {
	Watch       string   `json:"watch"`
	WorkspaceID string   `json:"workspaceId"`
	Paths       []string `json:"paths"`
	Overflow    bool     `json:"overflow"`
}

type StorageKeyParams struct {
	Key string `json:"key"`
}

type StorageListParams struct {
	Prefix string `json:"prefix"`
}

type StorageValue struct {
	Value json.RawMessage `json:"value"`
	Found bool            `json:"found"`
}

type StorageKeys struct {
	Keys []string `json:"keys"`
}

type RenderParams struct {
	WorkspaceID string          `json:"workspaceId"`
	Viewer      string          `json:"viewer,omitempty"`
	Slot        string          `json:"slot"`
	Tree        json.RawMessage `json:"tree,omitempty"`
	Base        int64           `json:"base,omitempty"`
	Delta       json.RawMessage `json:"delta,omitempty"`
}

type SlotParams struct {
	WorkspaceID string `json:"workspaceId"`
	Viewer      string `json:"viewer,omitempty"`
	Slot        string `json:"slot"`
}

type ApproveParams struct {
	WorkspaceID string            `json:"workspaceId"`
	Title       string            `json:"title"`
	Command     string            `json:"command"`
	Args        map[string]string `json:"args"`
	Body        string            `json:"body,omitempty"`
}

type RenderBoardParams struct {
	WorkspaceID string `json:"workspaceId"`
	Path        string `json:"path"`
	Root        string `json:"root"`
	Width       int    `json:"width"`
	Height      int    `json:"height,omitempty"`
	MaxBytes    int    `json:"maxBytes"`
}

type PhoneFile struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
}

type PhoneReport struct {
	Text       string      `json:"text"`
	DeviceID   string      `json:"deviceId"`
	Device     string      `json:"device"`
	Model      string      `json:"model"`
	AppVersion string      `json:"appVersion"`
	Mac        bool        `json:"mac"`
	Files      []PhoneFile `json:"files"`
}

type Notification struct {
	WorkspaceID string            `json:"workspaceId"`
	Session     string            `json:"session,omitempty"`
	Collapse    string            `json:"collapse,omitempty"`
	Title       string            `json:"title,omitempty"`
	Message     string            `json:"message"`
	Kind        string            `json:"kind,omitempty"`
	Quiet       bool              `json:"quiet,omitempty"`
	Always      bool              `json:"always,omitempty"`
	Request     string            `json:"request,omitempty"`
	Source      string            `json:"source,omitempty"`
	MacMessage  string            `json:"macMessage,omitempty"`
	Listed      bool              `json:"listed,omitempty"`
	Open        *NotificationOpen `json:"open,omitempty"`
}

type NotificationOpen struct {
	Section string `json:"section"`
	Page    string `json:"page"`
}

type FrameAckParams struct {
	Subscription string `json:"subscription"`
	Rev          int64  `json:"rev"`
}

type LegacySeed struct {
	WorkspaceID string `json:"workspaceId"`
	Slot        string `json:"slot"`
	Row         string `json:"row"`
}

type FocusParams struct {
	WorkspaceID string `json:"workspaceId"`
	Section     string `json:"section"`
	Slot        string `json:"slot"`
	Field       bool   `json:"field,omitempty"`
	Node        string `json:"node,omitempty"`
	OpenedFor   string `json:"openedFor,omitempty"`
	Root        string `json:"root,omitempty"`
	Viewer      string `json:"viewer,omitempty"`
}
