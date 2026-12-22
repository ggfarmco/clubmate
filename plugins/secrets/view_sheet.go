package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/secrets/sign"
)

const (
	fieldName     = "name"
	fieldValue    = "value"
	fieldFile     = "file"
	fieldEnv      = "env"
	fieldPrograms = "programs"
	fieldHosts    = "hosts"
	fieldMask     = "mask"
	fieldPolicy   = "policy"
	fieldHook     = "hookMayAllow"
	fieldWorks    = "works"
	fieldNote     = "note"
	fieldTarget   = "target"
	fieldBase     = "base"
	fieldSent     = "sent"
	fieldHeader   = "header"
	fieldQuery    = "query"
	fieldMethods  = "methods"
	fieldPaths    = "paths"
	fieldAlg      = "algorithm"
	fieldFrom     = "from"
	fieldKey      = "key"
	fieldPhrase   = "phrase"
	fieldPass     = "passphrase"
	fieldKeyPath  = "keyPath"
	fieldSpace    = "workspace/"
	fieldForm     = "form"

	worksAll    = "all"
	worksChosen = "chosen"

	sentBearer = "bearer"
	sentHeader = "header"
	sentQuery  = "query"
)

var (
	errExists = errors.New("this name exists. Open it to replace its value")

	kindOrder    = []string{kindHTTP, kindEnv, kindSSH, kindFile, kindSigner, kindReference}
	kindCaptions = map[string]string{
		kindHTTP:      "Clubmate adds it to each request. The agent never holds it.",
		kindEnv:       "One command gets it in its environment. Its output comes back masked.",
		kindSSH:       "One ssh, scp or git command can sign in with it.",
		kindFile:      "One command gets the path of a temporary copy. Clubmate hides the passwords and keys it can recognise in the file.",
		kindSigner:    "It signs inside Clubmate and never leaves it.",
		kindReference: "It stays where macOS keeps it. Clubmate records each use.",
	}
	sentOptions   = []sdui.Option{{Value: sentBearer, Label: "Authorization: Bearer"}, {Value: sentHeader, Label: "Another header…"}, {Value: sentQuery, Label: "Query parameter…"}}
	policyOptions = []sdui.Option{{Value: policySession, Label: "Once per session"}, {Value: policyEach, Label: "On every use"}, {Value: policyAuto, Label: "Never, only record it"}}
)

type draft struct {
	kind     string
	name     string
	env      string
	programs string
	hosts    string
	file     string
	mask     bool
	policy   string
	hook     bool
	works    string
	scope    []string
	note     string
	target   string
	base     string
	sent     string
	header   string
	query    string
	methods  string
	paths    string
	alg      string
	from     string
	path     string
	exportTo string
}

type sheet struct {
	id      string
	edit    *Secret
	draft   draft
	errs    map[string]string
	replace bool
	fromEnv string
	asked   string
	saving  bool
	names   []sdui.Option
	looked  bool

	export    bool
	exportErr string

	imp     *importForm
	profile *Profile
}

func (s *sheet) clone() *sheet {
	c := *s
	c.imp = s.imp.clone()
	c.errs, c.names, c.draft.scope = maps.Clone(s.errs), slices.Clone(s.names), slices.Clone(s.draft.scope)
	return &c
}

func (p *plugin) onSheet(change func(s *sheet, value string)) uiAction {
	return p.onView(func(v *viewState, value string) {
		if v.sheet != nil && !v.sheet.saving {
			change(v.sheet, value)
		}
	})
}

func (v *viewState) open(kind string, s sheet) {
	v.sheets++
	s.id = "secret/" + kind + "/" + strconv.Itoa(v.sheets)
	v.sheet = &s
}

func (p *plugin) openAdd(context.Context, pluginsdk.UIEvent) error {
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	p.view.open("add", sheet{draft: draft{kind: kindHTTP, sent: sentBearer, mask: true, policy: policySession, works: worksAll}})
	return nil
}

