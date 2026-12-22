package main

import (
	"cmp"
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/secrets/sign"
)

const (
	keyImport   = "import"
	addressEdge = 6
	noRules     = "None yet: every signature asks"
	onlyJWT     = "None: this key signs only JWT, and each one asks"
)

var (
	algorithmUses = map[string]string{sign.Secp256k1: "EVM, Hyperliquid, Bitcoin", sign.Ed25519: "Solana, Aptos, Sui, ssh", sign.P256: "JWT", sign.P384: "JWT", sign.RSA: "JWT"}
	fromOptions   = []sdui.Option{{Value: fromHex, Label: "Private key (hex)"}, {Value: fromPEM, Label: "PEM file"}, {Value: fromPhrase, Label: "Recovery phrase"}}
)

func (d draft) algorithm() string { return cmp.Or(d.alg, sign.Secp256k1) }

func (d draft) algorithms() []string {
	return slices.DeleteFunc(sign.Algorithms(), func(alg string) bool {
		return d.from == fromPhrase && sign.DefaultPath(alg) == "" || d.from == fromHex && alg == sign.RSA
	})
}

func (s *sheet) pickMode(mode string) {
	s.draft.from, s.errs = "", nil
	if mode == keyImport {
		s.draft.from = fromHex
	}
	s.fitAlgorithm()
}

func (s *sheet) pickFrom(from string) {
	if slices.ContainsFunc(fromOptions, func(o sdui.Option) bool { return o.Value == from }) {
		s.draft.from, s.errs = from, nil
		s.fitAlgorithm()
	}
}

func (s *sheet) fitAlgorithm() {
	if !slices.Contains(s.draft.algorithms(), s.draft.algorithm()) {
		s.draft.alg, s.draft.path = "", ""
	}
}

func (s *sheet) pickAlgorithm(alg string) {
	if slices.Contains(s.draft.algorithms(), alg) {
		if s.draft.path == sign.DefaultPath(s.draft.algorithm()) {
			s.draft.path = ""
		}
		s.draft.alg = alg
	}
}

