package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
	"clubmate/plugins/internal/secretsapi"
)

const (
	hlOrder  = `{"action":{"type":"order","orders":[{"a":4,"b":true,"p":"3120","s":"0.02","r":false,"t":{"limit":{"tif":"Ioc"}}}],"grouping":"na"},"nonce":1677777606040,"testnet":true}`
	hlCancel = `{"action":{"type":"cancel","cancels":[{"a":4,"o":77}]},"nonce":1677777606041,"testnet":true}`
	hlTitle  = "Hyperliquid testnet · buy 0.02 of asset 4 at 3120 USDC"
)

func (e *testEnv) signs(session, format string, payload any) (signReply, error) {
	e.t.Helper()
	var out signReply
	err := e.agent(cmdid.SecretsSign, session, map[string]any{"key": "HL_BOT", "format": format, "payload": payload}, &out)
	return out, err
}

func TestSignatureAuditHoldsHashAndSignature(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1)
	e.addKey("HL_BOT", map[string]any{"from": "hex", "value": dummyKey})
	type result struct {
		reply signReply
		err   error
	}
	done := make(chan result, 1)
	go func() {
		reply, err := e.signs(agt1, "hyperliquid-action", hlOrder)
		done <- result{reply, err}
	}()

	asked := e.waitAsks(f, 1)
	assert.Equal(t, "HL_BOT to sign", asked.Title)
	assert.True(t, asked.Once, "a signature is never allowed for the session")
	lines := strings.Split(asked.Text, "\n")
	assert.Equal(t, hlTitle, lines[0])
	assert.Equal(t, "Why it asks: no rules yet", lines[1])
	e.answer(asked, secretsapi.AnswerOnce)

	got := <-done
	require.NoError(t, got.err)
	assert.Len(t, got.reply.Signature, 2+65*2)
	assert.NotEmpty(t, got.reply.PublicKey)
	assert.NotEmpty(t, got.reply.Address)
	records := e.uses("HL_BOT")
	require.Len(t, records, 1)
	r := records[0]
	assert.Equal(t, got.reply.AuditID, r.ID)
	assert.Equal(t, []string{"HL_BOT", modeSign, decisionAllowed, whyOnce, hlTitle}, []string{r.Secret, r.Mode, r.Decision, r.Why, r.Target})
	require.NotNil(t, r.Sign)
	assert.Equal(t, "hyperliquid-action", r.Sign.Format)
	assert.Equal(t, got.reply.Signature, r.Sign.Signature)
	assert.Len(t, r.Sign.PayloadHash, 2+64)
	assert.NotEmpty(t, r.Sign.Summary)
}

func TestPassSignsOnlyTheSamePayload(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1)
	e.setup = func(p *plugin) { p.askWait = 0 }
	e.restart()
	e.addKey("HL_BOT", nil)
	_, err := e.signs(agt1, "hyperliquid-action", hlCancel)
	require.ErrorIs(t, err, errAsked)
	e.answer(e.waitAsks(f, 1), secretsapi.AnswerOnce)
	e.restart()

	_, err = e.signs(agt1, "hyperliquid-action", hlOrder)
	require.ErrorIs(t, err, errAsked)
	_, err = e.signs(agt1, "hyperliquid-action", json.RawMessage(hlCancel))
	require.NoError(t, err, "the payload can also be an object")
	_, err = e.signs(agt1, "hyperliquid-action", hlCancel)
	require.ErrorIs(t, err, errAsked, "an answer signs once")
}

func TestTheAuditHoldsNoWholeToken(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1)
	e.setup = func(p *plugin) { p.askWait = 0 }
	e.restart()
	e.addKey("HL_BOT", map[string]any{"algorithm": "p256"})
	token := `{"header":{"alg":"ES256"},"payload":{"sub":"bot","exp":1300819380}}`
	_, err := e.signs(agt1, "jws", token)
	require.ErrorIs(t, err, errAsked)
	e.answer(e.waitAsks(f, 1), secretsapi.AnswerOnce)
	reply, err := e.signs(agt1, "jws", token)
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(reply.Signed, "."+reply.Signature))
	records := e.uses("HL_BOT")
	assert.NotContains(t, records[0].Sign.Signature, reply.Signature)
	assert.NotEmpty(t, records[0].Sign.Signature)
}

func TestDigestIsRefusedByDefault(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1)
	e.addKey("HL_BOT", nil)
	_, err := e.signs(agt1, "digest", `"0x`+strings.Repeat("11", 32)+`"`)
	require.ErrorIs(t, err, errRawHash)
	assert.Empty(t, f.asked())
	records := e.uses("HL_BOT")
	require.Len(t, records, 1)
	assert.Equal(t, decisionRefused, records[0].Decision)
	assert.Empty(t, records[0].Sign.Signature)
}

func TestTheCardShowsAllOrNothingIsSigned(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1)
	e.addKey("HL_BOT", nil)
	_, err := e.signs(agt1, "eip191", `"`+strings.Repeat("a", maxSignDetails)+`"`)
	require.ErrorIs(t, err, errTooLong)
	assert.Empty(t, f.asked())
}

func TestOnlyASigningKeyOfThisWorkspaceSigns(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.agents(agt1)
	e.set("HL_BOT", "ghp_dummy_value_0123456789")
	_, err := e.signs(agt1, "hyperliquid-action", hlOrder)
	require.ErrorIs(t, err, errNotSigner)
	require.NoError(t, e.user("secrets.delete", map[string]any{"name": "HL_BOT"}, nil))
	e.addKey("HL_BOT", map[string]any{"allWorkspaces": false, "scope": []string{"ws_2"}})
	_, err = e.signs(agt1, "hyperliquid-action", hlOrder)
	require.ErrorContains(t, err, "does not work in this workspace")
}