func (p *plugin) openEdit(ctx context.Context, ev pluginsdk.UIEvent) error {
	s, ok, err := p.secret(ctx, textOf(ev.Value))
	if err != nil || !ok {
		return cmp.Or(err, errBadEvent)
	}
	p.view.mu.Lock()
	p.view.edit(s)
	p.view.mu.Unlock()
	if s.Kind == kindReference {
		p.findNames()
	}
	return nil
}

func (v *viewState) edit(s Secret) {
	d := draft{kind: s.Kind, name: s.Name, env: s.Env, programs: strings.Join(s.Programs, ", "), hosts: strings.Join(s.Hosts, ", "), mask: !s.NoMask, policy: s.Policy, hook: s.HookMayAllow, works: worksAll, scope: slices.Clone(s.Scope), note: s.Note, target: s.Target}
	if s.HTTP != nil {
		d.readRule(*s.HTTP)
	}
	if len(s.Scope) > 0 {
		d.works = worksChosen
	}
	v.focus = s.Name
	v.open("edit", sheet{edit: &s, draft: d})
}

func (p *plugin) pickKind(_ context.Context, ev pluginsdk.UIEvent) error {
	kind := textOf(ev.Value)
	if !slices.Contains(kindOrder, kind) {
		return errBadEvent
	}
	p.view.mu.Lock()
	if s := p.view.sheet; s != nil && s.edit == nil && !s.saving {
		s.draft.kind, s.errs = kind, nil
	}
	p.view.mu.Unlock()
	if kind == kindReference {
		p.findNames()
	}
	return nil
}

func (p *plugin) findNames() {
	p.view.mu.Lock()
	s := p.view.sheet
	p.view.mu.Unlock()
	if s == nil {
		return
	}
	go func() {
		names, err := p.identities(p.bg)
		logError("list the signing identities", err)
		p.view.mu.Lock()
		if p.view.sheet == s {
			s.names, s.looked = names, true
		}
		p.view.mu.Unlock()
		p.redraw()
	}()
}

func (p *plugin) closeSheet(_ context.Context, ev pluginsdk.UIEvent) error {
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	if s := p.view.sheet; s != nil && strings.HasPrefix(ev.NodeID, s.id) {
		p.view.sheet = nil
	}
	if strings.HasPrefix(ev.NodeID, recordForm+p.view.audit.record) {
		p.view.audit.record = ""
	}
	return nil
}

func (p *plugin) saveSheet(ctx context.Context, ev pluginsdk.UIEvent) error {
	var values map[string]any
	if json.Unmarshal(ev.Value, &values) != nil {
		return errBadEvent
	}
	path := textIn(values, fieldFile)
	var file string
	var fileErr error
	if path != "" {
		file, fileErr = readValueFile(path)
	}
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	s := p.view.sheet
	if s == nil || s.id != ev.NodeID || s.saving || s.imp != nil || s.profile != nil {
		return errBadEvent
	}
	s.read(values)
	value := textIn(values, fieldValue)
	switch {
	case s.fromEnv != "":
		value = os.Getenv(s.fromEnv)
	case s.draft.fromFile():
		value = file
	case s.draft.kind == kindSigner && s.draft.from == fromPhrase:
		value = textIn(values, fieldPhrase)
	}
	in, errs := s.input(value)
	if in.From == fromPhrase {
		in.Passphrase, _ = values[fieldPass].(string)
	}
	s.checkKey(in, errs)
	if s.draft.fromFile() && fileErr != nil {
		errs[fieldFile] = sentence(fileErr)
	}
	if _, taken, _ := p.secret(ctx, in.Name); taken && s.edit == nil {
		errs[fieldName] = in.Name + " exists. Open it to replace its value."
	}
	if s.errs = errs; len(errs) > 0 {
		return nil
	}
	s.saving = true
	go p.finishSave(s, in)
	return nil
}

