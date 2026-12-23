package editorapi

import "clubmate/plugins/internal/agentsapi"

const (
	TopicFile   = "editor-nvim.file"
	TopicReview = "editor-nvim.review"
	TopicReady  = "editor-nvim.ready"
)

type File struct {
	Workspace string `json:"workspace"`
	Root      string `json:"root"`
	Path      string `json:"path"`
}

type Selection struct {
	Path      string `json:"path" msgpack:"path"`
	StartLine int    `json:"startLine" msgpack:"startLine"`
	EndLine   int    `json:"endLine" msgpack:"endLine"`
	Text      string `json:"text" msgpack:"text"`
}

type Review struct {
	WorkspaceID string         `json:"workspaceId"`
	ID          string         `json:"id"`
	Worktree    string         `json:"worktree"`
	Base        string         `json:"base"`
	Head        string         `json:"head"`
	Opener      string         `json:"opener"`
	Recipient   string         `json:"recipient"`
	Reviewed    int            `json:"reviewed"`
	Total       int            `json:"total"`
	Open        int            `json:"open"`
	Sent        int            `json:"sent"`
	Closed      bool           `json:"closed"`
	Comments    []CommentState `json:"comments,omitempty"`
}

type CommentState struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
}

type CurrentReview struct {
	WorkspaceID string `json:"workspaceId"`
	Worktree    string `json:"worktree"`
	ID          string `json:"id"`
}

type ReviewComment struct {
	ID        int64    `msgpack:"id" json:"id"`
	File      string   `msgpack:"file" json:"file"`
	Side      string   `msgpack:"side" json:"side"`
	LineStart int      `msgpack:"line_start" json:"lineStart"`
	LineEnd   int      `msgpack:"line_end" json:"lineEnd"`
	Type      string   `msgpack:"type" json:"type"`
	Text      string   `msgpack:"text" json:"text"`
	Status    string   `msgpack:"status" json:"status,omitempty"`
	LineText  string   `msgpack:"line_text" json:"lineText,omitempty"`
	Replies   []string `msgpack:"-" json:"replies,omitempty"`
}

type ReviewCard struct {
	ID        string                   `json:"id"`
	Board     string                   `json:"board"`
	Number    int                      `json:"number,omitempty"`
	Step      string                   `json:"step,omitempty"`
	StepTitle string                   `json:"stepTitle,omitempty"`
	BackSteps []agentsapi.DecisionStep `json:"backSteps"`
	Earlier   []agentsapi.DecisionStep `json:"earlier,omitempty"`
}

type SendReviewArgs struct {
	Session  string          `json:"session"`
	Worktree string          `json:"worktree"`
	Review   string          `json:"review"`
	Base     string          `json:"base"`
	Head     string          `json:"head"`
	Reviewed int             `json:"reviewed"`
	Total    int             `json:"total"`
	Comments []ReviewComment `json:"comments"`
	Note     string          `json:"note"`
	Nrev     string          `json:"nrev"`
}

type SendReviewResult struct {
	Session string `json:"session"`
}

type OpenArgs struct {
	Path  string `json:"path"`
	Line  int    `json:"line,omitempty"`
	Col   int    `json:"col,omitempty"`
	Focus bool   `json:"focus,omitempty"`
}
