package editorapi

import (
	"slices"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

const (
	TopicFile          = "editors.file"
	TopicReview        = "editors.review"
	TopicCurrentReview = "editors.review.current"
	TopicReady         = "editors.ready"
	TopicChanged       = "editors.changed"

	UnknownReview = "unknown review"

	FromMac   = "mac"
	FromPhone = "phone"
)

const otherView = "Another part"

type File struct {
	Workspace string `json:"workspace"`
	Root      string `json:"root"`
	Path      string `json:"path"`
}

type Selection struct {
	Path      string `json:"path"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
	Text      string `json:"text"`
}

type Place struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Col  int    `json:"col,omitempty"`
	Text string `json:"text,omitempty"`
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
	Scope       string         `json:"scope,omitempty"`
	UsedAt      time.Time      `json:"usedAt,omitzero"`
	Counted     *bool          `json:"counted,omitempty"`
	Program     string         `json:"program,omitempty"`
}

func (r Review) HasCount() bool {
	return r.Counted == nil || *r.Counted
}

type Scope struct {
	ID    string   `json:"id" msgpack:"id"`
	Title string   `json:"title" msgpack:"title"`
	About []string `json:"about,omitempty" msgpack:"about"`
	Tab   string   `json:"tab" msgpack:"tab"`
	Left  string   `json:"left" msgpack:"left"`
	Right string   `json:"right,omitempty" msgpack:"right"`
}

type CommentState struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
}

type CurrentReview struct {
	WorkspaceID string `json:"workspaceId"`
	Worktree    string `json:"worktree"`
	ID          string `json:"id"`
	Open        int    `json:"open,omitempty"`
	Session     string `json:"session,omitempty"`
}

type ReviewsReady struct {
	Reviews []string `json:"reviews"`
}

type ReviewShow struct {
	ID       string `json:"id"`
	Worktree string `json:"worktree,omitempty"`
	Base     string `json:"base,omitempty"`
	Head     string `json:"head,omitempty"`
	Session  string `json:"session,omitempty"`
	From     string `json:"from,omitempty"`
}

type ReviewResult struct {
	ID       string `json:"id"`
	Worktree string `json:"worktree"`
	Base     string `json:"base"`
	Head     string `json:"head"`
	Offered  bool   `json:"offered,omitempty"`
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
	Rev       string   `msgpack:"-" json:"-"`
	Scope     string   `msgpack:"-" json:"-"`
	UpdatedAt string   `msgpack:"-" json:"-"`
}

type ReviewCard struct {
	ID        string                   `json:"id"`
	Board     string                   `json:"board"`
	Number    int                      `json:"number,omitempty"`
	Step      string                   `json:"step,omitempty"`
	StepTitle string                   `json:"stepTitle,omitempty"`
	BackSteps []agentsapi.DecisionStep `json:"backSteps"`
	Earlier   []agentsapi.DecisionStep `json:"earlier,omitempty"`
	Views     []ReviewView             `json:"views,omitempty"`
	Sent      bool                     `json:"sent,omitempty"`
}

type ReviewView struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Commit string `json:"commit,omitempty"`
}

type ViewComments[C any] struct {
	View     ReviewView
	Comments []C
}

func ByView[C any](views []ReviewView, comments []C, viewOf func(C) string) []ViewComments[C] {
	groups := make([]ViewComments[C], len(views), len(views)+1)
	for i, v := range views {
		groups[i].View = v
	}
	var other ViewComments[C]
	if len(views) > 0 {
		other.View.Name = otherView
	}
	for _, c := range comments {
		if i := slices.IndexFunc(views, func(v ReviewView) bool { return v.ID == viewOf(c) }); i >= 0 {
			groups[i].Comments = append(groups[i].Comments, c)
			continue
		}
		other.Comments = append(other.Comments, c)
	}
	return slices.DeleteFunc(append(groups, other), func(g ViewComments[C]) bool { return len(g.Comments) == 0 })
}

type DiffviewArgs struct {
	Cwd     string      `json:"cwd"`
	Rev     string      `json:"rev,omitempty"`
	Head    string      `json:"head,omitempty"`
	Base    string      `json:"base,omitempty"`
	Session string      `json:"session,omitempty"`
	Turn    int         `json:"turn,omitempty"`
	Card    *ReviewCard `json:"card,omitempty"`
	Scope   *Scope      `json:"scope,omitempty"`
	From    string      `json:"from,omitempty"`
	File    string      `json:"file,omitempty"`
}

type ReviewCardArgs struct {
	Card string `json:"card"`
	Send string `json:"send,omitempty"`
}

type ProgressArgs struct {
	Items []ProgressItem `json:"items"`
}

type ProgressItem struct {
	Cwd   string `json:"cwd"`
	Rev   string `json:"rev"`
	Head  string `json:"head,omitempty"`
	Scope string `json:"scope,omitempty"`
}

type ProgressReply struct {
	Items []Progress `json:"items"`
}

type Progress struct {
	Total     int    `json:"total"`
	Reviewed  int    `json:"reviewed"`
	Tests     int    `json:"tests,omitempty"`
	Generated int    `json:"generated,omitempty"`
	Error     string `json:"error,omitempty"`
}

type SendReviewArgs struct {
	Session  string          `json:"session"`
	New      bool            `json:"new,omitempty"`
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
	From  string `json:"from,omitempty"`
}
