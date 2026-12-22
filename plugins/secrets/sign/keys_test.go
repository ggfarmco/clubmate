package sign

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"strings"
	"testing"

	secpecdsa "github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

const (
	hardhatWords   = "test test test test test test test test test test test junk"
	hardhatKey     = "ac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80"
	hardhatAddress = "0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266"
	cookbookKey    = "ae2f9a10cac1ce71c7be3585a9af1f38de358abde0d875ad0a95352d49fbedf60fb9ba52b1f09445f1e3a7508d59f0797923acf744fbe2da303fb06da859ee87"
	cookbookSolana = "24PNhTaNtomHhoy3fTRaMhAFCRj4uHqhZEEoWrKDbR5p"
)

func vectors[T any](t *testing.T, name string) []T {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name + ".json")
	require.NoError(t, err)
	var file struct{ Vectors []T }
	require.NoError(t, json.Unmarshal(raw, &file))
	require.NotEmpty(t, file.Vectors)
	return file.Vectors
}

func unhex(t *testing.T, text string) []byte {
	t.Helper()
	raw, err := hex.DecodeString(strings.TrimPrefix(text, "0x"))
	require.NoError(t, err)
	return raw
}

func extended(t *testing.T, text string) node {
	t.Helper()
	n := new(big.Int)
	for _, c := range text {
		n.Add(n.Mul(n, big.NewInt(58)), big.NewInt(int64(strings.IndexRune(base58Digits, c))))
	}
	raw := n.FillBytes(make([]byte, 82))
	return node{chain: raw[13:45], key: raw[46:78]}
}

func TestPublishedDerivationVectors(t *testing.T) {
	for _, v := range vectors[struct{ Words, Seed, XPrv string }](t, "bip39") {
		seed, err := mnemonicSeed(v.Words, "TREZOR")
		require.NoError(t, err)
		assert.Equal(t, v.Seed, hex.EncodeToString(seed))
		master, err := derive(Secp256k1, seed, nil)
		require.NoError(t, err)
		assert.Equal(t, extended(t, v.XPrv), master)
	}
	for _, v := range vectors[struct{ Seed, Path, XPrv string }](t, "bip32") {
		steps, err := parsePath(v.Path)
		require.NoError(t, err)
		n, err := derive(Secp256k1, unhex(t, v.Seed), steps)
		require.NoError(t, err)
		assert.Equal(t, extended(t, v.XPrv), n, v.Path)
	}
	for _, v := range vectors[struct{ Seed, Path, Private, Public string }](t, "slip10") {
		steps, err := parsePath(v.Path)
		require.NoError(t, err)
		n, err := derive(Ed25519, unhex(t, v.Seed), steps)
		require.NoError(t, err)
		key, err := fromScalar(Ed25519, n.key)
		require.NoError(t, err)
		assert.Equal(t, []string{v.Private, v.Public}, []string{hex.EncodeToString(n.key), "00" + hex.EncodeToString(key.Public())}, v.Path)
	}
}

func TestPublishedKeysGiveTheirAddresses(t *testing.T) {
	evm, err := FromMnemonic("  TEST "+strings.TrimPrefix(hardhatWords, "test "), "", DefaultPath(Secp256k1), Secp256k1)
	require.NoError(t, err)
	address, err := evm.Address(AddressEVM)
	require.NoError(t, err)
	assert.Equal(t, hardhatAddress, address)
	assert.Equal(t, hardhatKey, hex.EncodeToString(evm.private()))

	sol, err := ImportHex(Ed25519, cookbookKey)
	require.NoError(t, err)
	address, err = sol.Address(AddressSolana)
	require.NoError(t, err)
	assert.Equal(t, cookbookSolana, address)
}

func TestABadPhraseOrPathIsRefusedWithoutItsWords(t *testing.T) {
	for _, tt := range []struct {
		name, words, path, alg string
		want                   error
	}{
		{"count", "test test", "m/0", Secp256k1, errWordCount},
		{"order", "junk " + strings.TrimSuffix(hardhatWords, " junk"), "m/0", Secp256k1, errChecksum},
		{"path", hardhatWords, "44'/60'", Secp256k1, errPath},
		{"path number", hardhatWords, "m/2147483648", Secp256k1, errPath},
		{"ed25519 needs hardened steps", hardhatWords, "m/44'/501'/0", Ed25519, errHardened},
		{"p256", hardhatWords, "m/0", P256, errNoPhrase},
	} {
		_, err := FromMnemonic(tt.words, "", tt.path, tt.alg)
		assert.ErrorIs(t, err, tt.want, tt.name)
	}
	_, err := FromMnemonic(strings.Replace(hardhatWords, "junk", "clubmate", 1), "", "m/0", Secp256k1)
	assert.EqualError(t, err, "phrase: word 12 is not in the English list of recovery words")
}

