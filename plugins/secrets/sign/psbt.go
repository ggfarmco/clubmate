package sign

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"

	secpecdsa "github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
)

const (
	bitcoinAsset    = "BTC"
	bitcoinDecimals = 8
	psbtMagic       = "psbt\xff"

	globalTx      = 0x00
	globalVersion = 0xfb

	inPrevTx       = 0x00
	inWitnessOut   = 0x01
	inPartialSig   = 0x02
	inSighash      = 0x03
	inRedeem       = 0x04
	inWitness      = 0x05
	inFinalScript  = 0x07
	inFinalWitness = 0x08
	inTapSig       = 0x13
	inTapLeaf      = 0x15
	inTapInternal  = 0x17
	inTapRoot      = 0x18

	spendLegacy = iota
	spendSegwit
	spendTaproot
)

var (
	errPSBT         = errors.New("these are not the bytes of one PSBT of version 0. Send it in base64")
	errPSBTVersion  = errors.New("Clubmate reads PSBT version 0 (BIP-174) only")
	errNoOwnInput   = errors.New("no input of this transaction belongs to this key")
	errPrevTx       = errors.New("the previous transaction of an input is not the one that the input names")
	errPrevTxNeeded = errors.New("an input without SegWit needs its previous transaction")
	errSighash      = errors.New("an input asks for another sighash type. Clubmate signs only with SIGHASH_ALL, on Taproot with the default")

	psbtInputKeys  = map[byte][]int{inPrevTx: {1}, inWitnessOut: {1}, inPartialSig: {34, 66}, inSighash: {1}, inRedeem: {1}, inWitness: {1}, 0x06: {34, 66}, inFinalScript: {1}, inFinalWitness: {1}, inTapSig: {1}, 0x14: {65}, 0x16: {33}, inTapInternal: {1}, inTapRoot: {1}}
	psbtOutputKeys = map[byte][]int{0x00: {1}, 0x01: {1}, 0x02: {34, 66}, 0x05: {1}, 0x06: {1}, 0x07: {33}}
	psbtValues     = map[byte][]int{inSighash: {4}, inTapSig: {64, 65}, 0x14: {64, 65}, inTapInternal: {32}, inTapRoot: {32}}
)

type psbtPair struct {
	key   []byte
	value []byte
}

type psbtMap []psbtPair

type psbt struct {
	globals psbtMap
	inputs  []psbtMap
	outputs []psbtMap
	tx      btcTx
}

type btcSpend struct {
	index      int
	kind       int
	digest     []byte
	merkleRoot []byte
}

type btcCoin struct {
	out    btcOut
	known  bool
	proven bool
}

func decodePSBT(v any, key Key) (Request, error) {
	text, ok := v.(string)
	raw, err := base64.StdEncoding.Strict().DecodeString(text)
	if !ok || err != nil {
		return Request{}, errPSBT
	}
	doc, err := readPSBT(raw)
	if err != nil {
		return Request{}, err
	}
	coins, err := doc.coins()
	if err != nil {
		return Request{}, err
	}
	spends, own, err := doc.spends(coins, key.Public())
	if err != nil {
		return Request{}, err
	}
	if len(spends) == 0 {
		return Request{}, errNoOwnInput
	}
	req := Request{From: hex.EncodeToString(key.Public()), run: func(key Key) (Signed, error) { return doc.sign(spends, key) }}
	for _, s := range spends {
		req.Digest = append(req.Digest, s.digest...)
	}
	return req, doc.describe(&req, coins, spends, own)
}

