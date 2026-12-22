package sign

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/asn1"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"

	"github.com/decred/dcrd/dcrec/secp256k1/v4"
	secpecdsa "github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"golang.org/x/crypto/sha3"
	"golang.org/x/crypto/ssh"
)

const (
	Secp256k1 = "secp256k1"
	Ed25519   = "ed25519"
	P256      = "p256"
	P384      = "p384"
	RSA       = "rsa"

	AddressEVM    = "evm"
	AddressSolana = "solana"

	SchemeRecoverable = "ecdsa-recoverable"
	SchemeECDSA       = "ecdsa"
	SchemeEd25519     = "ed25519"
	SchemeSchnorr     = "bip340"
	SchemePKCS1       = "rsa-pkcs1v15"
	SchemePSS         = "rsa-pss"

	hashSize   = 32
	scalarSize = 32
	compactID  = 27
)

var (
	ErrLocked = errors.New("the key has a passphrase. Clubmate cannot use it yet")

	errNoPEM   = errors.New("this is not a private key")
	errHex     = errors.New("this is not a private key: use 64 hex digits, for P-384 96")
	errHexRSA  = errors.New("an RSA key is not one number: import its PEM file")
	errRange   = errors.New("this number is no valid key")
	errHalves  = errors.New("the two halves of this key do not belong together")
	errStored  = errors.New("the stored key is damaged")
	errDigest  = errors.New("the hash to sign has the wrong length")
	algorithms = []string{Secp256k1, Ed25519, P256, P384, RSA}
	names      = map[string]string{Secp256k1: "secp256k1", Ed25519: "Ed25519", P256: "P-256", P384: "P-384", RSA: "RSA"}
	nist       = map[string]elliptic.Curve{P256: elliptic.P256(), P384: elliptic.P384()}

	oidSecp256k1 = asn1.ObjectIdentifier{1, 3, 132, 0, 10}
	oidECKey     = asn1.ObjectIdentifier{1, 2, 840, 10045, 2, 1}
)

type Key interface {
	Algorithm() string
	Public() []byte
	Address(format string) (string, error)
	Sign(digestOrMessage []byte, scheme string) ([]byte, error)

	private() []byte
	export() ([]byte, error)
}

type secpKey struct {
	key *secp256k1.PrivateKey
}

type edKey struct {
	key ed25519.PrivateKey
}

type nistKey struct {
	alg string
	key *ecdsa.PrivateKey
}

type pkcs8 struct {
	Version    int
	Algorithm  pkcs8Algorithm
	PrivateKey []byte
	Rest       asn1.RawValue `asn1:"optional"`
}

type pkcs8Algorithm struct {
	Algorithm asn1.ObjectIdentifier
	Curve     asn1.RawValue `asn1:"optional"`
}

type ecKey struct {
	Version    int
	PrivateKey []byte
	Curve      asn1.ObjectIdentifier `asn1:"optional,explicit,tag:0"`
	PublicKey  asn1.BitString        `asn1:"optional,explicit,tag:1"`
}

func Algorithms() []string { return slices.Clone(algorithms) }

func Name(alg string) string { return names[alg] }

func Generate(alg string) (Key, error) {
	switch alg {
	case Secp256k1:
		key, err := secp256k1.GeneratePrivateKey()
		if err != nil {
			return nil, err
		}
		return secpKey{key: key}, nil
	case Ed25519:
		_, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		return edKey{key: key}, nil
	case P256, P384:
		key, err := ecdsa.GenerateKey(nist[alg], rand.Reader)
		if err != nil {
			return nil, err
		}
		return nistKey{alg: alg, key: key}, nil
	case RSA:
		return generateRSA()
	}
	return nil, errAlgorithm(alg)
}

func ImportHex(alg, text string) (Key, error) {
	if !slices.Contains(algorithms, alg) {
		return nil, errAlgorithm(alg)
	}
	if alg == RSA {
		return nil, errHexRSA
	}
	text = strings.TrimSpace(text)
	raw, err := hex.DecodeString(strings.TrimPrefix(strings.TrimPrefix(text, "0x"), "0X"))
	if err != nil {
		return nil, errHex
	}
	if alg == Ed25519 && len(raw) == ed25519.PrivateKeySize {
		key := edKey{key: ed25519.NewKeyFromSeed(raw[:ed25519.SeedSize])}
		if !bytes.Equal(key.key, raw) {
			return nil, errHalves
		}
		return key, nil
	}
	if len(raw) != sizeOf(alg) {
		return nil, errHex
	}
	return fromScalar(alg, raw)
}

