package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/secrets/sign"
)

const (
	stateReplace = "replacing"
	stateMode    = "keyMode"

	fieldKind     = "kind"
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

	worksAll    = "all"
	worksChosen = "chosen"

	sentBearer = "bearer"
	sentHeader = "header"
	sentQuery  = "query"
)

var (
	errExists = errors.New("this name exists. Open it to replace its value")

	kindOrder    = availableKinds()
	kindCaptions = map[string]string{
		kindHTTP:      "Clubmate adds it to each request. The agent never holds it.",
		kindEnv:       "One command gets it in its environment. Its output comes back masked.",
		kindSSH:       "One ssh, scp or git command can sign in with it.",
		kindFile:      "One command gets the path of a temporary copy. Clubmate hides the passwords and keys it can recognise in the file.",
		kindSigner:    "It signs inside Clubmate and never leaves it.",
		kindReference: "It stays where macOS keeps it. Clubmate records each use.",
	}
	sentOptions   = []sdui.Option{{Value: sentBearer, Label: "Authorization: Bearer"}, {Value: sentHeader, Label: "Another header…"}, {Value: sentQuery, Label: "Query parameter…"}}
	formLabels    = [][2]string{{fieldName, "Name"}, {fieldTarget, "Stands for"}, {fieldFile, "File"}, {fieldValue, "Value"}, {fieldKey, "Private key"}, {fieldPhrase, "Phrase"}, {fieldKeyPath, "Path"}, {fieldBase, "Base URL"}, {fieldHeader, "Header"}, {fieldQuery, "Parameter"}, {fieldMethods, "Methods"}, {fieldPaths, "Paths"}, {fieldHosts, "Hosts"}, {fieldEnv, "Env name"}, {fieldWorks, "Works in"}}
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
}

// form is the form of one secret: what is typed in it is on the client, and a submit brings all of it.
type form struct {
	edit    *Secret
	draft   draft
	replace bool
	fromEnv string
	request string
	asked   string
	names   []sdui.Option
	looked  bool
	facts   page
}

type submitted struct {
	Edit    string `json:"edit"`
	Seen    string `json:"seen"`
	FromEnv string `json:"fromEnv"`
	Request string `json:"request"`
	Replace bool   `json:"replace"`
	KeyMode string `json:"keyMode"`
}

func newDraft(kind string) draft {
	return draft{kind: kind, sent: sentBearer, mask: true, policy: policySession, works: worksAll}
}

func draftOf(s Secret) draft {
	d := draft{kind: s.Kind, name: s.Name, env: s.Env, programs: strings.Join(s.Programs, ", "), hosts: strings.Join(s.Hosts, ", "), mask: !s.NoMask, policy: s.Policy, hook: s.HookMayAllow, works: worksAll, scope: slices.Clone(s.Scope), note: s.Note, target: s.Target}
	if s.HTTP != nil {
		d.readRule(*s.HTTP)
	}
	if len(s.Scope) > 0 {
		d.works = worksChosen
	}
	return d
}

func (s Secret) seen() string {
	seen, err := pluginsdk.Seen(s.Created, s.Updated)
	logError("make the mark of "+s.Name, err)
	return seen
}

func (p *plugin) formOf(ctx context.Context, name, request, env string) (*form, error) {
	switch {
	case name != "":
		s, err := p.stored(ctx, name)
		return &form{edit: &s, draft: draftOf(s)}, err
	case request != "":
		return p.requestForm(ctx, request)
	case env != "":
		if !slices.Contains(foundInEnv(p.all()), env) {
			return nil, pluginsdk.ErrGone
		}
		f := &form{fromEnv: env, draft: newDraft(kindEnv)}
		f.draft.name, f.draft.env = env, env
		return f, nil
	}
	return &form{draft: newDraft(kindHTTP)}, nil
}

func (p *plugin) editScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	f, err := p.formOf(ctx, r.Params[paramName], r.Params[paramRequest], r.Params[paramEnv])
	if err != nil {
		return sdui.Screen{}, err
	}
	f.facts = p.facts(ctx)
	if f.has(kindReference) {
		f.names, f.looked, err = p.view.names.get(p, struct{}{}, p.identities)
		logError("list the signing identities", err)
	}
	title := "Add a secret"
	if f.edit != nil {
		title = f.edit.Name
	}
	state := map[string]sdui.StateDef{stateReplace: {Type: "bool", Default: false}, stateMode: {Type: "string", Default: fromNew}}
	return sdui.Screen{Tree: sdui.Scroll(f.node()), State: state, Meta: sdui.ScreenMeta{Title: title}}, nil
}

