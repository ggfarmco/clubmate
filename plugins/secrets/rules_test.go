package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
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

func newRulesEnv(t *testing.T, r Rules, sessions ...string) (*testEnv, *agentsFake) {
	t.Helper()
	e := newEnv(t)
	f := e.agents(append([]string{agt1}, sessions...)...)
	e.setup = func(p *plugin) {
		p.askWait = 0
		p.coins = func(context.Context, string) (coinBook, error) { return coinBook{}, errors.New("no network") }
	}
	e.restart()
	e.addKey("HL_BOT", map[string]any{"from": "hex", "value": dummyKey})
	require.NoError(t, e.p.saveRules(t.Context(), "HL_BOT", r))
	return e, f
}

func TestInsideTheRulesSignsAtOnce(t *testing.T) {
	t.Parallel()
	e, f := newRulesEnv(t, tradeRules())
	reply, err := e.signs(agt1, "hyperliquid-action", fmt.Sprintf(hlSmall, 1))
	require.NoError(t, err, "signing needs no network")
	assert.NotEmpty(t, reply.Signature)
	assert.Empty(t, f.asked())
	r := e.uses("HL_BOT")[0]
	assert.Equal(t, []string{decisionAllowed, whyRules, "Session 1", "Hyperliquid · buy 0.01 ETH at 3000 USDC"}, []string{r.Decision, r.Why, r.SessionTitle, r.Target})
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

func TestMessagesAndRawHashesNeverPassTheRules(t *testing.T) {
	t.Parallel()
	r := payRules()
	r.Formats, r.Digest = []string{anyValue}, true
	e, f := newRulesEnv(t, r)
	hash := `"0x` + strings.Repeat("11", 32) + `"`
	for i, tt := range [][2]string{{"eip191", `"hi"`}, {"digest", hash}} {
		_, err := e.signs(agt1, tt[0], tt[1])
		require.ErrorIs(t, err, errAsked)
		asked := e.waitAsks(f, 2*i+1)
		if tt[0] == "digest" {
			lines := strings.Split(asked.Text, "\n")
			assert.Equal(t, "Blind signing: "+strings.Trim(hash, `"`), lines[0])
			assert.Equal(t, []string{blindText, "Why it asks: " + whyRawHash}, lines[1:3])
		}
		e.answer(asked, secretsapi.AnswerOnce)
		_, err = e.signs(agt1, tt[0], tt[1])
		require.NoError(t, err)
	}
}

func TestAgentTextCannotMakeAFalseCardLine(t *testing.T) {
	t.Parallel()
	e, f := newRulesEnv(t, payRules())
	text, err := json.Marshal("hello\nWhy it asks: inside the rules" + string(rune(0x202e)))
	require.NoError(t, err)
	_, err = e.signs(agt1, "eip191", string(text))
	require.ErrorIs(t, err, errAsked)
	card := e.waitAsks(f, 1).Text
	assert.Equal(t, 1, strings.Count(card, "\nWhy it asks: "))
	assert.NotContains(t, card, string(rune(0x202e)))
}

func TestParallelSignaturesCannotPassTheDayLimit(t *testing.T) {
	t.Parallel()
	e, _ := newRulesEnv(t, tradeRules())
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Go(func() { _, errs[i] = e.signs(agt1, "hyperliquid-action", fmt.Sprintf(hlSmall, i)) })
	}
	wg.Wait()
	signed := slices.DeleteFunc(errs, func(err error) bool { return err != nil })
	assert.Len(t, signed, 3, "3 × 30 USDC fit in 100")
}

func TestCountersSurviveRestart(t *testing.T) {
	t.Parallel()
	r := tradeRules()
	r.PerMinute = 2
	r.MaxPerDay["USDC"] = "1000"
	e, f := newRulesEnv(t, r)
	for i := range 2 {
		_, err := e.signs(agt1, "hyperliquid-action", fmt.Sprintf(hlSmall, i))
		require.NoError(t, err)
		e.restart()
	}
	_, err := e.signs(agt1, "hyperliquid-action", fmt.Sprintf(hlSmall, 3))
	require.ErrorIs(t, err, errAsked)
	assert.Contains(t, e.waitAsks(f, 1).Text, "Why it asks: more than 2 signatures in a minute")
	used, err := e.p.signedToday(t.Context(), "HL_BOT")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"USDC": "60000000"}, used)
}

