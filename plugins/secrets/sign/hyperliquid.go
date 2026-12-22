package sign

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	HyperliquidAsset = "USDC"

	usdcDecimals     = 6
	firstSpot        = 10_000
	firstBuilderPerp = 100_000
	addressSeparator = 1

	exchangeDomain = "EIP712Domain(string name,string version,uint256 chainId,address verifyingContract)"
	agentType      = "Agent(string source,bytes32 connectionId)"
	exchangeChain  = 1337
)

var (
	errHyperliquid = errors.New("write {action, nonce, testnet}, and vaultAddress or expiresAfter when you use them")

	decimalNumber = regexp.MustCompile(`^[0-9]{1,30}(\.[0-9]{1,30})?$`)
	orderID       = regexp.MustCompile(`^0x[0-9a-fA-F]{1,64}$`)
	userSigned    = []string{"usdSend", "spotSend", "withdraw3", "approveAgent", "approveBuilderFee", "usdClassTransfer", "sendAsset", "sendToEvmWithData", "userDexAbstraction", "userSetAbstraction", "tokenDelegate", "cDeposit", "cWithdraw", "convertToMultiSigUser", "multiSig"}
	groupings     = []any{"na", "normalTpsl", "positionTpsl"}
)

type hyperliquidAction struct {
	req    *Request
	asset  string
	names  map[string]string
	total  *big.Rat
	titles []string
	rows   []Line
}

func decodeHyperliquid(v any, names map[string]string) (Request, error) {
	o, ok := v.(*object)
	if !ok || len(o.others("action", "nonce", "testnet", "vaultAddress", "expiresAfter")) > 0 {
		return Request{}, errHyperliquid
	}
	action, err := o.object("action")
	if err != nil {
		return Request{}, err
	}
	kind, err := action.text("type")
	if err != nil {
		return Request{}, err
	}
	if slices.Contains(userSigned, kind) || action.has("signatureChainId") {
		return Request{}, fmt.Errorf("%s is typed data that the user signs, not an action of the exchange: send it as eip712", quoteShort(kind))
	}
	testnet, err := o.flag("testnet")
	if err != nil {
		return Request{}, err
	}
	req := Request{Action: kind, Chain: "mainnet"}
	name := "Hyperliquid"
	if testnet {
		req.Chain, name = "testnet", "Hyperliquid testnet"
	}
	if err := req.hashAction(o, action, testnet); err != nil {
		return Request{}, err
	}
	a := hyperliquidAction{req: &req, names: names, total: new(big.Rat)}
	if err := a.read(kind, action); err != nil {
		return Request{}, err
	}
	req.Title = name + " · " + a.titles[0]
	if more := len(a.titles) - 1; more > 0 {
		req.Title += " + " + strconv.Itoa(more) + " more"
	}
	if a.total.Sign() > 0 {
		req.Moves = []Move{{Asset: HyperliquidAsset, Value: roundUp(a.total, usdcDecimals)}}
		req.line("Counts as", units(req.Moves[0].Value, usdcDecimals)+" "+HyperliquidAsset)
	}
	req.Summary = append(req.Summary, a.rows...)
	if req.Vault != "" {
		req.line("Vault or subaccount", req.Vault)
	}
	if until, ok := number(o.values["expiresAfter"]); ok {
		req.line("Valid until", moment(until))
	}
	nonce, _ := number(o.values["nonce"])
	req.line("Nonce", nonce.String())
	return req, nil
}

func (r *Request) hashAction(o, action *object, testnet bool) error {
	nonce, err := o.quantity("nonce", maxUint64)
	if err != nil {
		return err
	}
	raw, err := msgpack(nil, action)
	if err != nil {
		return err
	}
	raw = binary.BigEndian.AppendUint64(raw, nonce.Uint64())
	if v := o.values["vaultAddress"]; v != nil {
		vault, err := addressOf(v)
		if err != nil {
			return fmt.Errorf("vaultAddress: %w", err)
		}
		raw = append(append(raw, addressSeparator), vault...)
		r.Vault = checksumAddress(vault)
	} else {
		raw = append(raw, 0)
	}
	if o.values["expiresAfter"] != nil {
		until, err := o.quantity("expiresAfter", maxUint64)
		if err != nil {
			return err
		}
		raw = binary.BigEndian.AppendUint64(append(raw, 0), until.Uint64())
	}
	source := "a"
	if testnet {
		source = "b"
	}
	domain := keccak(keccak([]byte(exchangeDomain)), keccak([]byte(hyperliquidDomain)), keccak([]byte("1")), big.NewInt(exchangeChain).FillBytes(make([]byte, hashSize)), make([]byte, hashSize))
	agent := keccak(keccak([]byte(agentType)), keccak([]byte(source)), keccak(raw))
	r.Digest = keccak([]byte{0x19, 0x01}, domain, agent)
	return nil
}

