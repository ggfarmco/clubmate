package sign

import (
	"encoding/hex"
	"encoding/json"
	"math/big"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testKey    = "0x0123456789012345678901234567890123456789012345678901234567890123"
	testVault  = "0x1719884eb866CB12B2287399b15f7dB5E7d775EA"
	limitOrder = `{"a":4,"b":true,"p":"3120","s":"0.02","r":false,"t":{"limit":{"tif":"Ioc"}}}`
	mailTypes  = `"types":{"Mail":[{"name":"to","type":"address"},{"name":"note","type":"string"}]},"primaryType":"Mail","domain":{"name":"Mail","chainId":8453}`
)

func TestVectorsSign(t *testing.T) {
	for _, format := range []string{EIP191, EIP712, HyperliquidAction, SolanaTx} {
		file := map[string]string{EIP191: "eip191", EIP712: "eip712", HyperliquidAction: "hyperliquid", SolanaTx: "solana"}[format]
		for _, v := range vectors[struct {
			Name, Key, Signature string
			Payload              json.RawMessage
			Fee                  *big.Int
		}](t, file) {
			t.Run(format+"/"+v.Name, func(t *testing.T) {
				key := importKey(t, format, v.Key)
				req, err := Decode(format, v.Payload, key)
				require.NoError(t, err)
				got, err := Sign(req, key)
				require.NoError(t, err)
				assert.Equal(t, v.Signature, got.Signature)
				assert.Equal(t, v.Fee, req.Fee)
			})
		}
	}
}

func TestOnlyADecodedRequestIsSigned(t *testing.T) {
	key := importKey(t, Digest, testKey)
	_, err := Sign(Request{Format: Digest, Digest: make([]byte, 32)}, key)
	assert.Error(t, err)

	req, err := Decode(Digest, json.RawMessage(`"0x`+strings.Repeat("11", 32)+`"`), key)
	require.NoError(t, err)
	assert.Equal(t, "Blind signing: 0x"+strings.Repeat("11", 32), req.Title)
	other, err := Generate(Secp256k1)
	require.NoError(t, err)
	_, err = Sign(req, other)
	assert.Error(t, err)

	_, err = Decode(SolanaTx, vectors[struct{ Payload json.RawMessage }](t, "solana")[0].Payload, importKey(t, SolanaTx, testKey))
	assert.ErrorContains(t, err, "does not ask for a signature of this key")
	_, err = Decode(EIP191, json.RawMessage(`"hi"`), importKey(t, SolanaTx, testKey))
	assert.ErrorContains(t, err, "secp256k1")
}

func importKey(t *testing.T, format, text string) Key {
	t.Helper()
	alg := Secp256k1
	if format == SolanaTx {
		alg = Ed25519
	}
	key, err := ImportHex(alg, text)
	require.NoError(t, err)
	return key
}

func FuzzDecode(f *testing.F) {
	raw, _ := hex.DecodeString(strings.TrimPrefix(testKey, "0x"))
	keys := map[string]Key{}
	for _, format := range Formats() {
		alg := Secp256k1
		if format == SolanaTx {
			alg = Ed25519
		}
		keys[format], _ = fromScalar(alg, raw)
	}
	for n, file := range []string{"evmtx", "eip191", "eip712", "hyperliquid", "solana", "psbt"} {
		raw, _ := os.ReadFile("testdata/" + file + ".json")
		var seeds struct {
			Vectors []struct{ Payload, JSON json.RawMessage }
		}
		_ = json.Unmarshal(raw, &seeds)
		for _, v := range seeds.Vectors {
			f.Add(n, []byte(string(v.Payload)+string(v.JSON)))
		}
	}
	f.Fuzz(func(t *testing.T, n int, payload []byte) {
		format := Formats()[(n%len(Formats())+len(Formats()))%len(Formats())]
		if req, err := Decode(format, payload, keys[format]); err == nil {
			_, err = Sign(req, keys[format])
			require.NoError(t, err)
		}
	})
}
