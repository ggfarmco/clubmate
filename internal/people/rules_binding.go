package people

import (
	"bytes"
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
	"unicode/utf8"

	"clubmate/pkg/contract"
)

var ErrBinding = errors.New("device binding denied")

func validID(s string) bool {
	return s != "" && len(s) <= maxIDBytes && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

func digest(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == 32 && hex.EncodeToString(b) == s
}

func validPair(d contract.DeviceBinding) bool {
	return validID(d.Device) && d.Person == contract.PersonOwner && digest(d.TokenHash) &&
		(d.TicketHash == "" || digest(d.TicketHash)) && (d.Legacy && len(d.PublicKey) == 0 || !d.Legacy && len(d.PublicKey) == ed25519.PublicKeySize)
}

func matches(d contract.DeviceBinding, line *contract.LineAdmission) bool {
	return line != nil && d.Generation != "" && d.Generation == line.DeviceGeneration && d.Operation != "" && d.Operation == line.Operation
}

func proof(d contract.DeviceBinding, key []byte, token, ticket, mode string) (contract.DevicePinResult, error) {
	if !validPair(d) || len(key) != ed25519.PublicKeySize || subtle.ConstantTimeCompare([]byte(d.TokenHash), []byte(token)) != 1 ||
		(mode != contract.PinCheck && mode != contract.PinLegacyProof) {
		return contract.DevicePinResult{}, ErrBinding
	}
	if !d.Legacy {
		if !bytes.Equal(d.PublicKey, key) {
			return contract.DevicePinResult{}, ErrBinding
		}
	} else if mode == contract.PinCheck {
		return contract.DevicePinResult{ProofRequired: true}, nil
	} else if d.TicketHash == "" || subtle.ConstantTimeCompare([]byte(d.TicketHash), []byte(ticket)) != 1 {
		return contract.DevicePinResult{}, ErrBinding
	}
	return contract.DevicePinResult{PublicKey: key}, nil
}