func (p *plugin) pressSave(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveWait)
	defer cancel()
	var values map[string]any
	in, err := pressed[submitted](ev)
	if err != nil || json.Unmarshal(ev.Value, &values) != nil || in.Edit != "" && in.Seen == "" {
		return sdui.Result{}, errNoObject
	}
	f, err := p.formOf(ctx, in.Edit, in.Request, in.FromEnv)
	if err != nil {
		return sdui.Result{}, err
	}
	f.replace = in.Replace
	f.read(values, in.KeyMode)
	value, fileErr := f.value(values)
	set, errs := f.input(value)
	if set.From == fromPhrase {
		set.Passphrase, _ = values[fieldPass].(string)
	}
	f.checkKey(set, errs)
	if fileErr != nil {
		errs[fieldFile] = sentence(fileErr)
	}
	if _, taken, _ := p.secret(ctx, set.Name); taken && f.edit == nil {
		errs[fieldName] = set.Name + " exists. Open it to replace its value."
	}
	if err := formError(errs, formLabels); err != nil {
		return sdui.Result{}, err
	}
	set.seen = in.Seen
	if _, err := p.set(ctx, set); err != nil {
		return sdui.Result{}, err
	}
	if in.Request != "" {
		logError("drop a request", p.h.StorageDelete(ctx, requestPrefix+in.Request))
	}
	if set.Kind == kindSigner && set.create {
		return replaced(routeEdit, sdui.Params{paramName: set.Name}), nil
	}
	return popped(), nil
}

// value is the typed value of the picked kind only: what is typed under another kind is not used.
func (f *form) value(values map[string]any) (string, error) {
	switch {
	case f.fromEnv != "":
		return os.Getenv(f.fromEnv), nil
	case f.draft.fromFile():
		if f.draft.file == "" || f.edit != nil && !f.replace {
			return "", nil
		}
		return readValueFile(f.draft.file)
	case f.draft.kind == kindSigner && f.draft.from == fromPhrase:
		return textIn(values, fieldPhrase), nil
	case f.draft.kind == kindSigner:
		return textIn(values, fieldKey), nil
	}
	return textIn(values, fieldValue), nil
}

// formError is one line for the whole form, with the name of the field: a press has one answer.
func formError(errs map[string]string, labels [][2]string) error {
	for _, l := range labels {
		if text := errs[l[0]]; text != "" {
			return errors.New(l[1] + ": " + text)
		}
	}
	for _, text := range errs {
		return errors.New(text)
	}
	return nil
}

func (p *plugin) pressDelete(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	name, err := nameOf(ev)
	if err != nil {
		return sdui.Result{}, err
	}
	if _, err := p.stored(ctx, name); err != nil {
		return sdui.Result{}, err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveWait)
	defer cancel()
	reply, err := p.remove(ctx, name)
	switch {
	case err != nil:
		return sdui.Result{}, err
	case reply.Note != "":
		return sdui.Result{}, errors.New(name + " is deleted. " + reply.Note)
	case ev.Route == routeEdit:
		return popped(), nil
	}
	return sdui.Result{}, nil
}

