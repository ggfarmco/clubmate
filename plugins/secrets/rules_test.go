package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/secrets/sign"
)

const (
	payee    = "0x70997970C51812dc3A010C7d01b50e0d17dc79C8"
	baseUSDC = "0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913"
	hlSmall  = `{"action":{"type":"order","orders":[{"a":4,"b":true,"p":"3000","s":"0.01","r":false,"t":{"limit":{"tif":"Ioc"}}}],"grouping":"na"},"nonce":%d,"testnet":false}`
)

func tradeRules() Rules {
	return Rules{
		Formats: []string{sign.HyperliquidAction}, Actions: []string{"order", "cancel"}, Coins: []string{"mainnet:4"},
		Known:      map[string]coin{"mainnet:4": {Name: "ETH", Quote: quoteUSDC}},
		MaxPerSign: map[string]string{"USDC": "50"}, MaxPerDay: map[string]string{"USDC": "100"},
	}
}

func payRules() Rules {
	return Rules{
		Formats: []string{sign.EVMTx}, Chains: []string{"8453"}, To: []string{payee}, Selectors: []string{"transfer"},
		MaxPerSign: map[string]string{"USDC": "100", "ETH": "0.01"}, MaxPerDay: map[string]string{"USDC": "1000", "ETH": "0.05"},
	}
}

func evmPay(more string) string {
	return `{"nonce":1,"chainId":8453,"gas":21000,"gasPrice":1000000,` + more + `}`
}

func usdc(method, to, amount string) string {
	return `"to":"` + baseUSDC + `","data":"0x` + method + strings.Repeat("0", 24) + strings.ToLower(to[2:]) + strings.Repeat("0", 64-len(amount)) + amount + `"`
}

