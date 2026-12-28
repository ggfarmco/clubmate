package main

import (
	"errors"
	"slices"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/acp"
)

const returnedForDevice = time.Minute

type sendWay int

const (
	sendTurn sendWay = iota
	sendWait
	sendAfterCall
	sendSteer
)

type sendFacts struct {
	Running  bool
	Steers   bool
	OpenTool bool
	Queued   bool
	Told     bool
}

func wayOf(f sendFacts) sendWay {
	switch {
	case !f.Running:
		return sendTurn
	case f.Queued, !f.Steers:
		return sendWait
	case f.OpenTool && f.Told:
		return sendAfterCall
	}
	return sendSteer
}

type steerEnd int

const (
	steerSent steerEnd = iota
	steerRefused
	steerUnknown
)

// steerEndOf calls a prompt refused only on the word of the agent: a timeout or a closed connection says nothing about whether the agent has it.
func steerEndOf(outcome string, err error) steerEnd {
	var refused *acp.Error
	switch {
	case err == nil && outcome == acp.SteerInjected:
		return steerSent
	case err == nil, errors.As(err, &refused):
		return steerRefused
	}
	return steerUnknown
}

func afterCut(steering, logged bool) steerEnd {
	switch {
	case logged:
		return steerSent
	case steering:
		return steerUnknown
	}
	return steerRefused
}

func returnedAt(list []sdui.Returned, now time.Time) []sdui.Returned {
	out := slices.Clone(list)
	for i := range out {
		if now.Sub(out[i].At) >= returnedForDevice {
			out[i].Device = ""
		}
	}
	return out
}
