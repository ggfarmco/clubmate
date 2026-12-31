package main

import (
	"slices"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/harness"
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

func afterCut(steering, logged bool) harness.SteerEnd {
	switch {
	case logged:
		return harness.SteerSent
	case steering:
		return harness.SteerUnknown
	}
	return harness.SteerRefused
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