func (a *hyperliquidAction) read(kind string, action *object) error {
	switch kind {
	case "order":
		return a.orders(action)
	case "modify":
		a.flag(action, "a", "Always place")
		a.others(action, "type", "a", "oid", "order")
		return a.modify(action)
	case "batchModify":
		a.flag(action, "a", "Always place")
		a.others(action, "type", "a", "modifies")
		return a.each(action, "modifies", func(o *object) error {
			a.others(o, "oid", "order")
			return a.modify(o)
		})
	case "cancel":
		a.flag(action, "f", "Fast")
		a.others(action, "type", "f", "cancels")
		return a.each(action, "cancels", func(o *object) error { return a.cancel(o, "a", "o") })
	case "cancelByCloid":
		a.flag(action, "f", "Fast")
		a.others(action, "type", "f", "cancels")
		return a.each(action, "cancels", func(o *object) error { return a.cancel(o, "asset", "cloid") })
	case "scheduleCancel":
		a.others(action, "type", "time")
		return a.schedule(action)
	}
	a.titles = []string{escape(kind)}
	a.req.unknown("the action %s is not decoded", quoteShort(kind))
	raw, err := plainJSON(action)
	a.rows = append(a.rows, Line{Label: "Action", Value: raw})
	return err
}

func (a *hyperliquidAction) orders(action *object) error {
	a.others(action, "type", "orders", "grouping", "builder")
	if builder := action.values["builder"]; builder != nil {
		raw, err := plainJSON(builder)
		if err != nil {
			return err
		}
		a.req.unknown("a builder gets a fee")
		a.rows = append(a.rows, Line{Label: "Builder", Value: raw})
	}
	grouping, isText := action.values["grouping"].(string)
	switch {
	case !isText || !slices.Contains(groupings, any(grouping)):
		raw, err := plainJSON(action.values["grouping"])
		if err != nil {
			return err
		}
		a.req.unknown("the grouping %s is not decoded, it can hold a fee", raw)
		a.rows = append(a.rows, Line{Label: "Grouping", Value: raw})
	case grouping != "na":
		if grouping == "positionTpsl" {
			a.req.unknown("an order on the whole position has no size to count")
		}
		a.rows = append(a.rows, Line{Label: "Grouping", Value: grouping})
	}
	return a.each(action, "orders", func(o *object) error { return a.order("", o) })
}

func (a *hyperliquidAction) modify(o *object) error {
	order, err := o.object("order")
	if err != nil {
		return err
	}
	id, err := orderNumber(o, "oid")
	if err != nil {
		return err
	}
	return a.order("change order "+id+": ", order)
}

func (a *hyperliquidAction) order(before string, o *object) error {
	a.others(o, "a", "b", "p", "s", "r", "t", "c")
	if err := a.takeAsset(o, "a"); err != nil {
		return err
	}
	buy, buyErr := o.flag("b")
	reduce, reduceErr := o.flag("r")
	price, priceErr := decimal(o, "p")
	size, sizeErr := decimal(o, "s")
	kind, kindErr := o.object("t")
	if err := errors.Join(buyErr, reduceErr, priceErr, sizeErr, kindErr); err != nil {
		return fmt.Errorf("order: %w", err)
	}
	highest, how, err := a.orderKind(kind, price)
	if err != nil {
		return fmt.Errorf("order: %w", err)
	}
	if highest.Sign() == 0 || size.Sign() == 0 {
		a.req.unknown("an order with the price 0 or the size 0 has no value to count")
	}
	a.total.Add(a.total, new(big.Rat).Mul(highest, size))
	side := "sell"
	if buy {
		side = "buy"
	}
	unit := ""
	if n, _ := strconv.Atoi(a.asset); n < firstSpot {
		unit = " " + HyperliquidAsset
	}
	text := before + side + " " + o.values["s"].(string) + " " + a.which("of ") + " at " + o.values["p"].(string) + unit
	if !buy {
		text += " or more"
	}
	if reduce {
		how += ", reduce only"
	}
	if id, ok := o.values["c"]; ok && id != nil {
		id, err := orderNumber(o, "c")
		if err != nil {
			return err
		}
		how += ", id " + id
	}
	a.titles = append(a.titles, text)
	a.rows = append(a.rows, Line{Label: "Order " + strconv.Itoa(len(a.titles)), Value: text + " (" + how + ")"})
	return nil
}

func (a *hyperliquidAction) orderKind(o *object, price *big.Rat) (highest *big.Rat, how string, err error) {
	a.others(o, "limit", "trigger")
	if len(o.keys) != 1 {
		return nil, "", errors.New("t: write limit or trigger")
	}
	if o.has("limit") {
		limit, err := o.object("limit")
		if err != nil {
			return nil, "", err
		}
		a.others(limit, "tif")
		tif, err := limit.text("tif")
		return price, "limit " + escape(tif), err
	}
	trigger, err := o.object("trigger")
	if err != nil {
		return nil, "", err
	}
	a.others(trigger, "isMarket", "triggerPx", "tpsl")
	market, marketErr := trigger.flag("isMarket")
	at, priceErr := decimal(trigger, "triggerPx")
	goal, goalErr := trigger.text("tpsl")
	if err := errors.Join(marketErr, priceErr, goalErr); err != nil {
		return nil, "", err
	}
	how = "trigger " + escape(goal) + " at " + trigger.values["triggerPx"].(string)
	if market {
		how += ", market"
	}
	if at.Cmp(price) > 0 {
		return at, how, nil
	}
	return price, how, nil
}