func (p *plugin) finishSave(s *sheet, in setInput) {
	ctx, cancel := context.WithTimeout(p.bg, saveWait)
	defer cancel()
	_, err := p.set(ctx, in)
	p.view.mu.Lock()
	open := p.view.sheet == s
	switch {
	case err == nil && open && in.Kind == kindSigner && in.create:
		added, _, _ := p.secret(ctx, in.Name)
		p.view.edit(added)
	case err == nil && open:
		p.view.sheet, p.view.focus = nil, in.Name
	case err != nil && open:
		s.saving, s.errs = false, map[string]string{fieldForm: sentence(err)}
	case err != nil:
		p.view.problem = in.Name + " was not saved. " + sentence(err)
	}
	p.view.mu.Unlock()
	p.render(p.bg)
}

func (p *plugin) deleteFromPage(ctx context.Context, ev pluginsdk.UIEvent) error {
	name := textOf(ev.Value)
	p.view.mu.Lock()
	if s := p.view.sheet; name == "" && s != nil && s.edit != nil && strings.HasPrefix(ev.NodeID, s.id) {
		name = s.edit.Name
	}
	p.view.mu.Unlock()
	if _, ok, err := p.secret(ctx, name); err != nil || !ok {
		return cmp.Or(err, errBadEvent)
	}
	p.view.mu.Lock()
	p.view.sheet = nil
	p.view.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(p.bg, saveWait)
		defer cancel()
		reply, err := p.remove(ctx, name)
		p.view.mu.Lock()
		if err != nil {
			p.view.problem = name + " was not deleted. " + sentence(err)
		}
		p.view.note = reply.Note
		p.view.mu.Unlock()
		p.render(p.bg)
	}()
	return nil
}

func (s *sheet) read(values map[string]any) {
	d := &s.draft
	for id, at := range map[string]*string{fieldName: &d.name, fieldEnv: &d.env, fieldPrograms: &d.programs, fieldHosts: &d.hosts, fieldFile: &d.file, fieldPolicy: &d.policy, fieldWorks: &d.works, fieldNote: &d.note, fieldTarget: &d.target, fieldBase: &d.base, fieldSent: &d.sent, fieldHeader: &d.header, fieldQuery: &d.query, fieldMethods: &d.methods, fieldPaths: &d.paths, fieldKeyPath: &d.path} {
		if _, ok := values[id].(string); ok {
			*at = textIn(values, id)
		}
	}
	if s.edit == nil {
		d.name = strings.ReplaceAll(strings.ToUpper(d.name), "-", "_")
	}
	if on, ok := values[fieldMask].(bool); ok {
		d.mask = on
	}
	if on, ok := values[fieldHook].(bool); ok {
		d.hook = on
	}
	for id, v := range values {
		space, ok := strings.CutPrefix(id, fieldSpace)
		if !ok {
			continue
		}
		d.scope = slices.DeleteFunc(d.scope, func(have string) bool { return have == space })
		if v == true {
			d.scope = append(d.scope, space)
		}
	}
}

