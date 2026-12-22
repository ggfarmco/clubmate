package sign

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

const (
	dynamicType  = 2
	selectorSize = 4
	storageKey   = 32
	shownData    = 4 << 10
)

var (
	errOldLegacy = errors.New("a transaction without a chain id (no EIP-155) is valid on every chain, so Clubmate does not sign it. Add chainId")
	errSignedTx  = errors.New("this transaction is signed already")
	errTxValue   = errors.New("write the transaction as an object, or its unsigned bytes as a text 0x…")

	txFields = []string{"type", "chainId", "nonce", "from", "to", "value", "data", "input", "gas", "gasLimit", "gasPrice", "maxFeePerGas", "maxPriorityFeePerGas", "accessList"}
)

type access struct {
	address []byte
	keys    [][]byte
}

type evmTx struct {
	dynamic                                bool
	chainID, nonce, tip, price, gas, value *big.Int
	to, data                               []byte
	accessList                             []access
}

type txNumber struct {
	key  string
	to   **big.Int
	most *big.Int
}

func decodeEVMTx(v any, key Key) (Request, error) {
	var tx evmTx
	var err error
	switch v := v.(type) {
	case string:
		tx, err = readEVMTx(v)
	case *object:
		tx, err = evmTxOf(v, key)
	default:
		err = errTxValue
	}
	if err != nil {
		return Request{}, err
	}
	if tx.chainID.Sign() == 0 {
		return Request{}, errOldLegacy
	}
	return tx.request(key)
}

func (tx evmTx) request(key Key) (Request, error) {
	from, err := key.Address(AddressEVM)
	if err != nil {
		return Request{}, err
	}
	id := tx.chainID.String()
	req := Request{Chain: id, From: from, FeeAsset: coinOf(id), Fee: new(big.Int).Mul(tx.gas, tx.price), Digest: keccak(tx.unsigned()), scheme: SchemeRecoverable, seal: tx.seal}
	amount := coins(tx.value, id)
	if tx.to == nil {
		req.Title = ChainName(id) + " · new contract, " + amount
		req.unknown("a new contract is not decoded")
	} else {
		req.To = checksumAddress(tx.to)
		req.Title = ChainName(id) + " · " + amount + " → " + req.To
	}
	if len(tx.data) > 0 && tx.to != nil {
		tx.call(&req, amount)
	}
	if tx.to != nil {
		label := "To"
		if req.Selector != "" {
			label = "Contract"
		}
		req.line(label, req.To)
	}
	req.line("Value", amount)
	if tx.value.Sign() > 0 {
		req.Moves = append(req.Moves, Move{To: req.To, Asset: coinOf(id), Value: tx.value})
	}
	if tx.to == nil {
		req.line("Not decoded", strconv.Itoa(len(tx.data))+" bytes of code")
		req.line("Code", shownBytes(tx.data))
	}
	req.line("From", from)
	req.line("Network fee", "at most "+coins(req.Fee, id))
	if len(tx.accessList) > 0 {
		req.line("Access list", strconv.Itoa(len(tx.accessList))+" addresses")
	}
	req.line("Chain", ChainName(id)+" ("+id+")")
	req.line("Nonce", tx.nonce.String())
	return req, nil
}

func (tx evmTx) call(req *Request, amount string) {
	if len(tx.data) < selectorSize {
		req.line("Not decoded", strconv.Itoa(len(tx.data))+" bytes of data")
		req.unknown("the data is not decoded")
		return
	}
	req.Selector = hex0x(tx.data[:selectorSize])
	if c, ok := readTokenCall(tx.data); ok {
		req.Selector = c.name
		req.Title = ChainName(req.Chain) + " · " + req.token(tokenAsset(req.Chain, tx.to), c)
		if tx.value.Sign() > 0 {
			req.Title += " + " + amount + " to the token contract"
		}
		req.line("Method", c.name)
		return
	}
	req.Title = ChainName(req.Chain) + " · method " + req.Selector + " of " + req.To + ", " + amount
	req.line("Method", req.Selector)
	req.line("Not decoded", strconv.Itoa(len(tx.data)-selectorSize)+" bytes of arguments")
	req.line("Data", shownBytes(tx.data))
	req.unknown("the method %s is not decoded", req.Selector)
}

func shownBytes(raw []byte) string {
	if len(raw) > shownData {
		return "too long to show, its keccak-256 is " + hex0x(keccak(raw))
	}
	return hex0x(raw)
}