func TestEachRuleRefuses(t *testing.T) {
	t.Parallel()
	key, err := sign.ImportHex(sign.Secp256k1, dummyKey)
	require.NoError(t, err)
	pay := evmPay(usdc("a9059cbb", payee, "f4240"))
	permit := `{"types":{"Permit":[{"name":"owner","type":"address"},{"name":"spender","type":"address"},{"name":"value","type":"uint256"},{"name":"nonce","type":"uint256"},{"name":"deadline","type":"uint256"}]},"primaryType":"Permit","domain":{"name":"USD Coin","chainId":8453,"verifyingContract":"` + baseUSDC + `"},"message":{"owner":"OWN","spender":"` + payee + `","value":"1000000","nonce":0,"deadline":1}}`
	own, err := key.Address(sign.AddressEVM)
	require.NoError(t, err)
	permit = strings.Replace(permit, "OWN", own, 1)
	permits := func() Rules {
		r := payRules()
		r.Formats, r.Domains, r.Primary = []string{sign.EIP712}, []string{"USD Coin"}, []string{"Permit"}
		return r
	}
	vault := strings.Replace(fmt.Sprintf(hlSmall, 1), `"testnet"`, `"vaultAddress":"`+payee+`","testnet"`, 1)
	free := strings.Replace(fmt.Sprintf(hlSmall, 1), `"p":"3000"`, `"p":"0"`, 1)
	empty := strings.Replace(fmt.Sprintf(hlSmall, 1), `"s":"0.01"`, `"s":"0"`, 1)
	whole := strings.Replace(fmt.Sprintf(hlSmall, 1), `"na"`, `"positionTpsl"`, 1)
	spot := strings.Replace(fmt.Sprintf(hlSmall, 1), `"a":4`, `"a":10107`, 1)
	any := []string{anyValue}
	noValue, noSize := "an order with the price 0 or the size 0 has no value to count", "an order on the whole position has no size to count"
	for name, tt := range map[string]struct {
		format, payload string
		rules           func() Rules
		change          func(r *Rules, list []string)
		why             string
		anyWhy          string
	}{
		"formats":        {sign.EVMTx, pay, payRules, func(r *Rules, l []string) { r.Formats = l }, "the format EVM transaction is not in the rules", ""},
		"chains":         {sign.EVMTx, pay, payRules, func(r *Rules, l []string) { r.Chains = l }, "chain 8453 is not in the rules", ""},
		"recipients":     {sign.EVMTx, pay, payRules, func(r *Rules, l []string) { r.To = l }, "the recipient is not in the rules", ""},
		"methods":        {sign.EVMTx, pay, payRules, func(r *Rules, l []string) { r.Selectors = l }, "the method transfer is not in the rules", ""},
		"domains":        {sign.EIP712, permit, permits, func(r *Rules, l []string) { r.Domains = l }, "the domain is not in the rules", ""},
		"primary types":  {sign.EIP712, permit, permits, func(r *Rules, l []string) { r.Primary = l }, "the primary type is not in the rules", ""},
		"spender":        {sign.EIP712, permit, permits, func(r *Rules, l []string) { r.To = l }, "the recipient is not in the rules", ""},
		"actions":        {sign.HyperliquidAction, fmt.Sprintf(hlSmall, 1), tradeRules, func(r *Rules, l []string) { r.Actions = l }, "the action order is not in the rules", ""},
		"coins":          {sign.HyperliquidAction, fmt.Sprintf(hlSmall, 1), tradeRules, func(r *Rules, l []string) { r.Coins = l }, "ETH (asset 4) is not in the rules", ""},
		"vault":          {sign.HyperliquidAction, vault, tradeRules, func(r *Rules, l []string) { r.To = l }, "the recipient is not in the rules", ""},
		"no price":       {sign.HyperliquidAction, free, tradeRules, func(r *Rules, l []string) { r.Coins = l }, noValue, noValue},
		"no size":        {sign.HyperliquidAction, empty, tradeRules, func(r *Rules, l []string) { r.Coins = l }, noValue, noValue},
		"whole position": {sign.HyperliquidAction, whole, tradeRules, func(r *Rules, l []string) { r.Coins = l }, noSize, noSize},
		"spot for what?": {sign.HyperliquidAction, spot, tradeRules, func(r *Rules, l []string) { r.Coins = l }, "asset 10107 is not in the rules", "asset 10107 is not known to be sold for USDC"},
	} {
		req, err := sign.Decode(tt.format, json.RawMessage(tt.payload), key)
		require.NoError(t, err, name)
		r := tt.rules()
		tt.change(&r, nil)
		_, why := r.Check(req)
		assert.Equal(t, tt.why, why, name)
		tt.change(&r, any)
		ok, why := r.Check(req)
		assert.Equal(t, tt.anyWhy, why, name)
		assert.Equal(t, tt.anyWhy == "", ok, name)
	}

	for name, tt := range map[string]struct {
		payload string
		change  func(r *Rules)
		why     string
	}{
		"no limit":            {pay, func(r *Rules) { delete(r.MaxPerSign, "USDC") }, "no limit for USDC"},
		"no day limit":        {pay, func(r *Rules) { delete(r.MaxPerDay, "USDC") }, "no limit for USDC for one day"},
		"over the limit":      {pay, func(r *Rules) { r.MaxPerSign["USDC"] = "0.99" }, "over the limit of 0.99 USDC for one signature"},
		"no limit of the fee": {pay, func(r *Rules) { delete(r.MaxPerSign, "ETH") }, "no limit for ETH, the network fee"},
		"a very high fee":     {strings.Replace(evmPay(`"to":"`+payee+`","value":0`), "1000000", "1000000000000", 1), func(*Rules) {}, "over the limit of 0.01 ETH for one signature"},
		"value and fee":       {evmPay(`"to":"` + payee + `","value":"10000000000000000"`), func(*Rules) {}, "over the limit of 0.01 ETH for one signature"},
		"0 to a stranger":     {evmPay(`"to":"` + baseUSDC + `"`), func(*Rules) {}, "the recipient is not in the rules"},
		"a method not known":  {evmPay(`"to":"` + payee + `","data":"0x3593564c"`), func(r *Rules) { r.Selectors = any }, "the method 0x3593564c is not decoded"},
		"unlimited approval":  {evmPay(usdc("095ea7b3", payee, strings.Repeat("f", 64))), func(r *Rules) { r.Selectors = any }, "an unlimited approval always asks"},
	} {
		req, err := sign.Decode(sign.EVMTx, json.RawMessage(tt.payload), key)
		require.NoError(t, err, name)
		r := payRules()
		tt.change(&r)
		_, why := r.Check(req)
		assert.Equal(t, tt.why, why, name)
	}
}
