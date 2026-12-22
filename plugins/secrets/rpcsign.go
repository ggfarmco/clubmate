package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"regexp"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/plugins/secrets/sign"
)

const (
	signRoute  = "sign"
	rpcVersion = "2.0"
	rpcBatch   = 100
	maxRPCBody = 2 * maxPayload

	rpcRefused    = 4001
	rpcNoMethod   = 4200
	rpcBadJSON    = -32700
	rpcBadRequest = -32600
	rpcBadParams  = -32602
)

var (
	errRPCRoute  = errors.New("use " + proxyRoute + "<caller token>/" + signRoute + "/<KEY>, or …/<KEY>/<chain id>")
	errRPCPost   = errors.New("send a JSON-RPC request with POST")
	errRPCBody   = fmt.Errorf("the request is larger than %d KiB, or it did not arrive", maxRPCBody>>10)
	errRPCJSON   = errors.New("the request is not JSON")
	errRPCShape  = errors.New(`send {"jsonrpc": "2.0", "id": …, "method": …, "params": […]}, or a list of 1 to 100 of them`)
	errRPCSend   = errors.New("Clubmate signs and does not send: call eth_signTransaction, then send the result with eth_sendRawTransaction to your own RPC address")
	errRPCMethod = errors.New("this address only signs: eth_accounts, eth_chainId, eth_signTransaction, eth_signTypedData_v4, personal_sign. Send other methods to your own RPC address")

	chainPattern = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)
)

type rpcCall struct {
	Version string            `json:"jsonrpc"`
	ID      json.RawMessage   `json:"id"`
	Method  string            `json:"method"`
	Params  []json.RawMessage `json:"params"`
}

type rpcReply struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcSigner struct {
	token string
	key   string
	chain string
}

func (e *rpcError) Error() string { return e.Message }

func signForm(name string) string {
	return "$" + contract.SecretsURLEnv + proxyRoute + "$" + contract.SecretsCallerEnv + "/" + signRoute + "/" + name
}

func signerRoute(path string) (rpcSigner, bool, error) {
	parts := strings.Split(strings.TrimPrefix(path, proxyRoute), "/")
	if !strings.HasPrefix(path, proxyRoute) || len(parts) < 2 || parts[1] != signRoute {
		return rpcSigner{}, false, nil
	}
	if n := len(parts); n > 3 && parts[n-1] == "" {
		parts = parts[:n-1]
	}
	if len(parts) < 3 || len(parts) > 4 || len(parts) == 4 && !chainPattern.MatchString(parts[3]) {
		return rpcSigner{}, true, errRPCRoute
	}
	to := rpcSigner{token: parts[0], key: parts[2]}
	if len(parts) == 4 {
		to.chain = parts[3]
	}
	return to, true, nil
}

func (p *plugin) serveSigner(w http.ResponseWriter, r *http.Request, to rpcSigner) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		refuse(w, http.StatusMethodNotAllowed, errRPCPost)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRPCBody))
	raw = bytes.TrimSpace(raw)
	var calls []json.RawMessage
	switch {
	case err != nil:
		sendRPC(w, failRPC(nil, &rpcError{Code: rpcBadRequest, Message: errRPCBody.Error()}))
		return
	case !json.Valid(raw):
		sendRPC(w, failRPC(nil, &rpcError{Code: rpcBadJSON, Message: errRPCJSON.Error()}))
		return
	case raw[0] != '[':
		sendRPC(w, p.answerRPC(r.Context(), to, raw))
		return
	case json.Unmarshal(raw, &calls) != nil || len(calls) == 0 || len(calls) > rpcBatch:
		sendRPC(w, failRPC(nil, &rpcError{Code: rpcBadRequest, Message: errRPCShape.Error()}))
		return
	}
	replies := make([]rpcReply, 0, len(calls))
	for _, one := range calls {
		if r.Context().Err() != nil {
			return
		}
		replies = append(replies, p.answerRPC(r.Context(), to, one))
	}
	sendRPC(w, replies)
}

