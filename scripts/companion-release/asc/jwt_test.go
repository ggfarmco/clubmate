package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTokenIsES256SignedByTheKeyFileWithTheAPIClaims(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "AuthKey.p8")
	require.NoError(t, os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600))

	tokens, err := newTokenSource(path, "KEY123", "issuer-1")
	require.NoError(t, err)
	token, err := tokens.Token()
	require.NoError(t, err)

	parts := strings.Split(token, ".")
	require.Len(t, parts, 3)
	enc := base64.RawURLEncoding
	var header map[string]string
	var claims map[string]any
	decodeJSON(t, parts[0], &header)
	decodeJSON(t, parts[1], &claims)
	require.Equal(t, map[string]string{"alg": "ES256", "kid": "KEY123", "typ": "JWT"}, header)
	require.Equal(t, "issuer-1", claims["iss"])
	require.Equal(t, "appstoreconnect-v1", claims["aud"])
	require.InDelta(t, tokenLifetime.Seconds(), claims["exp"].(float64)-claims["iat"].(float64), 0)

	sig, err := enc.DecodeString(parts[2])
	require.NoError(t, err)
	require.Len(t, sig, 64)
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r, s := new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])
	require.True(t, ecdsa.Verify(&key.PublicKey, digest[:], r, s))
}

func decodeJSON(t *testing.T, part string, v any) {
	t.Helper()
	data, err := base64.RawURLEncoding.DecodeString(part)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, v))
}