func (d psbt) describe(req *Request, coins []btcCoin, spends []btcSpend, own [][]byte) error {
	var titles []string
	out := new(big.Int)
	for i, o := range d.tx.outputs {
		value := new(big.Int).SetUint64(o.value)
		out.Add(out, value)
		amount := units(value, bitcoinDecimals) + " " + bitcoinAsset
		label := "Output " + strconv.Itoa(i+1)
		if slices.ContainsFunc(own, func(s []byte) bool { return bytes.Equal(s, o.script) }) {
			address, _ := bitcoinAddress(o.script)
			req.line(label, amount+" back to the key, "+address)
			continue
		}
		to, ok := bitcoinAddress(o.script)
		switch {
		case ok:
		case len(o.script) > 0 && o.script[0] == opReturn:
			to = "data " + hex0x(o.script)
			if o.value == 0 {
				req.line(label, to)
				continue
			}
		default:
			to = "script " + hex0x(o.script)
		}
		if !ok {
			req.unknown("output %d pays to no address", i+1)
		}
		titles = append(titles, amount+" → "+to)
		req.line(label, titles[len(titles)-1])
		req.Moves = append(req.Moves, Move{To: to, Asset: bitcoinAsset, Value: value})
	}
	req.Title = "Bitcoin · all of it goes back to the key"
	if len(titles) > 0 {
		req.Title = "Bitcoin · " + titles[0]
	}
	switch more := len(titles) - 1; {
	case more == 1:
		req.Title += " + 1 more output"
	case more > 1:
		req.Title += " + " + strconv.Itoa(more) + " more outputs"
	}
	if err := d.fee(req, coins, out); err != nil {
		return err
	}
	req.line("Inputs", fmt.Sprintf("%d, this key signs %d", len(d.tx.inputs), len(spends)))
	if d.tx.lockTime > 0 {
		req.line("Lock time", strconv.FormatUint(uint64(d.tx.lockTime), 10))
	}
	req.line("Addresses", "as bc1…, 1… and 3…: a PSBT does not name its network")
	return nil
}

func (d psbt) fee(req *Request, coins []btcCoin, out *big.Int) error {
	in := new(big.Int)
	for i, c := range coins {
		if !c.proven {
			req.unknown("the amount of input %d is not proven by its previous transaction, so the fee can be higher", i+1)
		}
		if !c.known {
			req.line("Network fee", "not known")
			return nil
		}
		in.Add(in, new(big.Int).SetUint64(c.out.value))
	}
	if in.Cmp(out) < 0 {
		return errors.New("the outputs are more than the inputs")
	}
	req.Fee, req.FeeAsset = in.Sub(in, out), bitcoinAsset
	req.line("Network fee", units(req.Fee, bitcoinDecimals)+" "+bitcoinAsset)
	return nil
}

func (d psbt) coins() ([]btcCoin, error) {
	coins := make([]btcCoin, len(d.inputs))
	for i, in := range d.inputs {
		if raw, ok := in.get(inWitnessOut); ok {
			r := btcReader{raw: raw}
			out := r.out()
			if r.bad || len(r.raw) > 0 || out.value > mostSatoshi {
				return nil, errPSBT
			}
			coins[i] = btcCoin{out: out, known: true, proven: len(d.inputs) == 1}
		}
		raw, ok := in.get(inPrevTx)
		if !ok {
			continue
		}
		prev, err := readBTC(raw, true)
		if err != nil {
			return nil, err
		}
		at := binary.LittleEndian.Uint32(d.tx.inputs[i].prev[hashSize:])
		if !bytes.Equal(prev.id(), d.tx.inputs[i].prev[:hashSize]) || uint64(at) >= uint64(len(prev.outputs)) {
			return nil, errPrevTx
		}
		out := prev.outputs[at]
		if coins[i].known && (coins[i].out.value != out.value || !bytes.Equal(coins[i].out.script, out.script)) {
			return nil, errPrevTx
		}
		coins[i] = btcCoin{out: out, known: true, proven: true}
	}
	return coins, nil
}

func (d psbt) spends(coins []btcCoin, public []byte) (spends []btcSpend, own [][]byte, err error) {
	hash := hash160(public)
	own = [][]byte{keyHashScript(hash), witnessScript(opFalse, hash), scriptHashScript(witnessScript(opFalse, hash))}
	if _, output, ok := tapTweak(public[1:], nil); ok {
		own = append(own, witnessScript(op1, output))
	}
	onlyTaproot := true
	for i, in := range d.inputs {
		_, script := in.get(inFinalScript)
		_, witness := in.get(inFinalWitness)
		if script || witness || !coins[i].known {
			continue
		}
		spend, ok, err := d.spend(i, coins, public)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			continue
		}
		if err := in.checkSighash(spend.kind); err != nil {
			return nil, nil, err
		}
		onlyTaproot = onlyTaproot && spend.kind == spendTaproot
		spends = append(spends, spend)
	}
	if onlyTaproot && len(spends) > 0 {
		for i := range coins {
			coins[i].proven = true
		}
	}
	return spends, own, nil
}

