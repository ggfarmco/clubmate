package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"time"

	"clubmate/pkg/contract"
)

const (
	pairOK      = "ok"
	pairBadCode = "bad-code"
	pairUsed    = "used"
	pairExpired = "expired"
	pairKnown   = "already-paired"
	pairGuest   = "other-person"

	proofOK     = "ok"
	proofNeeded = "proof-required"
	proofWrong  = "device_key"
)

// invitation is what this process keeps about the last link. After a restart no link is known.
type invitation struct {
	id      string
	hash    [sha256.Size]byte
	ticket  string
	expires time.Time
	// replaces lets a device that is already paired take a new pairing.
	replaces  bool
	used      bool
	cancelled bool
}

func (i invitation) live(now time.Time) bool {
	return i.id != "" && !i.used && !i.cancelled && now.Before(i.expires)
}

// answer looks at the code first, so a wrong code learns nothing about the link.
func (i invitation) answer(code [sha256.Size]byte, now time.Time, paired, guest, replace bool) string {
	switch {
	case i.id == "" || subtle.ConstantTimeCompare(code[:], i.hash[:]) != 1:
		return pairBadCode
	case i.used:
		return pairUsed
	case !i.live(now):
		return pairExpired
	case guest:
		return pairGuest
	case paired && !replace && !i.replaces:
		return pairKnown
	}
	return pairOK
}

// joinRefusal is the status of a refusal that the core gave to a new device of a person.
// Only a wrong code counts as a wrong attempt of this address. No reason means that the outcome is not known.
func joinRefusal(reason string) int {
	switch reason {
	case "":
		return http.StatusServiceUnavailable
	case contract.RefusedCode:
		return http.StatusForbidden
	case contract.RefusedUsed, contract.RefusedDevice:
		return http.StatusConflict
	case contract.RefusedExpired, contract.RefusedRevoked:
		return http.StatusGone
	case contract.ReasonGone:
		return http.StatusNotFound
	}
	return http.StatusBadRequest
}

// presented compares what a device showed on its line with its pairing. A yes still needs the core.
func (d device) presented(key []byte, ticketHash string) string {
	switch {
	case len(d.PublicKey) > 0:
		if subtle.ConstantTimeCompare(d.PublicKey, key) == 1 {
			return proofOK
		}
	case ticketHash == "":
		return proofNeeded
	case d.TicketHash != "" && subtle.ConstantTimeCompare([]byte(d.TicketHash), []byte(ticketHash)) == 1:
		return proofOK
	}
	return proofWrong
}