func (tx evmTx) fields() [][]byte {
	if !tx.dynamic {
		return [][]byte{rlpInt(tx.nonce), rlpInt(tx.price), rlpInt(tx.gas), rlpBytes(tx.to), rlpInt(tx.value), rlpBytes(tx.data)}
	}
	list := make([][]byte, 0, len(tx.accessList))
	for _, a := range tx.accessList {
		keys := make([][]byte, 0, len(a.keys))
		for _, k := range a.keys {
			keys = append(keys, rlpBytes(k))
		}
		list = append(list, rlpList(rlpBytes(a.address), rlpList(keys...)))
	}
	return [][]byte{rlpInt(tx.chainID), rlpInt(tx.nonce), rlpInt(tx.tip), rlpInt(tx.price), rlpInt(tx.gas), rlpBytes(tx.to), rlpInt(tx.value), rlpBytes(tx.data), rlpList(list...)}
}

func (tx evmTx) unsigned() []byte {
	if tx.dynamic {
		return append([]byte{dynamicType}, rlpList(tx.fields()...)...)
	}
	return rlpList(append(tx.fields(), rlpInt(tx.chainID), rlpBytes(nil), rlpBytes(nil))...)
}

func (tx evmTx) seal(signature []byte) Signed {
	r, s := new(big.Int).SetBytes(signature[:scalarSize]), new(big.Int).SetBytes(signature[scalarSize:2*scalarSize])
	v := big.NewInt(int64(signature[2*scalarSize]))
	if !tx.dynamic {
		v.Add(v, new(big.Int).Add(new(big.Int).Lsh(tx.chainID, 1), big.NewInt(35)))
	}
	raw := rlpList(append(tx.fields(), rlpInt(v), rlpInt(r), rlpInt(s))...)
	if tx.dynamic {
		raw = append([]byte{dynamicType}, raw...)
	}
	out := sealEVM(signature)
	out.Tx, out.TxHash = hex0x(raw), hex0x(keccak(raw))
	return out
}

func evmTxOf(o *object, key Key) (evmTx, error) {
	if more := o.others(txFields...); len(more) > 0 {
		return evmTx{}, fmt.Errorf("%s: Clubmate does not sign transactions with this field", escape(more[0]))
	}
	if o.has("type") {
		kind, err := o.quantity("type", maxUint64)
		if err != nil {
			return evmTx{}, err
		}
		if err := checkType(kind.Uint64()); err != nil {
			return evmTx{}, err
		}
		if (kind.Uint64() == dynamicType) == o.has("gasPrice") {
			return evmTx{}, errors.New("type 2 needs maxFeePerGas, type 0 needs gasPrice")
		}
	}
	tx := evmTx{dynamic: !o.has("gasPrice"), tip: new(big.Int), value: new(big.Int)}
	if !o.has("chainId") {
		return evmTx{}, errOldLegacy
	}
	gas := "gas"
	if !o.has(gas) {
		gas = "gasLimit"
	}
	price := "gasPrice"
	if tx.dynamic {
		price = "maxFeePerGas"
	} else if o.has("maxFeePerGas") || o.has("maxPriorityFeePerGas") || o.has("accessList") {
		return evmTx{}, errors.New("gasPrice does not go with maxFeePerGas, maxPriorityFeePerGas or accessList")
	}
	numbers := []txNumber{{"chainId", &tx.chainID, maxUint64}, {"nonce", &tx.nonce, maxUint64}, {gas, &tx.gas, maxUint64}, {price, &tx.price, maxUint256}}
	if tx.dynamic {
		numbers = append(numbers, txNumber{"maxPriorityFeePerGas", &tx.tip, maxUint256})
	}
	if o.has("value") {
		numbers = append(numbers, txNumber{"value", &tx.value, maxUint256})
	}
	for _, n := range numbers {
		v, err := o.quantity(n.key, n.most)
		if err != nil {
			return evmTx{}, err
		}
		*n.to = v
	}
	return tx.addresses(o, key)
}

func (tx evmTx) addresses(o *object, key Key) (evmTx, error) {
	if o.has("gas") && o.has("gasLimit") {
		return evmTx{}, errors.New("write gas or gasLimit, not both")
	}
	if from := o.values["from"]; from != nil {
		raw, err := addressOf(from)
		if err != nil {
			return evmTx{}, fmt.Errorf("from: %w", err)
		}
		if own, err := key.Address(AddressEVM); err != nil || own != checksumAddress(raw) {
			return evmTx{}, errors.New("from: this is not the address of the key")
		}
	}
	if to := o.values["to"]; to != nil {
		raw, err := addressOf(to)
		if err != nil {
			return evmTx{}, fmt.Errorf("to: %w", err)
		}
		tx.to = raw
	}
	for _, name := range []string{"data", "input"} {
		if !o.has(name) {
			continue
		}
		raw, ok := hexBytes(o.values[name])
		if !ok {
			return evmTx{}, fmt.Errorf("%s: write the bytes as 0x…", name)
		}
		if tx.data != nil && !bytes.Equal(tx.data, raw) {
			return evmTx{}, errors.New("data and input differ")
		}
		tx.data = raw
	}
	if tx.to == nil && len(tx.data) == 0 {
		return evmTx{}, errors.New("to: a transaction with no recipient and no data burns its value")
	}
	if !o.has("accessList") {
		return tx, nil
	}
	list, err := o.list("accessList")
	if err != nil {
		return evmTx{}, err
	}
	for _, item := range list {
		a, err := accessOf(item)
		if err != nil {
			return evmTx{}, err
		}
		tx.accessList = append(tx.accessList, a)
	}
	return tx, nil
}