func (d psbt) spend(i int, coins []btcCoin, public []byte) (btcSpend, bool, error) {
	in, out := d.inputs[i], coins[i].out
	hash := hash160(public)
	s := btcSpend{index: i, kind: spendSegwit}
	code := out.script
	if redeem, ok := in.get(inRedeem); ok {
		if !bytes.Equal(out.script, scriptHashScript(redeem)) {
			return s, false, errors.New("the redeem script of an input is not the one of its output")
		}
		code = redeem
	}
	if script, ok := in.get(inWitness); ok {
		sum := sha256.Sum256(script)
		if !bytes.Equal(code, witnessScript(opFalse, sum[:])) {
			return s, false, errors.New("the witness script of an input is not the one of its output")
		}
		s.digest = d.tx.segwitHash(i, script, out.value)
		return s, holds(multisigKeys(script), public), nil
	}
	switch {
	case bytes.Equal(code, witnessScript(opFalse, hash)):
		s.digest = d.tx.segwitHash(i, keyHashScript(hash), out.value)
		return s, true, nil
	case bytes.Equal(code, keyHashScript(hash)) || holds(multisigKeys(code), public):
		if _, ok := in.get(inPrevTx); !ok {
			return s, false, errPrevTxNeeded
		}
		s.kind, s.digest = spendLegacy, d.tx.legacyHash(i, code)
		return s, true, nil
	}
	return d.taproot(i, coins, public)
}

func (d psbt) taproot(i int, coins []btcCoin, public []byte) (btcSpend, bool, error) {
	s := btcSpend{index: i, kind: spendTaproot}
	s.merkleRoot, _ = d.inputs[i].get(inTapRoot)
	if internal, ok := d.inputs[i].get(inTapInternal); ok && !bytes.Equal(internal, public[1:]) {
		return s, false, nil
	}
	_, output, ok := tapTweak(public[1:], s.merkleRoot)
	if !ok || !bytes.Equal(coins[i].out.script, witnessScript(op1, output)) {
		return s, false, nil
	}
	spent := make([]btcOut, 0, len(coins))
	for _, c := range coins {
		if !c.known {
			return s, false, errors.New("a Taproot input needs the previous output of each input")
		}
		spent = append(spent, c.out)
	}
	s.digest = d.tx.taprootHash(i, spent)
	return s, true, nil
}

func (d psbt) sign(spends []btcSpend, key Key) (Signed, error) {
	k, ok := key.(secpKey)
	if !ok {
		return Signed{}, errOtherKey
	}
	d.inputs = slices.Clone(d.inputs)
	var signatures []string
	witnessOnly := true
	for _, s := range spends {
		pair := psbtPair{key: append([]byte{inPartialSig}, k.Public()...)}
		if s.kind == spendTaproot {
			signature, err := k.signTaproot(s.digest, s.merkleRoot)
			if err != nil {
				return Signed{}, err
			}
			pair = psbtPair{key: []byte{inTapSig}, value: signature}
		} else {
			pair.value = append(secpecdsa.Sign(k.key, s.digest).Serialize(), sighashAll)
		}
		_, nested := d.inputs[s.index].get(inRedeem)
		witnessOnly = witnessOnly && !nested && s.kind != spendLegacy
		d.inputs[s.index] = d.inputs[s.index].with(pair)
		signatures = append(signatures, hex.EncodeToString(pair.value))
	}
	out := Signed{Signature: strings.Join(signatures, ","), Tx: base64.StdEncoding.EncodeToString(d.bytes())}
	if witnessOnly && len(spends) == len(d.inputs) {
		id := d.tx.id()
		slices.Reverse(id)
		out.TxHash = hex.EncodeToString(id)
	}
	return out, nil
}

