package main

import (
	"strconv"
	"testing"
	"time"
)

func rosterApp(closed int) *app {
	a := &app{registry: newRegistry(), uiState: newUIState(), reviews: newReviewBoard(), watchdog: newWatchdog()}
	at := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	for i := range closed {
		id := "old" + strconv.Itoa(i)
		a.sessions[id] = newSession(record{ID: id, Workspace: "w", Status: statusClosed, Title: id, CreatedAt: at.Add(time.Duration(i) * time.Second)}, nil, true, nil)
	}
	a.sessions["live"] = newSession(record{ID: "live", Workspace: "w", Status: statusRunning, CreatedAt: at.Add(-time.Second)}, nil, true, nil)
	return a
}

func BenchmarkListWithClosedSessions(b *testing.B) {
	for _, closed := range []int{2000, 10000} {
		b.Run(strconv.Itoa(closed), func(b *testing.B) {
			a := rosterApp(closed)
			s := a.sessions["live"]
			b.ReportAllocs()
			for b.Loop() {
				s.mu.Lock()
				s.rec.Turns++
				s.mu.Unlock()
				a.list("w")
			}
		})
	}
}