func accessOf(v any) (access, error) {
	errAccess := errors.New("accessList: write [{address, storageKeys}]")
	o, ok := v.(*object)
	if !ok || len(o.others("address", "storageKeys")) > 0 {
		return access{}, errAccess
	}
	address, err := addressOf(o.values["address"])
	if err != nil {
		return access{}, fmt.Errorf("accessList: %w", err)
	}
	keys, err := o.list("storageKeys")
	if err != nil {
		return access{}, errAccess
	}
	a := access{address: address}
	for _, k := range keys {
		raw, ok := hexBytes(k)
		if !ok || len(raw) != storageKey {
			return access{}, errAccess
		}
		a.keys = append(a.keys, raw)
	}
	return a, nil
}

func checkType(kind uint64) error {
	if kind == 0 || kind == dynamicType {
		return nil
	}
	return fmt.Errorf("Clubmate does not sign transactions of type %d, only type 2 and type 0 with a chain id", kind)
}

func readEVMTx(text string) (evmTx, error) {
	raw, err := hex.DecodeString(strings.TrimPrefix(text, "0x"))
	if err != nil || len(raw) == 0 {
		return evmTx{}, errTxValue
	}
	tx := evmTx{dynamic: raw[0] < 0x80, tip: new(big.Int)}
	body := raw
	if tx.dynamic {
		if raw[0] == 0 {
			return evmTx{}, errRLP
		}
		if err := checkType(uint64(raw[0])); err != nil {
			return evmTx{}, err
		}
		body = raw[1:]
	}
	v, err := rlpDecode(body)
	if err != nil {
		return evmTx{}, err
	}
	items, ok := v.([]any)
	switch {
	case !ok:
		return evmTx{}, errRLP
	case tx.dynamic && len(items) == 12:
		return evmTx{}, errSignedTx
	case !tx.dynamic && len(items) == 6:
		return evmTx{}, errOldLegacy
	case len(items) != 9:
		return evmTx{}, errRLP
	}
	numbers, places := []**big.Int{&tx.nonce, &tx.price, &tx.gas, &tx.value, &tx.chainID}, []int{0, 1, 2, 4, 6}
	to, data := 3, 5
	if tx.dynamic {
		numbers, places = []**big.Int{&tx.chainID, &tx.nonce, &tx.tip, &tx.price, &tx.gas, &tx.value}, []int{0, 1, 2, 3, 4, 6}
		to, data = 5, 7
	}
	for i, n := range numbers {
		raw, ok := items[places[i]].([]byte)
		if !ok || len(raw) > 32 {
			return evmTx{}, errRLP
		}
		*n = new(big.Int).SetBytes(raw)
	}
	if err := tx.readBytes(items, to, data); err != nil {
		return evmTx{}, err
	}
	if !bytes.Equal(tx.unsigned(), raw) {
		if r, ok := items[7].([]byte); !tx.dynamic && ok && len(r) > 0 {
			return evmTx{}, errSignedTx
		}
		return evmTx{}, errRLP
	}
	return tx, nil
}

func (tx *evmTx) readBytes(items []any, to, data int) error {
	address, ok := items[to].([]byte)
	if !ok || len(address) != 0 && len(address) != addressBytes {
		return errRLP
	}
	if len(address) > 0 {
		tx.to = address
	}
	if tx.data, ok = items[data].([]byte); !ok {
		return errRLP
	}
	if tx.to == nil && len(tx.data) == 0 {
		return errors.New("a transaction with no recipient and no data burns its value")
	}
	if !tx.dynamic {
		return nil
	}
	list, ok := items[8].([]any)
	if !ok {
		return errRLP
	}
	for _, item := range list {
		pair, ok := item.([]any)
		if !ok || len(pair) != 2 {
			return errRLP
		}
		address, ok := pair[0].([]byte)
		keys, listed := pair[1].([]any)
		if !ok || !listed || len(address) != addressBytes {
			return errRLP
		}
		a := access{address: address}
		for _, k := range keys {
			raw, ok := k.([]byte)
			if !ok || len(raw) != storageKey {
				return errRLP
			}
			a.keys = append(a.keys, raw)
		}
		tx.accessList = append(tx.accessList, a)
	}
	return nil
}
