package sign

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"slices"
	"strings"

	"golang.org/x/crypto/ripemd160"
)

const (
	bech32Digits = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"
	bech32Const  = 1
	bech32mConst = 0x2bc830a3
	bech32Prefix = "bc"

	opFalse, op1, op16, opReturn              = 0x00, 0x51, 0x60, 0x6a
	opEqual, opEqualVerify, opHash160         = 0x87, 0x88, 0xa9
	opDup, opCheckSig, opCheckMultisig        = 0x76, 0xac, 0xae
	hash160Size                               = 20
	compressedSize                            = 33
	outpointSize                              = 36
	sighashAll                                = 1
	mostScript                                = 10_000
	mostSatoshi                        uint64 = 21_000_000 * 100_000_000
)

var errBitcoinTx = errors.New("these are not the bytes of one Bitcoin transaction")

type btcReader struct {
	raw []byte
	bad bool
}

type btcIn struct {
	prev     []byte
	script   []byte
	sequence uint32
}

type btcOut struct {
	value  uint64
	script []byte
}

type btcTx struct {
	version  uint32
	inputs   []btcIn
	outputs  []btcOut
	lockTime uint32
}

func (r *btcReader) take(n uint64) []byte {
	if r.bad || n > uint64(len(r.raw)) {
		r.bad = true
		return nil
	}
	out := r.raw[:n]
	r.raw = r.raw[n:]
	return out
}

func (r *btcReader) uint(size uint64) uint64 {
	var out uint64
	for i, b := range r.take(size) {
		out |= uint64(b) << (8 * i)
	}
	return out
}

func (r *btcReader) size() uint64 {
	first := r.uint(1)
	if first < 0xfd {
		return first
	}
	width := uint64(1) << (first - 0xfc)
	n := r.uint(width)
	if n < 0xfd || width > 2 && n>>(4*width) == 0 {
		r.bad = true
	}
	return n
}

func (r *btcReader) blob() []byte { return r.take(r.size()) }

func (r *btcReader) out() btcOut { return btcOut{value: r.uint(8), script: r.blob()} }

func readBTC(raw []byte, witness bool) (btcTx, error) {
	r := btcReader{raw: raw}
	tx := btcTx{version: uint32(r.uint(4))}
	witness = witness && len(r.raw) > 1 && r.raw[0] == 0 && r.raw[1] == 1
	if witness {
		r.take(2)
	}
	for n := r.size(); n > 0 && !r.bad; n-- {
		tx.inputs = append(tx.inputs, btcIn{prev: r.take(outpointSize), script: r.blob(), sequence: uint32(r.uint(4))})
	}
	for n := r.size(); n > 0 && !r.bad; n-- {
		tx.outputs = append(tx.outputs, r.out())
	}
	if witness {
		for range tx.inputs {
			for n := r.size(); n > 0 && !r.bad; n-- {
				r.blob()
			}
		}
	}
	tx.lockTime = uint32(r.uint(4))
	if r.bad || len(r.raw) > 0 {
		return tx, errBitcoinTx
	}
	var total uint64
	for _, o := range tx.outputs {
		if o.value > mostSatoshi {
			return tx, errBitcoinTx
		}
		if total += o.value; total > mostSatoshi {
			return tx, errBitcoinTx
		}
	}
	return tx, nil
}

func (o btcOut) bytes() []byte {
	return append(binary.LittleEndian.AppendUint64(nil, o.value), btcBlob(o.script)...)
}

func (tx btcTx) bytes() []byte {
	out := binary.LittleEndian.AppendUint32(nil, tx.version)
	out = append(out, btcSize(len(tx.inputs))...)
	for _, in := range tx.inputs {
		out = append(append(out, in.prev...), btcBlob(in.script)...)
		out = binary.LittleEndian.AppendUint32(out, in.sequence)
	}
	out = append(out, btcSize(len(tx.outputs))...)
	for _, o := range tx.outputs {
		out = append(out, o.bytes()...)
	}
	return binary.LittleEndian.AppendUint32(out, tx.lockTime)
}

func (tx btcTx) id() []byte { return doubleSHA(tx.bytes()) }

func (tx btcTx) legacyHash(index int, scriptCode []byte) []byte {
	tx.inputs = slices.Clone(tx.inputs)
	for i := range tx.inputs {
		tx.inputs[i].script = nil
	}
	tx.inputs[index].script = scriptCode
	return doubleSHA(binary.LittleEndian.AppendUint32(tx.bytes(), sighashAll))
}

func (tx btcTx) parts() (prevouts, sequences, outputs []byte) {
	for _, in := range tx.inputs {
		prevouts = append(prevouts, in.prev...)
		sequences = binary.LittleEndian.AppendUint32(sequences, in.sequence)
	}
	for _, o := range tx.outputs {
		outputs = append(outputs, o.bytes()...)
	}
	return prevouts, sequences, outputs
}

func (tx btcTx) segwitHash(index int, scriptCode []byte, value uint64) []byte {
	prevouts, sequences, outputs := tx.parts()
	in := tx.inputs[index]
	out := binary.LittleEndian.AppendUint32(nil, tx.version)
	out = append(append(out, doubleSHA(prevouts)...), doubleSHA(sequences)...)
	out = append(append(out, in.prev...), btcBlob(scriptCode)...)
	out = binary.LittleEndian.AppendUint64(out, value)
	out = binary.LittleEndian.AppendUint32(out, in.sequence)
	out = append(out, doubleSHA(outputs)...)
	out = binary.LittleEndian.AppendUint32(out, tx.lockTime)
	return doubleSHA(binary.LittleEndian.AppendUint32(out, sighashAll))
}

