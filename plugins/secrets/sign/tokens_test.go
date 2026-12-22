package sign

import (
	"encoding/json"
	"math/big"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	baseUSDC  = "0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913"
	someToken = "0x70997970C51812dc3A010C7d01b50e0d17dc79C8"
	allTokens = "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
)

func word(text string) string { return strings.Repeat("0", 64-len(text)) + strings.ToLower(text) }

func TestTokenCallsAreDecoded(t *testing.T) {
	key := importKey(t, EVMTx, testKey)
	to, amount := word(testVault[2:]), word("ee6b280")
	for name, tt := range map[string]struct {
		contract, data, title, unknown string
		moves                          []Move
	}{
		"transfer":               {baseUSDC, "a9059cbb" + to + amount, "Base · 250 USDC → " + testVault, "", []Move{{testVault, "USDC", big.NewInt(250_000_000)}}},
		"transferFrom":           {baseUSDC, "23b872dd" + word(someToken[2:]) + to + amount, "Base · 250 USDC from " + someToken + " → " + testVault, "", []Move{{testVault, "USDC", big.NewInt(250_000_000)}}},
		"approve":                {baseUSDC, "095ea7b3" + to + amount, "Base · 250 USDC may be spent by " + testVault, "", []Move{{testVault, "USDC", big.NewInt(250_000_000)}}},
		"increaseAllowance":      {baseUSDC, "39509351" + to + amount, "Base · 250 USDC more may be spent by " + testVault, "", []Move{{testVault, "USDC", big.NewInt(250_000_000)}}},
		"unlimited":              {baseUSDC, "095ea7b3" + to + allTokens, "Base · UNLIMITED USDC may be spent by " + testVault, unlimitedApproval, []Move{{testVault, "USDC", maxUint256}}},
		"token with no name":     {someToken, "a9059cbb" + to + amount, "Base · 250000000 units of token " + someToken + " → " + testVault, "", []Move{{testVault, someToken, big.NewInt(250_000_000)}}},
		"bytes after the call":   {baseUSDC, "a9059cbb" + to + amount + "00", "Base · method 0xa9059cbb of " + baseUSDC + ", 0 ETH", "the method 0xa9059cbb is not decoded", nil},
		"bytes before the owner": {baseUSDC, "a9059cbb" + "01" + to[2:] + amount, "Base · method 0xa9059cbb of " + baseUSDC + ", 0 ETH", "the method 0xa9059cbb is not decoded", nil},
	} {
		req, err := Decode(EVMTx, json.RawMessage(`{"nonce":"0x1","chainId":"0x2105","gas":"21000","gasPrice":"1","to":"`+tt.contract+`","data":"0x`+tt.data+`"}`), key)
		require.NoError(t, err, name)
		assert.Equal(t, tt.title, req.Title, name)
		assert.Equal(t, tt.moves, req.Moves, name)
		assert.Equal(t, tt.unknown, strings.Join(req.Unknown, ""), name)
	}
}