func (s *sheet) checkKey(in setInput, errs map[string]string) {
	if in.Kind != kindSigner || !in.create || in.From == fromNew {
		return
	}
	field := map[string]string{fromHex: fieldValue, fromPEM: fieldFile, fromPhrase: fieldPhrase}[in.From]
	switch value := given(in.Value, ""); {
	case value == "" && in.From == fromHex:
		errs[field] = "Paste the key."
	case value == "" && in.From == fromPhrase:
		errs[field] = "Type the words of the phrase."
	case value == "" && s.draft.file == "":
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

func (s *sheet) newKeyRows() []sdui.Node {
	d := s.draft
	mode := fromNew
	if d.from != "" {
		mode = keyImport
	}
	tabs := sdui.WithSegmented(sdui.WithAction(sdui.Tabs(s.id+"/key", []sdui.Item{{ID: fromNew, Label: "Make a new key"}, {ID: keyImport, Label: "Import"}}, mode), actKeyMode))
	rows := []sdui.Node{propertyRow("Key", tabs)}
	if mode == keyImport {
		rows = append(rows, propertyRow("From", sdui.WithAction(sdui.Select(fieldFrom, fromOptions, d.from), actKeyFrom)))
	}
	options := make([]sdui.Option, 0, len(algorithmUses))
	for _, alg := range d.algorithms() {
		options = append(options, sdui.Option{Value: alg, Label: sign.Name(alg) + " · " + algorithmUses[alg]})
	}
	algorithm := s.field("Algorithm", sdui.WithAction(sdui.Select(fieldAlg, options, d.algorithm()), actKeyAlg))
	switch d.from {
	case fromHex:
		digits := "64 hex digits"
		if d.algorithm() == sign.P384 {
			digits = "96 hex digits"
		}
		rows = append(rows, s.field("Private key", sdui.WithSecure(sdui.TextField(fieldValue, "", digits)), "After you add it, Clubmate never shows it again.")...)
	case fromPEM:
		rows = append(rows, s.field("PEM file", sdui.WithDrop(sdui.TextField(fieldFile, d.file, "Drop the file, or type its path")), "Clubmate copies the key to the Keychain. The file stays where it is.")...)
	case fromPhrase:
		rows = append(rows, s.field("Phrase", sdui.WithSecure(sdui.TextField(fieldPhrase, "", "12 to 24 words")), "Clubmate stores only the key made from it, not the phrase.")...)
		rows = append(rows, s.field("Passphrase", sdui.WithSecure(sdui.TextField(fieldPass, "", "none")))...)
		path := sign.DefaultPath(d.algorithm())
		rows = append(rows, algorithm...)
		algorithm = s.field("Path", sdui.TextField(fieldKeyPath, cmp.Or(d.path, path), path))
	}
	rows = append(rows, algorithm...)
	return append(rows, propertyRow("Rules", sdui.Text(noRules)), captionRow("Set them after you add the key."))
}

func (s *sheet) storedKeyRows() []sdui.Node {
	k := s.edit
	rows := []sdui.Node{propertyRow("Algorithm", sdui.Text(sign.Name(k.Algorithm)+" · "+algorithmUses[k.Algorithm]))}
	if k.Address != "" {
		rows = append(rows, copyRow(s.id, "Address", "address", k.Address))
	}
	rules := propertyRow("Rules", sdui.Text(onlyJWT))
	if len(rulesFormats(k.Algorithm)) > 0 {
		rules = propertyRow("Rules", sdui.Text(k.Rules.words()), sdui.WithVariant(sdui.WithAction(sdui.Button(s.id+"/rules", "Rules…", ""), actRules), sdui.VariantSecondary))
	}
	return append(rows, copyRow(s.id, "Public key", "public", k.Public), rules,
		propertyRow("Key file", s.exportButton()),
		captionRow("Writes the key to a file on this Mac. Anyone who reads the file can sign."))
}

func copyRow(form, label, id, text string) sdui.Node {
	return propertyRow(label, sdui.WithTruncate(sdui.Text(text), "middle"), sdui.WithVariant(sdui.WithCopy(sdui.Button(form+"/copy/"+id, "Copy", ""), text), sdui.VariantGhost))
}

func (s *sheet) exportButton() sdui.Node {
	id, name := s.id+"/export", s.edit.Name
	path := sdui.TextField(fieldKeyPath, cmp.Or(s.draft.exportTo, "~/Downloads/"+name+".key"), "~/Downloads/"+name+".key")
	if s.exportErr != "" {
		path = sdui.WithError(path, s.exportErr)
	}
	write := sdui.WithVariant(sdui.WithConfirmMessage(sdui.Button(id+"/write", "Write the file", ""), "Write the private key of "+name+" to a file?", "Anyone who reads the file can sign."), sdui.VariantDanger)
	form := sdui.WithAction(sdui.Form(id+"/form", propertyRow("Path", path), sdui.HStack(write)), actKeyWrite)
	button := sdui.WithVariant(sdui.WithAction(sdui.Button(id, "Export key…", ""), actKeyOpen), sdui.VariantSecondary)
	return sdui.WithPopover(sdui.WithOpen(button, s.export), form)
}

func (p *plugin) openKeyExport(context.Context, pluginsdk.UIEvent) error {
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	s := p.view.sheet
	if s == nil || s.edit == nil || s.edit.Kind != kindSigner {
		return errBadEvent
	}
	s.export, s.exportErr = !s.export, ""
	return nil
}

func (p *plugin) exportFromSheet(ctx context.Context, ev pluginsdk.UIEvent) error {
	var values map[string]any
	if json.Unmarshal(ev.Value, &values) != nil {
		return errBadEvent
	}
	p.view.mu.Lock()
	s := p.view.sheet
	open := s != nil && s.edit != nil && ev.NodeID == s.id+"/export/form"
	p.view.mu.Unlock()
	if !open {
		return errBadEvent
	}
	typed := textIn(values, fieldKeyPath)
	key, path, err := p.checkKeyExport(ctx, exportKeyArgs{Name: s.edit.Name, Path: typed})
	var reply exportKeyReply
	if err == nil {
		reply, err = p.exportKey(ctx, key, path)
	}
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	s.draft.exportTo, s.exportErr = typed, ""
	if err != nil {
		s.exportErr = sentence(err)
		return nil
	}
	s.export = false
	p.view.note = "The key of " + key.Name + " is in " + filepath.Base(reply.Path) + "."
	return nil
}

func shortAddress(address string) string {
	if len(address) <= 2*addressEdge {
		return address
	}
	return address[:addressEdge] + "…" + address[len(address)-4:]
}
