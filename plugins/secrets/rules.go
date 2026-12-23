package main

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/plugins/secrets/sign"
)

const (
	countPrefix = "count/"
	countMinute = "minute"
	countWait   = 5 * time.Second
	anyValue    = "*"
	mostMinute  = 1000

	quoteUSDC = "USDC"
	firstSpot = 10_000

	whyRules    = "inside the rules"
	whyNoRules  = "no rules yet"
	whyRawHash  = "a raw hash always asks"
	whyNoAmount = "no limit for %s"
)

var (
	errCount = errors.New("Clubmate could not count this signature against the limits, so it is not given. Try again")

	alwaysAsk = map[string]string{sign.EIP191: "a personal message always asks", sign.JWS: "a JWT always asks", sign.Digest: whyRawHash}
)

type countMode int

const (
	countLook countMode = iota + 1
	countRules
	countAsked
)

type Rules struct {
	Formats    []string          `json:"formats,omitempty"`
	Chains     []string          `json:"chains,omitempty"`
	Domains    []string          `json:"domains,omitempty"`
	Primary    []string          `json:"primary,omitempty"`
	To         []string          `json:"to,omitempty"`
	Selectors  []string          `json:"selectors,omitempty"`
	Actions    []string          `json:"actions,omitempty"`
	Coins      []string          `json:"coins,omitempty"`
	Known      map[string]coin   `json:"known,omitempty"`
	MaxPerSign map[string]string `json:"maxPerSign,omitempty"`
	MaxPerDay  map[string]string `json:"maxPerDay,omitempty"`
	PerMinute  int               `json:"perMinute,omitempty"`
	Digest     bool              `json:"digest,omitempty"`
}

type coin struct {
	Name  string `json:"name"`
	Quote string `json:"quote"`
}

type need struct {
	asset  string
	amount *big.Int
	fee    bool
}

type listRule struct {
	list  []string
	value string
	why   string
}

func (r *Rules) Check(req sign.Request) (ok bool, reason string) {
	reason = r.outside(req)
	return reason == "", reason
}

func (r *Rules) outside(req sign.Request) string {
	switch {
	case r == nil:
		return whyNoRules
	case alwaysAsk[req.Format] != "":
		return alwaysAsk[req.Format]
	case !allows(r.Formats, req.Format):
		return "the format " + sign.FormatName(req.Format) + " is not in the rules"
	case len(req.Unknown) > 0:
		return req.Unknown[0]
	}
	for _, l := range r.lists(req) {
		if !allows(l.list, l.value) {
			return l.why
		}
	}
	for _, n := range needs(req) {
		most, ok := limitOf(r.MaxPerSign, n.asset)
		switch {
		case !ok && n.fee:
			return fmt.Sprintf(whyNoAmount, n.asset) + ", the network fee"
		case !ok:
			return fmt.Sprintf(whyNoAmount, n.asset)
		case n.amount.Cmp(most) > 0:
			return "over the limit of " + sign.Amount(n.asset, most) + " for one signature"
		}
		if _, ok := limitOf(r.MaxPerDay, n.asset); !ok {
			return fmt.Sprintf(whyNoAmount, n.asset) + " for one day"
		}
	}
	return ""
}

func (r *Rules) lists(req sign.Request) []listRule {
	var out []listRule
	switch req.Format {
	case sign.EVMTx, sign.EIP712:
		out = append(out, listRule{r.Chains, req.Chain, "chain " + req.Chain + " is not in the rules"})
	case sign.HyperliquidAction:
		out = append(out, listRule{r.Actions, req.Action, "the action " + req.Action + " is not in the rules"})
	}
	if req.Format == sign.EIP712 {
		out = append(out, listRule{r.Domains, req.Domain, "the domain is not in the rules"}, listRule{r.Primary, req.Primary, "the primary type is not in the rules"})
	}
	if req.Selector != "" {
		out = append(out, listRule{r.Selectors, req.Selector, "the method " + req.Selector + " is not in the rules"})
	}
	for _, id := range req.Assets {
		out = append(out, listRule{r.Coins, id, r.coinWords(id) + " is not in the rules"})
		if len(req.Moves) > 0 && isSpot(id) && r.Known[id].Quote != quoteUSDC {
			out = append(out, listRule{nil, id, r.coinWords(id) + " is not known to be sold for USDC"})
		}
	}
	for _, to := range recipients(req) {
		out = append(out, listRule{r.To, to, "the recipient is not in the rules"})
	}
	return out
}

func (r *Rules) coinWords(id string) string {
	network, number, _ := strings.Cut(id, ":")
	text := "asset " + number
	if name := r.names()[id]; name != "" {
		text = name + " (" + text + ")"
	}
	if network != mainnet {
		text += " on " + network
	}
	return text
}

func (r *Rules) names() map[string]string {
	if r == nil {
		return nil
	}
	out := make(map[string]string, len(r.Known))
	for id, c := range r.Known {
		out[id] = c.Name
	}
	return out
}

func (r *Rules) empty() bool { return r == nil || len(r.Formats) == 0 }

func (r *Rules) allowsDigest() bool { return r != nil && r.Digest }