func TestEveryAlgorithmSignsAndSurvivesItsStoredForm(t *testing.T) {
	message := []byte("a dummy message")
	digest := sha256.Sum256(message)
	for alg, check := range map[string]func(k Key) bool{
		Secp256k1: func(k Key) bool {
			sig, err := k.Sign(digest[:], SchemeRecoverable)
			require.NoError(t, err)
			pub, _, err := secpecdsa.RecoverCompact(append([]byte{sig[64] + compactID}, sig[:64]...), digest[:])
			require.NoError(t, err)
			return bytes.Equal(pub.SerializeCompressed(), k.Public())
		},
		Ed25519: func(k Key) bool {
			sig, err := k.Sign(message, SchemeEd25519)
			require.NoError(t, err)
			return ed25519.Verify(k.Public(), message, sig)
		},
		P384: func(k Key) bool { return len(k.Public()) == 49 },
		RSA: func(k Key) bool {
			sig, err := k.Sign(digest[:], SchemePKCS1)
			require.NoError(t, err)
			return rsa.VerifyPKCS1v15(&k.(rsaKey).key.PublicKey, crypto.SHA256, digest[:], sig) == nil
		},
		P256: func(k Key) bool {
			sig, err := k.Sign(digest[:], SchemeECDSA)
			require.NoError(t, err)
			x, y := elliptic.UnmarshalCompressed(elliptic.P256(), k.Public())
			pub := ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}
			return ecdsa.Verify(&pub, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:]))
		},
	} {
		key, err := Generate(alg)
		require.NoError(t, err)
		stored, err := Parse(Marshal(key))
		require.NoError(t, err)
		assert.Equal(t, key.Public(), stored.Public(), alg)
		assert.True(t, check(stored), alg)
		_, err = stored.Sign(digest[:], "other")
		assert.Error(t, err, alg)

		out, err := Export(key)
		require.NoError(t, err)
		read := ImportPEM
		if alg == Secp256k1 {
			read = ImportHex
		}
		back, err := read(alg, string(out))
		require.NoError(t, err)
		assert.Equal(t, key.Public(), back.Public(), alg)
	}
}

func TestImportReadsTheUsualKeyFiles(t *testing.T) {
	_, ed, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	block, err := ssh.MarshalPrivateKey(ed, "")
	require.NoError(t, err)
	locked, err := ssh.MarshalPrivateKeyWithPassphrase(ed, "", []byte("dummy"))
	require.NoError(t, err)
	p256, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	sec1, err := x509.MarshalECPrivateKey(p256)
	require.NoError(t, err)
	openssl, err := os.ReadFile("testdata/openssl-secp256k1.pem")
	require.NoError(t, err)
	openssl8, err := os.ReadFile("testdata/openssl-secp256k1-pkcs8.pem")
	require.NoError(t, err)

	for name, in := range map[string]struct{ alg, text string }{
		"openssh":        {Ed25519, string(pem.EncodeToMemory(block))},
		"sec1":           {P256, string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: sec1}))},
		"openssl ec":     {Secp256k1, string(openssl)},
		"openssl pkcs8":  {Secp256k1, string(openssl8)},
		"ed25519 as hex": {Ed25519, ""},
	} {
		if in.text == "" {
			_, err = ImportHex(in.alg, hex.EncodeToString(ed))
		} else {
			_, err = ImportPEM(in.alg, in.text)
		}
		assert.NoError(t, err, name)
	}
	_, err = ImportPEM(Ed25519, string(pem.EncodeToMemory(locked)))
	assert.ErrorIs(t, err, ErrLocked)
	_, err = ImportPEM(Ed25519, string(openssl))
	assert.EqualError(t, err, "the file holds a key for secp256k1, not for Ed25519")
	_, err = ImportPEM(P256, "no key")
	assert.ErrorIs(t, err, errNoPEM)

	order := "fffffffffffffffffffffffffffffffebaaedce6af48a03bbfd25e8cd0364141"
	for _, bad := range []string{order, strings.Repeat("0", 64)} {
		_, err = ImportHex(Secp256k1, bad)
		assert.ErrorIs(t, err, errRange)
	}
	_, err = ImportHex(Secp256k1, "0x1234")
	assert.ErrorIs(t, err, errHex)
	_, err = ImportHex(Ed25519, hex.EncodeToString(append(ed.Seed(), make([]byte, 32)...)))
	assert.ErrorIs(t, err, errHalves)
}
