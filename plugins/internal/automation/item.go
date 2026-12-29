package automation

import (
	"encoding/json"
	"slices"

	"clubmate/pkg/pluginsdk"
)

type Item struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Workspace string          `json:"workspace"`
	Command   string          `json:"command"`
	Args      json.RawMessage `json:"args,omitempty"`
	Enabled   bool            `json:"enabled"`
	Owner     string          `json:"owner,omitempty"`
	CreatedBy string          `json:"createdBy,omitempty"`
	By        string          `json:"by,omitempty"`
	Failures  int             `json:"failures,omitempty"`
	LastError string          `json:"lastError,omitempty"`
	History   []Run           `json:"history,omitempty"`
	Paused    []Span          `json:"paused,omitempty"`

	Applied []pluginsdk.Applied `json:"applied,omitempty"`
}

func (i *Item) Ledger() *[]pluginsdk.Applied {
	return &i.Applied
}

func (i *Item) Author() *string {
	return &i.By
}

func (i *Item) Action() Action {
	return Action{
		ID:        i.ID,
		Name:      i.Name,
		Workspace: i.Workspace,
		Command:   i.Command,
		Args:      i.Args,
		Owner:     i.Owner,
		CreatedBy: i.CreatedBy,
		By:        i.By,
	}
}

func (i *Item) StorageKey() (workspace, id string) {
	return i.Workspace, i.ID
}

func (i *Item) Record(r Run) (paused bool) {
	i.History = append(i.History, r)
	if extra := len(i.History) - MaxHistory; extra > 0 {
		i.History = i.History[extra:]
	}
	switch r.Status {
	case StatusOK:
		i.Failures, i.LastError = 0, ""
	case StatusError:
		i.Failures++
		i.LastError = r.Reason
		paused = i.Failures >= MaxFailures
	}
	i.Paused = KeepSpans(i.Paused, i.History)
	if paused {
		i.Enabled = false
		i.Paused = Pause(i.Paused, r.At, i.LastError)
	}
	return paused
}

func (i *Item) Detach() {
	i.History = slices.Clone(i.History)
	i.Paused = slices.Clone(i.Paused)
}
