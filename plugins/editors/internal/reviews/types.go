package reviews

import (
	"time"

	"clubmate/plugins/editors/internal/launch"
	"clubmate/plugins/internal/editorapi"
)

type Record struct {
	ID             string                `json:"id"`
	Workspace      string                `json:"workspace"`
	Worktree       string                `json:"worktree"`
	BaseName       string                `json:"baseName"`
	Base           string                `json:"base"`
	Head           string                `json:"head,omitempty"`
	Left           string                `json:"left,omitempty"`
	Right          string                `json:"right,omitempty"`
	Scope          *editorapi.Scope      `json:"scope,omitempty"`
	Opener         string                `json:"opener,omitempty"`
	OpenerTitle    string                `json:"openerTitle,omitempty"`
	Recipient      string                `json:"recipient,omitempty"`
	RecipientTitle string                `json:"recipientTitle,omitempty"`
	Sent           int                   `json:"sent,omitempty"`
	Card           *editorapi.ReviewCard `json:"card,omitempty"`
	ShownBy        string                `json:"shownBy,omitempty"`
	WasShown       bool                  `json:"wasShown,omitempty"`
	Shown          []string              `json:"shown,omitzero"`
	Tests          []string              `json:"tests,omitempty"`
	Generated      []string              `json:"generated,omitempty"`
	Count          *editorapi.Progress   `json:"count,omitempty"`
	Terminal       string                `json:"terminal,omitempty"`
	Command        string                `json:"command,omitempty"`
	Tree           string                `json:"tree,omitempty"`
	UsedAt         time.Time             `json:"usedAt"`
	SentAt         time.Time             `json:"sentAt,omitzero"`
}

func (r Record) scopeID() string {
	if r.Scope == nil {
		return ""
	}
	return r.Scope.ID
}

type About struct {
	Title     string   `json:"title,omitempty"`
	Subtitle  string   `json:"subtitle,omitempty"`
	Base      string   `json:"base,omitempty"`
	Changes   string   `json:"changes,omitempty"`
	Recipient string   `json:"recipient,omitempty"`
	Sent      int      `json:"sent,omitempty"`
	Card      string   `json:"card,omitempty"`
	Tab       string   `json:"tab,omitempty"`
	About     []string `json:"about,omitempty"`
}

type Ask struct {
	Workspace string     `json:"-"`
	Who       launch.Who `json:"-"`
	Base      string     `json:"base"`
	Head      string     `json:"head"`
	Cwd       string     `json:"cwd"`
	From      string     `json:"from"`
}

type Diff struct {
	Workspace string     `json:"-"`
	Who       launch.Who `json:"-"`
	editorapi.DiffviewArgs
}

type Show struct {
	Workspace string
	Who       launch.Who
	Review    editorapi.ReviewShow
}

type End struct {
	Workspace string
	Who       launch.Who
	ID        string
}

type showParams struct {
	ID       string           `json:"id"`
	Worktree string           `json:"worktree"`
	BaseName string           `json:"baseName"`
	Base     string           `json:"base"`
	Head     string           `json:"head,omitempty"`
	Scope    *editorapi.Scope `json:"scope,omitempty"`
	Layout   string           `json:"layout,omitempty"`
	Labels   labels           `json:"labels"`
	About    About            `json:"about"`
	File     string           `json:"file,omitempty"`
}

type labels struct {
	Left  string `json:"left"`
	Right string `json:"right"`
}

type idParams struct {
	ID string `json:"id"`
}

type aboutParams struct {
	ID    string `json:"id"`
	About About  `json:"about"`
}

type Layout struct {
	Workspace string `json:"-"`
	Terminal  string `json:"terminal"`
	Layout    string `json:"layout"`
}

type layoutParams struct {
	ID     string `json:"id"`
	Layout string `json:"layout"`
}