func (s *sheet) input(value string) (setInput, map[string]string) {
	d := s.draft
	errs := map[string]string{}
	in := setInput{Name: d.name, Kind: d.kind, Note: &d.note, AllWorkspaces: d.works != worksChosen, create: s.edit == nil}
	if !namePattern.MatchString(d.name) {
		errs[fieldName] = "Use letters, digits and _, for example GH_TOKEN."
	}
	if !in.AllWorkspaces {
		in.Scope = &d.scope
		if len(d.scope) == 0 {
			errs[fieldWorks] = "Tick at least one workspace."
		}
	}
	if d.kind == kindReference {
		in.Target = &d.target
		if d.target == "" {
			errs[fieldTarget] = "Pick a name."
		}
		return in, errs
	}
	if d.kind == kindSigner {
		if s.edit == nil {
			in.Algorithm, in.From = d.algorithm(), cmp.Or(d.from, fromNew)
			if in.From != fromNew {
				in.Value = &value
			}
			if in.From == fromPhrase {
				in.Path = cmp.Or(d.path, sign.DefaultPath(in.Algorithm))
			}
		}
		return in, errs
	}
	if s.edit != nil {
		in.HookMayAllow = &d.hook
	}
	if d.fromFile() {
		s.fileInput(&in, value, errs)
		return in, errs
	}
	in.Policy = d.policy
	if d.kind == kindHTTP {
		in.Env = &d.env
		in.useRule(d.rule(errs))
		if d.env != "" {
			if err := checkEnvName(d.env); err != nil {
				errs[fieldEnv] = sentence(err)
			}
		}
	} else {
		env, programs, plain := cmp.Or(d.env, d.name), splitList(d.programs), !d.mask
		in.Env, in.Programs, in.NoMask = &env, &programs, &plain
		if err := checkEnvName(env); err != nil && errs[fieldName] == "" {
			errs[fieldEnv] = sentence(err)
		}
	}
	if s.edit != nil && !s.replace {
		return in, errs
	}
	in.Value = &value
	if err := checkValue(value); err != nil {
		errs[fieldValue] = sentence(err)
	}
	switch {
	case value == "" && s.edit != nil:
		errs[fieldValue] = "Paste the new value, or keep the old one."
	case value == "":
		errs[fieldValue] = "Paste the value."
	case strings.Contains(value, "-----BEGIN"):
		errs[fieldValue] = "This value has several lines. Use the kind File, or import it from a .env file."
	}
	return in, errs
}

func (d *draft) readRule(r HTTPRule) {
	d.base, d.sent, d.methods, d.paths = r.Base, sentHeader, strings.Join(r.Methods, ", "), strings.Join(r.Paths, ", ")
	switch {
	case r.Query != "":
		d.sent, d.query = sentQuery, r.Query
	case r.Header == authHeader && r.Template == bearerForm:
		d.sent = sentBearer
	default:
		d.header = r.Header + ": " + r.Template
	}
}

func (d draft) rule(errs map[string]string) HTTPRule {
	var r HTTPRule
	note := func(field string, err error) {
		if err != nil {
			errs[field] = sentence(err)
		}
	}
	var err error
	r.Base, err = cleanBase(d.base)
	note(fieldBase, err)
	switch d.sent {
	case sentHeader:
		name, template, _ := strings.Cut(d.header, ":")
		if r.Header, r.Template, _, err = cleanPlace(name, template, ""); d.header == "" || template == "" {
			err = errTemplate
		}
		note(fieldHeader, err)
	case sentQuery:
		if _, _, r.Query, err = cleanPlace("", "", d.query); d.query == "" {
			err = errQueryName
		}
		note(fieldQuery, err)
	}
	r.Methods, err = cleanMethods(splitList(d.methods))
	note(fieldMethods, err)
	r.Paths, err = cleanPaths(splitList(d.paths))
	note(fieldPaths, err)
	return r
}

func (d draft) fromFile() bool {
	return d.kind == kindSSH || d.kind == kindFile || d.kind == kindSigner && d.from == fromPEM
}

func (s *sheet) fileInput(in *setInput, value string, errs map[string]string) {
	d := s.draft
	in.Policy = d.policy
	if d.kind == kindSSH {
		hosts, err := cleanHosts(splitList(d.hosts))
		switch {
		case err != nil:
			errs[fieldHosts] = sentence(err)
		case len(hosts) == 0:
			errs[fieldHosts] = sentence(errNoHosts)
		}
		in.Hosts = &hosts
	} else {
		env := cmp.Or(d.env, d.name)
		if err := checkEnvName(env); err != nil && errs[fieldName] == "" {
			errs[fieldEnv] = sentence(err)
		}
		in.Env = &env
	}
	if s.edit != nil && !s.replace {
		return
	}
	in.Value, in.file = &value, d.file
	err := checkSize(value)
	if err == nil && d.kind == kindSSH {
		err = checkSSHKey(value)
	}
	switch {
	case d.file == "" && s.edit != nil:
		errs[fieldFile] = "Drop the new file, or keep the old one."
	case d.file == "":
		errs[fieldFile] = "Drop the file, or type its path."
	case value == "":
		errs[fieldFile] = "The file is empty."
	case err != nil:
		errs[fieldFile] = sentence(err)
	}
}

