package main

import (
	"time"

	"clubmate/plugins/internal/agentsapi"
)

const (
	kindStart   = "start"
	kindDiscuss = "discuss"
)

type startMark struct {
	Session string    `json:"session"`
	Kind    string    `json:"kind"`
	Request string    `json:"request,omitempty"`
	Agent   string    `json:"agent,omitempty"`
	At      time.Time `json:"at"`
}

type startStep int

const (
	stepWait startStep = iota
	stepFinish
	stepFree
	stepDrop
	stepReplace
	stepBusy
)

func startOutcome(otherRequest bool, found string) startStep {
	switch {
	case found == agentsapi.StartExists:
		return stepFinish
	case found == agentsapi.StartClosed && otherRequest:
		return stepReplace
	case found == agentsapi.StartClosed:
		return stepDrop
	case otherRequest:
		return stepBusy
	case found == agentsapi.StartAbsent:
		return stepFree
	}
	return stepWait
}

func sameStart(a, b *startMark) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Session == b.Session
}

func (m *startMark) of(request string) bool {
	return request != "" && m.Request == request
}
