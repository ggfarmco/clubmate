package main

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestOnlyARealLookAtThePhoneEndsAnAbsence(t *testing.T) {
	f := newFixture(t)
	var got []time.Duration
	f.srv.returns = &returnTracker{kv: f.kv, publish: func(_ context.Context, ev returnedEvent) error {
		got = append(got, ev.Until.Sub(ev.Since))
		return nil
	}}
	pass := func(d time.Duration) {
		for ; d > 0; d -= time.Second {
			f.clock.mu.Lock()
			f.clock.now = f.clock.now.Add(time.Second)
			f.clock.mu.Unlock()
			f.srv.trackReturn(t.Context())
		}
	}
	stream := func(d time.Duration, front bool) {
		st, ok := f.srv.hub.openLine(device{ID: "phone"}, pathRelay, false, func() bool { return true })
		assert.True(t, ok)
		f.srv.hub.tell(st.device, st.id, front)
		for ; d > 0; d -= time.Second {
			f.srv.hub.heard(st)
			pass(time.Second)
		}
		f.srv.hub.close(st)
		f.srv.trackReturn(t.Context())
	}
	stream(time.Minute, true)
	pass(20 * time.Minute)
	stream(5*time.Second, false)
	pass(20 * time.Minute)
	stream(20*time.Second, false)
	pass(30 * time.Minute)
	assert.Empty(t, got)

	stream(time.Minute, true)
	assert.Equal(t, []time.Duration{70*time.Minute + 26*time.Second}, got)
}
