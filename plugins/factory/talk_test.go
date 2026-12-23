package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestTheReplyWordIsOfTheNewestQuestion(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return start.Add(time.Duration(m) * time.Minute) }
	ask := func(m int, to ...recipient) delivery { return delivery{At: at(m), To: to} }
	to := func(run, outcome string, m int) recipient { return recipient{Run: run, Outcome: outcome, At: at(m)} }
	for name, tt := range map[string]struct {
		asked []delivery
		want  string
	}{
		"the second waits":               {[]delivery{ask(0, to("a", gotReplied, 1)), ask(2, to("a", "", 2))}, ""},
		"the first answer came after it": {[]delivery{ask(0, to("a", gotReplied, 3)), ask(2, to("a", "", 2))}, ""},
		"the second is answered":         {[]delivery{ask(0, to("a", gotReplied, 1)), ask(2, to("a", gotReplied, 3))}, "replied"},
		"an older one still waits":       {[]delivery{ask(0, to("a", "", 0)), ask(2, to("b", gotReplied, 3))}, "replied"},
		"asked again":                    {[]delivery{ask(0, to("a", gotReplied, 1), to("b", "", 4)), ask(2, to("a", gotReplied, 3))}, ""},
		"one of two agents answered":     {[]delivery{ask(0, to("a", gotReplied, 1), to("b", "", 0))}, "replied"},
	} {
		_, got := replyWord(tt.asked)
		assert.Equal(t, tt.want, got, name)
	}
}