func (p *plugin) reserve(ctx context.Context, s Secret, req sign.Request, mode countMode) (giveBack func(), reason string, err error) {
	ctx, cancel := context.WithTimeout(ctx, countWait)
	defer cancel()
	key := countPrefix + s.Name + "/"
	defer p.lockName(key)()
	at := p.now().UTC()
	day := key + at.Format(time.DateOnly)
	used, times := map[string]string{}, []int64{}
	found, err := p.h.StorageGet(ctx, day, &used)
	if err != nil {
		return nil, "", countError(err)
	}
	if _, err := p.h.StorageGet(ctx, key+countMinute, &times); err != nil {
		return nil, "", countError(err)
	}
	times = slices.DeleteFunc(times, func(ms int64) bool { return ms <= at.Add(-time.Minute).UnixMilli() })
	next := map[string]string{}
	for asset, text := range used {
		next[asset] = text
	}
	for _, n := range needs(req) {
		sum, err := spent(used, n.asset)
		if err != nil {
			return nil, "", countError(err)
		}
		sum.Add(sum, n.amount)
		if most, ok := s.Rules.dayLimit(n.asset); mode != countAsked && (!ok || sum.Cmp(most) > 0) {
			return nil, "over the limit of " + sign.Amount(n.asset, most) + " for one day (UTC)", nil
		}
		next[n.asset] = sum.String()
	}
	most := s.Rules.perMinute()
	if most > 0 && mode != countAsked && len(times) >= most {
		return nil, fmt.Sprintf("more than %d signatures in a minute", most), nil
	}
	if mode == countLook {
		return func() {}, "", nil
	}
	stamp := int64(0)
	if most > 0 {
		stamp = at.UnixMilli()
		if err := p.h.StorageSet(ctx, key+countMinute, append(times, stamp)); err != nil {
			return nil, "", countError(err)
		}
	}
	if err := p.h.StorageSet(ctx, day, next); err != nil {
		return nil, "", countError(err)
	}
	if !found {
		p.dropOldDays(ctx, key, day)
	}
	return func() { p.giveBack(context.WithoutCancel(ctx), key, day, stamp, req) }, "", nil
}

func (p *plugin) giveBack(ctx context.Context, key, day string, stamp int64, req sign.Request) {
	ctx, cancel := context.WithTimeout(ctx, countWait)
	defer cancel()
	defer p.lockName(key)()
	times := []int64{}
	if _, err := p.h.StorageGet(ctx, key+countMinute, &times); err != nil {
		logError("give back a counted signature", err)
	} else if i := slices.Index(times, stamp); i >= 0 {
		logError("give back a counted signature", p.h.StorageSet(ctx, key+countMinute, slices.Delete(times, i, i+1)))
	}
	used := map[string]string{}
	if _, err := p.h.StorageGet(ctx, day, &used); err != nil {
		logError("give back a counted signature", err)
		return
	}
	for _, n := range needs(req) {
		sum, err := spent(used, n.asset)
		if err != nil || sum.Cmp(n.amount) < 0 {
			logError("give back a counted signature", errCount)
			return
		}
		used[n.asset] = sum.Sub(sum, n.amount).String()
	}
	logError("give back a counted signature", p.h.StorageSet(ctx, day, used))
}

func (p *plugin) dropOldDays(ctx context.Context, key, today string) {
	keys, err := p.h.StorageList(ctx, key)
	logError("list the old day counts", err)
	for _, k := range keys {
		if k != today && k != key+countMinute {
			logError("drop an old day count", p.h.StorageDelete(ctx, k))
		}
	}
}

func (p *plugin) signedToday(ctx context.Context, name string) (map[string]string, error) {
	used := map[string]string{}
	_, err := p.h.StorageGet(ctx, countPrefix+name+"/"+p.now().UTC().Format(time.DateOnly), &used)
	return used, err
}

func (r *Rules) dayLimit(asset string) (*big.Int, bool) {
	if r == nil {
		return new(big.Int), false
	}
	most, ok := limitOf(r.MaxPerDay, asset)
	if !ok {
		return new(big.Int), false
	}
	return most, true
}

func (r *Rules) perMinute() int {
	if r == nil {
		return 0
	}
	return r.PerMinute
}

func countError(err error) error {
	logError("count a signature", err)
	return errCount
}

func spent(used map[string]string, asset string) (*big.Int, error) {
	text, ok := used[asset]
	if !ok {
		return new(big.Int), nil
	}
	n, ok := new(big.Int).SetString(text, 10)
	if !ok || n.Sign() < 0 {
		return nil, fmt.Errorf("the count of %s is damaged", asset)
	}
	return n, nil
}

func needs(req sign.Request) []need {
	var out []need
	add := func(asset string, amount *big.Int, fee bool) {
		i := slices.IndexFunc(out, func(n need) bool { return n.asset == asset })
		if i < 0 {
			out = append(out, need{asset: asset, amount: new(big.Int).Set(amount), fee: fee})
			return
		}
		out[i].amount.Add(out[i].amount, amount)
	}
	for _, m := range req.Moves {
		add(m.Asset, m.Value, false)
	}
	if req.Fee != nil {
		add(req.FeeAsset, req.Fee, true)
	}
	return out
}

func recipients(req sign.Request) []string {
	var out []string
	for _, m := range req.Moves {
		if m.To != "" {
			out = append(out, m.To)
		}
	}
	if len(req.Moves) == 0 && req.To != "" {
		out = append(out, req.To)
	}
	if req.Vault != "" {
		out = append(out, req.Vault)
	}
	return out
}

func limitOf(limits map[string]string, asset string) (*big.Int, bool) {
	text, ok := limits[asset]
	if !ok {
		return nil, false
	}
	most, err := sign.ParseAmount(asset, text)
	return most, err == nil
}

func allows(list []string, value string) bool {
	return slices.Contains(list, anyValue) || value != "" && slices.Contains(list, value)
}

func isSpot(id string) bool {
	_, number, _ := strings.Cut(id, ":")
	n, err := strconv.Atoi(number)
	return err != nil || n >= firstSpot
}
