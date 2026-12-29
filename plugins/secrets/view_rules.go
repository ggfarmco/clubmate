package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/secrets/sign"
)

const (
	actRules     = "rules"
	actSaveRules = "saveRules"

	stateRows  = "assets"
	stateGone  = "gone"
	spareRows  = 8
	fieldAsset = "asset"
	fieldOne   = "one"
	fieldDay   = "day"

	fieldActions = "actions"
	fieldCoins   = "coins"
	fieldTo      = "to"
	fieldChains  = "chains"
	fieldSelect  = "selectors"
	fieldDomains = "domains"
	fieldPrimary = "primary"
	fieldMinute  = "perMinute"
	formatPrefix = "format/"

	listText = "* means any. Empty means it asks."
)

var (
	formatBoxes = map[string]string{
		sign.HyperliquidAction: "Hyperliquid action", sign.EVMTx: "EVM transaction", sign.EIP712: "EVM typed data (EIP-712)",
		sign.SolanaTx: "Solana transaction", sign.PSBT: "Bitcoin transaction (PSBT)", sign.Digest: "Raw hash",
	}
	formatOrder = []string{sign.HyperliquidAction, sign.EVMTx, sign.EIP712, sign.SolanaTx, sign.PSBT, sign.Digest}
	formatRows  = map[string][]string{
		sign.HyperliquidAction: {fieldActions, fieldCoins, fieldTo},
		sign.EVMTx:             {fieldChains, fieldTo, fieldSelect},
		sign.EIP712:            {fieldChains, fieldDomains, fieldPrimary, fieldTo},
		sign.SolanaTx:          {fieldTo},
		sign.PSBT:              {fieldTo},
	}
	ruleLabels = map[string]string{fieldActions: "Actions", fieldCoins: "Coins", fieldTo: "Recipients", fieldChains: "Chains", fieldSelect: "Methods", fieldDomains: "Domains", fieldPrimary: "Primary types"}
	ruleHints  = map[string]string{fieldActions: "order, cancel", fieldCoins: "BTC, ETH, HYPE/USDC", fieldTo: "asks", fieldChains: "8453", fieldSelect: "transfer, approve", fieldDomains: "USD Coin", fieldPrimary: "Permit"}

	tradeActions = []string{"order", "modify", "batchModify", "cancel", "cancelByCloid", "scheduleCancel"}
)

type limitRow struct {
	id    int
	asset string
	one   string
	day   string
}

type rulesForm struct {
	key    string
	alg    string
	seen   string
	ruled  bool
	ticked map[string]bool
	text   map[string]string
	known  map[string]coin
	limits []limitRow
}

func rulesFormats(alg string) []string {
	return slices.DeleteFunc(slices.Clone(formatOrder), func(f string) bool { return !slices.Contains(sign.FormatsFor(alg), f) })
}

func (r *Rules) words() string {
	if r.empty() {
		return noRules
	}
	text := "Signs " + count(len(r.Formats), "format")
	assets := map[string]bool{}
	for asset := range r.MaxPerSign {
		assets[asset] = true
	}
	if len(assets) > 0 {
		text += " · " + count(len(assets), "limit")
	}
	return text
}

func (r *Rules) short() string {
	if r.empty() {
		return "no rules"
	}
	return "signs " + count(len(r.Formats), "format")
}

func (r *Rules) policy() string {
	if r.empty() {
		return "every signature asks"
	}
	return "rules"
}

func count(n int, word string) string {
	if n != 1 {
		word += "s"
	}
	return strconv.Itoa(n) + " " + word
}