func (f *form) read(values map[string]any, mode string) {
	d := &f.draft
	for id, at := range map[string]*string{fieldName: &d.name, fieldEnv: &d.env, fieldPrograms: &d.programs, fieldHosts: &d.hosts, fieldFile: &d.file, fieldPolicy: &d.policy, fieldWorks: &d.works, fieldNote: &d.note, fieldTarget: &d.target, fieldBase: &d.base, fieldSent: &d.sent, fieldHeader: &d.header, fieldQuery: &d.query, fieldMethods: &d.methods, fieldPaths: &d.paths} {
		if _, ok := values[id].(string); ok {
			*at = textIn(values, id)
		}
	}
	if kind := textIn(values, fieldKind); f.edit == nil {
		d.name = strings.ReplaceAll(strings.ToUpper(d.name), "-", "_")
		if slices.Contains(f.kinds(), kind) {
			d.kind = kind
		}
		if d.kind == kindSigner && mode == keyImport {
			d.from = textIn(values, fieldFrom)
		}
		d.alg = textIn(values, algorithmField(d.from))
		d.path = textIn(values, fieldKeyPath+"/"+d.alg)
	} else {
		d.name = f.edit.Name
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
	slices.Sort(d.scope)
}

func (s *form) input(value string) (setInput, map[string]string) {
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

func (s *form) fileInput(in *setInput, value string, errs map[string]string) {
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

func availableKinds() []string {
	kinds := []string{kindHTTP, kindEnv, kindSSH, kindFile}
	if runtime.GOOS == "darwin" {
		kinds = append(kinds, kindSigner, kindReference)
	}
	return kinds
}

func (f *form) kinds() []string {
	switch {
	case f.edit != nil:
		return []string{f.edit.Kind}
	case f.fromEnv != "":
		return []string{kindEnv, kindHTTP}
	}
	return kindOrder
}

func (f *form) has(kind string) bool { return slices.Contains(f.kinds(), kind) }

// rows are shown for these kinds only: an edit knows its kind, a new secret has the rows of each kind and the client shows those of the picked one.
func (f *form) rows(kinds []string, extra string, nodes ...sdui.Node) []sdui.Node {
	mine := slices.DeleteFunc(slices.Clone(kinds), func(k string) bool { return !f.has(k) })
	if len(mine) == 0 {
		return nil
	}
	var cond []string
	if len(mine) < len(f.kinds()) {
		either := make([]string, 0, len(mine))
		for _, k := range mine {
			either = append(either, is(fieldKind, k))
		}
		cond = append(cond, "("+strings.Join(either, " || ")+")")
	}
	if extra != "" {
		cond = append(cond, "("+extra+")")
	}
	if len(cond) == 0 {
		return nodes
	}
	out := make([]sdui.Node, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, showIf(n, strings.Join(cond, " && ")))
	}
	return out
}

func (f *form) node() sdui.Node {
	d := f.draft
	submit := event(actSave, map[string]any{"replace": sdui.X(stateReplace), "keyMode": sdui.X(stateMode)})
	submit.Secret = true
	rows, label := []sdui.Node{sheetTitle("Add a secret")}, "Add"
	if f.asked != "" {
		rows = append(rows, sdui.MutedText(f.asked))
		submit.Value.(map[string]any)["request"] = f.request
	}
	if f.edit != nil {
		label = "Save"
		submit.Value.(map[string]any)["edit"], submit.Value.(map[string]any)[valueSeen] = f.edit.Name, f.edit.seen()
		rows = []sdui.Node{sheetTitle(f.edit.Name), propertyRow("Kind", sdui.Text(kindWords[d.kind])), propertyRow("Name", sdui.Text(d.name))}
	} else {
		if f.fromEnv != "" {
			submit.Value.(map[string]any)["fromEnv"] = f.fromEnv
		}
		var kinds []sdui.Option
		var captions []sdui.Node
		for _, k := range f.kinds() {
			kinds = append(kinds, sdui.Option{Value: k, Label: kindWords[k]})
			captions = append(captions, f.rows([]string{k}, "", captionRow(kindCaptions[k]))...)
		}
		rows = slices.Concat(rows, []sdui.Node{propertyRow("Kind", sdui.Select(fieldKind, kinds, d.kind))}, captions, []sdui.Node{propertyRow("Name", sdui.TextField(fieldName, d.name, "GH_TOKEN"))})
	}
	rows = slices.Concat(rows, f.targetRows(), f.keyRows(), f.fileRows(), f.valueRows(), f.requestRows(), f.programRows(), f.askRows(), f.worksRows())
	rows = append(rows, propertyRow("Note", sdui.TextField(fieldNote, d.note, "What it is for (optional)")))
	if f.edit != nil {
		drop := sdui.WithOn(sdui.WithVariant(sdui.WithConfirmMessage(sdui.Button("delete", "Delete secret…", ""), "Delete "+f.edit.Name+"?", f.edit.deleteWords()), sdui.VariantDanger), sdui.OnTap, f.press(actDelete))
		rows = append(rows, f.usedRow(), propertyRow("", drop))
	}
	save := submitButton(label)
	if f.edit == nil && f.looked && len(f.names) == 0 {
		save = showIf(save, field(fieldKind)+" != '"+kindReference+"'")
	}
	return sdui.WithOn(sdui.Form("secret", append(rows, sdui.HStack(closeButton("Cancel"), save))...), sdui.OnSubmit, submit)
}

func (f *form) press(action string) sdui.Action {
	return event(action, map[string]any{paramName: f.edit.Name})
}

func (f *form) targetRows() []sdui.Node {
	names := f.names
	if t := f.draft.target; t != "" && !slices.ContainsFunc(names, func(o sdui.Option) bool { return o.Value == t }) {
		names = append([]sdui.Option{{Value: t, Label: t}}, names...)
	}
	row := propertyRow("Stands for", sdui.MutedText("Looking on this Mac…"))
	switch {
	case len(names) > 0:
		row = propertyRow("Stands for", sdui.Select(fieldTarget, names, cmp.Or(f.draft.target, names[0].Value)))
	case f.looked:
		row = propertyRow("Stands for", sdui.MutedText("No signing identity on this Mac."))
	}
	return f.rows([]string{kindReference}, "", row)
}

func (f *form) valueRows() []sdui.Node {
	kinds := []string{kindHTTP, kindEnv}
	secure := func(placeholder string) sdui.Node {
		return sdui.WithSecure(sdui.TextField(fieldValue, "", placeholder))
	}
	if f.edit == nil {
		if f.fromEnv != "" {
			return f.rows(kinds, "", propertyRow("Value", sdui.Text("from the environment")))
		}
		return f.rows(kinds, "", propertyRow("Value", secure("Paste the value")), captionRow("After you add it, Clubmate never shows it again."))
	}
	rows := f.storedRows(kinds, "Value", secure("New value"))
	if f.edit.short() {
		rows = append(rows, f.rows(kinds, "", propertyRow("", sdui.WithTone(sdui.Text("The value has under 8 characters, so transcripts do not mask it."), "warning")))...)
	}
	return rows
}

// storedRows shows that a value is set, and the field for a new one only after "Replace…".
func (f *form) storedRows(kinds []string, label string, control sdui.Node, captions ...sdui.Node) []sdui.Node {
	turn := func(id, text, variant string) sdui.Node {
		return sdui.WithOn(sdui.WithVariant(sdui.Button(id, text, ""), variant), sdui.OnTap, sdui.Action{Do: sdui.DoToggle, State: stateReplace})
	}
	set := propertyRow(label, sdui.Text("set · "+f.edit.valueDate()), turn("replace", "Replace…", sdui.VariantSecondary))
	typed := propertyRow(label, control, turn("keep", "Keep the old one", sdui.VariantGhost))
	return append(f.rows(kinds, "!"+stateReplace, set), f.rows(kinds, stateReplace, append([]sdui.Node{typed}, captions...)...)...)
}

func (f *form) requestRows() []sdui.Node {
	d := f.draft
	row := func(extra, label, id, value, hint string) []sdui.Node {
		return f.rows([]string{kindHTTP}, extra, propertyRow(label, sdui.TextField(id, value, hint)))
	}
	return slices.Concat(
		row("", "Base URL", fieldBase, d.base, "https://api.github.com"),
		f.rows([]string{kindHTTP}, "", propertyRow("Sent as", sdui.Select(fieldSent, sentOptions, cmp.Or(d.sent, sentBearer)))),
		row(is(fieldSent, sentHeader), "Header", fieldHeader, d.header, "X-Api-Key: "+valueMark),
		row(is(fieldSent, sentQuery), "Parameter", fieldQuery, d.query, "key"),
		row("", "Methods", fieldMethods, d.methods, "all · or GET, POST"),
		row("", "Paths", fieldPaths, d.paths, "all · or /repos/example"),
	)
}

func (f *form) fileRows() []sdui.Node {
	d := f.draft
	drop := func(placeholder string) sdui.Node {
		return sdui.WithDrop(sdui.TextField(fieldFile, d.file, placeholder))
	}
	caption := func(what string) sdui.Node {
		if runtime.GOOS == "linux" {
			return captionRow("Clubmate encrypts a copy of the " + what + ". The file stays where it is.")
		}
		return captionRow("Clubmate copies the " + what + " to the Keychain. The file stays where it is.")
	}
	var rows []sdui.Node
	switch {
	case f.edit != nil && d.kind == kindSSH:
		rows = f.storedRows([]string{kindSSH}, "Key file", drop("Drop the new file, or type its path"), caption("key"))
	case f.edit != nil:
		rows = f.storedRows([]string{kindFile}, "File", drop("Drop the new file, or type its path"), caption("content"))
	default:
		label := bound(sdui.MutedText("File"), "text", is(fieldKind, kindSSH)+" ? 'Key file' : "+is(fieldKind, kindSigner)+" ? 'PEM file' : 'File'")
		pem := is(fieldKind, kindSigner) + " && " + stateMode + " == '" + keyImport + "' && " + is(fieldFrom, fromPEM)
		file := sdui.WithGap(sdui.HStack(label, drop("Drop the file, or type its path")), rowGap)
		if f.has(kindSigner) {
			rows = append(rows, showIf(file, is(fieldKind, kindSSH)+" || "+is(fieldKind, kindFile)+" || "+pem))
		}
		rows = slices.Concat(rows, f.rows([]string{kindSSH}, "", caption("key")), f.rows([]string{kindFile}, "", caption("content")), f.rows([]string{kindSigner}, stateMode+" == '"+keyImport+"' && "+is(fieldFrom, fromPEM), caption("key")))
	}
	return append(rows, f.rows([]string{kindSSH}, "", propertyRow("Hosts", sdui.TextField(fieldHosts, d.hosts, "github.com, 10.0.0.5")))...)
}

func (f *form) programRows() []sdui.Node {
	const same, none = "same as Name", "none · for tools that read it from the env"
	env := sdui.TextField(fieldEnv, f.draft.env, same)
	switch {
	case f.edit == nil:
		env = bound(env, "placeholder", is(fieldKind, kindHTTP)+" ? '"+none+"' : '"+same+"'")
	case f.edit.Kind == kindHTTP:
		env = sdui.TextField(fieldEnv, f.draft.env, none)
	}
	return append(f.rows([]string{kindHTTP, kindEnv, kindFile}, "", propertyRow("Env name", env)),
		f.rows([]string{kindEnv}, "", propertyRow("Programs", sdui.TextField(fieldPrograms, f.draft.programs, "any · or psql, npm")),
			captionRow("Shells and inline code (sh, python -c) are refused unless you name them."),
			propertyRow("Mask", sdui.Toggle(fieldMask, f.draft.mask)))...)
}

func (f *form) askRows() []sdui.Node {
	kinds := []string{kindHTTP, kindEnv, kindSSH, kindFile}
	rows := append(f.rows(kinds, "", propertyRow("Ask me", sdui.Select(fieldPolicy, policyOptions, f.draft.policy))),
		f.rows(kinds, is(fieldPolicy, policySession), captionRow("The answer also covers the sessions below that session."))...)
	if f.edit == nil {
		return rows
	}
	return append(rows, f.rows(kinds, "", propertyRow("Hook may allow", sdui.Toggle(fieldHook, f.draft.hook)), captionRow("Your secret-requested hook can say yes without a card."))...)
}

func (f *form) worksRows() []sdui.Node {
	rows := []sdui.Node{propertyRow("Works in", sdui.Select(fieldWorks, []sdui.Option{{Value: worksAll, Label: "All workspaces"}, {Value: worksChosen, Label: "Chosen workspaces"}}, f.draft.works))}
	tick := func(id, label string, on bool) {
		rows = append(rows, showIf(propertyRow("", sdui.Checkbox(fieldSpace+id, label, on)), is(fieldWorks, worksChosen)))
	}
	known := map[string]bool{}
	for _, w := range f.facts.workspaces {
		known[w.ID] = true
		tick(w.ID, w.Name, slices.Contains(f.draft.scope, w.ID))
	}
	for _, id := range f.draft.scope {
		if !known[id] {
			tick(id, "a deleted workspace", true)
		}
	}
	return rows
}

func (f *form) usedRow() sdui.Node {
	r, ok := f.facts.uses[f.edit.Name]
	if !ok || r.At.Before(f.edit.Created) {
		return propertyRow("Last used", sdui.Text("never"))
	}
	return propertyRow("Last used", sdui.Text(ago(r.At, f.facts.now)+" · "+r.who()), sdui.WithOn(sdui.WithVariant(sdui.Button("show", "Show in Audit", ""), sdui.VariantGhost), sdui.OnTap, f.press(actShow)))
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