func ImportPEM(alg, text string) (Key, error) {
	if !slices.Contains(algorithms, alg) {
		return nil, errAlgorithm(alg)
	}
	key, err := readPEM([]byte(text))
	if err != nil {
		return nil, err
	}
	if key.Algorithm() != alg {
		return nil, fmt.Errorf("the file holds a key for %s, not for %s", Name(key.Algorithm()), Name(alg))
	}
	return key, nil
}

func Marshal(k Key) []byte {
	return []byte(k.Algorithm() + ":" + hex.EncodeToString(k.private()))
}

func Parse(stored []byte) (Key, error) {
	alg, text, _ := strings.Cut(string(stored), ":")
	raw, err := hex.DecodeString(text)
	if err == nil && alg == RSA {
		return parseRSA(raw)
	}
	if err != nil || !slices.Contains(algorithms, alg) || len(raw) != sizeOf(alg) {
		return nil, errStored
	}
	return fromScalar(alg, raw)
}

func Export(k Key) ([]byte, error) { return k.export() }

func (secpKey) Algorithm() string { return Secp256k1 }

func (k secpKey) Public() []byte { return k.key.PubKey().SerializeCompressed() }

func (k secpKey) Address(format string) (string, error) {
	if format != AddressEVM {
		return "", errAddress(format, Secp256k1)
	}
	return checksumAddress(keccak(k.key.PubKey().SerializeUncompressed()[1:])[12:]), nil
}

func (k secpKey) Sign(digest []byte, scheme string) ([]byte, error) {
	if len(digest) != hashSize {
		return nil, errDigest
	}
	if scheme == SchemeSchnorr {
		return schnorrSign(&k.key.Key, digest)
	}
	sig := secpecdsa.SignCompact(k.key, digest, false)
	switch scheme {
	case SchemeRecoverable:
		return append(slices.Clone(sig[1:]), sig[0]-compactID), nil
	case SchemeECDSA:
		return slices.Clone(sig[1:]), nil
	}
	return nil, errScheme(scheme, Secp256k1)
}

func (k secpKey) private() []byte { return k.key.Serialize() }

func (k secpKey) export() ([]byte, error) {
	return []byte("0x" + hex.EncodeToString(k.private()) + "\n"), nil
}

func (edKey) Algorithm() string { return Ed25519 }

func (k edKey) Public() []byte { return slices.Clone(k.key[ed25519.SeedSize:]) }

func (k edKey) Address(format string) (string, error) {
	if format != AddressSolana {
		return "", errAddress(format, Ed25519)
	}
	return base58(k.Public()), nil
}

func (k edKey) Sign(message []byte, scheme string) ([]byte, error) {
	if scheme != SchemeEd25519 {
		return nil, errScheme(scheme, Ed25519)
	}
	return ed25519.Sign(k.key, message), nil
}

func (k edKey) private() []byte { return k.key.Seed() }

func (k edKey) export() ([]byte, error) { return exportPEM(k.key) }

func (k nistKey) Algorithm() string { return k.alg }

func (k nistKey) Public() []byte {
	return elliptic.MarshalCompressed(k.key.Curve, k.key.X, k.key.Y)
}

func (k nistKey) Address(format string) (string, error) { return "", errAddress(format, k.alg) }

func (k nistKey) Sign(digest []byte, scheme string) ([]byte, error) {
	size := sizeOf(k.alg)
	if len(digest) != size {
		return nil, errDigest
	}
	if scheme != SchemeECDSA {
		return nil, errScheme(scheme, k.alg)
	}
	r, s, err := ecdsa.Sign(rand.Reader, k.key, digest)
	if err != nil {
		return nil, err
	}
	return append(r.FillBytes(make([]byte, size)), s.FillBytes(make([]byte, size))...), nil
}

func (k nistKey) private() []byte { return k.key.D.FillBytes(make([]byte, sizeOf(k.alg))) }

func (k nistKey) export() ([]byte, error) { return exportPEM(k.key) }

func fromScalar(alg string, raw []byte) (Key, error) {
	switch alg {
	case Secp256k1:
		var n secp256k1.ModNScalar
		if n.SetByteSlice(raw) || n.IsZero() {
			return nil, errRange
		}
		return secpKey{key: secp256k1.NewPrivateKey(&n)}, nil
	case Ed25519:
		return edKey{key: ed25519.NewKeyFromSeed(raw)}, nil
	}
	key, err := ecdsa.ParseRawPrivateKey(nist[alg], raw)
	if err != nil {
		return nil, errRange
	}
	return nistKey{alg: alg, key: key}, nil
}

