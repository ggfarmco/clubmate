package sign

import (
	"encoding/base64"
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

func TestVectorsSignEVMTransactions(t *testing.T) {
	for _, v := range vectors[struct {
		Name, Key, Unsigned, Signature, Signed, Hash string
		JSON                                         json.RawMessage
	}](t, "evmtx") {
		t.Run(v.Name, func(t *testing.T) {
			key := importKey(t, EVMTx, v.Key)
			for _, payload := range []string{`"` + v.Unsigned + `"`, string(v.JSON)} {
				req, err := Decode(EVMTx, json.RawMessage(payload), key)
				require.NoError(t, err)
				got, err := Sign(req, key)
				require.NoError(t, err)
				assert.Equal(t, Signed{Signature: v.Signature, TxHash: v.Hash, Tx: v.Signed}, got)
			}
		})
	}
}

func TestUnknownTransactionTypesAreRefused(t *testing.T) {
	key := importKey(t, EVMTx, testKey)
	plain := `"nonce":"0x1","gas":"0x5208","to":"` + testVault + `","value":"0x1"`
	tests := []struct {
		name, payload, want string
	}{
		{"legacy with no chain id", `{` + plain + `,"gasPrice":"0x1"}`, "chainId"},
		{"legacy bytes with no chain id", `"0xe40901825208943535353535353535353535353535353535353535880de0b6b3a764000080"`, "EIP-155"},
		{"type 1", `{` + plain + `,"type":"0x1","chainId":"0x1","gasPrice":"0x1","accessList":[]}`, "type 1"},
		{"type 1 bytes", `"0x01c0"`, "type 1"},
		{"type 3", `{` + plain + `,"type":"0x3","chainId":"0x1","maxFeePerGas":"0x1"}`, "type 3"},
		{"type 3 bytes", `"0x03c0"`, "type 3"},
		{"type 4 bytes", `"0x04c0"`, "type 4"},
		{"a list of authorizations", `{` + plain + `,"type":"0x2","chainId":"0x1","maxFeePerGas":"0x1","maxPriorityFeePerGas":"0x1","authorizationList":[]}`, "authorizationList"},
		{"two prices", `{` + plain + `,"chainId":"0x1","gasPrice":"0x1","maxFeePerGas":"0x1"}`, "gasPrice"},
		{"another sender", `{` + plain + `,"chainId":"0x1","gasPrice":"0x1","from":"` + testVault + `"}`, "from"},
		{"a wrong checksum", `{"nonce":"0x1","gas":"0x5208","to":"0x1719884Eb866CB12B2287399b15f7dB5E7d775EA","value":"0x1","chainId":"0x1","gasPrice":"0x1"}`, "checksum"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Decode(EVMTx, json.RawMessage(tt.payload), key)
			assert.ErrorContains(t, err, tt.want)
		})
	}
}

func TestTrailingBytesAreRefused(t *testing.T) {
	evm := vectors[struct{ Unsigned, Key string }](t, "evmtx")
	for _, v := range evm {
		for _, payload := range []string{v.Unsigned + "00", v.Unsigned[:len(v.Unsigned)-2]} {
			_, err := Decode(EVMTx, json.RawMessage(`"`+payload+`"`), importKey(t, EVMTx, v.Key))
			assert.Error(t, err)
		}
	}
	for _, v := range vectors[struct{ Payload, Key string }](t, "solana") {
		raw, err := base64.StdEncoding.DecodeString(v.Payload)
		require.NoError(t, err)
		for _, message := range [][]byte{append(raw, 0), raw[:len(raw)-1]} {
			payload, err := json.Marshal(base64.StdEncoding.EncodeToString(message))
			require.NoError(t, err)
			_, err = Decode(SolanaTx, payload, importKey(t, SolanaTx, v.Key))
			assert.Error(t, err)
		}
	}
	for _, format := range Formats() {
		_, err := Decode(format, json.RawMessage(`"0x00" "0x00"`), importKey(t, format, testKey))
		assert.ErrorContains(t, err, "JSON", format)
	}
}

func TestHyperliquidKeyOrderIsKept(t *testing.T) {
	digest := func(order string) []byte {
		req, err := hyperliquid(t, `{"type":"order","orders":[`+order+`],"grouping":"na"}`)
		require.NoError(t, err)
		return req.Digest
	}
	assert.NotEqual(t, digest(limitOrder), digest(`{"b":true,"a":4,"p":"3120","s":"0.02","r":false,"t":{"limit":{"tif":"Ioc"}}}`))

	for _, order := range []string{strings.Replace(limitOrder, `"a":4`, `"a":4,"a":5`, 1), strings.Replace(limitOrder, `"a":4`, `"a":4.5`, 1), strings.Replace(limitOrder, `"3120"`, `"-3120"`, 1)} {
		_, err := hyperliquid(t, `{"type":"order","orders":[`+order+`],"grouping":"na"}`)
		assert.Error(t, err, order)
	}
}