func sendRPC(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func failRPC(id json.RawMessage, err error) rpcReply {
	out := rpcReply{Version: rpcVersion, ID: id}
	if !errors.As(err, &out.Error) {
		out.Error = &rpcError{Code: rpcRefused, Message: strings.ReplaceAll(err.Error(), "\n", "; ")}
	}
	return out
}

func (p *plugin) answerRPC(ctx context.Context, to rpcSigner, raw json.RawMessage) rpcReply {
	var call rpcCall
	if json.Unmarshal(raw, &call) != nil || call.Version != rpcVersion || len(call.ID) == 0 || strings.ContainsAny(string(call.ID[:1]), "{[") {
		return failRPC(nil, &rpcError{Code: rpcBadRequest, Message: errRPCShape.Error()})
	}
	result, err := p.callRPC(ctx, to, call)
	if err != nil {
		return failRPC(call.ID, err)
	}
	return rpcReply{Version: rpcVersion, ID: call.ID, Result: result}
}

func (p *plugin) callRPC(ctx context.Context, to rpcSigner, call rpcCall) (any, error) {
	c, err := p.resolve(ctx, to.token)
	if err != nil {
		return nil, err
	}
	found, err := p.known([]string{to.key})
	if err != nil {
		return nil, err
	}
	s := found[0]
	switch {
	case s.Kind != kindSigner || s.Algorithm != sign.Secp256k1:
		return nil, fmt.Errorf("%s is no signing key for EVM, see secrets_list", s.Name)
	case !s.inWorkspace(c.Workspace):
		return nil, fmt.Errorf("%s does not work in this workspace", s.Name)
	}
	switch call.Method {
	case "eth_accounts":
		return []string{s.Address}, nil
	case "eth_chainId":
		return chainOf(s, to.chain)
	case "eth_signTransaction":
		if len(call.Params) != 1 {
			return nil, badParams("[transaction]")
		}
		out, err := p.signPayload(ctx, c, s.Name, sign.EVMTx, call.Params[0])
		return out.Signed, err
	case "eth_signTypedData_v4":
		payload, err := s.typedParams(call.Params)
		if err != nil {
			return nil, err
		}
		out, err := p.signPayload(ctx, c, s.Name, sign.EIP712, payload)
		return out.Signature, err
	case "personal_sign":
		payload, err := s.messageParams(call.Params)
		if err != nil {
			return nil, err
		}
		out, err := p.signPayload(ctx, c, s.Name, sign.EIP191, payload)
		return out.Signature, err
	case "eth_sendTransaction":
		return nil, &rpcError{Code: rpcNoMethod, Message: errRPCSend.Error()}
	}
	return nil, &rpcError{Code: rpcNoMethod, Message: errRPCMethod.Error()}
}

func chainOf(s Secret, chain string) (string, error) {
	if chain == "" && s.Rules != nil && len(s.Rules.Chains) == 1 {
		chain = s.Rules.Chains[0]
	}
	id, ok := new(big.Int).SetString(chain, 10)
	if !ok {
		return "", fmt.Errorf("which chain? Put its number at the end of the address, for example …/%s/%s/8453", signRoute, s.Name)
	}
	return "0x" + id.Text(16), nil
}

func badParams(form string) error {
	return &rpcError{Code: rpcBadParams, Message: "params: write " + form}
}

func (s Secret) typedParams(params []json.RawMessage) (json.RawMessage, error) {
	if len(params) != 2 {
		return nil, badParams("[address, typed data]")
	}
	if err := s.signsAs(params[0]); err != nil {
		return nil, err
	}
	return signArgs{Payload: params[1]}.payload(), nil
}

func (s Secret) messageParams(params []json.RawMessage) (json.RawMessage, error) {
	var text string
	if len(params) < 2 || json.Unmarshal(params[0], &text) != nil || !strings.HasPrefix(text, "0x") {
		return nil, badParams("[message as 0x…, address]")
	}
	if _, err := hex.DecodeString(text[2:]); err != nil {
		return nil, badParams("[message as 0x…, address]")
	}
	if err := s.signsAs(params[1]); err != nil {
		return nil, err
	}
	return json.Marshal(map[string]string{"raw": text})
}

func (s Secret) signsAs(raw json.RawMessage) error {
	var address string
	if json.Unmarshal(raw, &address) != nil || !strings.EqualFold(address, s.Address) {
		return fmt.Errorf("this is not the address of %s, which is %s", s.Name, s.Address)
	}
	return nil
}
