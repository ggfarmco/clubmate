package agentsapi

import (
	"slices"
	"strings"
	"time"

	"clubmate/pkg/texts"
)

const (
	LimitLeast     = time.Minute
	LimitMostStops = 500
	LimitWaited    = "Waited for the limit"

	LimitWeekly  = "weekly"
	LimitSession = "session"

	sessionHours = "5-hour"
)

type Limit struct {
	Runtime string    `json:"runtime"`
	Name    string    `json:"name,omitempty"`
	Reset   time.Time `json:"reset,omitzero"`
}

type CardStop struct {
	ID     string `json:"id"`
	Card   string `json:"card"`
	Number int    `json:"number,omitempty"`
	Part   int    `json:"part,omitempty"`
	Title  string `json:"title,omitempty"`
	Limit
	From time.Time `json:"from"`
	End  time.Time `json:"end,omitzero"`
}

type StopsSet struct {
	Stops []CardStop `json:"stops"`
}

func (l Limit) Label() string {
	name := l.Name
	if name == LimitSession {
		name = sessionHours
	}
	runtime := l.Runtime
	if runtime != "" {
		runtime = strings.ToUpper(runtime[:1]) + runtime[1:]
	}
	return strings.TrimSpace(runtime + " " + name)
}

func (l Limit) Stops(model string) bool {
	switch l.Name {
	case "", LimitWeekly, LimitSession:
		return true
	}
	family, _, _ := strings.Cut(model, " ")
	return slices.ContainsFunc(strings.Fields(l.Name), func(w string) bool { return strings.EqualFold(w, family) })
}

func (l Limit) Split(from, to time.Time) (before, after time.Duration, known bool) {
	whole := max(0, to.Sub(from))
	if l.Reset.IsZero() {
		return 0, 0, false
	}
	before = min(max(0, l.Reset.Sub(from)), whole)
	return before, whole - before, true
}

func SplitWords(before, after time.Duration) string {
	first, rest := SplitSeconds(before, after)
	return first + " before the reset · " + rest + " after"
}

func SplitSeconds(before, after time.Duration) (first, rest string) {
	b := before.Round(time.Second)
	return secondsWords(b), secondsWords((before + after).Round(time.Second) - b)
}

func secondsWords(d time.Duration) string {
	if d == 0 {
		return "0 s"
	}
	return texts.Clock(int64(d / time.Second))
}

func (l Limit) Same(o Limit) bool {
	return l.Runtime == o.Runtime && l.Name == o.Name && l.Reset.Equal(o.Reset)
}
