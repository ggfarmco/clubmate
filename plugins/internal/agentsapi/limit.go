package agentsapi

import (
	"slices"
	"strings"
	"time"
	"unicode"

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
	LimitOf
}

// LimitOf names the quota that refused a turn. All fields are empty in a record from before them, and Name alone decides then.
type LimitOf struct {
	// Quota is the id of a Quota.
	Quota string `json:"quota,omitempty"`
	// Account is the hash of the provider and the account.
	Account string `json:"account,omitempty"`
	// Models are the models that the quota holds, each by its id and by its name. None means each model of the agent.
	Models []string `json:"models,omitempty"`
	// Refused is the model whose turn the quota refused, in the words of Served.Model.
	Refused string `json:"refused,omitempty"`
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

// Stops reports whether the limit holds the model, given by its id or its name.
func (l Limit) Stops(model string) bool {
	if len(l.Models) == 0 && (l.Quota != "" || !l.NamesModel()) {
		return true
	}
	if slices.ContainsFunc(l.Models, func(m string) bool { return strings.EqualFold(m, model) }) {
		return true
	}
	parts := strings.FieldsFunc(model, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return slices.ContainsFunc(strings.Fields(l.Name), func(w string) bool {
		return strings.ContainsFunc(w, unicode.IsLetter) && slices.ContainsFunc(parts, func(p string) bool { return strings.EqualFold(p, w) })
	})
}

// NamesModel reports whether the name of the limit is of one model and not of a time.
func (l Limit) NamesModel() bool {
	switch l.Name {
	case "", LimitWeekly, LimitSession:
		return false
	}
	return true
}

// Shown is the limit without the account, for a record that a guest can read.
func (l Limit) Shown() Limit {
	return Limit{Runtime: l.Runtime, Name: l.Name, Reset: l.Reset}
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