func newRulesForm(s Secret) *rulesForm {
	r := s.Rules
	if r == nil {
		r = &Rules{}
	}
	f := &rulesForm{key: s.Name, alg: s.Algorithm, seen: s.seen(), ruled: !s.Rules.empty(), ticked: map[string]bool{sign.Digest: r.Digest}, known: maps.Clone(r.Known)}
	for _, format := range r.Formats {
		f.ticked[format] = true
	}
	coins := make([]string, 0, len(r.Coins))
	for _, id := range r.Coins {
		coins = append(coins, typedCoin(id, r.Known[id]))
	}
	f.text = map[string]string{fieldActions: joined(r.Actions), fieldCoins: joined(coins), fieldTo: joined(r.To), fieldChains: joined(r.Chains), fieldSelect: joined(r.Selectors), fieldDomains: joined(r.Domains), fieldPrimary: joined(r.Primary)}
	if r.PerMinute > 0 {
		f.text[fieldMinute] = strconv.Itoa(r.PerMinute)
	}
	assets := maps.Clone(r.MaxPerDay)
	if assets == nil {
		assets = map[string]string{}
	}
	maps.Copy(assets, r.MaxPerSign)
	for _, asset := range slices.Sorted(maps.Keys(assets)) {
		f.limits = append(f.limits, limitRow{id: len(f.limits), asset: asset, one: r.MaxPerSign[asset], day: r.MaxPerDay[asset]})
	}
	return f
}

func joined(list []string) string { return strings.Join(list, ", ") }

func typedCoin(id string, c coin) string {
	network, number, _ := strings.Cut(id, ":")
	text := cmp.Or(c.Name, number)
	if network == testnet {
		text = testnet + ":" + text
	}
	return text
}

// take reads the whole form of the client: the ticks, the lists and each limit that was not taken away.
func (f *rulesForm) take(values map[string]any) {
	for _, format := range formatOrder {
		f.ticked[format] = values[formatPrefix+format] == true
	}
	for _, id := range append(slices.Collect(maps.Keys(ruleLabels)), fieldMinute) {
		f.text[id] = textIn(values, id)
	}
	f.limits = nil
	for id := range values {
		text, ok := strings.CutPrefix(id, fieldAsset+"/")
		row := limitRow{}
		var err error
		if row.id, err = strconv.Atoi(text); !ok || err != nil || values[row.field(stateGone)] == true {
			continue
		}
		row.asset, row.one, row.day = textIn(values, row.field(fieldAsset)), textIn(values, row.field(fieldOne)), textIn(values, row.field(fieldDay))
		f.limits = append(f.limits, row)
	}
	slices.SortFunc(f.limits, func(a, b limitRow) int { return a.id - b.id })
}

func (r limitRow) field(name string) string { return name + "/" + strconv.Itoa(r.id) }

func (f *rulesForm) rules() (r Rules, coins []string, errs map[string]string) {
	errs = map[string]string{}
	list := func(field string, clean func(string) (string, error)) []string {
		var out []string
		for _, text := range splitList(f.text[field]) {
			text = strings.TrimSpace(text)
			if text == "" {
				continue
			}
			if text != anyValue && clean != nil {
				good, err := clean(text)
				if err != nil {
					errs[field] = clipLine(strconv.Quote(text), maxNameShown) + ": " + err.Error() + "."
					continue
				}
				text = good
			}
			if !slices.Contains(out, text) {
				out = append(out, text)
			}
		}
		return out
	}
	for _, format := range rulesFormats(f.alg) {
		if format != sign.Digest && f.ticked[format] {
			r.Formats = append(r.Formats, format)
		}
	}
	r.Digest = f.ticked[sign.Digest] && slices.Contains(rulesFormats(f.alg), sign.Digest)
	r.Actions = list(fieldActions, checkAction)
	r.To = list(fieldTo, sign.Recipient)
	r.Chains = list(fieldChains, checkChain)
	r.Selectors = list(fieldSelect, sign.Method)
	r.Domains, r.Primary = list(fieldDomains, nil), list(fieldPrimary, nil)
	r.MaxPerSign, r.MaxPerDay = map[string]string{}, map[string]string{}
	f.checkLimits(&r, errs)
	if text := f.text[fieldMinute]; text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 || n > mostMinute {
			errs[fieldMinute] = fmt.Sprintf("Write a whole number from 1 to %d, or leave it empty.", mostMinute)
		}
		r.PerMinute = n
	}
	return r, list(fieldCoins, nil), errs
}