func (k secpKey) signTaproot(digest, merkleRoot []byte) ([]byte, error) {
	d, public := evenKey(&k.key.Key)
	tweak, _, ok := tapTweak(public, merkleRoot)
	if !ok {
		return nil, errSchnorr
	}
	return schnorrSign(d.Add(&tweak), digest)
}

func readPSBT(raw []byte) (psbt, error) {
	if !bytes.HasPrefix(raw, []byte(psbtMagic)) {
		return psbt{}, errPSBT
	}
	r := btcReader{raw: raw[len(psbtMagic):]}
	var d psbt
	var err error
	if d.globals, err = readPairs(&r, map[byte][]int{globalTx: {1}, globalVersion: {1}}, nil); err != nil {
		return d, err
	}
	if version, ok := d.globals.get(globalVersion); ok && (len(version) != 4 || binary.LittleEndian.Uint32(version) != 0) {
		return d, errPSBTVersion
	}
	unsigned, ok := d.globals.get(globalTx)
	if !ok {
		return d, errPSBT
	}
	if d.tx, err = readBTC(unsigned, false); err != nil {
		return d, err
	}
	for _, in := range d.tx.inputs {
		if len(in.script) > 0 {
			return d, errPSBT
		}
		pairs, err := readPairs(&r, psbtInputKeys, psbtValues)
		if err != nil {
			return d, err
		}
		d.inputs = append(d.inputs, pairs)
	}
	for range d.tx.outputs {
		pairs, err := readPairs(&r, psbtOutputKeys, map[byte][]int{0x05: {32}})
		if err != nil {
			return d, err
		}
		d.outputs = append(d.outputs, pairs)
	}
	if len(r.raw) > 0 {
		return d, errPSBT
	}
	return d, nil
}

func readPairs(r *btcReader, keys, values map[byte][]int) (psbtMap, error) {
	var out psbtMap
	seen := map[string]bool{}
	for {
		key := r.blob()
		if r.bad {
			return nil, errPSBT
		}
		if len(key) == 0 {
			return out, nil
		}
		value := r.blob()
		sizes, known := keys[key[0]]
		lengths, fixed := values[key[0]]
		if key[0] == inTapLeaf && len(keys) == len(psbtInputKeys) && (len(key) < 34 || (len(key)-34)%hashSize != 0) {
			return nil, errPSBT
		}
		if r.bad || seen[string(key)] || known && !slices.Contains(sizes, len(key)) || fixed && !slices.Contains(lengths, len(value)) {
			return nil, errPSBT
		}
		seen[string(key)] = true
		out = append(out, psbtPair{key: key, value: value})
	}
}

func (d psbt) bytes() []byte {
	out := []byte(psbtMagic)
	for _, pairs := range slices.Concat([]psbtMap{d.globals}, d.inputs, d.outputs) {
		for _, p := range pairs {
			out = append(append(out, btcBlob(p.key)...), btcBlob(p.value)...)
		}
		out = append(out, 0)
	}
	return out
}

func (m psbtMap) get(kind byte) ([]byte, bool) {
	for _, p := range m {
		if len(p.key) == 1 && p.key[0] == kind {
			return p.value, true
		}
	}
	return nil, false
}

func (m psbtMap) with(pair psbtPair) psbtMap {
	out := slices.DeleteFunc(slices.Clone(m), func(p psbtPair) bool { return bytes.Equal(p.key, pair.key) })
	at := slices.IndexFunc(out, func(p psbtPair) bool { return bytes.Compare(p.key, pair.key) > 0 })
	if at < 0 {
		at = len(out)
	}
	return slices.Insert(out, at, pair)
}

func (m psbtMap) checkSighash(kind int) error {
	raw, ok := m.get(inSighash)
	want := uint32(sighashAll)
	if kind == spendTaproot {
		want = 0
	}
	if ok && binary.LittleEndian.Uint32(raw) != want {
		return errSighash
	}
	return nil
}

func holds(keys [][]byte, public []byte) bool {
	return slices.ContainsFunc(keys, func(k []byte) bool { return bytes.Equal(k, public) })
}