func TestPermitsAreDecoded(t *testing.T) {
	key := importKey(t, EIP712, testKey)
	own, err := key.Address(AddressEVM)
	require.NoError(t, err)
	const (
		permit  = `"Permit":[{"name":"owner","type":"address"},{"name":"spender","type":"address"},{"name":"value","type":"uint256"},{"name":"nonce","type":"uint256"},{"name":"deadline","type":"uint256"}]`
		all     = `"Permit":[{"name":"holder","type":"address"},{"name":"spender","type":"address"},{"name":"nonce","type":"uint256"},{"name":"expiry","type":"uint256"},{"name":"allowed","type":"bool"}]`
		details = `"PermitDetails":[{"name":"token","type":"address"},{"name":"amount","type":"uint160"},{"name":"expiration","type":"uint48"},{"name":"nonce","type":"uint48"}]`
		batch   = `"PermitBatch":[{"name":"details","type":"PermitDetails[]"},{"name":"spender","type":"address"},{"name":"sigDeadline","type":"uint256"}],` + details
		move    = `"PermitTransferFrom":[{"name":"permitted","type":"TokenPermissions"},{"name":"spender","type":"address"},{"name":"nonce","type":"uint256"},{"name":"deadline","type":"uint256"}],"TokenPermissions":[{"name":"token","type":"address"},{"name":"amount","type":"uint256"}]`
	)
	item := func(amount string) string {
		return `{"token":"` + baseUSDC + `","amount":"` + amount + `","expiration":1,"nonce":0}`
	}
	other := "typed data that moves no known token has no value that a limit can check"
	for name, tt := range map[string]struct {
		contract, types, primary, message, title, unknown string
	}{
		"permit":           {baseUSDC, permit, "Permit", `{"owner":"` + own + `","spender":"` + testVault + `","value":"250000000","nonce":0,"deadline":1}`, "Base · 250 USDC may be spent by " + testVault, ""},
		"of another owner": {baseUSDC, permit, "Permit", `{"owner":"` + someToken + `","spender":"` + testVault + `","value":"1","nonce":0,"deadline":1}`, "Base · typed data “Permit” for “Token”", other},
		"permit for all":   {baseUSDC, all, "Permit", `{"holder":"` + own + `","spender":"` + testVault + `","nonce":0,"expiry":1,"allowed":true}`, "Base · UNLIMITED USDC may be spent by " + testVault, unlimitedApproval},
		"Permit2 batch":    {permit2, batch, "PermitBatch", `{"details":[` + item("250000000") + `,` + item(maxUint160.String()) + `],"spender":"` + testVault + `","sigDeadline":1}`, "Base · 250 USDC may be spent by " + testVault + " + 1 more", unlimitedApproval},
		"Permit2 transfer": {permit2, move, "PermitTransferFrom", `{"permitted":{"token":"` + baseUSDC + `","amount":"1"},"spender":"` + testVault + `","nonce":0,"deadline":1}`, "Base · 0.000001 USDC may be spent by " + testVault, ""},
		"false Permit2":    {someToken, move, "PermitTransferFrom", `{"permitted":{"token":"` + baseUSDC + `","amount":"1"},"spender":"` + testVault + `","nonce":0,"deadline":1}`, "Base · typed data “PermitTransferFrom” for “Token”", other},
	} {
		req, err := Decode(EIP712, json.RawMessage(`{"types":{`+tt.types+`},"primaryType":"`+tt.primary+`","domain":{"name":"Token","chainId":8453,"verifyingContract":"`+tt.contract+`"},"message":`+tt.message+`}`), key)
		require.NoError(t, err, name)
		assert.Equal(t, tt.title, req.Title, name)
		assert.Equal(t, tt.unknown, strings.Join(req.Unknown, ""), name)
		assert.Equal(t, tt.unknown == other, len(req.Moves) == 0, name)
	}
}

func TestWhatTheUserTypesInTheRules(t *testing.T) {
	for text, want := range map[string]string{
		strings.ToLower(testVault):                                       testVault,
		"US517G5965aydkZ46HS38QLi7UQiSojurfbQfKCELFx":                    "US517G5965aydkZ46HS38QLi7UQiSojurfbQfKCELFx",
		"1BvBMSEYstWetqTFn5Au4m4GFg7xJaNVN2":                             "1BvBMSEYstWetqTFn5Au4m4GFg7xJaNVN2",
		"tb1qw508d6qejxtdg4y5r3zarvary0c5xw7kxpjzsx":                     "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4",
		"BC1P0XLXVLHEMJA6C4DQV22UAPCTQUPFHLXM9H8Z3K2E72Q4K9HCZ7VQZK5JJ0": "bc1p0xlxvlhemja6c4dqv22uapctqupfhlxm9h8z3k2e72q4k9hcz7vqzk5jj0",
		"0x7099": "",
		"bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t5":  "",
		"tb1q0xlxvlhemja6c4dqv22uapctqupfhlxm9h8z3k2": "",
		"1BvBMSEYstWetqTFn5Au4m4GFg7xJaNVN3":          "",
		"":                                            "",
	} {
		got, err := Recipient(text)
		assert.Equal(t, want, got, text)
		assert.Equal(t, want == "", err != nil, text)
	}

	asset, ok := Asset(strings.ToLower(baseUSDC))
	assert.True(t, ok)
	assert.Equal(t, "USDC", asset)
	_, ok = Asset("MYCOIN")
	assert.False(t, ok, "a symbol that a contract gives itself is never used")

	n, err := ParseAmount("ETH", "0.01")
	require.NoError(t, err)
	assert.Equal(t, big.NewInt(10_000_000_000_000_000), n)
	for asset, text := range map[string]string{"USDC": "0.0000001", someToken: "1.5", "ETH": "-1", "SOL": "1,5"} {
		_, err := ParseAmount(asset, text)
		assert.Error(t, err, asset)
	}

	method, err := Method("0xa9059cbb")
	require.NoError(t, err)
	assert.Equal(t, "transfer", method)
	_, err = Method("mint")
	assert.Error(t, err)
}
