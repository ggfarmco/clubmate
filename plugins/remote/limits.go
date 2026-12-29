package main

import (
	"net/netip"
	"sync"
	"time"
)

// All paths share one budget per verified source address. Reserve before
// checking a proof. Release the reservation unless the receiver rejects the proof.
type attemptBudget interface {
	reserve(netip.Addr, time.Time) (finish func(release bool), err error)
}

// The pairing lock protects this map, but issuing an invitation never replaces it.
type addressBudget struct {
	owner *pairing
	byIP  map[netip.Addr]attempts
	sweep time.Time
}

func newAttemptBudget(p *pairing) *addressBudget {
	return &addressBudget{owner: p, byIP: make(map[netip.Addr]attempts)}
}

func (b *addressBudget) reserve(ip netip.Addr, now time.Time) (func(bool), error) {
	ip = ip.Unmap()
	if !validSource(ip) {
		return nil, errAdmission
	}
	b.owner.mu.Lock()
	defer b.owner.mu.Unlock()
	if next, due := nextSweep(now, b.sweep); due {
		for addr, a := range b.byIP {
			if a.recent(now).count() == 0 {
				delete(b.byIP, addr)
			}
		}
		b.sweep = next
	}
	a := b.byIP[ip].recent(now)
	if !a.available() {
		return nil, errAdmission
	}
	a.pending++
	b.byIP[ip] = a
	var once sync.Once
	return func(release bool) {
		once.Do(func() {
			b.owner.mu.Lock()
			defer b.owner.mu.Unlock()
			a := b.byIP[ip]
			a.pending--
			if !release {
				a.failures = append(a.failures, now)
			}
			if a.count() == 0 {
				delete(b.byIP, ip)
			} else {
				b.byIP[ip] = a
			}
		})
	}, nil
}

// openings counts the sockets whose request has no answer yet. They hold memory and files of
// this computer, and anybody who reaches the address can open them.
type openings struct {
	mu   sync.Mutex
	all  int
	byIP map[netip.Addr]int
}

func (o *openings) enter(ip netip.Addr) (leave func(), ok bool) {
	ip = openingSource(ip)
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.all >= openingLimit || o.byIP[ip] >= openingLimitPerAddress {
		return nil, false
	}
	if o.byIP == nil {
		o.byIP = map[netip.Addr]int{}
	}
	o.all++
	o.byIP[ip]++
	return sync.OnceFunc(func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.all--
		if o.byIP[ip]--; o.byIP[ip] == 0 {
			delete(o.byIP, ip)
		}
	}), true
}
