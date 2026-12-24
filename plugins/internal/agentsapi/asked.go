package agentsapi

import "time"

const (
	AskedOpen     = "open"
	AskedAnswered = "answered"
	AskedMoved    = "moved"
	AskedClosed   = "closed"
	AskedGone     = "gone"
)

type AskedArgs struct {
	Session string `json:"session"`
	Request string `json:"request,omitempty"`
	Turn    int    `json:"turn,omitempty"`
}

type Asked struct {
	State  string       `json:"state"`
	By     string       `json:"by,omitempty"`
	At     time.Time    `json:"at,omitzero"`
	Text   string       `json:"text,omitempty"`
	Fields []AskedField `json:"fields,omitempty"`
}

type AskedField struct {
	Title  string   `json:"title,omitempty"`
	Text   string   `json:"text,omitempty"`
	Values []string `json:"values,omitempty"`
	Other  string   `json:"other,omitempty"`
}