func (tx btcTx) taprootHash(index int, spent []btcOut) []byte {
	prevouts, sequences, outputs := tx.parts()
	var amounts, scripts []byte
	for _, o := range spent {
		amounts = binary.LittleEndian.AppendUint64(amounts, o.value)
		scripts = append(scripts, btcBlob(o.script)...)
	}
	out := []byte{0, 0}
	out = binary.LittleEndian.AppendUint32(out, tx.version)
	out = binary.LittleEndian.AppendUint32(out, tx.lockTime)
	for _, part := range [][]byte{prevouts, amounts, scripts, sequences, outputs} {
		sum := sha256.Sum256(part)
		out = append(out, sum[:]...)
	}
	return taggedHash("TapSighash", binary.LittleEndian.AppendUint32(append(out, 0), uint32(index)))
}

func btcSize(n int) []byte {
	switch {
	case n < 0xfd:
		return []byte{byte(n)}
	case n < 1<<16:
		return binary.LittleEndian.AppendUint16([]byte{0xfd}, uint16(n))
	}
	return binary.LittleEndian.AppendUint32([]byte{0xfe}, uint32(n))
}

func btcBlob(raw []byte) []byte { return append(btcSize(len(raw)), raw...) }

func doubleSHA(raw []byte) []byte {
	first := sha256.Sum256(raw)
	second := sha256.Sum256(first[:])
	return second[:]
}

func hash160(raw []byte) []byte {
	first := sha256.Sum256(raw)
	h := ripemd160.New()
	h.Write(first[:])
	return h.Sum(nil)
}

func keyHashScript(hash []byte) []byte {
	return slices.Concat([]byte{opDup, opHash160, hash160Size}, hash, []byte{opEqualVerify, opCheckSig})
}

func scriptHashScript(script []byte) []byte {
	return slices.Concat([]byte{opHash160, hash160Size}, hash160(script), []byte{opEqual})
}

func witnessScript(version byte, program []byte) []byte {
	return append([]byte{version, byte(len(program))}, program...)
}

func multisigKeys(script []byte) [][]byte {
	n := len(script)
	if n < 3 || n > mostScript || script[n-1] != opCheckMultisig || script[0] < op1 || script[0] > op16 {
		return nil
	}
	var keys [][]byte
	body := script[1 : n-2]
	for len(body) > 0 {
		if len(body) < compressedSize+1 || body[0] != compressedSize {
			return nil
		}
		keys = append(keys, body[1:compressedSize+1])
		body = body[compressedSize+1:]
	}
	if len(keys) == 0 || len(keys) != int(script[n-2])-op1+1 || int(script[0])-op1+1 > len(keys) {
		return nil
	}
	return keys
}

func bitcoinAddress(script []byte) (string, bool) {
	n := len(script)
	switch {
	case n == 25 && bytes.Equal(script, keyHashScript(script[3:23])):
		return base58Check(0x00, script[3:23]), true
	case isScriptHash(script):
		return base58Check(0x05, script[2:22]), true
	case !isWitness(script):
		return "", false
	case script[0] == opFalse:
		return bech32(bech32Prefix, 0, script[2:], bech32Const), n == 22 || n == 34
	default:
		return bech32(bech32Prefix, script[0]-op1+1, script[2:], bech32mConst), true
	}
}

func isScriptHash(script []byte) bool {
	return len(script) == 23 && script[0] == opHash160 && script[1] == hash160Size && script[22] == opEqual
}

func isWitness(script []byte) bool {
	n := len(script)
	return n >= 4 && n <= 42 && int(script[1]) == n-2 && (script[0] == opFalse || script[0] >= op1 && script[0] <= op16)
}

func base58Check(version byte, hash []byte) string {
	raw := append([]byte{version}, hash...)
	return base58(append(raw, doubleSHA(raw)[:4]...))
}

func bech32(prefix string, version byte, program []byte, checksum uint32) string {
	data := []byte{version}
	var buffer, bits uint32
	for _, b := range program {
		buffer, bits = buffer<<8|uint32(b), bits+8
		for bits >= 5 {
			bits -= 5
			data = append(data, byte(buffer>>bits&31))
		}
	}
	if bits > 0 {
		data = append(data, byte(buffer<<(5-bits)&31))
	}
	values := make([]byte, 0, 2*len(prefix)+len(data)+7)
	for _, c := range []byte(prefix) {
		values = append(values, c>>5)
	}
	values = append(values, 0)
	for _, c := range []byte(prefix) {
		values = append(values, c&31)
	}
	sum := bech32Sum(append(append(values, data...), 0, 0, 0, 0, 0, 0)) ^ checksum
	var out strings.Builder
	out.WriteString(prefix + "1")
	for _, d := range data {
		out.WriteByte(bech32Digits[d])
	}
	for i := range 6 {
		out.WriteByte(bech32Digits[sum>>(5*(5-i))&31])
	}
	return out.String()
}

func bech32Sum(values []byte) uint32 {
	sum := uint32(1)
	for _, v := range values {
		top := sum >> 25
		sum = sum&0x1ffffff<<5 ^ uint32(v)
		for i, g := range []uint32{0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3} {
			if top>>i&1 == 1 {
				sum ^= g
			}
		}
	}
	return sum
}
