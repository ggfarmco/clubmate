package sign

import (
	"errors"
	"fmt"
)

func decodeDigest(v any, key Key) (Request, error) {
	raw, ok := hexBytes(v)
	if !ok || len(raw) != hashSize {
		return Request{}, errors.New("write the hash as 0x and 64 hex digits, in quotes")
	}
	if key.Algorithm() == P384 || key.Algorithm() == RSA {
		return Request{}, fmt.Errorf("a key for %s signs only a JWT", Name(key.Algorithm()))
	}
	req := Request{Title: blindTitle + hex0x(raw), Digest: raw}
	req.line("Hash", hex0x(raw))
	req.unknown("nobody can see what a raw hash signs")
	switch key.Algorithm() {
	case Ed25519:
		req.scheme, req.seal = SchemeEd25519, sealHex
	case P256:
		req.scheme, req.seal = SchemeECDSA, sealHex
	}
	return req, nil
}

func sealHex(signature []byte) Signed { return Signed{Signature: hex0x(signature)} }
