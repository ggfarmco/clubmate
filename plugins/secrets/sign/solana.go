package sign

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"unicode/utf8"
)

const (
	solanaAsset     = "SOL"
	solDecimals     = 9
	lamportsPerSign = 5_000
	mostUnits       = 1_400_000
	microLamports   = 1_000_000
	versionFlag     = 0x80

	systemProgram  = "11111111111111111111111111111111"
	budgetProgram  = "ComputeBudget111111111111111111111111111111"
	tokenProgram   = "TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA"
	token2022      = "TokenzQdBNbLqP5VEhdkAS6EPFLC1PHnBqCXEpPxuEb"
	memoProgram    = "MemoSq4gqABAXKb96qnH8TysNcWxMyWCqXgDLGmfcHr"
	systemTransfer = 2
	tokenChecked   = 12
	unitLimit      = 2
	unitPrice      = 3
)

var (
	errSolana      = errors.New("these are not the bytes of one transaction message. Send the message, not the whole transaction, in base64")
	errSolanaOther = errors.New("this transaction does not ask for a signature of this key")

	signaturePrograms = []string{"Ed25519SigVerify111111111111111111111111111", "KeccakSecp256k11111111111111111111111111111", "Secp256r1SigVerify1111111111111111111111111"}
)

type solanaMessage struct {
	version      string
	signers      int
	keys         [][]byte
	instructions []solanaInstruction
	tables       int
}

type solanaInstruction struct {
	program  int
	accounts []byte
	data     []byte
}

type solanaReader struct {
	raw []byte
	bad bool
}

type solanaBudget struct {
	limit, price *big.Int
	signatures   int64
}

func decodeSolana(v any, key Key) (Request, error) {
	text, ok := v.(string)
	raw, err := base64.StdEncoding.Strict().DecodeString(text)
	if !ok || err != nil {
		return Request{}, errSolana
	}
	m, err := readSolana(raw)
	if err != nil {
		return Request{}, err
	}
	own := slices.IndexFunc(m.keys[:m.signers], func(k []byte) bool { return bytes.Equal(k, key.Public()) })
	if own < 0 {
		return Request{}, errSolanaOther
	}
	req := Request{From: base58(key.Public()), Digest: raw, scheme: SchemeEd25519, seal: func(signature []byte) Signed {
		out := Signed{Signature: base58(signature)}
		if own == 0 {
			out.TxHash = out.Signature
		}
		return out
	}}
	budget := solanaBudget{price: new(big.Int), signatures: int64(m.signers)}
	var titles []string
	for _, in := range m.instructions {
		title, err := m.describe(&req, &budget, in)
		if err != nil {
			return Request{}, err
		}
		if title != "" {
			titles = append(titles, title)
		}
	}
	req.Title = "Solana · " + solanaTitle(titles, len(req.Unknown))
	req.line("From", req.From)
	if own == 0 {
		req.Fee, req.FeeAsset = budget.fee(), solanaAsset
		req.line("Network fee", "at most "+units(req.Fee, solDecimals)+" SOL")
	} else {
		req.line("Fee payer", base58(m.keys[0]))
	}
	if m.signers > 1 {
		req.line("Signatures", strconv.Itoa(m.signers)+" keys must sign")
	}
	return req, nil
}

func solanaTitle(titles []string, unknown int) string {
	text := ""
	switch {
	case len(titles) == 0 && unknown == 0:
		return "a transaction that moves nothing"
	case len(titles) == 0:
		return "a transaction that is not decoded"
	case unknown > 0:
		text = "not all decoded: "
	}
	text += titles[0]
	if more := len(titles) - 1; more > 0 {
		text += " + " + strconv.Itoa(more) + " more"
	}
	return text
}

func (m solanaMessage) describe(req *Request, budget *solanaBudget, in solanaInstruction) (string, error) {
	program := base58(m.keys[in.program])
	switch {
	case program == budgetProgram && budget.read(in.data):
		return "", nil
	case program == systemProgram && len(in.data) == 12 && binary.LittleEndian.Uint32(in.data) == systemTransfer && len(in.accounts) == 2:
		return m.move(req, in, 1, solanaAsset, solDecimals, binary.LittleEndian.Uint64(in.data[4:])), nil
	case (program == tokenProgram || program == token2022) && len(in.data) == 10 && in.data[0] == tokenChecked && len(in.accounts) >= 4:
		mint, ok := m.account(in.accounts[1])
		if !ok {
			req.unknown("the token stands in an address table")
		}
		return m.move(req, in, 2, mint, int(in.data[9]), binary.LittleEndian.Uint64(in.data[1:])), nil
	case program == memoProgram && utf8.Valid(in.data):
		req.line("Memo", quote(string(in.data)))
		return "", nil
	case slices.Contains(signaturePrograms, program) && len(in.data) > 0:
		budget.signatures += int64(in.data[0])
	}
	req.unknown("the program %s is not decoded", program)
	req.line("Not decoded", program+", "+strconv.Itoa(len(in.data))+" bytes")
	return "", nil
}

