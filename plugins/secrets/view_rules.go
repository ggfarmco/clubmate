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
	actRules       = "rules"
	actRulesFormat = "rulesFormat"
	actAddAsset    = "addAsset"
	actDropAsset   = "dropAsset"
	actSaveRules   = "saveRules"
	actCloseRules  = "closeRules"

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
	id     string
	key    string
	alg    string
	ticked map[string]bool
	text   map[string]string
	known  map[string]coin
	limits []limitRow
	rows   int
	errs   map[string]string
	saving bool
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

func newRulesForm(id string, s Secret) *rulesForm {
	r := s.Rules
	if r == nil {
		r = &Rules{}
	}
	f := &rulesForm{id: id, key: s.Name, alg: s.Algorithm, ticked: map[string]bool{sign.Digest: r.Digest}, known: maps.Clone(r.Known), errs: map[string]string{}}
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
		f.addLimit(limitRow{asset: asset, one: r.MaxPerSign[asset], day: r.MaxPerDay[asset]})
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

func (f *rulesForm) addLimit(row limitRow) {
	f.rows++
	row.id = f.rows
	f.limits = append(f.limits, row)
}

func (f *rulesForm) clone() *rulesForm {
	c := *f
	c.ticked, c.text, c.known, c.errs, c.limits = maps.Clone(f.ticked), maps.Clone(f.text), maps.Clone(f.known), maps.Clone(f.errs), slices.Clone(f.limits)
	return &c
}

func (f *rulesForm) take(raw json.RawMessage) error {
	var values map[string]any
	if json.Unmarshal(raw, &values) != nil {
		return errBadEvent
	}
	for _, format := range formatOrder {
		if on, ok := values[formatPrefix+format].(bool); ok {
			f.ticked[format] = on
		}
	}
	for _, field := range append(slices.Collect(maps.Keys(ruleLabels)), fieldMinute) {
		if _, ok := values[field].(string); ok {
			f.text[field] = textIn(values, field)
		}
	}
	for i, row := range f.limits {
		if _, ok := values[row.field("asset")].(string); ok {
			f.limits[i] = limitRow{id: row.id, asset: textIn(values, row.field("asset")), one: textIn(values, row.field("one")), day: textIn(values, row.field("day"))}
		}
	}
	return nil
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
			errs[row.field("asset")] = "Write ETH, USDC or another coin that Clubmate knows, or the full address of a token."
			continue
		case seen[asset]:
			errs[row.field("asset")] = asset + " has a limit already."
			continue
		}
		seen[asset] = true
		for name, limit := range map[string]struct {
			text string
			to   map[string]string
		}{"one": {row.one, r.MaxPerSign}, "day": {row.day, r.MaxPerDay}} {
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

func (p *plugin) saveRules(ctx context.Context, name string, r Rules) error {
	defer p.lockName(name)()
	s, ok, err := p.secret(ctx, name)
	switch {
	case err != nil:
		return err
	case !ok || s.Kind != kindSigner:
		return errBadEvent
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

func (p *plugin) openRules(ctx context.Context, ev pluginsdk.UIEvent) error {
	name := textOf(ev.Value)
	p.view.mu.Lock()
	if name == "" && p.view.sheet != nil && p.view.sheet.edit != nil {
		name = p.view.sheet.edit.Name
	}
	p.view.mu.Unlock()
	if id, ok := strings.CutPrefix(ev.NodeID, actRules+"/"); ok && name == "" {
		u, err := p.useByID(refusedPrefix, pluginsdk.UIEvent{NodeID: actRules + "/" + id})
		if err != nil {
			return err
		}
		name = u.Secret
	}
	s, ok, err := p.secret(ctx, name)
	if err != nil || !ok || s.Kind != kindSigner || len(rulesFormats(s.Algorithm)) == 0 {
		return errors.Join(err, errBadEvent)
	}
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	p.view.sheets++
	p.view.sheet, p.view.rules = nil, newRulesForm("rules/"+strconv.Itoa(p.view.sheets), s)
	return nil
}

func (p *plugin) onRules(change func(f *rulesForm, ev pluginsdk.UIEvent) error) uiAction {
	return func(_ context.Context, ev pluginsdk.UIEvent) error {
		p.view.mu.Lock()
		defer p.view.mu.Unlock()
		if p.view.rules == nil || p.view.rules.saving || !strings.HasPrefix(ev.NodeID, p.view.rules.id) && ev.Action != actRulesFormat {
			return errBadEvent
		}
		return change(p.view.rules, ev)
	}
}

func (f *rulesForm) tick(ev pluginsdk.UIEvent) error {
	var on bool
	format, ok := strings.CutPrefix(ev.NodeID, formatPrefix)
	if !ok || json.Unmarshal(ev.Value, &on) != nil {
		return errBadEvent
	}
	f.ticked[format] = on
	return nil
}

func (f *rulesForm) add(ev pluginsdk.UIEvent) error {
	if err := f.take(ev.Value); err != nil {
		return err
	}
	f.addLimit(limitRow{})
	return nil
}

func (f *rulesForm) drop(ev pluginsdk.UIEvent) error {
	if err := f.take(ev.Value); err != nil {
		return err
	}
	f.limits = slices.DeleteFunc(f.limits, func(r limitRow) bool { return ev.NodeID == f.id+"/"+r.field("drop") })
	return nil
}

func (p *plugin) closeRules(context.Context, pluginsdk.UIEvent) error {
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	p.view.rules = nil
	return nil
}

func (p *plugin) saveRulesPage(ctx context.Context, ev pluginsdk.UIEvent) error {
	p.view.mu.Lock()
	f := p.view.rules
	if f == nil || f.saving || ev.NodeID != f.id {
		p.view.mu.Unlock()
		return errBadEvent
	}
	if err := f.take(ev.Value); err != nil {
		p.view.mu.Unlock()
		return err
	}
	r, typed, errs := f.rules()
	name, known := f.key, maps.Clone(f.known)
	f.errs, f.saving = errs, len(errs) == 0
	p.view.mu.Unlock()
	if len(errs) > 0 {
		return nil
	}
	p.render(ctx)
	ids, found, err := p.findCoins(ctx, typed, known)
	if err == nil {
		r.Coins, r.Known = ids, found
		if err = p.saveRules(ctx, name, r); err != nil {
			logError("save the rules of "+name, err)
			errs[fieldForm] = "The rules were not saved. Try again."
		}
	} else {
		errs[fieldCoins] = sentence(err)
	}
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	if p.view.rules != f {
		return nil
	}
	f.saving = false
	if err != nil {
		f.errs = errs
		return nil
	}
	p.view.rules, p.view.note = nil, "The rules of "+name+" are saved."
	return nil
}

func (pg page) rulesNode() sdui.Node {
	f := pg.rules
	back := sdui.WithVariant(sdui.WithAction(sdui.Button(f.id+"/back", "Back", ""), actCloseRules), sdui.VariantGhost)
	crumb := sdui.Crumb(sdui.CrumbProps{Parts: []string{"Secrets", f.key}, Leaf: "Rules"}, back)
	head := "No rules yet: you get a card for each signature."
	if pg.ruled {
		head = "Inside these rules a signature goes out at once. Outside them you get a card for each one."
	}
	rows := []sdui.Node{sdui.Text(head), sdui.StrongText("What it may sign")}
	formats := rulesFormats(f.alg)
	for _, format := range formats {
		rows = append(rows, sdui.WithAction(sdui.Checkbox(formatPrefix+format, formatBoxes[format], f.ticked[format]), actRulesFormat))
	}
	if slices.Contains(formats, sign.Digest) {
		blind := sdui.MutedText("Raw hash is blind signing: nobody can see what is signed. On: a card for each one. Off: refused with no card.")
		if f.ticked[sign.Digest] {
			blind = sdui.WithTone(sdui.Text("Raw hash is blind signing: nobody can see what is signed. On: a card for each one. Off: refused with no card."), "warning")
		}
		rows = append(rows, blind)
	}
	shown := map[string]bool{}
	for _, format := range formats {
		if !f.ticked[format] || formatRows[format] == nil {
			continue
		}
		var group []sdui.Node
		for _, field := range formatRows[format] {
			if !shown[field] {
				shown[field] = true
				group = append(group, f.listRows(field)...)
			}
		}
		if len(group) > 0 {
			rows = append(append(rows, sdui.StrongText(formatBoxes[format])), group...)
		}
	}
	rows = append(rows, pg.limitRows()...)
	if text := f.errs[fieldForm]; text != "" {
		rows = append(rows, sdui.WithTone(sdui.Text(text), "danger"))
	}
	cancel := sdui.WithVariant(sdui.WithAction(sdui.Button(f.id+"/cancel", "Cancel", ""), actCloseRules), sdui.VariantSecondary)
	save := sdui.WithShortcut(sdui.WithVariant(sdui.Button(f.id+"/save", "Save rules", ""), sdui.VariantPrimary), saveKey)
	if f.saving {
		save = sdui.WithLoading(save, "Saving…")
	}
	form := sdui.WithAction(sdui.Form(f.id, append(rows, sdui.WithGap(sdui.HStack(sdui.Spacer(), cancel, save), rowGap))...), actSaveRules)
	return sdui.WithGap(sdui.VStack(crumb, form), 12)
}

func (f *rulesForm) listRows(field string) []sdui.Node {
	control := sdui.TextField(field, f.text[field], ruleHints[field])
	if text := f.errs[field]; text != "" {
		control = sdui.WithError(control, text)
	}
	rows := []sdui.Node{propertyRow(ruleLabels[field], control)}
	captions := []string{listText}
	switch field {
	case fieldTo:
		captions = []string{"Full addresses of accounts and contracts, with commas between them. " + listText}
		if f.ticked[sign.HyperliquidAction] {
			captions = append(captions, "An order for a vault or a subaccount needs its address here.")
		}
	case fieldChains:
		captions = append(chainWords(f.text[field]), captions...)
	case fieldCoins:
		captions = append(f.coinWords(), captions...)
	case fieldActions:
		captions = append(captions, "An order counts price × size in USDC, a cancel counts nothing. A sell can fill above its price, so it can be worth more than its limit.")
	}
	for _, text := range captions {
		rows = append(rows, captionRow(text))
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

func (pg page) limitRows() []sdui.Node {
	f := pg.rules
	rows := []sdui.Node{sdui.StrongText("Limits")}
	for _, r := range f.limits {
		field := func(name, value, hint string) sdui.Node {
			n := sdui.TextField(r.field(name), value, hint)
			if text := f.errs[n.ID]; text != "" {
				n = sdui.WithError(n, text)
			}
			return n
		}
		drop := sdui.WithForm(sdui.WithVariant(sdui.WithAction(sdui.Button(f.id+"/"+r.field("drop"), "×", ""), actDropAsset), sdui.VariantGhost))
		rows = append(rows,
			propertyRow("Asset", field("asset", r.asset, "USDC"), sdui.MutedText("signed today: "+pg.signed(r.asset)), drop),
			propertyRow("One signature", field("one", r.one, "asks")),
			propertyRow("One day (UTC)", field("day", r.day, "asks")))
	}
	add := sdui.WithForm(sdui.WithVariant(sdui.WithAction(sdui.Button(f.id+"/add", "Add an asset", ""), actAddAsset), sdui.VariantSecondary))
	rows = append(rows, sdui.HStack(add, sdui.Spacer()),
		sdui.MutedText("An asset that is not here always asks. An unlimited approval always asks."),
		sdui.MutedText("The network fee counts too, so a token transfer also needs a limit for the coin of its chain."))
	minute := sdui.TextField(fieldMinute, f.text[fieldMinute], "no limit")
	if text := f.errs[fieldMinute]; text != "" {
		minute = sdui.WithError(minute, text)
	}
	return append(rows, propertyRow("Per minute", minute, sdui.Text("signatures")))
}

func (pg page) signed(text string) string {
	asset, ok := sign.Asset(text)
	n, isNumber := new(big.Int).SetString(cmp.Or(pg.today[asset], "0"), 10)
	switch {
	case !ok || !isNumber:
		return "0"
	case n.BitLen() >= 96:
		return "unlimited"
	}
	amount, _, _ := strings.Cut(sign.Amount(asset, n), " ")
	return amount
}
