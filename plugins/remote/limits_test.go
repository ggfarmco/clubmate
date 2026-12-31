package main

import (
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRollingAddressLimit(t *testing.T) {
	now := time.Unix(3599, 0)
	p := newPairing(func() time.Time { return now })
	b := newAttemptBudget(p)
	ip := netip.MustParseAddr("100.64.1.1")
	for i := range 10 {
		if i == 9 {
			p.issue(false)
		}
		done, err := b.reserve(ip, now.Add(time.Duration(i)*time.Second))
		require.NoError(t, err)
		done(false)
		done(true)
	}
	_, err := b.reserve(netip.MustParseAddr("::ffff:100.64.1.1"), now.Add(time.Hour-1))
	require.ErrorIs(t, err, errAdmission)
	done, err := b.reserve(ip.Next(), now)
	require.NoError(t, err)
	done(true)
	done, err = b.reserve(ip, now.Add(time.Hour))
	require.NoError(t, err)
	done(false)
	_, err = b.reserve(ip, now.Add(time.Hour))
	require.ErrorIs(t, err, errAdmission)
}

func TestConcurrentReservations(t *testing.T) {
	b := newAttemptBudget(newPairing(time.Now))
	now := time.Now()
	ip := netip.IPv6Loopback()
	held := make(chan func(bool), 24)
	var wg sync.WaitGroup
	for range 24 {
		wg.Go(func() {
			if done, err := b.reserve(ip, now); err == nil {
				held <- done
			}
		})
	}
	wg.Wait()
	require.Len(t, held, 10)
	_, err := b.reserve(ip, now.Add(time.Hour))
	require.Error(t, err)
	close(held)
	for done := range held {
		wg.Go(func() { done(true) })
	}
	wg.Wait()
	require.Empty(t, b.byIP)
}
