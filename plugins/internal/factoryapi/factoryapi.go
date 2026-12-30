package factoryapi

import "strings"

type SendReviewArgs struct {
	Card     string          `json:"card"`
	Mode     string          `json:"mode"`
	Step     string          `json:"step,omitempty"`
	From     string          `json:"from,omitempty"`
	Comments []ReviewComment `json:"comments"`
	Key      string          `json:"key,omitempty"`
}

type ReviewComment struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Text     string `json:"text"`
	View     string `json:"view,omitempty"`
	LineText string `json:"lineText,omitempty"`
	Old      bool   `json:"old,omitempty"`
}

type Presence struct {
	Boards int `json:"boards"`
}

type MayHandoffArgs struct {
	Card    string `json:"card"`
	Session string `json:"session"`
	Prompt  bool   `json:"prompt,omitempty"`
	// Request names the handoff that the user picked an agent for. Done takes the mark of it away. Empty asks as before.
	Request string `json:"request,omitempty"`
	Runtime string `json:"runtime,omitempty"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
	Done    bool   `json:"done,omitempty"`
}

type MayHandoffReply struct {
	OK     bool   `json:"ok"`
	Text   string `json:"text,omitempty"`
	Prompt string `json:"prompt,omitempty"`
}

type Places struct {
	Boards []Place `json:"boards"`
}

type Place struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// DayPrefix starts the id of a daily retro, which the Factory lists beside its cards.
const DayPrefix = "fd"

func IsDay(id string) bool { return strings.HasPrefix(id, DayPrefix+"_") }
