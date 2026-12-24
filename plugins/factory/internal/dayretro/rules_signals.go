package dayretro

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/texts"
	"clubmate/plugins/internal/landgate"
)

const (
	SignalBack    = "back"
	SignalWords   = "words"
	SignalFinding = "finding"
	SignalWait    = "wait"

	longWait     = 30 * time.Minute
	signalText   = 1200
	signalPrefix = "s"
	shortHash    = 4
)

type CardDay struct {
	ID       string
	Number   string
	Title    string
	USD      float64
	Work     []Work
	Backs    []Back
	Words    []Words
	Waits    []Wait
	Findings []Finding
}

type Work struct {
	Agent string
	Step  string
	USD   float64
}

type Who struct {
	Agent string
	Name  string
}

type Back struct {
	ID   string
	At   time.Time
	By   Who
	To   Who
	From string
	Into string
	Note string
}

type Words struct {
	ID   string
	At   time.Time
	Text string
}

type Wait struct {
	For  string
	Step string
	From time.Time
	To   time.Time
}

type Signal struct {
	ID   string
	Kind string
	Card string
	At   time.Time
	Text string
	For  []string
}

type LandEnd struct {
	Run string
	At  time.Time
}

func Signals(c CardDay) []Signal {
	var out []Signal
	add := func(kind, key string, at time.Time, text string, agents ...string) {
		agents = slices.DeleteFunc(agents, func(a string) bool { return a == "" })
		out = append(out, Signal{ID: signalPrefix + hashOf(shortHash, c.ID, kind, key), Kind: kind, Card: c.ID, At: at, Text: texts.Clip(text, signalText), For: agents})
	}
	for _, b := range c.Backs {
		if b.By.Agent == "" {
			add(SignalBack, b.ID, b.At, b.text())
			continue
		}
		add(SignalBack, b.ID, b.At, b.text(), b.By.Agent, b.To.Agent)
	}
	for _, w := range c.Words {
		add(SignalWords, w.ID, w.At, "The user said: "+strings.TrimSpace(w.Text))
	}
	for _, f := range c.Findings {
		if f.Verdict != nil && f.Verdict.Outcome == landgate.Changes {
			add(SignalFinding, f.Verdict.Gate+f.Verdict.At.UTC().Format(time.RFC3339Nano), f.Verdict.At, "The review before the landing found: "+findingText(*f.Verdict))
		}
	}
	for _, w := range longWaits(c.Waits) {
		add(SignalWait, w.For, w.at, w.text())
	}
	slices.SortStableFunc(out, func(x, y Signal) int { return cmp.Or(x.At.Compare(y.At), cmp.Compare(x.ID, y.ID)) })
	return out
}

func Unanswered(ends []LandEnd, have []Finding) []LandEnd {
	return slices.DeleteFunc(slices.Clone(ends), func(end LandEnd) bool { return end.answered(ends, have) })
}

func WithNone(ends []LandEnd, read []Finding) []Finding {
	out := slices.Clone(read)
	for _, end := range Unanswered(ends, read) {
		out = append(out, Finding{Run: end.Run, At: end.At})
	}
	return out
}

func (end LandEnd) answered(ends []LandEnd, have []Finding) bool {
	var before time.Time
	for _, other := range ends {
		if other.Run == end.Run && other.At.Before(end.At) && other.At.After(before) {
			before = other.At
		}
	}
	return slices.ContainsFunc(have, func(f Finding) bool {
		switch {
		case f.Run != end.Run:
			return false
		case f.Verdict == nil:
			return f.At.Equal(end.At)
		}
		return f.Verdict.At.After(before) && !f.Verdict.At.After(end.At)
	})
}

func (b Back) text() string {
	line := fmt.Sprintf("%s sent it back from %s to %s", b.By.Name, b.From, b.Into)
	if b.From == b.Into {
		line = fmt.Sprintf("%s asked for another pass of %s", b.By.Name, b.From)
	}
	if b.To.Name != "" {
		line += " (" + b.To.Name + ")"
	}
	if note := strings.TrimSpace(b.Note); note != "" {
		line += ": " + note
	}
	return line
}

type waitSum struct {
	Wait
	at    time.Time
	took  time.Duration
	times int
}

func longWaits(waits []Wait) []waitSum {
	var out []waitSum
	for _, w := range waits {
		took := w.To.Sub(w.From)
		if took < longWait {
			continue
		}
		i := slices.IndexFunc(out, func(s waitSum) bool { return s.For == w.For })
		if i < 0 {
			out = append(out, waitSum{Wait: w, at: w.From, took: took, times: 1})
			continue
		}
		out[i].took += took
		out[i].times++
		if !slices.Contains(strings.Split(out[i].Step, ", "), w.Step) {
			out[i].Step += ", " + w.Step
		}
	}
	return out
}

func (w waitSum) text() string {
	minutes := int(w.took.Minutes())
	return fmt.Sprintf("The card stood %d h %02d min at %s: %s (waits over 30 min: %d)", minutes/60, minutes%60, w.Step, w.For, w.times)
}

func findingText(v landgate.Verdict) string {
	return cmp.Or(strings.Join(v.Findings, " · "), v.Summary, "no text")
}

func hashOf(size int, parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:size])
}