func (f *rulesForm) checkLimits(r *Rules, errs map[string]string) {
	seen := map[string]bool{}
	for _, row := range f.limits {
		if row.asset == "" && row.one == "" && row.day == "" {
			continue
		}
		asset, ok := sign.Asset(row.asset)
		switch {
		case !ok:
			errs[row.field(fieldAsset)] = "Write ETH, USDC or another coin that Clubmate knows, or the full address of a token."
			continue
		case seen[asset]:
			errs[row.field(fieldAsset)] = asset + " has a limit already."
			continue
		}
		seen[asset] = true
		for name, limit := range map[string]struct {
			text string
			to   map[string]string
		}{fieldOne: {row.one, r.MaxPerSign}, fieldDay: {row.day, r.MaxPerDay}} {
			if limit.text == "" {
				continue
			}
			if _, err := sign.ParseAmount(asset, limit.text); err != nil {
				errs[row.field(name)] = sentence(err)
				continue
			}
			limit.to[asset] = limit.text
		}
	}
}

func checkAction(text string) (string, error) {
	if !slices.Contains(tradeActions, text) {
		return "", errors.New("always asks. Only " + strings.Join(tradeActions, ", ") + " can be in the rules")
	}
	return text, nil
}

func checkChain(text string) (string, error) {
	n, err := strconv.ParseUint(text, 10, 64)
	if err != nil || n == 0 {
		return "", errors.New("write the number of the chain, for example 8453")
	}
	return strconv.FormatUint(n, 10), nil
}

func (p *plugin) saveRules(ctx context.Context, name, seen string, r Rules) error {
	defer p.lockName(name)()
	s, ok, err := p.secret(ctx, name)
	switch {
	case err != nil:
		return err
	case !ok || s.Kind != kindSigner:
		return pluginsdk.ErrGone
	case s.seen() != seen:
		return errStale
	}
	s.Rules, s.Updated = &r, p.now()
	if err := p.storeMeta(ctx, s); err != nil {
		return err
	}
	p.auditChange(ctx, name, s.Scope, decisionChanged, "rules: "+r.words())
	for _, u := range p.jobUses(refusedPrefix) {
		if u.Secret == name {
			logError("drop a refused job", p.dropUse(ctx, refusedPrefix, u.jobSecret))
		}
	}
	p.publishChanged(ctx)
	return nil
}

func (p *plugin) signer(ctx context.Context, name string) (Secret, error) {
	s, err := p.stored(ctx, name)
	if err == nil && (s.Kind != kindSigner || len(rulesFormats(s.Algorithm)) == 0) {
		err = pluginsdk.ErrGone
	}
	return s, err
}

func (p *plugin) rulesScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	s, err := p.signer(ctx, r.Params[paramName])
	if err != nil {
		return sdui.Screen{}, err
	}
	today, err := p.signedToday(ctx, s.Name)
	logError("read the day count", err)
	f := newRulesForm(s)
	state := map[string]sdui.StateDef{stateRows: {Type: "number", Default: len(f.limits)}}
	for i := range len(f.limits) + spareRows {
		state[stateGone+strconv.Itoa(i)] = sdui.StateDef{Type: "bool", Default: false}
	}
	return sdui.Screen{Tree: sdui.Scroll(f.node(today)), State: state, Meta: sdui.ScreenMeta{Title: "Rules"}}, nil
}

func (p *plugin) pressRules(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveWait)
	defer cancel()
	var values map[string]any
	if json.Unmarshal(ev.Value, &values) != nil || textIn(values, paramName) == "" || textIn(values, valueSeen) == "" {
		return sdui.Result{}, errNoObject
	}
	s, err := p.signer(ctx, textIn(values, paramName))
	if err != nil {
		return sdui.Result{}, err
	}
	f := newRulesForm(s)
	f.take(values)
	r, typed, errs := f.rules()
	if err := formError(errs, f.labels()); err != nil {
		return sdui.Result{}, err
	}
	if r.Coins, r.Known, err = p.findCoins(ctx, typed, f.known); err != nil {
		return sdui.Result{}, formError(map[string]string{fieldCoins: sentence(err)}, f.labels())
	}
	if err := p.saveRules(ctx, s.Name, textIn(values, valueSeen), r); err != nil {
		if pluginsdk.ReasonOf(err) != "" {
			return sdui.Result{}, err
		}
		logError("save the rules of "+s.Name, err)
		return sdui.Result{}, errors.New("the rules were not saved. Try again")
	}
	return popped(), nil
}

