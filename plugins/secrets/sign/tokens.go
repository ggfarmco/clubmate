package sign

import (
	"bytes"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
)

const (
	permit2 = "0x000000000022D473030F116dDEE9F6B43aC78BA3"

	permitType        = "Permit(address owner,address spender,uint256 value,uint256 nonce,uint256 deadline)"
	permitAllType     = "Permit(address holder,address spender,uint256 nonce,uint256 expiry,bool allowed)"
	permitSingleType  = "PermitSingle(PermitDetails details,address spender,uint256 sigDeadline)PermitDetails(address token,uint160 amount,uint48 expiration,uint48 nonce)"
	permitBatchType   = "PermitBatch(PermitDetails[] details,address spender,uint256 sigDeadline)PermitDetails(address token,uint160 amount,uint48 expiration,uint48 nonce)"
	permitMoveType    = "PermitTransferFrom(TokenPermissions permitted,address spender,uint256 nonce,uint256 deadline)TokenPermissions(address token,uint256 amount)"
	permitMovesType   = "PermitBatchTransferFrom(TokenPermissions[] permitted,address spender,uint256 nonce,uint256 deadline)TokenPermissions(address token,uint256 amount)"
	unlimitedApproval = "an unlimited approval always asks"
)

var (
	maxUint160 = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 160), big.NewInt(1))
	maxUint96  = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 96), big.NewInt(1))

	tokens = map[string]map[string]string{
		"1": {
			"0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48": "USDC",
			"0xdAC17F958D2ee523a2206206994597C13D831ec7": "USDT",
			"0x6B175474E89094C44Da98b954EedeAC495271d0F": "DAI",
			"0xC02aaA39b223FE8D0A0e5C4F27eAD9083C756Cc2": "WETH",
		},
		"10": {
			"0x0b2C639c533813f4Aa9D7837CAf62653d097Ff85": "USDC",
			"0x94b008aA00579c1307B0EF2c499aD98a8ce58e58": "USDT",
			"0xDA10009cBd5D07dd0CeCc66161FC93D7c9000da1": "DAI",
			"0x4200000000000000000000000000000000000006": "WETH",
		},
		"137": {
			"0x3c499c542cEF5E3811e1192ce70d8cC03d5c3359": "USDC",
			"0xc2132D05D31c914a87C6611C10748AEb04B58e8F": "USDT",
			"0x8f3Cf7ad23Cd3CaDbD9735AFf958023239c6A063": "DAI",
			"0x7ceB23fD6bC0adD59E62ac25578270cFf1b9f619": "WETH",
		},
		"998": {"0x2B3370eE501B4a559b57D449569354196457D8Ab": "USDC"},
		"999": {"0xb88339CB7199b77E23DB6E890353E22632Ba630f": "USDC"},
		"8453": {
			"0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913": "USDC",
			"0xfde4C96c8593536E31F229EA8f37b2ADa2699bb2": "USDT",
			"0x50c5725949A6F0c72E6C4a641F24049A917DB0Cb": "DAI",
			"0x4200000000000000000000000000000000000006": "WETH",
		},
		"42161": {
			"0xaf88d065e77c8cC2239327C5EDb3A432268e5831": "USDC",
			"0xDA10009cBd5D07dd0CeCc66161FC93D7c9000da1": "DAI",
			"0x82aF49447D8a07e3bd95BD0d56f35241523fBab1": "WETH",
		},
		"43114": {
			"0xB97EF9Ef8734C71904D8002F8b6Bc66Dd9c48a6E": "USDC",
			"0x9702230A8Ea53601f5cD2dc00fDBc13d4dF4A8c7": "USDT",
			"0x49D5c2BdFfac6CE2BFdB6640F4F80f226bc10bAB": "WETH",
		},
		"84532":    {"0x036CbD53842c5426634e7929541eC2318f3dCF7e": "USDC"},
		"421614":   {"0x75faf114eafb1BDbe2F0316DF893fd58CE46AA4d": "USDC"},
		"11155111": {"0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238": "USDC"},
	}
	decimals = map[string]int{
		"ETH": evmDecimals, "BNB": evmDecimals, "xDAI": evmDecimals, "POL": evmDecimals, "HYPE": evmDecimals, "AVAX": evmDecimals, "WETH": evmDecimals, "DAI": evmDecimals,
		"USDC": usdcDecimals, "USDT": usdcDecimals, bitcoinAsset: bitcoinDecimals, solanaAsset: solDecimals,
	}

	tokenMethods = []tokenMethod{
		{name: "transfer", args: "(address,uint256)"},
		{name: "transferFrom", args: "(address,address,uint256)"},
		{name: "approve", args: "(address,uint256)", approves: true},
		{name: "increaseAllowance", args: "(address,uint256)", approves: true},
	}

	errAmount    = errors.New("write a number with a point, for example 1.5")
	errRecipient = errors.New("this is not a full address")
	errMethod    = errors.New("write a method that Clubmate decodes (transfer, transferFrom, approve, increaseAllowance) or a selector 0x and 8 hex digits")
)