func (m solanaMessage) move(req *Request, in solanaInstruction, to int, asset string, decimals int, amount uint64) string {
	recipient, ok := m.account(in.accounts[to])
	if !ok {
		req.unknown("a recipient stands in an address table")
		recipient = "an address in a table"
	}
	value := new(big.Int).SetUint64(amount)
	req.Moves = append(req.Moves, Move{To: recipient, Asset: asset, Value: value})
	text := units(value, decimals) + " SOL → " + recipient
	if asset != solanaAsset {
		text = value.String() + " units of token " + asset + " → token account " + recipient
	}
	req.line("Transfer "+strconv.Itoa(len(req.Moves)), text)
	return text
}

func (m solanaMessage) account(index byte) (string, bool) {
	if int(index) >= len(m.keys) {
		return "", false
	}
	return base58(m.keys[index]), true
}

func (b *solanaBudget) read(data []byte) bool {
	switch {
	case len(data) == 5 && data[0] == unitLimit && b.limit == nil:
		b.limit = big.NewInt(int64(min(binary.LittleEndian.Uint32(data[1:]), mostUnits)))
	case len(data) == 9 && data[0] == unitPrice && b.price.Sign() == 0:
		b.price = new(big.Int).SetUint64(binary.LittleEndian.Uint64(data[1:]))
	case len(data) == 5 && (data[0] == 1 || data[0] == 4):
	default:
		return false
	}
	return true
}

func (b *solanaBudget) fee() *big.Int {
	limit := b.limit
	if limit == nil {
		limit = big.NewInt(mostUnits)
	}
	extra := roundUp(new(big.Rat).SetFrac(new(big.Int).Mul(b.price, limit), big.NewInt(microLamports)), 0)
	return extra.Add(extra, big.NewInt(b.signatures*lamportsPerSign))
}

func readSolana(raw []byte) (solanaMessage, error) {
	r := solanaReader{raw: raw}
	m := solanaMessage{version: "legacy"}
	if len(raw) > 0 && raw[0]&versionFlag != 0 {
		if raw[0] != versionFlag {
			return m, fmt.Errorf("Clubmate does not sign Solana messages of version %d, only legacy and 0", raw[0]&^versionFlag)
		}
		m.version = "0"
		r.take(1)
	}
	header := r.take(3)
	for range r.size() {
		m.keys = append(m.keys, r.take(hashSize))
	}
	r.take(hashSize)
	for range r.size() {
		m.instructions = append(m.instructions, solanaInstruction{program: int(r.one()), accounts: r.take(r.size()), data: r.take(r.size())})
	}
	if m.version != "legacy" {
		for range r.size() {
			r.take(hashSize)
			m.tables += len(r.take(r.size())) + len(r.take(r.size()))
		}
	}
	if r.bad || len(r.raw) > 0 {
		return m, errSolana
	}
	m.signers = int(header[0])
	if m.signers == 0 || m.signers > len(m.keys) || int(header[1]) >= m.signers || int(header[2]) > len(m.keys)-m.signers {
		return m, errSolana
	}
	for _, in := range m.instructions {
		for _, a := range in.accounts {
			if int(a) >= len(m.keys)+m.tables {
				return m, errSolana
			}
		}
		if in.program == 0 || in.program >= len(m.keys) {
			return m, errSolana
		}
	}
	return m, nil
}

func (r *solanaReader) take(n int) []byte {
	if r.bad || n > len(r.raw) {
		r.bad = true
		return nil
	}
	out := r.raw[:n]
	r.raw = r.raw[n:]
	return out
}

func (r *solanaReader) one() byte {
	if b := r.take(1); b != nil {
		return b[0]
	}
	return 0
}

func (r *solanaReader) size() int {
	n := 0
	for shift := 0; shift < 21; shift += 7 {
		b := r.one()
		n |= int(b&0x7f) << shift
		if b&0x80 == 0 {
			if shift > 0 && b == 0 || n > 1<<16-1 {
				r.bad = true
			}
			if r.bad {
				return 0
			}
			return n
		}
	}
	r.bad = true
	return 0
}
