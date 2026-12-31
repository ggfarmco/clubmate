package launch

import (
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorapi"
)

const (
	ForFiles   = "files"
	ForReviews = "reviews"

	CommandID = "command"

	agentsPlugin = "agents"
	phonePlugin  = pluginsdk.ViaRemote
)

type Who struct {
	Via    string
	Caller string
	Agent  bool
	User   bool
}

type Open struct {
	Workspace string
	Root      string
	Path      string
	From      string
	Line      int
	Col       int
	Who       Who
}

type Reply struct {
	Offered bool   `json:"offered,omitempty"`
	Note    string `json:"note,omitempty"`
}

type Locations struct {
	Workspace string
	Title     string
	Items     []editorapi.Place
	From      string
	Who       Who
}

type Choose struct {
	Workspace string
	For       string
	Editor    string
	Command   string
	Terminal  *bool
	Who       Who
}

type Chosen struct {
	Offered bool   `json:"offered,omitempty"`
	Name    string `json:"name"`
}

type ReviewStart struct {
	Workspace string
	ID        string
	Worktree  string
	Base      string
	Head      string
	Subject   string
	Command   string
	From      string
	Who       Who
	Reopen    bool
	Was       Started
}

type Started struct {
	Terminal string
	Command  string
	Base     string
	Tree     string
}

type Terminal struct {
	Workspace string
	Command   []string
	Title     string
	Root      string
	Quiet     bool
	Once      bool
	Editor    bool
}

type Run struct {
	Dir      string
	Argv     []string
	StopLate bool
}

type Ended struct {
	Running bool
	Code    int
	Last    string
}

type Settings struct {
	Files   Setting
	Reviews Setting
	State   editorapi.State
}

type Setting struct {
	Picked  string
	Editors []Editor
	Name    string
	Gone    bool
	Linked  bool
	Field   *Field
}

type Editor struct {
	ID   string
	Name string
}

type Field struct {
	Command        string
	Draft          bool
	Refusal        *Refusal
	Terminal       bool
	NeedsTerminal  string
	ComparesItself bool
}

type Refusal struct {
	Lead string
	Rest string
}

func (r *Refusal) Error() string {
	return r.Lead + " " + r.Rest
}
