package links

import (
	"slices"
	"time"

	"clubmate/pkg/contract"
	"clubmate/plugins/internal/editorapi"
)

type Link struct {
	ID           string
	Instance     string
	Workspace    string
	Session      string
	Editor       contract.EditorInfo
	Roots        []string
	Capabilities []string
	Active       contract.EditorActive
}

func (l Link) Can(capability string) bool {
	return slices.Contains(l.Capabilities, capability)
}

type File struct {
	Path string `json:"path"`
	Line int    `json:"line,omitempty"`
	Col  int    `json:"col,omitempty"`
}

type List struct {
	Title string            `json:"title"`
	Items []editorapi.Place `json:"items"`
}

type linked struct {
	link    Link
	dirs    []dir
	reviews []contract.EditorReview
	known   bool
	used    time.Time
	polled  time.Time
	fetched int64
	last    int64
	queue   []contract.EditorRequest
	waiting map[int64]chan reply
	wake    chan struct{}
}

type dir struct {
	path string
	tree string
}

type reply struct {
	result []byte
	err    error
}
