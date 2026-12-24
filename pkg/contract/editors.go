package contract

import "encoding/json"

const (
	EditorProtocol    = 1
	UnknownEditorLink = "unknown link"

	EditorCanOpen      = "open"
	EditorCanLocations = "locations"
	EditorCanSelection = "selection"
	EditorCanUnsaved   = "unsaved"
	EditorCanReload    = "reload"
	EditorCanReview    = "review"

	EditorRoots      = "editor/roots"
	EditorActiveFile = "editor/active"
	EditorOpenFile   = "editor/open"
	EditorLocations  = "editor/locations"
	EditorSelection  = "editor/selection"
	EditorUnsaved    = "editor/unsaved"
	EditorReload     = "editor/reload"

	EditorReviewState  = "review/state"
	EditorReviewSend   = "review/send"
	EditorReviewShow   = "review/show"
	EditorReviewAbout  = "review/about"
	EditorReviewLayout = "review/layout"
	EditorReviewClose  = "review/close"

	EditorReviewOpen   = "open"
	EditorReviewClosed = "closed"
)

type EditorInfo struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

type EditorReview struct {
	ID        string          `json:"id"`
	State     string          `json:"state"`
	Worktree  string          `json:"worktree"`
	BaseName  string          `json:"baseName"`
	Base      string          `json:"base"`
	Head      string          `json:"head,omitempty"`
	Scope     json.RawMessage `json:"scope,omitempty"`
	Shown     []string        `json:"shown,omitzero"`
	Tests     []string        `json:"tests,omitempty"`
	Generated []string        `json:"generated,omitempty"`
}

type EditorActive struct {
	Path   string `json:"path,omitempty"`
	Review string `json:"review,omitempty"`
}

type EditorLinkOpen struct {
	Instance     string         `json:"instance"`
	Session      string         `json:"session,omitempty"`
	Protocol     int            `json:"protocol"`
	Editor       EditorInfo     `json:"editor"`
	Roots        []string       `json:"roots"`
	Capabilities []string       `json:"capabilities"`
	Active       EditorActive   `json:"active,omitzero"`
	Reviews      []EditorReview `json:"reviews,omitzero"`
}

type EditorLinkOpened struct {
	Link string `json:"link"`
	App  string `json:"app"`
	Nrev string `json:"nrev"`
}

type EditorLinkNext struct {
	Link  string `json:"link"`
	After int64  `json:"after"`
}

type EditorLinkRequests struct {
	Requests []EditorRequest `json:"requests"`
}

type EditorRequest struct {
	ID           int64           `json:"id"`
	Method       string          `json:"method"`
	Params       json.RawMessage `json:"params,omitempty"`
	Notification bool            `json:"notification,omitempty"`
}

type EditorLinkReply struct {
	Link   string          `json:"link"`
	ID     int64           `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *EditorError    `json:"error,omitempty"`
}

type EditorError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type EditorLinkNotify struct {
	Link   string          `json:"link"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type EditorLinkClose struct {
	Link string `json:"link"`
}

type EditorReviewArgv struct {
	ID       string `json:"id"`
	Terminal string `json:"terminal,omitempty"`
}

type EditorReviewCommand struct {
	Argv []string `json:"argv"`
}
