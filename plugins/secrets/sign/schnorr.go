package sign

import (
	"crypto/sha256"
	"errors"

	"github.com/decred/dcrd/dcrec/secp256k1/v4"
)

var errSchnorr = errors.New("the signature did not pass its own check")

func schnorrSign(secret *secp256k1.ModNScalar, message []byte) ([]byte, error) {
	d, public := evenKey(secret)
	secretBytes := d.Bytes()
	masked := taggedHash("BIP0340/aux", make([]byte, scalarSize))
	for i := range masked {
		masked[i] ^= secretBytes[i]
	}
	var nonce secp256k1.ModNScalar
	nonce.SetByteSlice(taggedHash("BIP0340/nonce", masked, public, message))
	if nonce.IsZero() {
		return nil, errSchnorr
	}
	k, r := evenKey(&nonce)
	var e secp256k1.ModNScalar
	e.SetByteSlice(taggedHash("BIP0340/challenge", r, public, message))
	s := e.Mul(&d).Add(&k).Bytes()
	signature := append(r, s[:]...)
	if !schnorrVerify(public, message, signature) {
		return nil, errSchnorr
	}
	return signature, nil
}

func schnorrVerify(public, message, signature []byte) bool {
	point, ok := liftX(public)
	if !ok || len(signature) != 2*scalarSize {
		return false
	}
	var r secp256k1.FieldVal
	var s, e secp256k1.ModNScalar
	if r.SetByteSlice(signature[:scalarSize]) || s.SetByteSlice(signature[scalarSize:]) {
		return false
	}
	e.SetByteSlice(taggedHash("BIP0340/challenge", signature[:scalarSize], public, message))
	var sg, ep, sum secp256k1.JacobianPoint
	secp256k1.ScalarBaseMultNonConst(&s, &sg)
	secp256k1.ScalarMultNonConst(e.Negate(), &point, &ep)
	secp256k1.AddNonConst(&sg, &ep, &sum)
	if sum.X.IsZero() && sum.Y.IsZero() || sum.Z.IsZero() {
		return false
	}
	sum.ToAffine()
	return !sum.Y.IsOdd() && sum.X.Equals(&r)
}

func evenKey(secret *secp256k1.ModNScalar) (secp256k1.ModNScalar, []byte) {
	d := *secret
	public := secp256k1.NewPrivateKey(&d).PubKey().SerializeCompressed()
	if public[0] == secp256k1.PubKeyFormatCompressedOdd {
		d.Negate()
	}
	return d, public[1:]
}

func liftX(x []byte) (point secp256k1.JacobianPoint, ok bool) {
	if len(x) != scalarSize {
		return point, false
	}
	key, err := secp256k1.ParsePubKey(append([]byte{secp256k1.PubKeyFormatCompressedEven}, x...))
	if err != nil {
		return point, false
	}
	key.AsJacobian(&point)
	return point, true
}

func tapTweak(public, merkleRoot []byte) (tweak secp256k1.ModNScalar, output []byte, ok bool) {
	point, ok := liftX(public)
	if !ok || tweak.SetByteSlice(taggedHash("TapTweak", public, merkleRoot)) {
		return tweak, nil, false
	}
	var tg, sum secp256k1.JacobianPoint
	secp256k1.ScalarBaseMultNonConst(&tweak, &tg)
	secp256k1.AddNonConst(&point, &tg, &sum)
	sum.ToAffine()
	x := sum.X.Bytes()
	return tweak, x[:], true
}

func taggedHash(tag string, parts ...[]byte) []byte {
	name := sha256.Sum256([]byte(tag))
	h := sha256.New()
	h.Write(name[:])
	h.Write(name[:])
	for _, p := range parts {
		h.Write(p)
	}
	return h.Sum(nil)
}
