package main

import "testing"

func TestStepMatchesByPrefixOnlyWhenAsked(t *testing.T) {
	text := "[Clubmate] Answers to the doc"
	for _, c := range []struct {
		s    step
		want bool
	}{
		{step{Match: "Answers to"}, true},
		{step{Match: "Answers to", Prefix: true}, false},
		{step{Match: "[Clubmate] Answers", Prefix: true}, true},
	} {
		if got := c.s.matches(text); got != c.want {
			t.Errorf("match %q prefix %v: got %v, want %v", c.s.Match, c.s.Prefix, got, c.want)
		}
	}
}
