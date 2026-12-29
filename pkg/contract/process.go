package contract

import "time"

type ProcessInfo struct {
	PID       int       `json:"pid"`
	PPID      int       `json:"ppid"`
	PGID      int       `json:"pgid"`
	Comm      string    `json:"comm"`
	Args      []string  `json:"args"`
	StartTime time.Time `json:"startTime"`
	RSSKiB    int64     `json:"rssKiB"`
	CPU       float64   `json:"cpu"`
}

type ProcessNode struct {
	Process   ProcessInfo `json:"process"`
	SessionID string      `json:"sessionId"`
	Orphan    bool        `json:"orphan"`
	Duplicate bool        `json:"duplicate"`
}

type ProcessRoot struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	Label       string `json:"label"`
	Owner       string `json:"owner"`
	PID         int    `json:"pid"`
	Ended       bool   `json:"ended"`
}

// ProcessRef is one process: the start time tells it from a later one with the same pid.
type ProcessRef struct {
	PID   int       `json:"pid"`
	Start time.Time `json:"startTime"`
}

type KillRequest struct {
	PIDs []int `json:"pids"`
	// Processes names the targets with their start times, in place of PIDs. One that is not the same process now refuses the whole request.
	Processes   []ProcessRef `json:"processes,omitempty"`
	SessionID   string       `json:"sessionId"`
	WorkspaceID string       `json:"workspaceId"`
	OrphansOnly bool         `json:"orphansOnly"`
}