func TestUserSignedActionsAreRefused(t *testing.T) {
	for _, action := range []string{`{"type":"usdSend","destination":"0x00"}`, `{"type":"approveAgent"}`, `{"type":"newThing","signatureChainId":"0x66eee"}`} {
		_, err := hyperliquid(t, action)
		assert.ErrorContains(t, err, "send it as eip712")
	}
}

func TestWhatAHyperliquidActionHolds(t *testing.T) {
	order := func(more ...string) string { return strings.NewReplacer(more...).Replace(limitOrder) }
	tests := []struct {
		name, action string
		title        string
		value        int64
		assets       []string
		unknown      string
	}{
		{"order", `{"type":"order","orders":[` + limitOrder + `],"grouping":"na"}`, "Hyperliquid · buy 0.02 of asset 4 at 3120 USDC", 62_400_000, []string{"mainnet:4"}, ""},
		{"two orders", `{"type":"order","orders":[` + limitOrder + `,` + order(`"a":4`, `"a":5`, `"b":true`, `"b":false`) + `],"grouping":"na"}`, "Hyperliquid · buy 0.02 of asset 4 at 3120 USDC + 1 more", 124_800_000, []string{"mainnet:4", "mainnet:5"}, ""},
		{"rounded up", `{"type":"order","orders":[` + order(`"3120"`, `"0.0000001"`) + `],"grouping":"na"}`, "Hyperliquid · buy 0.02 of asset 4 at 0.0000001 USDC", 1, []string{"mainnet:4"}, ""},
		{"trigger", `{"type":"order","orders":[` + order(`{"limit":{"tif":"Ioc"}}`, `{"trigger":{"isMarket":true,"triggerPx":"4000","tpsl":"sl"}}`) + `],"grouping":"na"}`, "Hyperliquid · buy 0.02 of asset 4 at 3120 USDC", 80_000_000, []string{"mainnet:4"}, ""},
		{"builder", `{"type":"order","orders":[` + limitOrder + `],"grouping":"na","builder":{"b":"0x00","f":10}}`, "", 62_400_000, []string{"mainnet:4"}, "builder"},
		{"priority fee", `{"type":"order","orders":[` + limitOrder + `],"grouping":{"p":5}}`, "", 62_400_000, []string{"mainnet:4"}, "grouping"},
		{"unknown field of an order", `{"type":"order","orders":[` + order(`"a":4`, `"a":4,"z":1`) + `],"grouping":"na"}`, "", 62_400_000, []string{"mainnet:4"}, "z"},
		{"builder perp", `{"type":"order","orders":[` + order(`"a":4`, `"a":110000`) + `],"grouping":"na"}`, "", 62_400_000, []string{"mainnet:110000"}, "110000"},
		{"modify with its flag", `{"type":"modify","oid":7,"order":` + limitOrder + `,"a":true}`, "Hyperliquid · change order 7: buy 0.02 of asset 4 at 3120 USDC", 62_400_000, []string{"mainnet:4"}, ""},
		{"modify with a number as the flag", `{"type":"modify","oid":7,"order":` + limitOrder + `,"a":9}`, "", 62_400_000, []string{"mainnet:4"}, "a"},
		{"batch modify", `{"type":"batchModify","modifies":[{"oid":"0x01","order":` + limitOrder + `}]}`, "Hyperliquid · change order 0x01: buy 0.02 of asset 4 at 3120 USDC", 62_400_000, []string{"mainnet:4"}, ""},
		{"cancel", `{"type":"cancel","cancels":[{"a":4,"o":77}],"f":true}`, "Hyperliquid · cancel order 77 of asset 4", 0, []string{"mainnet:4"}, ""},
		{"cancel by cloid", `{"type":"cancelByCloid","cancels":[{"asset":5,"cloid":"0x01"}]}`, "Hyperliquid · cancel order 0x01 of asset 5", 0, []string{"mainnet:5"}, ""},
		{"another action", `{"type":"updateLeverage","asset":4,"isCross":true,"leverage":20}`, "Hyperliquid · updateLeverage", 0, nil, "updateLeverage"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := hyperliquid(t, tt.action)
			require.NoError(t, err)
			if tt.title != "" {
				assert.Equal(t, tt.title, req.Title)
			}
			value := new(big.Int)
			for _, m := range req.Moves {
				assert.Equal(t, "USDC", m.Asset)
				value.Add(value, m.Value)
			}
			assert.Equal(t, tt.value, value.Int64())
			assert.Equal(t, tt.assets, req.Assets)
			if tt.unknown == "" {
				assert.Empty(t, req.Unknown)
				return
			}
			assert.Contains(t, strings.Join(req.Unknown, "\n"), tt.unknown)
		})
	}
}

func TestTheModifyFlagIsNotAnAsset(t *testing.T) {
	req, err := hyperliquid(t, `{"type":"batchModify","modifies":[{"oid":7,"order":`+limitOrder+`}],"a":true}`)
	require.NoError(t, err)
	assert.Equal(t, []string{"mainnet:4"}, req.Assets)
	assert.Contains(t, req.Summary, Line{Label: "Always place", Value: "yes"})
}