func readPEM(text []byte) (Key, error) {
	for {
		block, rest := pem.Decode(text)
		if block == nil {
			return nil, errNoPEM
		}
		text = rest
		if block.Type == "ENCRYPTED PRIVATE KEY" || block.Headers["DEK-Info"] != "" {
			return nil, ErrLocked
		}
		switch block.Type {
		case "PRIVATE KEY":
			return readPKCS8(block.Bytes)
		case "RSA PRIVATE KEY":
			key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
			if err != nil {
				return nil, errNoPEM
			}
			return fromStd(key)
		case "EC PRIVATE KEY":
			return readEC(block.Bytes, nil)
		case "OPENSSH PRIVATE KEY":
			return readSSH(block)
		}
	}
}

func readPKCS8(der []byte) (Key, error) {
	var outer pkcs8
	if _, err := asn1.Unmarshal(der, &outer); err != nil {
		return nil, errNoPEM
	}
	if outer.Algorithm.Algorithm.Equal(oidECKey) {
		var curve asn1.ObjectIdentifier
		if _, err := asn1.Unmarshal(outer.Algorithm.Curve.FullBytes, &curve); err == nil && curve.Equal(oidSecp256k1) {
			return readEC(outer.PrivateKey, curve)
		}
	}
	key, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, errNoPEM
	}
	return fromStd(key)
}

func readEC(der []byte, curve asn1.ObjectIdentifier) (Key, error) {
	var ec ecKey
	if _, err := asn1.Unmarshal(der, &ec); err != nil {
		return nil, errNoPEM
	}
	if curve == nil {
		curve = ec.Curve
	}
	if curve.Equal(oidSecp256k1) {
		if len(ec.PrivateKey) > scalarSize {
			return nil, errRange
		}
		return fromScalar(Secp256k1, new(big.Int).SetBytes(ec.PrivateKey).FillBytes(make([]byte, scalarSize)))
	}
	key, err := x509.ParseECPrivateKey(der)
	if err != nil {
		return nil, errNoPEM
	}
	return fromStd(key)
}

func readSSH(block *pem.Block) (Key, error) {
	key, err := ssh.ParseRawPrivateKey(pem.EncodeToMemory(block))
	if _, locked := errors.AsType[*ssh.PassphraseMissingError](err); locked {
		return nil, ErrLocked
	}
	if err != nil {
		return nil, errNoPEM
	}
	return fromStd(key)
}

func fromStd(key any) (Key, error) {
	switch k := key.(type) {
	case ed25519.PrivateKey:
		return edKey{key: k}, nil
	case *ed25519.PrivateKey:
		return edKey{key: *k}, nil
	case *ecdsa.PrivateKey:
		for alg, curve := range nist {
			if k.Curve == curve {
				return nistKey{alg: alg, key: k}, nil
			}
		}
	case *rsa.PrivateKey:
		return checkRSA(k)
	}
	return nil, fmt.Errorf("the file holds a kind of key that Clubmate does not sign with: use %s", known())
}

func sizeOf(alg string) int {
	if alg == P384 {
		return 48
	}
	return scalarSize
}

func exportPEM(key crypto.PrivateKey) ([]byte, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}

func checksumAddress(raw []byte) string {
	text := []byte(hex.EncodeToString(raw))
	sum := keccak(text)
	for i, c := range text {
		if c > '9' && sum[i/2]>>(4*(1-i%2))&0xf > 7 {
			text[i] = c - 'a' + 'A'
		}
	}
	return "0x" + string(text)
}

func keccak(parts ...[]byte) []byte {
	h := sha3.NewLegacyKeccak256()
	for _, p := range parts {
		h.Write(p)
	}
	return h.Sum(nil)
}

func known() string {
	out := make([]string, 0, len(algorithms))
	for _, a := range algorithms {
		out = append(out, Name(a))
	}
	return strings.Join(out, ", ")
}

func errAlgorithm(alg string) error {
	return fmt.Errorf("algorithm: %q is not one of %s", alg, strings.Join(algorithms, ", "))
}

func errScheme(scheme, alg string) error {
	return fmt.Errorf("a key for %s cannot sign with %q", Name(alg), scheme)
}

func errAddress(format, alg string) error {
	return fmt.Errorf("a key for %s has no %q address", Name(alg), format)
}