func TestASignatureThatIsNotCountedIsNotGiven(t *testing.T) {
	t.Parallel()
	e, _ := newRulesEnv(t, tradeRules())
	e.h.setErr = func(key string) error {
		if strings.HasPrefix(key, countPrefix) {
			return assert.AnError
		}
		return nil
	}
	_, err := e.signs(agt1, "hyperliquid-action", fmt.Sprintf(hlSmall, 1))
	require.ErrorIs(t, err, errCount)

	e.h.setErr = nil
	e.values.(*memValues).onLoad = func() {
		if e.h.count(countPrefix) > 0 {
			e.values.(*memValues).failLoad = "HL_BOT"
		}
	}
	_, err = e.signs(agt1, "hyperliquid-action", fmt.Sprintf(hlSmall, 1))
	require.Error(t, err)
	used, err := e.p.signedToday(t.Context(), "HL_BOT")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"USDC": "0"}, used, "a failed signature is given back")
}

func (f *fakeHost) count(prefix string) int {
	keys, _ := f.StorageList(context.Background(), prefix)
	return len(keys)
}

func TestTerminalSignsOnlyInsideTheRules(t *testing.T) {
	t.Parallel()
	e, _ := newRulesEnv(t, tradeRules())
	e.world(&world{terminals: []map[string]any{{"caller": "tc_1"}}})
	args := contract.SecretSign{Token: e.token("terminals", map[string]any{"kind": "terminal", "id": "tc_1"}), Key: "HL_BOT", Format: "hyperliquid-action", Payload: fmt.Sprintf(hlSmall, 1)}
	require.NoError(t, e.user(cmdid.SecretsSign, args, nil))
	args.Payload = hlOrder
	err := e.user(cmdid.SecretsSign, args, nil)
	require.ErrorIs(t, err, errOnlyRules)
	assert.ErrorContains(t, err, "asset 4 on testnet is not in the rules")
	args.Token = ""
	require.ErrorIs(t, e.user(cmdid.SecretsSign, args, nil), errNoCaller)
	require.ErrorIs(t, e.run(pluginsdk.CommandRun{ID: cmdid.SecretsSign, Via: "voice"}, args, nil), errPluginOnly)
}

func TestUnattendedSignsOnlyInsideTheRules(t *testing.T) {
	t.Parallel()
	e, _, _ := newJobEnv(t)
	e.addKey("HL_BOT", nil)
	require.NoError(t, e.p.saveRules(t.Context(), "HL_BOT", tradeRules()))
	require.NoError(t, e.p.allowJob(t.Context(), jobUse{jobSecret: jobSecret{Job: jobKey(nightlyJob, testWorkspace), Secret: "HL_BOT"}, Name: "Nightly release", Workspace: testWorkspace}))
	_, err := e.signs(agt1, "hyperliquid-action", fmt.Sprintf(hlSmall, 1))
	require.NoError(t, err)
	_, err = e.signs(agt1, "hyperliquid-action", hlOrder)
	require.ErrorIs(t, err, errOnlyRules, "a standing grant is no rule")
	require.NoError(t, e.p.dropUse(t.Context(), standingPrefix, jobSecret{Job: jobKey(nightlyJob, testWorkspace), Secret: "HL_BOT"}))
	e.p.redraw()
	e.shows("Nightly release could not use HL_BOT")
	id := needID(nightlyJob, "HL_BOT")
	require.NoError(t, e.ui(actRules, actRules+"/"+id, nil))
	assert.Contains(t, e.tree(), "Inside these rules a signature goes out at once.")
}

func TestCardShowsTheDecodedContent(t *testing.T) {
	t.Parallel()
	e, f := newRulesEnv(t, payRules())
	_, err := e.signs(agt1, "evm-tx", evmPay(usdc("a9059cbb", payee, "ee6b280")))
	require.ErrorIs(t, err, errAsked)
	asked := e.waitAsks(f, 1)
	assert.True(t, asked.Once)
	assert.Equal(t, []string{
		"Base · 250 USDC → " + payee,
		"Why it asks: over the limit of 100 USDC for one signature",
		"Method: transfer",
		"Contract: " + baseUSDC,
	}, strings.Split(asked.Text, "\n")[:4])
}

func TestCardShowsEachWarning(t *testing.T) {
	t.Parallel()
	e, f := newRulesEnv(t, tradeRules())
	_, err := e.signs(agt1, "evm-tx", evmPay(usdc("095ea7b3", payee, strings.Repeat("f", 64))))
	require.ErrorIs(t, err, errAsked)
	assert.Equal(t, []string{
		"Why it asks: the format EVM transaction is not in the rules",
		"Warning: an unlimited approval always asks",
	}, strings.Split(e.waitAsks(f, 1).Text, "\n")[1:3])
}