func TestFeeOfEachFormat(t *testing.T) {
	key := importKey(t, EVMTx, testKey)
	base := `"nonce":"0x1","to":"` + testVault + `","chainId":"0x2105","gas":"100000",`
	for payload, want := range map[string]int64{
		`{` + base + `"gasPrice":"20"}`:                                2_000_000,
		`{` + base + `"maxFeePerGas":"30","maxPriorityFeePerGas":"1"}`: 3_000_000,
	} {
		req, err := Decode(EVMTx, json.RawMessage(payload), key)
		require.NoError(t, err)
		assert.Equal(t, big.NewInt(want), req.Fee)
		assert.Equal(t, "ETH", req.FeeAsset)
	}
	req, err := hyperliquid(t, `{"type":"scheduleCancel"}`)
	require.NoError(t, err)
	assert.Nil(t, req.Fee)
}

func TestWhatATransactionMoves(t *testing.T) {
	bob := "US517G5965aydkZ46HS38QLi7UQiSojurfbQfKCELFx"
	sol := map[string]Request{}
	for _, v := range vectors[struct {
		Name, Key string
		Payload   json.RawMessage
	}](t, "solana") {
		req, err := Decode(SolanaTx, v.Payload, importKey(t, SolanaTx, v.Key))
		require.NoError(t, err)
		sol[v.Name] = req
	}
	assert.Equal(t, []Move{{To: bob, Asset: "SOL", Value: big.NewInt(1_500_000_000)}}, sol["transfer"].Moves)
	assert.Equal(t, "Solana · 1.5 SOL → "+bob, sol["transfer"].Title)
	assert.Empty(t, sol["transfer"].Unknown)
	assert.Equal(t, "EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v", sol["token transfer"].Moves[0].Asset)
	assert.NotEmpty(t, sol["recipient in an address table"].Unknown)
	assert.True(t, strings.HasPrefix(sol["recipient in an address table"].Title, "Solana · not all decoded: 1.5 SOL"))

	key := importKey(t, EVMTx, testKey)
	evm := func(more string) Request {
		req, err := Decode(EVMTx, json.RawMessage(`{"nonce":"0x1","chainId":"0x2105","gas":"21000","gasPrice":"1","value":"200000000000000000"`+more+`}`), key)
		require.NoError(t, err)
		return req
	}
	plain := evm(`,"to":"` + strings.ToLower(testVault) + `"`)
	assert.Equal(t, "Base · 0.2 ETH → "+testVault, plain.Title)
	assert.Equal(t, []Move{{To: testVault, Asset: "ETH", Value: big.NewInt(200_000_000_000_000_000)}}, plain.Moves)
	assert.Empty(t, plain.Unknown)
	call := evm(`,"to":"` + testVault + `","data":"0x3593564c00"`)
	assert.Equal(t, "0x3593564c", call.Selector)
	assert.NotEmpty(t, call.Unknown)
	create := evm(`,"data":"0x6000"`)
	assert.Equal(t, "Base · new contract, 0.2 ETH", create.Title)
	assert.NotEmpty(t, create.Unknown)
}

func TestTypedDataThatDoesNotFitItsTypesIsRefused(t *testing.T) {
	key := importKey(t, EIP712, testKey)
	doc := func(message string) json.RawMessage {
		return json.RawMessage(`{` + mailTypes + `,"message":` + message + `}`)
	}
	req, err := Decode(EIP712, doc(`{"to":"`+testVault+`","note":"a\nWhy it asks: no\u202e","more":1}`), key)
	require.NoError(t, err)
	assert.Equal(t, "Base · typed data “Mail” for “Mail”", req.Title)
	assert.Contains(t, req.Summary, Line{Label: "note", Value: `“a\nWhy it asks: no\u202e”`})
	assert.Contains(t, req.Summary, Line{Label: "Not signed", Value: "“more”"})

	for _, message := range []string{`{"to":"` + testVault + `"}`, `{"to":"0x01","note":""}`, `{"to":"` + testVault + `","note":5}`, `{"to":null,"note":""}`} {
		_, err := Decode(EIP712, doc(message), key)
		assert.Error(t, err, message)
	}

	_, err = Decode(EIP712, json.RawMessage(`{"types":{"Mail":[{"name":"to","type":"address[x) Evil(uint256 y][]"}]},"primaryType":"Mail","domain":{},"message":{"to":[]}}`), key)
	assert.ErrorContains(t, err, "is no type")

	req, err = Decode(EIP712, json.RawMessage(`{"types":{"Agent":[{"name":"source","type":"string"},{"name":"connectionId","type":"bytes32"}]},"primaryType":"Agent","domain":{"name":"Exchange","version":"1","chainId":1337,"verifyingContract":"0x0000000000000000000000000000000000000000"},"message":{"source":"a","connectionId":"0x`+strings.Repeat("11", 32)+`"}}`), key)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(req.Title, "Blind signing: "), req.Title)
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

func hyperliquid(t *testing.T, action string) (Request, error) {
	t.Helper()
	return Decode(HyperliquidAction, json.RawMessage(`{"action":`+action+`,"nonce":1,"testnet":false}`), importKey(t, HyperliquidAction, testKey))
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
