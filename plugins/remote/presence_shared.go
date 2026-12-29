package main

import "time"

const (
	awayAfterEnv     = "CLUBMATE_REMOTE_AWAY_AFTER"
	presenceEnv      = "CLUBMATE_REMOTE_PRESENCE"
	presenceHere     = "here"
	defaultAwayAfter = 5 * time.Minute
)

type presence interface {
	atMac() bool
	inputSince(t time.Time) bool
	lastInput() (time.Time, bool)
}

type fixedPresence bool

func (p fixedPresence) atMac() bool {
	return bool(p)
}

func (p fixedPresence) inputSince(time.Time) bool {
	return bool(p)
}

func (p fixedPresence) lastInput() (time.Time, bool) {
	return time.Now(), bool(p)
}