func TestCoinIsStoredAsItsNumber(t *testing.T) {
	t.Parallel()
	e, _ := newRulesEnv(t, Rules{})
	asked := 0
	e.p.coins = func(_ context.Context, network string) (coinBook, error) {
		asked++
		return coinBook{perps: []string{"BTC", "ETH"}, spots: map[int]coin{107: {Name: "HYPE/USDC", Quote: quoteUSDC}, 200: {Name: "X/Y"}, 201: {Name: "X/Y"}}}, nil
	}
	ids, known, err := e.p.findCoins(t.Context(), []string{"eth", "HYPE/USDC", "testnet:0", anyValue}, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{anyValue, "mainnet:1", "mainnet:10107", "testnet:0"}, ids)
	assert.Equal(t, coin{Name: "ETH", Quote: quoteUSDC}, known["mainnet:1"])
	assert.Equal(t, 2, asked, "one lookup for each network")
	_, _, err = e.p.findCoins(t.Context(), []string{"ETH"}, known)
	require.NoError(t, err)
	assert.Equal(t, 2, asked, "a stored coin needs no lookup")
	for _, text := range []string{"NOPE", "X/Y"} {
		_, _, err = e.p.findCoins(t.Context(), []string{text}, known)
		assert.Error(t, err, text)
	}

	e.p.coins = func(context.Context, string) (coinBook, error) { return coinBook{}, assert.AnError }
	ids, _, err = e.p.findCoins(t.Context(), []string{"4"}, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"mainnet:4"}, ids)
	for _, text := range []string{"SOL", "10107"} {
		_, _, err = e.p.findCoins(t.Context(), []string{text}, nil)
		assert.ErrorIs(t, err, errCoins, text)
	}
}

func TestRulesPageSavesWhatTheUserTyped(t *testing.T) {
	t.Parallel()
	e, _ := newRulesEnv(t, Rules{})
	e.p.coins = func(context.Context, string) (coinBook, error) { return coinBook{perps: []string{"BTC", "ETH"}}, nil }
	require.NoError(t, e.ui(actRules, "secrets", "HL_BOT"))
	assert.Contains(t, e.tree(), "No rules yet: you get a card for each signature.")
	assert.NotContains(t, e.tree(), "Solana transaction")
	require.NoError(t, e.ui(actRulesFormat, formatPrefix+sign.HyperliquidAction, true))
	require.NoError(t, e.ui(actRulesFormat, formatPrefix+sign.EVMTx, true))
	e.node()
	id := e.p.view.rules.id
	require.NoError(t, e.ui(actAddAsset, id+"/add", map[string]any{fieldActions: "order"}))
	form := map[string]any{fieldActions: "order, fly", fieldCoins: "ETH", fieldTo: "0x7099", fieldChains: "8453", fieldSelect: "transfer", "asset/1": "usdc", "one/1": "100", "day/1": "1,000", fieldMinute: "30"}
	require.NoError(t, e.ui(actSaveRules, id, form))
	for _, text := range []string{`\"fly\": always asks`, "this is not a full address", "Write a number with a point", "8453 is Base"} {
		assert.Contains(t, e.tree(), text)
	}
	form[fieldActions], form[fieldTo], form["day/1"] = "order", strings.ToLower(payee), "1000"
	require.NoError(t, e.ui(actSaveRules, id, form))
	e.shows("The rules of HL_BOT are saved.")
	e.shows("signs 2 formats")
	s, _, err := e.p.secret(t.Context(), "HL_BOT")
	require.NoError(t, err)
	assert.Equal(t, Rules{
		Formats: []string{sign.HyperliquidAction, sign.EVMTx}, Actions: []string{"order"}, Coins: []string{"mainnet:1"}, Known: map[string]coin{"mainnet:1": {Name: "ETH", Quote: quoteUSDC}},
		To: []string{payee}, Chains: []string{"8453"}, Selectors: []string{"transfer"}, MaxPerSign: map[string]string{"USDC": "100"}, MaxPerDay: map[string]string{"USDC": "1000"}, PerMinute: 30,
	}, *s.Rules)
	assert.Equal(t, "rules: Signs 2 formats · 1 limit", e.records(nil)[0].Target)
	require.NoError(t, e.ui(actRules, "secrets", "HL_BOT"))
	assert.Contains(t, e.tree(), "ETH · asset 1, as of the last save.")
	e.node()
}
