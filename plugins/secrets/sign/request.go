package sign

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
)

const (
	EVMTx             = "evm-tx"
	EIP191            = "eip191"
	EIP712            = "eip712"
	HyperliquidAction = "hyperliquid-action"
	SolanaTx          = "solana-tx"
	PSBT              = "psbt"
	JWS               = "jws"
	Digest            = "digest"

	blindTitle = "Blind signing: "
)

var (
	errNotDecoded = errors.New("this request was not decoded")
	errOtherKey   = errors.New("this request was decoded for another key")

	formats = []string{EVMTx, EIP191, EIP712, HyperliquidAction, SolanaTx, PSBT, JWS, Digest}
	words   = map[string]string{EVMTx: "EVM transaction", EIP191: "EVM personal message", EIP712: "EVM typed data", HyperliquidAction: "Hyperliquid action", SolanaTx: "Solana transaction", PSBT: "Bitcoin transaction", JWS: "JWT", Digest: "Raw hash"}
	needs   = map[string]string{EVMTx: Secp256k1, EIP191: Secp256k1, EIP712: Secp256k1, HyperliquidAction: Secp256k1, SolanaTx: Ed25519, PSBT: Secp256k1}
)

type Line struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type Move struct {
	To    string
	Asset string
	Value *big.Int
}

type Request struct {
	Format   string
	Title    string
	Chain    string
	From     string
	To       string
	Moves    []Move
	Fee      *big.Int
	FeeAsset string
	Selector string
	Domain   string
	Primary  string
	Action   string
	Assets   []string
	Vault    string
	Summary  []Line
	Unknown  []string
	Digest   []byte

	scheme string
	public []byte
	seal   func(signature []byte) Signed
	run    func(key Key) (Signed, error)
}

type Signed struct {
	Signature string
	TxHash    string
	Tx        string
	Token     bool
}

func Formats() []string { return slices.Clone(formats) }

func FormatName(format string) string { return words[format] }

func FormatsFor(alg string) []string {
	return slices.DeleteFunc(Formats(), func(format string) bool {
		if needs[format] != "" {
			return needs[format] != alg
		}
		return format == Digest && (alg == P384 || alg == RSA)
	})
}

func Decode(format string, payload json.RawMessage, key Key) (Request, error) {
	return DecodeNamed(format, payload, key, nil)
}

func DecodeNamed(format string, payload json.RawMessage, key Key, names map[string]string) (Request, error) {
	if !slices.Contains(formats, format) {
		return Request{}, fmt.Errorf("format: %q is not one of %s", format, strings.Join(formats, ", "))
	}
	if alg := needs[format]; alg != "" && alg != key.Algorithm() {
		return Request{}, fmt.Errorf("format %s needs a key for %s, this one is for %s", format, Name(alg), Name(key.Algorithm()))
	}
	v, err := parseJSON(payload)
	if err != nil {
		return Request{}, err
	}
	var req Request
	switch format {
	case EVMTx:
		req, err = decodeEVMTx(v, key)
	case EIP191:
		req, err = decodeEIP191(v)
	case EIP712:
		req, err = decodeEIP712(v, key)
	case HyperliquidAction:
		req, err = decodeHyperliquid(v, names)
	case SolanaTx:
		req, err = decodeSolana(v, key)
	case PSBT:
		req, err = decodePSBT(v, key)
	case JWS:
		req, err = decodeJWS(payload, v, key)
	case Digest:
		req, err = decodeDigest(v, key)
	}
	if err != nil {
		return Request{}, fmt.Errorf("%s: %w", format, err)
	}
	req.Format, req.public = format, key.Public()
	if req.scheme == "" && req.run == nil {
		req.scheme, req.seal = SchemeRecoverable, sealEVM
	}
	return req, nil
}

func Sign(req Request, key Key) (Signed, error) {
	switch {
	case req.seal == nil && req.run == nil:
		return Signed{}, errNotDecoded
	case !slices.Equal(req.public, key.Public()):
		return Signed{}, errOtherKey
	case req.run != nil:
		return req.run(key)
	}
	signature, err := key.Sign(req.Digest, req.scheme)
	if err != nil {
		return Signed{}, err
	}
	return req.seal(signature), nil
}

func (r *Request) line(label, value string) {
	r.Summary = append(r.Summary, Line{Label: label, Value: value})
}

func (r *Request) unknown(format string, args ...any) {
	if text := fmt.Sprintf(format, args...); !slices.Contains(r.Unknown, text) {
		r.Unknown = append(r.Unknown, text)
	}
}

func sealEVM(signature []byte) Signed {
	out := slices.Clone(signature)
	out[len(out)-1] += compactID
	return Signed{Signature: hex0x(out)}
}