func (f *rulesForm) labels() [][2]string {
	var out [][2]string
	for _, id := range []string{fieldActions, fieldCoins, fieldTo, fieldChains, fieldSelect, fieldDomains, fieldPrimary} {
		out = append(out, [2]string{id, ruleLabels[id]})
	}
	for _, row := range f.limits {
		out = append(out, [2]string{row.field(fieldAsset), "Asset"}, [2]string{row.field(fieldOne), row.asset + ", one signature"}, [2]string{row.field(fieldDay), row.asset + ", one day"})
	}
	return append(out, [2]string{fieldMinute, "Per minute"})
}

func (f *rulesForm) node(today map[string]string) sdui.Node {
	back := sdui.WithOn(sdui.WithVariant(sdui.Button("back", "Back", ""), sdui.VariantGhost), sdui.OnTap, sdui.Action{Do: sdui.DoPop})
	crumb := sdui.Crumb(sdui.CrumbProps{Parts: []string{"Secrets", f.key}, Leaf: "Rules"}, back)
	head := "No rules yet: you get a card for each signature."
	if f.ruled {
		head = "Inside these rules a signature goes out at once. Outside them you get a card for each one."
	}
	rows := []sdui.Node{sdui.Text(head), sdui.StrongText("What it may sign")}
	formats := rulesFormats(f.alg)
	for _, format := range formats {
		rows = append(rows, sdui.Checkbox(formatPrefix+format, formatBoxes[format], f.ticked[format]))
	}
	if slices.Contains(formats, sign.Digest) {
		const blind = "Raw hash is blind signing: nobody can see what is signed. On: a card for each one. Off: refused with no card."
		rows = append(rows, bound(sdui.MutedText(blind), "tone", field(formatPrefix+sign.Digest)+" ? 'warning' : 'muted'"))
	}
	rows = append(rows, f.listRows(formats)...)
	value := map[string]any{paramName: f.key, valueSeen: f.seen}
	rows = append(rows, f.limitRows(today, value)...)
	cancel := sdui.WithOn(sdui.WithVariant(sdui.Button("cancel", "Cancel", ""), sdui.VariantSecondary), sdui.OnTap, sdui.Action{Do: sdui.DoPop})
	bar := sdui.WithGap(sdui.HStack(sdui.Spacer(), cancel, submitButton("Save rules")), rowGap)
	form := sdui.WithOn(sdui.Form("rules", append(rows, bar)...), sdui.OnSubmit, event(actSaveRules, value))
	return sdui.WithGap(sdui.VStack(crumb, form), 12)
}

// listRows are the lists of the ticked formats. A list of one format is under its name, one that more formats use comes once, after them.
func (f *rulesForm) listRows(formats []string) []sdui.Node {
	users := map[string][]string{}
	for _, format := range formats {
		for _, id := range formatRows[format] {
			users[id] = append(users[id], format)
		}
	}
	ticked := func(formats []string) string {
		var out []string
		for _, format := range formats {
			out = append(out, field(formatPrefix+format))
		}
		return strings.Join(out, " || ")
	}
	var own, shared []sdui.Node
	placed := map[string]bool{}
	for _, format := range formats {
		var mine []sdui.Node
		for _, id := range formatRows[format] {
			switch {
			case placed[id]:
			case len(users[id]) == 1:
				mine = append(mine, f.listRow(id, ticked(users[id]))...)
			default:
				shared = append(shared, f.listRow(id, ticked(users[id]))...)
			}
			placed[id] = true
		}
		if len(mine) > 0 {
			own = append(append(own, showIf(sdui.StrongText(formatBoxes[format]), ticked([]string{format}))), mine...)
		}
	}
	return append(own, shared...)
}