func (a *hyperliquidAction) cancel(o *object, asset, id string) error {
	a.others(o, asset, id)
	if err := a.takeAsset(o, asset); err != nil {
		return err
	}
	which, err := orderNumber(o, id)
	if err != nil {
		return err
	}
	a.titles = append(a.titles, "cancel order "+which+" of "+a.which(""))
	a.rows = append(a.rows, Line{Label: "Cancel", Value: "order " + which + " of " + a.which("")})
	return nil
}

func (a *hyperliquidAction) schedule(o *object) error {
	if o.values["time"] == nil {
		a.titles = []string{"stop the planned cancel of all orders"}
		return nil
	}
	at, err := o.quantity("time", maxUint64)
	if err != nil {
		return err
	}
	a.titles = []string{"cancel all orders at " + moment(at)}
	return nil
}

func (a *hyperliquidAction) each(o *object, key string, read func(*object) error) error {
	list, err := o.list(key)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return fmt.Errorf("%s: the list is empty", key)
	}
	for _, item := range list {
		v, ok := item.(*object)
		if !ok {
			return fmt.Errorf("%s: an object is missing", key)
		}
		if err := read(v); err != nil {
			return err
		}
	}
	return nil
}

func (a *hyperliquidAction) takeAsset(o *object, key string) error {
	v, isNumber := o.values[key].(json.Number)
	n, ok := number(v)
	if !isNumber || !ok || !n.IsInt64() || n.Sign() < 0 {
		return fmt.Errorf("%s: the number of an asset is missing", key)
	}
	a.asset = n.String()
	if id := a.req.Chain + ":" + a.asset; !slices.Contains(a.req.Assets, id) {
		a.req.Assets = append(a.req.Assets, id)
		if name := a.names[id]; name != "" {
			a.rows = append(a.rows, Line{Label: "Asset", Value: name + " is asset " + a.asset})
		}
	}
	if n.Int64() >= firstBuilderPerp {
		a.req.unknown("asset %s can have another currency than USDC", a.asset)
	}
	return nil
}

func (a *hyperliquidAction) which(before string) string {
	if name := a.names[a.req.Chain+":"+a.asset]; name != "" {
		return name
	}
	return before + "asset " + a.asset
}

func (a *hyperliquidAction) flag(o *object, key, label string) {
	if !o.has(key) {
		return
	}
	v, ok := o.values[key].(bool)
	if !ok {
		a.req.unknown("the field %s is no flag", quoteShort(key))
		return
	}
	a.rows = append(a.rows, Line{Label: label, Value: yesNo(v)})
}

func (a *hyperliquidAction) others(o *object, known ...string) {
	for _, key := range o.others(known...) {
		a.req.unknown("the field %s is not decoded", quoteShort(key))
		raw, err := plainJSON(o.values[key])
		if err != nil {
			raw = "?"
		}
		a.rows = append(a.rows, Line{Label: "Not decoded", Value: quote(key) + ": " + raw})
	}
}

func orderNumber(o *object, key string) (string, error) {
	if text, ok := o.values[key].(string); ok && orderID.MatchString(text) {
		return text, nil
	}
	if v, ok := o.values[key].(json.Number); ok {
		if n, ok := number(v); ok && n.Sign() >= 0 {
			return n.String(), nil
		}
	}
	return "", fmt.Errorf("%s: the number of an order is missing", key)
}

func decimal(o *object, key string) (*big.Rat, error) {
	text, ok := o.values[key].(string)
	if !ok || !decimalNumber.MatchString(text) {
		return nil, fmt.Errorf("%s: write the number as a text with a point, for example \"1.5\"", key)
	}
	n, _ := new(big.Rat).SetString(text)
	return n, nil
}

func roundUp(n *big.Rat, decimals int) *big.Int {
	scaled := new(big.Rat).Mul(n, new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)))
	out, rest := new(big.Int).QuoRem(scaled.Num(), scaled.Denom(), new(big.Int))
	if rest.Sign() > 0 {
		out.Add(out, big.NewInt(1))
	}
	return out
}

func moment(ms *big.Int) string {
	if !ms.IsInt64() || ms.Int64() > time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli() {
		return ms.String() + " ms"
	}
	return time.UnixMilli(ms.Int64()).UTC().Format("2006-01-02 15:04:05 UTC")
}

func plainJSON(v any) (string, error) {
	switch v := v.(type) {
	case *object:
		out := make([]string, 0, len(v.keys))
		for _, key := range v.keys {
			text, err := plainJSON(v.values[key])
			if err != nil {
				return "", err
			}
			out = append(out, strconv.Quote(key)+": "+text)
		}
		return "{" + strings.Join(out, ", ") + "}", nil
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			text, err := plainJSON(item)
			if err != nil {
				return "", err
			}
			out = append(out, text)
		}
		return "[" + strings.Join(out, ", ") + "]", nil
	case string:
		return strconv.Quote(v), nil
	}
	raw, err := json.Marshal(v)
	return string(raw), err
}
