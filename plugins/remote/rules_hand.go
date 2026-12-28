package main

import "time"

const (
	// lineQuiet is how long a line may say nothing before it counts as stopped: the phone pings every 5 s.
	lineQuiet   = 15 * time.Second
	streamGrace = 60 * time.Second
)

type handLine struct {
	front bool
	probe bool
	heard time.Time
}

func (l handLine) live(now time.Time) bool {
	return l.front && !l.probe && now.Sub(l.heard) < lineQuiet
}

func (l handLine) inHand(now time.Time, grace bool) bool {
	if l.probe {
		return false
	}
	return l.live(now) || l.front && grace && now.Sub(l.stopped(now)) < streamGrace
}

func (l handLine) stopped(now time.Time) time.Time {
	if end := l.heard.Add(lineQuiet); end.Before(now) {
		return end
	}
	return now
}