func splitList(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == '\n' })
}

func (pg page) sheetNode() sdui.Node {
	switch {
	case pg.sheet.imp != nil:
		return pg.importNode()
	case pg.sheet.profile != nil:
		return pg.profileNode()
	}
	s, d := pg.sheet, pg.sheet.draft
	rows := []sdui.Node{sheetTitle("Add a secret")}
	if s.asked != "" {
		rows = append(rows, sdui.MutedText(s.asked))
	}
	if s.edit != nil {
		rows = []sdui.Node{sheetTitle(s.edit.Name), propertyRow("Kind", sdui.Text(kindWords[d.kind])), propertyRow("Name", sdui.Text(d.name))}
	} else {
		kinds := make([]sdui.Option, 0, len(kindOrder))
		for _, k := range kindOrder {
			kinds = append(kinds, sdui.Option{Value: k, Label: kindWords[k]})
		}
		rows = append(rows, propertyRow("Kind", sdui.WithAction(sdui.Select(actKind, kinds, d.kind), actKind)), captionRow(kindCaptions[d.kind]))
		rows = append(rows, s.field("Name", sdui.TextField(fieldName, d.name, "GH_TOKEN"))...)
	}
	switch {
	case d.kind == kindReference:
		rows = append(rows, s.targetRows()...)
	case d.kind == kindSigner && s.edit != nil:
		rows = append(rows, s.storedKeyRows()...)
	case d.kind == kindSigner:
		rows = append(rows, s.newKeyRows()...)
	case d.fromFile():
		rows = append(rows, append(s.fileRows(), s.askRows()...)...)
	default:
		rows = append(rows, append(pg.valueRows(), s.askRows()...)...)
	}
	rows = append(rows, pg.worksRows()...)
	rows = append(rows, propertyRow("Note", sdui.TextField(fieldNote, d.note, "What it is for (optional)")))
	if s.edit != nil {
		rows = append(rows, pg.usedRow(*s.edit), propertyRow("", sdui.WithVariant(sdui.WithConfirmMessage(sdui.WithAction(sdui.Button(s.id+"/delete", "Delete secret…", ""), actDelete), "Delete "+s.edit.Name+"?", s.edit.deleteWords()), sdui.VariantDanger)))
	}
	if text := s.errs[fieldForm]; text != "" {
		rows = append(rows, sdui.WithTone(sdui.Text(text), "danger"))
	}
	form := sdui.WithAction(sdui.Form(s.id, append(rows, s.actions())...), actSave)
	form.Props["sheet"] = true
	return form
}

func (s *sheet) actions() sdui.Node {
	buttons := []sdui.Node{sdui.WithVariant(sdui.WithAction(sdui.Button(s.id+"/cancel", "Cancel", ""), actCancel), sdui.VariantSecondary)}
	if s.draft.kind == kindReference && s.looked && len(s.names) == 0 && s.edit == nil {
		return sdui.HStack(buttons...)
	}
	label := "Add"
	if s.edit != nil {
		label = "Save"
	}
	save := sdui.WithShortcut(sdui.WithVariant(sdui.Button(s.id+"/save", label, ""), sdui.VariantPrimary), saveKey)
	if s.saving {
		save = sdui.WithLoading(save, "Saving…")
	}
	return sdui.HStack(append(buttons, save)...)
}

func (s *sheet) field(label string, control sdui.Node, captions ...string) []sdui.Node {
	if text := s.errs[control.ID]; text != "" {
		control = sdui.WithError(control, text)
	}
	rows := []sdui.Node{propertyRow(label, control)}
	for _, c := range captions {
		rows = append(rows, captionRow(c))
	}
	return rows
}

