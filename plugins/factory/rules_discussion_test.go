package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTalkHoldsTheTimer(t *testing.T) {
	start := time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)
	gate := func(left, after time.Duration) Request {
		r := Request{ID: "rq", Kind: requestGate, To: userLocal}
		if after > 0 {
			deadline := start.Add(left)
			r.Fallback, r.Deadline = &Fallback{After: after, To: "agent:opus"}, &deadline
		}
		return r
	}
	left := func(r Request, now time.Time) time.Duration {
		require.NotNil(t, r.Deadline)
		return r.Deadline.Sub(now)
	}
	later := start.Add(3 * time.Hour)
	for name, tt := range map[string]struct {
		left, after, want time.Duration
		ended             bool
	}{
		"the rest is kept":                      {left: 40 * time.Minute, after: time.Hour, want: 40 * time.Minute, ended: true},
		"a short rest gets ten minutes":         {left: 2 * time.Minute, after: time.Hour, want: talkGrace, ended: true},
		"a short wait never gets more than all": {left: 0, after: time.Minute, want: time.Minute, ended: true},
		"a talk that did not open adds nothing": {left: 2 * time.Minute, after: time.Hour, want: 2 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			r := gate(tt.left, tt.after)
			r.Discuss = &Discussion{Run: "fs_talk"}
			holdTalk(&r, start)
			resumeTimer(&r, later)
			assert.Nil(t, r.Deadline)
			assert.True(t, r.Paused)

			r.Discuss = nil
			if tt.ended {
				endHold(&r)
			}
			resumeTimer(&r, later)
			assert.False(t, r.Paused)
			assert.Equal(t, tt.want, left(r, later))
		})
	}
	t.Run("a new fallback waits too", func(t *testing.T) {
		r := gate(0, 0)
		r.Discuss = &Discussion{Run: "fs_talk"}
		holdTalk(&r, start)
		assert.True(t, refit(&r, Gate{Fallback: &Fallback{After: time.Hour, To: "agent:opus"}}, later))
		assert.Nil(t, r.Deadline)
	})
	t.Run("a question in the thread and a talk", func(t *testing.T) {
		e := newAskEnv(t)
		c, run := e.atGate()
		e.clk.advance(time.Hour - askLeft)
		e.post(c.ID, "Why this way?")
		e.told(run, 1)
		e.paused(c, true)
		e.fx.Set(func(f *fakeExecutor) { f.Talks["fs_talk"] = TalkNow{Started: true} })
		talk := func(d *Discussion) {
			_, _, err := e.a.store.mutateGate(t.Context(), testWS, c.ID, func(_ *Card, put func(Request) Request) error {
				r := e.gate(c)
				r.Discuss = d
				if d != nil {
					holdTalk(&r, e.clk.now())
				} else {
					endHold(&r)
				}
				resumeTimer(&r, e.clk.now())
				put(r)
				return nil
			})
			require.NoError(t, err)
		}
		talk(&Discussion{Run: "fs_talk"})
		assert.Equal(t, askLeft, e.gate(c).PausedLeft)
		talk(nil)
		assert.True(t, e.gate(c).Paused)
		talk(&Discussion{Run: "fs_talk"})
		e.says(run, c.ID, "Because of the index")
		require.Empty(t, e.gate(c).WaitsOn)
		e.clk.advance(3 * time.Hour)
		e.reload()
		due, err := e.a.handOver(t.Context(), testWS, e.clk.now(), func(Address) bool { return false }, nil)
		require.NoError(t, err)
		assert.Empty(t, due)
		assert.True(t, e.gate(c).Paused)
		talk(nil)
		assert.Equal(t, askLeft, left(e.gate(c), e.clk.now()))
	})
}