func (f *rulesForm) listRow(id, shown string) []sdui.Node {
	rows := []sdui.Node{showIf(propertyRow(ruleLabels[id], sdui.TextField(id, f.text[id], ruleHints[id])), shown)}
	caption := func(text string) { rows = append(rows, showIf(captionRow(text), shown)) }
	switch id {
	case fieldTo:
		caption("Full addresses of accounts and contracts, with commas between them. " + listText)
		if slices.Contains(rulesFormats(f.alg), sign.HyperliquidAction) {
			rows = append(rows, showIf(captionRow("An order for a vault or a subaccount needs its address here."), field(formatPrefix+sign.HyperliquidAction)))
		}
		return rows
	case fieldChains:
		for _, text := range chainWords(f.text[id]) {
			caption(text)
		}
	case fieldCoins:
		for _, text := range f.coinWords() {
			caption(text)
		}
	}
	caption(listText)
	if id == fieldActions {
		caption("An order counts price × size in USDC, a cancel counts nothing. A sell can fill above its price, so it can be worth more than its limit.")
	}
	return rows
}

func chainWords(text string) []string {
	var out []string
	for _, id := range splitList(text) {
		id = strings.TrimSpace(id)
		if name := sign.ChainName(id); id != "" && id != anyValue && !strings.HasPrefix(name, "Chain ") {
			out = append(out, id+" is "+name)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return []string{strings.Join(out, ", ") + "."}
}

func (f *rulesForm) coinWords() []string {
	var out []string
	for _, id := range slices.Sorted(maps.Keys(f.known)) {
		network, number, _ := strings.Cut(id, ":")
		text := f.known[id].Name + " · asset " + number
		if network == testnet {
			text += " on testnet"
		}
		out = append(out, text)
	}
	if len(out) == 0 {
		return []string{"Clubmate asks Hyperliquid for the number of each coin when you save."}
	}
	return []string{strings.Join(out, ", ") + ", as of the last save."}
}

// limitRows has some empty rows more than there are limits: "Add an asset" shows the next one on the client, and "×" takes one away there.
func (f *rulesForm) limitRows(today map[string]string, value map[string]any) []sdui.Node {
	rows := []sdui.Node{sdui.StrongText("Limits")}
	all := slices.Clone(f.limits)
	for len(all) < len(f.limits)+spareRows {
		all = append(all, limitRow{id: len(all)})
	}
	for _, r := range all {
		gone := stateGone + strconv.Itoa(r.id)
		value[r.field(stateGone)] = sdui.X(stateRows + " <= " + strconv.Itoa(r.id) + " || " + gone)
		shown := func(n sdui.Node) sdui.Node {
			return showIf(n, stateRows+" > "+strconv.Itoa(r.id)+" && !"+gone)
		}
		asset := []sdui.Node{sdui.TextField(r.field(fieldAsset), r.asset, "USDC")}
		if r.asset != "" {
			asset = append(asset, sdui.MutedText("signed today: "+signed(today, r.asset)))
		}
		drop := sdui.WithOn(sdui.WithVariant(sdui.Button(r.field("drop"), "×", ""), sdui.VariantGhost), sdui.OnTap, sdui.Action{Do: sdui.DoSet, State: gone, Value: true})
		rows = append(rows, shown(propertyRow("Asset", append(asset, drop)...)),
			shown(propertyRow("One signature", sdui.TextField(r.field(fieldOne), r.one, "asks"))),
			shown(propertyRow("One day (UTC)", sdui.TextField(r.field(fieldDay), r.day, "asks"))))
	}
	add := sdui.WithOn(sdui.WithVariant(sdui.Button("add", "Add an asset", ""), sdui.VariantSecondary), sdui.OnTap, sdui.Action{Do: sdui.DoSet, State: stateRows, Value: sdui.X(stateRows + " + 1")})
	return append(rows, showIf(sdui.HStack(add, sdui.Spacer()), stateRows+" < "+strconv.Itoa(len(all))),
		sdui.MutedText("An asset that is not here always asks. An unlimited approval always asks."),
		sdui.MutedText("The network fee counts too, so a token transfer also needs a limit for the coin of its chain."),
		propertyRow("Per minute", sdui.TextField(fieldMinute, f.text[fieldMinute], "no limit"), sdui.Text("signatures")))
}

func signed(today map[string]string, text string) string {
	asset, ok := sign.Asset(text)
	n, isNumber := new(big.Int).SetString(cmp.Or(today[asset], "0"), 10)
	switch {
	case !ok || !isNumber:
		return "0"
	case n.BitLen() >= 96:
		return "unlimited"
	}
	amount, _, _ := strings.Cut(sign.Amount(asset, n), " ")
	return amount
}
