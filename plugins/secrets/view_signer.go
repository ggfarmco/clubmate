package main

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/secrets/sign"
)

const (
	keyImport   = "import"
	fieldExport = "exportTo"
	addressEdge = 6
	noRules     = "None yet: every signature asks"
	onlyJWT     = "None: this key signs only JWT, and each one asks"
)

var (
	algorithmUses = map[string]string{sign.Secp256k1: "EVM, Hyperliquid, Bitcoin", sign.Ed25519: "Solana, Aptos, Sui, ssh", sign.P256: "JWT", sign.P384: "JWT", sign.RSA: "JWT"}
	fromOptions   = []sdui.Option{{Value: fromHex, Label: "Private key (hex)"}, {Value: fromPEM, Label: "PEM file"}, {Value: fromPhrase, Label: "Recovery phrase"}}
)

func (d draft) algorithm() string { return cmp.Or(d.alg, sign.Secp256k1) }

func algorithmsFor(from string) []string {
	return slices.DeleteFunc(sign.Algorithms(), func(alg string) bool {
		return from == fromPhrase && sign.DefaultPath(alg) == "" || from == fromHex && alg == sign.RSA
	})
}

// algorithmField is one field for each list of algorithms: the list depends on where the key comes from.
func algorithmField(from string) string {
	if from == fromHex || from == fromPhrase {
		return fieldAlg + "/" + from
	}
	return fieldAlg
}

func (f *form) checkKey(in setInput, errs map[string]string) {
	if in.Kind != kindSigner || !in.create || in.From == fromNew {
		return
	}
	field := map[string]string{fromHex: fieldKey, fromPEM: fieldFile, fromPhrase: fieldPhrase}[in.From]
	switch value := given(in.Value, ""); {
	case value == "" && in.From == fromHex:
		errs[field] = "Paste the key."
	case value == "" && in.From == fromPhrase:
		errs[field] = "Type the words of the phrase."
	case value == "" && f.draft.file == "":
		errs[field] = "Drop the file, or type its path."
	case value == "":
		errs[field] = "The file is empty."
	default:
		if _, err := in.key(); err != nil {
			if strings.HasPrefix(err.Error(), "path: ") {
				field = fieldKeyPath
			}
			errs[field] = sentence(err)
		}
	}
}

func (f *form) keyRows() []sdui.Node {
	kind := []string{kindSigner}
	if f.edit != nil {
		if !f.has(kindSigner) {
			return nil
		}
		return f.storedKeyRows()
	}
	importing := func(from string) string { return stateMode + " == '" + keyImport + "' && " + is(fieldFrom, from) }
	tabs := sdui.WithOn(bound(sdui.WithSegmented(sdui.Tabs("keyMode", []sdui.Item{{ID: fromNew, Label: "Make a new key"}, {ID: keyImport, Label: "Import"}}, fromNew)), "selected", stateMode), sdui.OnSelect, sdui.Action{Do: sdui.DoSet, State: stateMode, Value: sdui.X("item.id")})
	algorithm := func(from string) sdui.Node {
		var options []sdui.Option
		for _, alg := range algorithmsFor(from) {
			options = append(options, sdui.Option{Value: alg, Label: sign.Name(alg) + " · " + algorithmUses[alg]})
		}
		return propertyRow("Algorithm", sdui.Select(algorithmField(from), options, sign.Secp256k1))
	}
	rows := slices.Concat(
		f.rows(kind, "", propertyRow("Key", tabs)),
		f.rows(kind, stateMode+" == '"+keyImport+"'", propertyRow("From", sdui.Select(fieldFrom, fromOptions, fromHex))),
		f.rows(kind, importing(fromPhrase),
			propertyRow("Phrase", sdui.WithSecure(sdui.TextField(fieldPhrase, "", "12 to 24 words"))), captionRow("Clubmate stores only the key made from it, not the phrase."),
			propertyRow("Passphrase", sdui.WithSecure(sdui.TextField(fieldPass, "", "none"))), algorithm(fromPhrase)),
	)
	for _, alg := range algorithmsFor(fromPhrase) {
		path := sign.DefaultPath(alg)
		rows = append(rows, f.rows(kind, importing(fromPhrase)+" && "+is(algorithmField(fromPhrase), alg), propertyRow("Path", sdui.TextField(fieldKeyPath+"/"+alg, path, path)))...)
	}
	return slices.Concat(rows,
		f.rows(kind, importing(fromHex), propertyRow("Private key", sdui.WithSecure(sdui.TextField(fieldKey, "", "64 hex digits, 96 for P-384"))), captionRow("After you add it, Clubmate never shows it again."), algorithm(fromHex)),
		f.rows(kind, stateMode+" == '"+fromNew+"' || "+is(fieldFrom, fromPEM), algorithm(fromNew)),
		f.rows(kind, "", propertyRow("Rules", sdui.Text(noRules)), captionRow("Set them after you add the key.")))
}

func (f *form) storedKeyRows() []sdui.Node {
	k := f.edit
	rows := []sdui.Node{propertyRow("Algorithm", sdui.Text(sign.Name(k.Algorithm)+" · "+algorithmUses[k.Algorithm]))}
	if k.Address != "" {
		rows = append(rows, copyRow("Address", "address", k.Address))
	}
	rules := propertyRow("Rules", sdui.Text(onlyJWT))
	if len(rulesFormats(k.Algorithm)) > 0 {
		open := sdui.WithOn(sdui.WithVariant(sdui.Button("rules", "Rules…", ""), sdui.VariantSecondary), sdui.OnTap, sdui.Push(routeRules, map[string]any{paramName: k.Name}, nil))
		rules = propertyRow("Rules", sdui.Text(k.Rules.words()), open)
	}
	return append(rows, copyRow("Public key", "public", k.Public), rules,
		propertyRow("Key file", f.exportButton()),
		captionRow("Writes the key to a file on this Mac. Anyone who reads the file can sign."))
}

func copyRow(label, id, text string) sdui.Node {
	return propertyRow(label, sdui.WithTruncate(sdui.Text(text), "middle"), sdui.WithVariant(sdui.WithCopy(sdui.Button("copy/"+id, "Copy", ""), text), sdui.VariantGhost))
}

func (f *form) exportButton() sdui.Node {
	name := f.edit.Name
	path := "~/Downloads/" + name + ".key"
	write := sdui.WithVariant(sdui.WithConfirmMessage(sdui.Button("export/write", "Write the file", ""), "Write the private key of "+name+" to a file?", "Anyone who reads the file can sign."), sdui.VariantDanger)
	form := sdui.WithOn(sdui.Form("export/form", propertyRow("Path", sdui.TextField(fieldExport, path, path)), sdui.HStack(write)), sdui.OnSubmit, f.press(actKeyWrite))
	return sdui.WithPopover(sdui.WithVariant(sdui.Button("export", "Export key…", ""), sdui.VariantSecondary), form)
}

func (p *plugin) exportFromForm(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	in, err := pressed[struct {
		Name string `json:"name"`
		Path string `json:"exportTo"`
	}](ev)
	if err != nil || in.Name == "" {
		return sdui.Result{}, errNoObject
	}
	key, path, err := p.checkKeyExport(ctx, exportKeyArgs{Name: in.Name, Path: in.Path})
	if err != nil {
		return sdui.Result{}, err
	}
	_, err = p.exportKey(ctx, key, path)
	return sdui.Result{}, err
}

func shortAddress(address string) string {
	if len(address) <= 2*addressEdge {
		return address
	}
	return address[:addressEdge] + "…" + address[len(address)-4:]
}
