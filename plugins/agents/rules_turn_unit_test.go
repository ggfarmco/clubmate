package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The table of the ends of a turn: who learns of the end, and which last actions follow.
func TestEveryEndOfATurnHasOneOutcome(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		f    endFacts
		want turnVerdict
	}{
		"finished":                           {endFacts{Planned: true}, turnVerdict{endFinished, true, true, tailAll}},
		"finished by a stop":                 {endFacts{Planned: true, Cancelled: true}, turnVerdict{endFinished, true, false, tailStopped}},
		"failed":                             {endFacts{Failed: true}, turnVerdict{endFailed, true, true, tailGate}},
		"failed after a stop":                {endFacts{Failed: true, Cancelled: true}, turnVerdict{endFailed, true, false, tailGate}},
		"failed with a prompt in the queue":  {endFacts{Failed: true, Runs: true}, turnVerdict{endFailed, true, true, tailGate}},
		"the process went away":              {endFacts{Failed: true, Broke: true}, turnVerdict{endFailed, true, true, tailGate}},
		"the process went away after a stop": {endFacts{Failed: true, Broke: true, Cancelled: true}, turnVerdict{endFailed, true, true, tailGate}},
		"the prompt did not go":              {endFacts{Failed: true, Broke: true, NotSent: true}, turnVerdict{End: endNext}},
		"the prompt did not go twice":        {endFacts{Failed: true, Broke: true, NotSent: true, Resent: true}, turnVerdict{endFailed, true, true, tailGate}},
		"next":                               {endFacts{Runs: true}, turnVerdict{endNext, true, false, ""}},
		"next after a stop":                  {endFacts{Runs: true, Now: true, Cancelled: true}, turnVerdict{endNext, true, false, tailGate}},
		"a stop holds the queue":             {endFacts{Runs: true, Cancelled: true, Planned: true}, turnVerdict{endFinished, true, false, tailStopped}},
		"background":                         {endFacts{Works: true}, turnVerdict{endBackground, true, false, ""}},
		"stopped, background still works":    {endFacts{Works: true, Cancelled: true}, turnVerdict{endCancelled, true, false, tailGate}},
		"held":                               {endFacts{Planned: true, Held: true}, turnVerdict{End: endHeld}},
		"held and stopped":                   {endFacts{Planned: true, Held: true, Cancelled: true}, turnVerdict{End: endHeld}},
		"the plan is old":                    {endFacts{Planned: true, Stale: true}, turnVerdict{End: endStale}},
		"no plan":                            {endFacts{}, turnVerdict{End: endStale}},
		"closed":                             {endFacts{Closed: true, Runs: true}, turnVerdict{End: endClosed}},
		"closed after an error":              {endFacts{Closed: true, Failed: true}, turnVerdict{End: endClosed, Tail: tailGate}},
		"closed after a stop":                {endFacts{Closed: true, Cancelled: true}, turnVerdict{End: endClosed, Tail: tailGate}},
	} {
		assert.Equal(t, c.want, settle(c.f), name)
	}
}

// The bar of a phone shows the segments and then this time, so a state that a segment or a badge says must not stand twice.
func TestHeaderTimeDoesNotRepeatTheState(t *testing.T) {
	for _, c := range []struct {
		activity string
		segments []string
		told     bool
		want     string
	}{
		{"15 min", []string{"Running", "shop"}, false, "15 min"},
		{"asking", []string{"Asking", "shop"}, false, ""},
		{"asking", []string{"shop"}, true, ""},
		{"", []string{"Running"}, false, ""},
	} {
		if got := headerTime(c.activity, c.segments, c.told); got != c.want {
			t.Errorf("headerTime(%q, %q, %v) = %q, want %q", c.activity, c.segments, c.told, got, c.want)
		}
	}
}
