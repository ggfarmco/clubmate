package sign

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJWSVectorsSign(t *testing.T) {
	for _, v := range vectors[struct{ Name, Algorithm, PEM, Key, Signed string }](t, "jws") {
		var key Key
		var err error
		if v.PEM != "" {
			key, err = ImportPEM(v.Algorithm, v.PEM)
		} else {
			key, err = ImportHex(v.Algorithm, v.Key)
		}
		require.NoError(t, err)
		input := v.Signed[:strings.LastIndex(v.Signed, ".")]
		req, err := Decode(JWS, quoted(t, input), key)
		require.NoError(t, err)
		got, err := Sign(req, key)
		require.NoError(t, err)
		assert.Equal(t, v.Signed, got.Tx, v.Name)
	}
}

func TestJWSSignaturesVerify(t *testing.T) {
	ec := func(sum []byte) func(Key, []byte) bool {
		return func(k Key, sig []byte) bool {
			half := len(sig) / 2
			return ecdsa.Verify(&k.(nistKey).key.PublicKey, sum, new(big.Int).SetBytes(sig[:half]), new(big.Int).SetBytes(sig[half:]))
		}
	}
	input := func(alg string) []byte {
		return []byte(base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"`+alg+`"}`)) + "." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"bot","aud":["a","b"],"exp":1300819380}`)))
	}
	s256, p256, s384 := sha256.Sum256(input("ES256")), sha256.Sum256(input("PS256")), sha512.Sum384(input("ES384"))
	for alg, tt := range map[string]struct {
		key    string
		verify func(Key, []byte) bool
	}{
		"ES256": {P256, ec(s256[:])},
		"ES384": {P384, ec(s384[:])},
		"PS256": {RSA, func(k Key, sig []byte) bool {
			return rsa.VerifyPSS(&k.(rsaKey).key.PublicKey, crypto.SHA256, p256[:], sig, nil) == nil
		}},
	} {
		key, err := Generate(tt.key)
		require.NoError(t, err)
		req, err := Decode(JWS, json.RawMessage(`{"header": {"alg":"`+alg+`"}, "payload": {"sub":"bot", "aud":["a","b"], "exp":1300819380}}`), key)
		require.NoError(t, err)
		assert.Equal(t, `JWT for “["a", "b"]” as “bot”`, req.Title)
		assert.Contains(t, req.Summary, Line{Label: "Expires", Value: "2011-03-22 18:43:00 UTC"})
		signed, err := Sign(req, key)
		require.NoError(t, err)
		sig, err := base64.RawURLEncoding.DecodeString(signed.Signature)
		require.NoError(t, err)
		assert.True(t, tt.verify(key, sig), alg)
	}
}

func TestJWSRefusesAMismatchedAlg(t *testing.T) {
	key, err := Generate(P256)
	require.NoError(t, err)
	for header, want := range map[string]string{
		`{"alg":"none"}`:  "none",
		`{}`:              "alg",
		`{"alg":"RS256"}`: "needs a key for RSA",
		`{"alg":"ES256","b64":false,"crit":["b64"]}`: "crit",
		`{"alg":"ES256","alg":"none"}`:               "twice",
	} {
		_, err := Decode(JWS, json.RawMessage(`{"header":`+header+`,"payload":{}}`), key)
		assert.ErrorContains(t, err, want, header)
	}
}