func (s *sheet) targetRows() []sdui.Node {
	names := s.names
	if t := s.draft.target; t != "" && !slices.ContainsFunc(names, func(o sdui.Option) bool { return o.Value == t }) {
		names = append([]sdui.Option{{Value: t, Label: t}}, names...)
	}
	switch {
	case len(names) > 0:
		return s.field("Stands for", sdui.Select(fieldTarget, names, cmp.Or(s.draft.target, names[0].Value)))
	case s.looked:
		return []sdui.Node{propertyRow("Stands for", sdui.MutedText("No signing identity on this Mac."))}
	}
	return []sdui.Node{propertyRow("Stands for", sdui.MutedText("Looking on this Mac…"))}
}

func (pg page) valueRows() []sdui.Node {
	s, d := pg.sheet, pg.sheet.draft
	var rows []sdui.Node
	switch {
	case s.fromEnv != "":
		rows = []sdui.Node{propertyRow("Value", sdui.Text("from the environment"))}
		if text := s.errs[fieldValue]; text != "" {
			rows = append(rows, propertyRow("", sdui.WithTone(sdui.Text(text), "danger")))
		}
	case s.edit == nil:
		rows = s.field("Value", sdui.WithSecure(sdui.TextField(fieldValue, "", "Paste the value")), "After you add it, Clubmate never shows it again.")
	case s.replace:
		rows = s.field("Value", sdui.WithSecure(sdui.TextField(fieldValue, "", "New value")))
		rows[0].Children = append(rows[0].Children, s.keepButton())
	default:
		rows = []sdui.Node{s.storedRow("Value")}
	}
	if s.edit != nil && s.edit.short() {
		rows = append(rows, propertyRow("", sdui.WithTone(sdui.Text("The value has under 8 characters, so transcripts do not mask it."), "warning")))
	}
	if d.kind == kindHTTP {
		return append(rows, s.requestRows()...)
	}
	rows = append(rows, s.envRow()...)
	rows = append(rows, s.field("Programs", sdui.TextField(fieldPrograms, d.programs, "any · or psql, npm"), "Shells and inline code (sh, python -c) are refused unless you name them.")...)
	return append(rows, propertyRow("Mask", sdui.Toggle(fieldMask, d.mask)))
}

func (s *sheet) requestRows() []sdui.Node {
	d := s.draft
	rows := s.field("Base URL", sdui.TextField(fieldBase, d.base, "https://api.github.com"))
	rows = append(rows, propertyRow("Sent as", sdui.WithAction(sdui.Select(fieldSent, sentOptions, cmp.Or(d.sent, sentBearer)), actSent)))
	switch d.sent {
	case sentHeader:
		rows = append(rows, s.field("Header", sdui.TextField(fieldHeader, d.header, "X-Api-Key: "+valueMark))...)
	case sentQuery:
		rows = append(rows, s.field("Parameter", sdui.TextField(fieldQuery, d.query, "key"))...)
	}
	rows = append(rows, s.field("Methods", sdui.TextField(fieldMethods, d.methods, "all · or GET, POST"))...)
	rows = append(rows, s.field("Paths", sdui.TextField(fieldPaths, d.paths, "all · or /repos/example"))...)
	return append(rows, s.field("Env name", sdui.TextField(fieldEnv, d.env, "none · for tools that read it from the env"))...)
}

func (s *sheet) fileRows() []sdui.Node {
	d := s.draft
	label, what := "File", "content"
	if d.kind == kindSSH {
		label, what = "Key file", "key"
	}
	field := func(placeholder string) []sdui.Node {
		return s.field(label, sdui.WithDrop(sdui.TextField(fieldFile, d.file, placeholder)), "Clubmate copies the "+what+" to the Keychain. The file stays where it is.")
	}
	var rows []sdui.Node
	switch {
	case s.edit == nil:
		rows = field("Drop the file, or type its path")
	case s.replace:
		rows = field("Drop the new file, or type its path")
		rows[0].Children = append(rows[0].Children, s.keepButton())
	default:
		rows = []sdui.Node{s.storedRow(label)}
	}
	if d.kind == kindSSH {
		return append(rows, s.field("Hosts", sdui.TextField(fieldHosts, d.hosts, "github.com, 10.0.0.5"))...)
	}
	return append(rows, s.envRow()...)
}

