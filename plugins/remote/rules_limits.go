package main

import (
	"crypto/sha256"
	"net/http"
	"net/netip"
	"time"
)

const (
	attemptLimit  = 10
	attemptWindow = time.Hour

	openingLimit           = 256
	openingLimitPerAddress = 32
	// The first frame of a handshake holds a key and a short hello.
	helloLimit = 4 << 10
)

type attempts struct {
	pending  int
	failures []time.Time
}

func (a attempts) recent(now time.Time) attempts {
	var kept []time.Time
	for _, at := range a.failures {
		if now.Sub(at) < attemptWindow {
			kept = append(kept, at)
		}
	}
	return attempts{pending: a.pending, failures: kept}
}

func (a attempts) count() int      { return a.pending + len(a.failures) }
func (a attempts) available() bool { return a.count() < attemptLimit }

func nextSweep(now, due time.Time) (time.Time, bool) {
	return now.Add(attemptWindow), !now.Before(due)
}

// openingSource is one IPv4 address or one IPv6 network: a single host has a whole /64 of its own.
// In a tailnet each address is one device.
func openingSource(ip netip.Addr) netip.Addr {
	if ip = ip.Unmap(); ip.Is4() || isTailnet(ip) {
		return ip
	}
	network, _ := ip.Prefix(64)
	return network.Addr()
}

// Inner proof receivers use 401 for a rejected token and 403 for a
// rejected code, key or signature. A request for more proof (428),
// rekey, or an unavailable core must leave the failure count unchanged.
func invalidProof(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden
}

// relaySource is an address of our own for one relay ticket. The first bytes keep it out of the Tailscale range.
func relaySource(ticketHash string) netip.Addr {
	sum := sha256.Sum256([]byte("Clubmate relay source\x00" + ticketHash))
	ip := [16]byte{0: 0xfd}
	copy(ip[2:], sum[:])
	return netip.AddrFrom16(ip)
}
