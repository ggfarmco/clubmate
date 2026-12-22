package sign

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"unicode/utf8"
)

var (
	errJWS = errors.New("write {header, payload}, or the text header.payload in base64url")

	jwsKeys = map[string]string{"ES256": P256, "ES384": P384, "RS256": RSA, "PS256": RSA, "EdDSA": Ed25519}
)

func decodeJWS(raw json.RawMessage, v any, key Key) (Request, error) {
	header, payload, err := jwsParts(raw, v)
	if err != nil {
		return Request{}, err
	}
	parsed, err := parseJSON(header)
	if err != nil {
		return Request{}, errJWS
	}
	h, ok := parsed.(*object)
	if !ok {
		return Request{}, errJWS
	}
	alg, _ := h.values["alg"].(string)
	switch {
	case jwsKeys[alg] == "":
		return Request{}, fmt.Errorf("alg: %s is not one of ES256, ES384, RS256, PS256, EdDSA", quoteShort(alg))
	case jwsKeys[alg] != key.Algorithm():
		return Request{}, fmt.Errorf("alg: %s needs a key for %s, this one is for %s", alg, Name(jwsKeys[alg]), Name(key.Algorithm()))
	case h.has("crit") || h.has("b64"):
		return Request{}, errors.New("header: crit and b64 change what is signed, so Clubmate refuses them")
	}
	input := []byte(base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload))
	req := Request{Digest: input, scheme: SchemeEd25519}
	switch alg {
	case "ES256", "RS256", "PS256":
		sum := sha256.Sum256(input)
		req.Digest = sum[:]
		req.scheme = map[string]string{"ES256": SchemeECDSA, "RS256": SchemePKCS1, "PS256": SchemePSS}[alg]
	case "ES384":
		sum := sha512.Sum384(input)
		req.Digest, req.scheme = sum[:], SchemeECDSA
	}
	req.seal = func(signature []byte) Signed {
		text := base64.RawURLEncoding.EncodeToString(signature)
		return Signed{Signature: text, Tx: string(input) + "." + text, Token: true}
	}
	req.unknown("a JWT has no value that a limit can check")
	return req, req.describeJWS(h, payload)
}

func (r *Request) describeJWS(header *object, payload []byte) error {
	claims, isClaims := (*object)(nil), false
	if v, err := parseJSON(payload); err == nil {
		claims, isClaims = v.(*object)
	}
	if !isClaims {
		r.Title = "JWS that is no JWT"
		if utf8.Valid(payload) {
			r.line("Payload", quote(string(payload)))
		} else {
			r.line("Payload", hex0x(payload))
		}
	} else {
		r.Title = "JWT for " + claimText(claims, "aud") + " as " + claimText(claims, "sub")
		for _, key := range claims.keys {
			text, err := plainJSON(claims.values[key])
			if err != nil {
				return err
			}
			if n, ok := number(claims.values[key]); ok && (key == "exp" || key == "iat" || key == "nbf") {
				text = moment(n.Mul(n, big.NewInt(1000)))
			}
			r.line(claimLabel(key), text)
		}
		if !claims.has("exp") {
			r.line("Expires", "never")
		}
	}
	text, err := plainJSON(header)
	r.line("Header", text)
	return err
}

func claimText(claims *object, key string) string {
	switch v := claims.values[key].(type) {
	case nil:
		return "nobody named"
	case string:
		return quoteShort(v)
	default:
		text, _ := plainJSON(v)
		return quoteShort(text)
	}
}

func claimLabel(key string) string {
	if label, ok := map[string]string{"iss": "Issuer", "sub": "Subject", "aud": "Audience", "exp": "Expires", "iat": "Issued", "nbf": "Not before"}[key]; ok {
		return label
	}
	return "Claim " + quote(key)
}

func jwsParts(raw json.RawMessage, v any) (header, payload []byte, err error) {
	switch v := v.(type) {
	case string:
		first, second, ok := strings.Cut(v, ".")
		header, headerErr := base64.RawURLEncoding.Strict().DecodeString(first)
		payload, payloadErr := base64.RawURLEncoding.Strict().DecodeString(second)
		if !ok || errors.Join(headerErr, payloadErr) != nil || strings.ContainsAny(v, "\r\n") {
			return nil, nil, errJWS
		}
		return header, payload, nil
	case *object:
		var parts struct{ Header, Payload json.RawMessage }
		if len(v.others("header", "payload")) > 0 || json.Unmarshal(raw, &parts) != nil || parts.Header == nil || parts.Payload == nil {
			return nil, nil, errJWS
		}
		var h, p bytes.Buffer
		if err := errors.Join(json.Compact(&h, parts.Header), json.Compact(&p, parts.Payload)); err != nil {
			return nil, nil, errJWS
		}
		return h.Bytes(), p.Bytes(), nil
	}
	return nil, nil, errJWS
}