type tokenMethod struct {
	name     string
	args     string
	approves bool
}

type tokenCall struct {
	tokenMethod
	from, to []byte
	value    *big.Int
}

func Asset(text string) (string, bool) {
	for symbol := range decimals {
		if strings.EqualFold(symbol, text) {
			return symbol, true
		}
	}
	if id, ok := strings.CutPrefix(text, unknownCoin); ok {
		_, err := strconv.ParseUint(id, 10, 64)
		return text, err == nil
	}
	raw, err := addressOf(text)
	if err != nil {
		return text, isSolanaAddress(text)
	}
	address := checksumAddress(raw)
	for _, known := range tokens {
		if symbol, ok := known[address]; ok {
			return symbol, true
		}
	}
	return address, true
}

func Amount(asset string, n *big.Int) string {
	if d, ok := decimalsOf(asset); ok {
		return units(n, d) + " " + asset
	}
	return n.String() + " units of token " + asset
}

func ParseAmount(asset, text string) (*big.Int, error) {
	d, _ := decimalsOf(asset)
	if !decimalNumber.MatchString(text) {
		return nil, errAmount
	}
	n, _ := new(big.Rat).SetString(text)
	n.Mul(n, new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(d)), nil)))
	switch {
	case !n.IsInt() && d == 0:
		return nil, errors.New("a token that Clubmate does not know is counted in its smallest units: write a whole number")
	case !n.IsInt():
		return nil, fmt.Errorf("%s has at most %d digits after the point", asset, d)
	}
	return n.Num(), nil
}

func Recipient(text string) (string, error) {
	if strings.HasPrefix(text, "0x") {
		address, err := addressOf(text)
		if err != nil {
			return "", err
		}
		return checksumAddress(address), nil
	}
	if isSolanaAddress(text) {
		return text, nil
	}
	if script, ok := bitcoinScript(text); ok {
		if address, ok := bitcoinAddress(script); ok {
			return address, nil
		}
	}
	return "", errRecipient
}

func Method(text string) (string, error) {
	for _, m := range tokenMethods {
		if m.name == text {
			return m.name, nil
		}
	}
	raw, ok := hexBytes(text)
	if !ok || len(raw) != selectorSize {
		return "", errMethod
	}
	if m, ok := methodOf(raw); ok {
		return m.name, nil
	}
	return hex0x(raw), nil
}

func decimalsOf(asset string) (int, bool) {
	if strings.HasPrefix(asset, unknownCoin) {
		return evmDecimals, true
	}
	d, ok := decimals[asset]
	return d, ok
}

func tokenAsset(chain string, contract []byte) string {
	address := checksumAddress(contract)
	if symbol, ok := tokens[chain][address]; ok {
		return symbol
	}
	return address
}

func methodOf(selector []byte) (tokenMethod, bool) {
	for _, m := range tokenMethods {
		if bytes.Equal(keccak([]byte(m.name + m.args))[:selectorSize], selector) {
			return m, true
		}
	}
	return tokenMethod{}, false
}

func readTokenCall(data []byte) (tokenCall, bool) {
	m, ok := methodOf(data[:selectorSize])
	c, args := tokenCall{tokenMethod: m}, data[selectorSize:]
	addresses := strings.Count(m.args, "address")
	if !ok || len(args) != (addresses+1)*hashSize {
		return c, false
	}
	for i := range addresses {
		word := args[i*hashSize : (i+1)*hashSize]
		if !bytes.Equal(word[:hashSize-addressBytes], make([]byte, hashSize-addressBytes)) {
			return c, false
		}
		c.from, c.to = c.to, word[hashSize-addressBytes:]
	}
	c.value = new(big.Int).SetBytes(args[addresses*hashSize:])
	return c, true
}

