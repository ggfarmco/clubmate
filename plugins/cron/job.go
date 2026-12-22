package main

import (
	"time"

	"clubmate/plugins/internal/automation"
)

const (
	missedOnce = "once"
	missedSkip = "skip"
)

type Run = automation.Run

type Job struct {
	automation.Item
	Schedule Schedule  `json:"schedule"`
	Missed   string    `json:"missed"`
	NextRun  time.Time `json:"nextRun,omitzero"`
}

func (j *Job) Clone() *Job {
	c := *j
	c.Detach()
	return &c
}
