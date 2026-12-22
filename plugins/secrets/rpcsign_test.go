package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/secretsapi"
	"clubmate/plugins/secrets/sign"
)

type rpcSaid struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

const (
	evmOwn   = "0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266"
	rpcRoute = "/sign/HL_BOT"
	rpcPay   = `{"type":"0x0","from":"` + evmOwn + `","nonce":"0x1","chainId":"0x2105","gas":"0x5208","gasPrice":"0xf4240","to":"` + payee + `","value":"0x1"}`
	rpcTyped = `{"types":{"EIP712Domain":[{"name":"chainId","type":"uint256"}],"Hello":[{"name":"text","type":"string"}]},"primaryType":"Hello","domain":{"chainId":8453},"message":{"text":"dummy"}}`
)

func (e *testEnv) rpc(token, route, method, params string) rpcSaid {
	e.t.Helper()
	res := e.call("POST", token, route, strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"`+method+`","params":`+params+`}`))
	require.Equal(e.t, http.StatusOK, res.StatusCode)
	var out rpcSaid
	require.NoError(e.t, json.Unmarshal([]byte(bodyOf(e.t, res)), &out))
	assert.JSONEq(e.t, "7", string(out.ID))
	return out
}

func (s rpcSaid) text(t *testing.T) string {
	t.Helper()
	require.Nil(t, s.Error)
	var out string
	require.NoError(t, json.Unmarshal(s.Result, &out))
	return out
}

func TestEachMethodSignsThroughTheRules(t *testing.T) {
	t.Parallel()
	e, f := newRulesEnv(t, payRules())
	token := e.sessionToken(agt1)
	own, err := json.Marshal([]string{evmOwn})
	require.NoError(t, err)
	assert.JSONEq(t, string(own), string(e.rpc(token, rpcRoute, "eth_accounts", "[]").Result))
	assert.Equal(t, "0x2105", e.rpc(token, rpcRoute, "eth_chainId", "[]").text(t))
	assert.Equal(t, "0x1", e.rpc(token, rpcRoute+"/1", "eth_chainId", "[]").text(t))

	tx := e.rpc(token, rpcRoute, "eth_signTransaction", "["+rpcPay+"]").text(t)
	same, err := e.signs(agt1, sign.EVMTx, rpcPay)
	require.NoError(t, err)
	assert.Equal(t, same.Signed, tx)
	assert.Empty(t, f.asked())

	typed, err := json.Marshal(rpcTyped)
	require.NoError(t, err)
	for _, call := range []struct{ method, params, format, line string }{
		{"personal_sign", `["0x64756d6d79","` + strings.ToLower(evmOwn) + `"]`, sign.EIP191, `Message: “dummy”`},
		{"eth_signTypedData_v4", `["` + evmOwn + `",` + string(typed) + `]`, sign.EIP712, "Hello"},
		{"eth_signTypedData_v4", `["` + evmOwn + `",` + rpcTyped + `]`, sign.EIP712, "Hello"},
	} {
		assert.Equal(t, rpcRefused, e.rpc(token, rpcRoute, call.method, call.params).Error.Code)
		ask := f.asked()[len(f.asked())-1]
		assert.Contains(t, ask.Text, call.line)
		e.answer(ask, secretsapi.AnswerOnce)
		got := e.rpc(token, rpcRoute, call.method, call.params).text(t)
		uses := e.uses("HL_BOT")
		assert.Equal(t, got, uses[0].Sign.Signature)
		assert.Equal(t, call.format, uses[0].Sign.Format)
	}
}

func TestSendTransactionIsRefused(t *testing.T) {
	t.Parallel()
	e, _ := newRulesEnv(t, payRules())
	token := e.sessionToken(agt1)
	send := e.rpc(token, rpcRoute, "eth_sendTransaction", "["+rpcPay+"]").Error
	assert.Equal(t, rpcNoMethod, send.Code)
	assert.Contains(t, send.Message, "eth_signTransaction")
	assert.Equal(t, rpcNoMethod, e.rpc(token, rpcRoute, "eth_sign", `["`+evmOwn+`","0x00"]`).Error.Code)
	assert.Empty(t, e.uses("HL_BOT"))
}

func TestARefusalIs4001(t *testing.T) {
	t.Parallel()
	e, _ := newRulesEnv(t, payRules())
	token := e.sessionToken(agt1)
	e.set("GH_TOKEN", apiToken)
	e.addKey("SOL_KEY", map[string]any{"from": "new", "algorithm": sign.Ed25519})
	other := strings.Replace(rpcPay, evmOwn, payee, 1)
	for name, call := range map[string]struct{ token, route, method, params, text string }{
		"unknown caller": {"nobody", rpcRoute, "eth_accounts", "[]", "caller"},
		"unknown key":    {token, "/sign/NOPE", "eth_accounts", "[]", "NOPE"},
		"no signing key": {token, "/sign/GH_TOKEN", "eth_accounts", "[]", "GH_TOKEN"},
		"another curve":  {token, "/sign/SOL_KEY", "eth_accounts", "[]", "SOL_KEY"},
		"another from":   {token, rpcRoute, "eth_signTransaction", "[" + other + "]", "not the address of the key"},
		"a big payload":  {token, rpcRoute, "eth_signTransaction", `[{"data":"0x` + strings.Repeat("00", maxPayload/2) + `"}]`, errPayloadSize.Error()},
		"another signer": {token, rpcRoute, "personal_sign", `["0x64","` + payee + `"]`, "not the address of HL_BOT"},
	} {
		got := e.rpc(call.token, call.route, call.method, call.params)
		require.NotNil(t, got.Error, name)
		assert.Equal(t, rpcRefused, got.Error.Code, name)
		assert.Contains(t, got.Error.Message, call.text, name)
	}
	require.NoError(t, e.p.saveRules(t.Context(), "HL_BOT", tradeRules()))
	assert.Contains(t, e.rpc(token, rpcRoute, "eth_chainId", "[]").Error.Message, "/sign/HL_BOT/8453")
}

func TestABatchIsAnsweredInItsOrder(t *testing.T) {
	t.Parallel()
	e, _ := newRulesEnv(t, payRules())
	token := e.sessionToken(agt1)
	res := e.call("POST", token, rpcRoute, strings.NewReader(`[{"jsonrpc":"2.0","id":"a","method":"eth_chainId"},{"jsonrpc":"2.0","method":"eth_accounts"},3,{"jsonrpc":"2.0","id":2,"method":"personal_sign","params":["dummy"]}]`))
	var out []rpcSaid
	require.NoError(t, json.Unmarshal([]byte(bodyOf(t, res)), &out))
	require.Len(t, out, 4)
	assert.Equal(t, `"a"`, string(out[0].ID))
	assert.Equal(t, "0x2105", out[0].text(t))
	for i, code := range map[int]int{1: rpcBadRequest, 2: rpcBadRequest, 3: rpcBadParams} {
		assert.Equal(t, code, out[i].Error.Code)
	}
	for body, code := range map[string]int{"{": rpcBadJSON, "[]": rpcBadRequest, "[" + strings.Repeat("1,", rpcBatch) + "1]": rpcBadRequest, `"` + strings.Repeat("a", maxRPCBody) + `"`: rpcBadRequest} {
		var one rpcSaid
		require.NoError(t, json.Unmarshal([]byte(bodyOf(t, e.call("POST", token, rpcRoute, strings.NewReader(body)))), &one))
		assert.Equal(t, code, one.Error.Code)
	}
	assert.Equal(t, http.StatusMethodNotAllowed, e.call("GET", token, rpcRoute, nil).StatusCode)
}