func (r *Request) token(asset string, c tokenCall) string {
	to := checksumAddress(c.to)
	r.Moves = append(r.Moves, Move{To: to, Asset: asset, Value: c.value})
	amount := Amount(asset, c.value)
	switch {
	case c.approves && unlimited(c.value):
		r.unknown(unlimitedApproval)
		amount = "UNLIMITED " + asset
		if _, ok := decimalsOf(asset); !ok {
			amount = "UNLIMITED units of token " + asset
		}
	case c.name == "increaseAllowance":
		amount += " more"
	}
	switch {
	case c.approves:
		return amount + " may be spent by " + to
	case c.from != nil:
		return amount + " from " + checksumAddress(c.from) + " → " + to
	}
	return amount + " → " + to
}

func unlimited(n *big.Int) bool {
	return n.Cmp(maxUint160) == 0 || n.Cmp(maxUint96) == 0 || n.BitLen() == maxUint256.BitLen()
}

func (d *typedData) permits(req *Request, message *object, own string) []string {
	kind, err := d.signature(req.Primary)
	if err != nil || req.Chain == "" || req.To == "" {
		return nil
	}
	to, err := addressOf(message.values["spender"])
	if err != nil {
		return nil
	}
	approve := func(token any, value *big.Int) string {
		contract, _ := addressOf(token)
		return req.token(tokenAsset(req.Chain, contract), tokenCall{tokenMethod: tokenMethod{approves: true}, to: to, value: value})
	}
	amount := func(o *object, key string) *big.Int {
		n, _ := number(o.values[key])
		return n
	}
	ownedBy := func(key string) bool {
		owner, err := addressOf(message.values[key])
		return err == nil && checksumAddress(owner) == own
	}
	switch {
	case kind == permitType && ownedBy("owner"):
		return []string{approve(req.To, amount(message, "value"))}
	case kind == permitAllType && ownedBy("holder"):
		value := new(big.Int)
		if allowed, _ := message.values["allowed"].(bool); allowed {
			value = maxUint256
		}
		return []string{approve(req.To, value)}
	}
	list, ok := map[string]string{permitSingleType: "details", permitBatchType: "details", permitMoveType: "permitted", permitMovesType: "permitted"}[kind]
	if !ok || req.To != permit2 {
		return nil
	}
	items, isList := message.values[list].([]any)
	if !isList {
		items = []any{message.values[list]}
	}
	titles := make([]string, 0, len(items))
	for _, item := range items {
		o, ok := item.(*object)
		if !ok {
			return nil
		}
		titles = append(titles, approve(o.values["token"], amount(o, "amount")))
	}
	return titles
}

func isSolanaAddress(text string) bool {
	raw, ok := fromBase58(text)
	return ok && len(raw) == hashSize
}

func fromBase58(text string) ([]byte, bool) {
	if text == "" || len(text) > 100 {
		return nil, false
	}
	n := new(big.Int)
	for _, c := range []byte(text) {
		digit := strings.IndexByte(base58Digits, c)
		if digit < 0 {
			return nil, false
		}
		n.Add(n.Mul(n, big.NewInt(int64(len(base58Digits)))), big.NewInt(int64(digit)))
	}
	zeros := len(text) - len(strings.TrimLeft(text, base58Digits[:1]))
	return append(make([]byte, zeros), n.Bytes()...), true
}

func bitcoinScript(text string) ([]byte, bool) {
	if raw, ok := fromBase58(text); ok && len(raw) == 1+hash160Size+4 {
		version, hash := raw[0], raw[1:1+hash160Size]
		if base58Check(version, hash) != text {
			return nil, false
		}
		switch version {
		case 0x00, 0x6f:
			return keyHashScript(hash), true
		case 0x05, 0xc4:
			return slices.Concat([]byte{opHash160, hash160Size}, hash, []byte{opEqual}), true
		}
		return nil, false
	}
	text = strings.ToLower(text)
	prefix, data, ok := strings.Cut(text, "1")
	if !ok || !slices.Contains([]string{bech32Prefix, "tb", "bcrt"}, prefix) || len(data) < 7 {
		return nil, false
	}
	version := strings.IndexByte(bech32Digits, data[0])
	var program []byte
	var buffer, bits uint32
	for _, c := range []byte(data[1 : len(data)-6]) {
		digit := strings.IndexByte(bech32Digits, c)
		if digit < 0 {
			return nil, false
		}
		buffer, bits = buffer<<5|uint32(digit), bits+5
		if bits >= 8 {
			bits -= 8
			program = append(program, byte(buffer>>bits))
		}
	}
	opcode, checksum := byte(opFalse), uint32(bech32Const)
	if version > 0 {
		opcode, checksum = op1+byte(version)-1, bech32mConst
	}
	if version < 0 || version > 16 || len(program) > 40 || bech32(prefix, byte(version), program, checksum) != text {
		return nil, false
	}
	return witnessScript(opcode, program), true
}
