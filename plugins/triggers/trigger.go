package main

import (
	"encoding/json"

	"clubmate/plugins/internal/automation"
)

const (
	triggerPrefix = "trigger/"
	idPrefix      = "tr"
	graphsPlugin  = "agents"
)

type Run = automation.Run

type Trigger struct {
	automation.Item
	On       string          `json:"on"`
	Match    json.RawMessage `json:"match,omitempty"`
	Limit    int             `json:"limit,omitempty"`
	Parallel bool            `json:"parallel,omitempty"`
	Run      string          `json:"run,omitempty"`
	RunTitle string          `json:"runTitle,omitempty"`
}

func (t *Trigger) Work() automation.Work {
	return automation.Work{Command: t.Command, Args: t.Args, When: []any{t.On, t.Match}}
}

func (t *Trigger) Clone() *Trigger {
	c := *t
	c.Detach()
	return &c
}