func (s *sheet) storedRow(label string) sdui.Node {
	return propertyRow(label, sdui.Text("set · "+s.edit.valueDate()), sdui.WithVariant(sdui.WithAction(sdui.Button(s.id+"/replace", "Replace…", ""), actReplace), sdui.VariantSecondary))
}

func (s *sheet) keepButton() sdui.Node {
	return sdui.WithVariant(sdui.WithAction(sdui.Button(s.id+"/keep", "Keep the old one", ""), actKeep), sdui.VariantGhost)
}

func (s *sheet) envRow() []sdui.Node {
	env := s.draft.env
	if s.edit == nil && s.fromEnv == "" && env == s.draft.name {
		env = ""
	}
	return s.field("Env name", sdui.TextField(fieldEnv, env, "same as Name"))
}

func (s *sheet) askRows() []sdui.Node {
	rows := []sdui.Node{propertyRow("Ask me", sdui.WithAction(sdui.Select(fieldPolicy, policyOptions, s.draft.policy), actAsk))}
	if s.draft.policy == policySession {
		rows = append(rows, captionRow("The answer also covers the sessions below that session."))
	}
	if s.edit != nil {
		rows = append(rows, propertyRow("Hook may allow", sdui.Toggle(fieldHook, s.draft.hook)), captionRow("Your secret-requested hook can say yes without a card."))
	}
	return rows
}

func (pg page) worksRows() []sdui.Node {
	s, d := pg.sheet, pg.sheet.draft
	rows := s.field("Works in", sdui.WithAction(sdui.Select(fieldWorks, []sdui.Option{{Value: worksAll, Label: "All workspaces"}, {Value: worksChosen, Label: "Chosen workspaces"}}, d.works), actWorks))
	if d.works != worksChosen {
		return rows
	}
	known := map[string]bool{}
	for _, w := range pg.workspaces {
		known[w.ID] = true
		rows = append(rows, propertyRow("", sdui.Checkbox(fieldSpace+w.ID, w.Name, slices.Contains(d.scope, w.ID))))
	}
	for _, id := range d.scope {
		if !known[id] {
			rows = append(rows, propertyRow("", sdui.Checkbox(fieldSpace+id, "a deleted workspace", true)))
		}
	}
	return rows
}

func (pg page) usedRow(s Secret) sdui.Node {
	r, ok := pg.uses[s.Name]
	if !ok || r.At.Before(s.Created) {
		return propertyRow("Last used", sdui.Text("never"))
	}
	return propertyRow("Last used", sdui.Text(ago(r.At, pg.now)+" · "+r.who()), sdui.WithVariant(sdui.WithAction(sdui.Button(pg.sheet.id+"/show", "Show in Audit", ""), actShow), sdui.VariantGhost))
}

func (s Secret) valueDate() string {
	at := s.ValueAt
	if at.IsZero() {
		at = s.Created
	}
	return at.Local().Format("2 Jan 2006")
}

func sheetTitle(text string) sdui.Node {
	n := sdui.Text(text)
	n.Props["style"] = "title"
	return n
}

func textIn(values map[string]any, id string) string {
	s, _ := values[id].(string)
	return strings.TrimSpace(s)
}

func sentence(err error) string {
	text := strings.TrimSpace(strings.ReplaceAll(err.Error(), "\n", " "))
	for _, field := range []string{fieldName, fieldEnv, fieldNote, fieldPolicy, fieldTarget, fieldHosts, fieldBase, fieldHeader, fieldQuery, fieldMethods, fieldPaths, "template", "scope", "path", "phrase", "algorithm", "profile", "file", "lines"} {
		text = strings.TrimPrefix(text, field+": ")
	}
	if text == "" {
		return fmt.Sprintf("%T.", err)
	}
	text = strings.ToUpper(text[:1]) + text[1:]
	if !strings.HasSuffix(text, ".") {
		text += "."
	}
	return text
}
