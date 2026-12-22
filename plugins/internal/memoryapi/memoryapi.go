package memoryapi

import "time"

type Note struct {
	ID         string    `json:"id"`
	Text       string    `json:"text"`
	Source     string    `json:"source,omitempty"`
	Run        string    `json:"run,omitempty"`
	At         time.Time `json:"at"`
	New        bool      `json:"new,omitempty"`
	Prev       string    `json:"prev,omitempty"`
	PrevSource string    `json:"prevSource,omitempty"`
	PrevRun    string    `json:"prevRun,omitempty"`
}
