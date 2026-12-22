package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/gitrepo"
)

const (
	actImportEnv     = "importEnv"
	actPickEnv       = "pickEnv"
	actTickEnv       = "tickEnv"
	actReadEnv       = "readEnv"
	actSaveEnv       = "saveEnv"
	actOpenProfile   = "openProfile"
	actDeleteProfile = "deleteProfile"

	fieldEnvFile = "envFile"
	fieldEnvPath = "envPath"
	fieldProfile = "profile"
	fieldServed  = "served"
	fieldTakeOut = "takeOut"
	fieldIgnore  = "ignore"
	linePrefix   = "line/"
	maskPrefix   = "mask/"

	otherFile  = "other"
	staysText  = "stays in the file"
	findWait   = 3 * time.Second
	findDepth  = 3
	findFolder = 2000
	findMost   = 50
	plainPart  = 16
	plainDigit = 5
)

var (
	secretWords = regexp.MustCompile(`(?i)SECRET|TOKEN|KEY|PASS|PWD|AUTH|CRED|PRIVATE|DSN|PIN`)
	plainWords  = regexp.MustCompile(`(?i)^(true|false|yes|no|on|off|development|production|staging|test|local|debug|info|warn|error)$`)
	numberOnly  = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)
	copyEndings = []string{".example", ".sample", ".template", ".dist", ".defaults"}
	skipFolders = []string{"node_modules", "vendor", "dist", "build", "target", "Pods", "DerivedData"}
)

type importForm struct {
	found   []sdui.Option
	looked  bool
	pick    string
	path    string
	file    *envFile
	saved   map[string]plannedVar
	ticks   map[int]bool
	masks   map[int]bool
	profile string
	served  string
	policy  string
	takeOut bool
	ignore  bool
	ignored bool
}

func (f *importForm) clone() *importForm {
	if f == nil {
		return nil
	}
	c := *f
	c.found, c.saved, c.ticks, c.masks = slices.Clone(f.found), maps.Clone(f.saved), maps.Clone(f.ticks), maps.Clone(f.masks)
	return &c
}

func (p *plugin) openImportEnv(context.Context, pluginsdk.UIEvent) error {
	p.view.mu.Lock()
	p.view.open("import", sheet{imp: &importForm{}})
	s := p.view.sheet
	p.view.mu.Unlock()
	go func() {
		found := p.findEnvFiles(p.bg)
		p.view.mu.Lock()
		if p.view.sheet == s {
			s.imp.found, s.imp.looked, s.imp.pick = found, true, otherFile
			if len(found) > 0 {
				s.imp.pick = found[0].Value
			}
		}
		p.view.mu.Unlock()
		p.redraw()
	}()
	return nil
}

func (p *plugin) findEnvFiles(ctx context.Context) []sdui.Option {
	ctx, cancel := context.WithTimeout(ctx, findWait)
	defer cancel()
	spaces, err := p.h.ListWorkspaces(ctx)
	logError("read the workspaces", err)
	var out []sdui.Option
	for _, w := range spaces {
		for _, folder := range w.Folders {
			if !w.Home && !gitrepo.Home().Is(folder.Path) {
				out = append(out, envFilesIn(ctx, folder.Path)...)
			}
		}
	}
	slices.SortFunc(out, func(a, b sdui.Option) int {
		return cmp.Or(strings.Compare(a.Label, b.Label), strings.Compare(a.Value, b.Value))
	})
	out = slices.CompactFunc(out, func(a, b sdui.Option) bool { return a.Value == b.Value })
	return out[:min(len(out), findMost)]
}

func envFilesIn(ctx context.Context, root string) []sdui.Option {
	var out []sdui.Option
	folders := 0
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return cmp.Or(ctx.Err(), fs.SkipDir)
		}
		inside, _ := filepath.Rel(root, path)
		if d.IsDir() {
			folders++
			if path != root && (strings.HasPrefix(d.Name(), ".") || slices.Contains(skipFolders, d.Name()) || strings.Count(inside, "/") >= findDepth) {
				return fs.SkipDir
			}
			if folders > findFolder {
				return fs.SkipAll
			}
			return nil
		}
		if info, err := os.Stat(path); isEnvFile(d.Name()) && err == nil && info.Mode().IsRegular() {
			out = append(out, sdui.Option{Value: path, Label: filepath.Join(filepath.Base(root), inside)})
		}
		return nil
	})
	return out
}

func isEnvFile(name string) bool {
	return (name == ".env" || strings.HasPrefix(name, ".env.")) && !slices.ContainsFunc(copyEndings, func(end string) bool { return strings.HasSuffix(name, end) })
}

func (s *sheet) pickFile(path string) {
	if s.imp != nil && s.imp.file == nil {
		s.imp.pick, s.errs = path, nil
	}
}

func (p *plugin) importSheet(ev pluginsdk.UIEvent) (*sheet, map[string]any, error) {
	var values map[string]any
	if json.Unmarshal(ev.Value, &values) != nil {
		return nil, nil, errBadEvent
	}
	s := p.view.sheet
	if s == nil || s.imp == nil || s.id != ev.NodeID || s.saving {
		return nil, nil, errBadEvent
	}
	return s, values, nil
}

func (p *plugin) readEnv(_ context.Context, ev pluginsdk.UIEvent) error {
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	s, values, err := p.importSheet(ev)
	if err != nil {
		return err
	}
	f := s.imp
	if pick := textIn(values, fieldEnvFile); pick != "" {
		f.pick = pick
	}
	f.path = textIn(values, fieldEnvPath)
	path := f.pick
	if len(f.found) == 0 || f.pick == otherFile {
		path = f.path
	}
	s.saving, s.errs = true, nil
	go p.finishRead(s, path)
	return nil
}

func (p *plugin) finishRead(s *sheet, path string) {
	ctx, cancel := context.WithTimeout(p.bg, saveWait)
	defer cancel()
	next, err := p.lookAt(ctx, path)
	p.view.mu.Lock()
	if s.saving = false; err != nil {
		s.errs = map[string]string{fieldEnvPath: sentence(err)}
	} else {
		next.found, next.looked, next.pick, next.path = s.imp.found, s.imp.looked, s.imp.pick, s.imp.path
		s.imp = next
	}
	p.view.mu.Unlock()
	p.render(p.bg)
}

func (p *plugin) lookAt(ctx context.Context, path string) (*importForm, error) {
	file, err := readEnvFile(path)
	if err != nil {
		return nil, err
	}
	f := &importForm{file: file, saved: map[string]plannedVar{}, ticks: map[int]bool{}, masks: map[int]bool{}, profile: defaultProfile, served: filepath.Base(file.path), policy: policySession, takeOut: true, ignore: true, ignored: ignored(ctx, file.path)}
	var clear []envLine
	for i, l := range file.lines {
		f.ticks[i], f.masks[i] = l.Why == "", !l.plain()
		if l.Why == "" {
			clear = append(clear, l)
		}
	}
	vars, err := p.planVars(ctx, clear, defaultProfile, f.args())
	for _, v := range vars {
		f.saved[v.Env] = v
	}
	return f, err
}

func (l envLine) plain() bool {
	if secretWords.MatchString(l.Name) {
		return false
	}
	if plainWords.MatchString(l.Value) || numberOnly.MatchString(l.Value) && len(l.Value) <= plainDigit {
		return true
	}
	u, err := url.Parse(l.Value)
	if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return !slices.ContainsFunc(append(strings.Split(u.Path, "/"), strings.Split(u.Hostname(), ".")...), func(part string) bool { return len(part) >= plainPart })
}

func (p *plugin) tickEnv(_ context.Context, ev pluginsdk.UIEvent) error {
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	s := p.view.sheet
	at, err := strconv.Atoi(strings.TrimPrefix(ev.NodeID, linePrefix))
	var on bool
	if s == nil || s.imp == nil || s.imp.file == nil || s.saving || err != nil || at < 0 || at >= len(s.imp.file.lines) || json.Unmarshal(ev.Value, &on) != nil {
		return errBadEvent
	}
	s.imp.ticks[at] = on && s.imp.file.lines[at].Why == ""
	return nil
}

func (p *plugin) saveEnv(_ context.Context, ev pluginsdk.UIEvent) error {
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	s, values, err := p.importSheet(ev)
	if err != nil || s.imp.file == nil {
		return cmp.Or(err, errBadEvent)
	}
	s.imp.take(values)
	s.saving, s.errs = true, nil
	go p.finishImport(s, s.imp.file, s.imp.args())
	return nil
}

func (f *importForm) take(values map[string]any) {
	for i, l := range f.file.lines {
		if on, ok := values[linePrefix+strconv.Itoa(i)].(bool); ok {
			f.ticks[i] = on && l.Why == ""
		}
		if on, ok := values[maskPrefix+strconv.Itoa(i)].(bool); ok {
			f.masks[i] = on
		}
	}
	for field, at := range map[string]*string{fieldProfile: &f.profile, fieldServed: &f.served, fieldPolicy: &f.policy} {
		if _, ok := values[field].(string); ok {
			*at = textIn(values, field)
		}
	}
	for field, at := range map[string]*bool{fieldTakeOut: &f.takeOut, fieldIgnore: &f.ignore} {
		if on, ok := values[field].(bool); ok {
			*at = on
		}
	}
}

func (f *importForm) args() importArgs {
	in := importArgs{Profile: f.profile, File: f.served, Policy: f.policy, KeepFile: !f.takeOut, Gitignore: f.ignore && !f.ignored}
	for i, l := range f.file.lines {
		if !f.ticks[i] {
			continue
		}
		in.Lines = append(in.Lines, l.Name)
		if !f.masks[i] {
			in.NoMask = append(in.NoMask, l.Name)
		}
	}
	return in
}

func (p *plugin) finishImport(s *sheet, file *envFile, in importArgs) {
	ctx, cancel := context.WithTimeout(p.bg, saveWait)
	defer cancel()
	reply, err := p.importEnv(ctx, file, in)
	var again *importForm
	if errors.Is(err, errFileChanged) {
		var readErr error
		if again, readErr = p.lookAt(ctx, file.path); readErr != nil {
			err = readErr
		}
	}
	p.view.mu.Lock()
	open := p.view.sheet == s
	s.saving = false
	switch {
	case err == nil:
		if open {
			p.view.sheet = nil
		}
		p.view.note = reply.words()
	case !open:
		p.view.problem = file.path + " was not imported. " + sentence(err)
	default:
		s.errs = map[string]string{importField(err): sentence(err)}
		if again != nil {
			again.keep(s.imp)
			s.imp = again
		}
	}
	p.view.mu.Unlock()
	p.render(p.bg)
}

func importField(err error) string {
	_, taken := errors.AsType[takenError](err)
	switch {
	case taken, errors.Is(err, errProfileName):
		return fieldProfile
	case errors.Is(err, errServed):
		return fieldServed
	}
	return fieldForm
}

func (f *importForm) keep(old *importForm) {
	ticks, masks := map[string]bool{}, map[string]bool{}
	for i, l := range old.file.lines {
		ticks[l.Name], masks[l.Name] = old.ticks[i] || l.Why != "", old.masks[i]
	}
	for i, l := range f.file.lines {
		if on, ok := ticks[l.Name]; ok {
			f.ticks[i], f.masks[i] = on && l.Why == "", masks[l.Name]
		}
	}
	f.found, f.looked, f.pick, f.path = old.found, old.looked, old.pick, old.path
	f.profile, f.served, f.policy, f.takeOut, f.ignore = old.profile, old.served, old.policy, old.takeOut, old.ignore
}

func (r importReply) words() string {
	text := filepath.Base(r.Repo) + " · " + r.Profile + " is ready with " + count(len(r.Vars), "value") + "."
	if r.Deleted {
		text += " The file is deleted."
	}
	if len(r.Stays) > 0 {
		text += " " + count(len(r.Stays), "line") + " left in the file."
	}
	return strings.TrimSpace(text + " " + r.Note)
}

func (p *plugin) openProfile(_ context.Context, ev pluginsdk.UIEvent) error {
	key := textOf(ev.Value)
	p.mu.Lock()
	pf, ok := p.profiles[key]
	p.mu.Unlock()
	if !ok {
		return errBadEvent
	}
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	p.view.open("profile", sheet{profile: &pf})
	return nil
}

func (p *plugin) deleteProfile(ctx context.Context, ev pluginsdk.UIEvent) error {
	p.view.mu.Lock()
	s := p.view.sheet
	if s == nil || s.profile == nil || !strings.HasPrefix(ev.NodeID, s.id) {
		p.view.mu.Unlock()
		return errBadEvent
	}
	p.view.sheet = nil
	p.view.mu.Unlock()
	defer p.lockName(s.profile.key())()
	return p.dropProfile(ctx, *s.profile)
}

func (pg page) profileRows() []sdui.Node {
	if len(pg.profiles) == 0 {
		return nil
	}
	items := make([]sdui.Item, 0, len(pg.profiles))
	for _, pf := range pg.profiles {
		items = append(items, sdui.Item{ID: pf.key(), Label: pf.label(), Icon: "doc.text", Caption: count(len(pf.Vars), "value") + " · served as " + pf.File, Detail: pg.profileUse(pf)})
	}
	list := sdui.WithAction(sdui.List("profiles", items, ""), actOpenProfile)
	list.Props["focus"] = items[0].ID
	return []sdui.Node{sdui.StrongText(".env profiles"), list}
}

func (pg page) profileUse(pf Profile) string {
	var last time.Time
	for _, name := range pf.names() {
		if r, ok := pg.uses[name]; ok && r.At.After(last) && r.At.After(pf.At) {
			last = r.At
		}
	}
	if last.IsZero() {
		return "never used"
	}
	return ago(last, pg.now)
}

func (pg page) profileNode() sdui.Node {
	s, pf := pg.sheet, *pg.sheet.profile
	command := "cm secrets run --profile " + pf.Name + " -- npm run dev"
	rows := []sdui.Node{
		sheetTitle(pf.label()),
		propertyRow("Served as", sdui.Text(pf.File)),
		propertyRow("Run with", sdui.MonoText(command), sdui.WithCopy(sdui.WithVariant(sdui.Button(s.id+"/copy", "Copy", ""), sdui.VariantGhost), command)),
	}
	stored := map[string]bool{}
	for _, one := range pg.secrets {
		stored[one.Name] = one.Kind == kindEnv
	}
	for i, v := range pf.Vars {
		text := v.Env
		if v.Secret != v.Env {
			text += " → " + v.Secret
		}
		value := sdui.Text(text)
		if !stored[v.Secret] {
			value = sdui.WithTone(sdui.Text(text+" · deleted, so the profile does not run"), "warning")
		}
		label := ""
		if i == 0 {
			label = "Values"
		}
		rows = append(rows, propertyRow(label, value))
	}
	drop := sdui.WithVariant(sdui.WithConfirmMessage(sdui.WithAction(sdui.Button(s.id+"/delete", "Delete profile…", ""), actDeleteProfile), "Delete "+pf.label()+"?", "The secrets stay."), sdui.VariantDanger)
	rows = append(rows, propertyRow("", drop), captionRow("The secrets stay."),
		sdui.HStack(sdui.WithVariant(sdui.WithAction(sdui.Button(s.id+"/cancel", "Close", ""), actCancel), sdui.VariantSecondary)))
	form := sdui.WithAction(sdui.Form(s.id, rows...), actCancel)
	form.Props["sheet"] = true
	return form
}

func (pg page) importNode() sdui.Node {
	s := pg.sheet
	rows, action, label, verb := s.pickRows(), actReadEnv, "Read file", "Reading…"
	if s.imp.file != nil {
		rows, action, label, verb = pg.lineRows(), actSaveEnv, "Import", "Importing…"
	}
	if text := s.errs[fieldForm]; text != "" {
		rows = append(rows, sdui.WithTone(sdui.Text(text), "danger"))
	}
	save := sdui.WithShortcut(sdui.WithVariant(sdui.Button(s.id+"/save", label, ""), sdui.VariantPrimary), saveKey)
	if s.saving {
		save = sdui.WithLoading(save, verb)
	}
	rows = append(rows, sdui.HStack(sdui.WithVariant(sdui.WithAction(sdui.Button(s.id+"/cancel", "Cancel", ""), actCancel), sdui.VariantSecondary), save))
	form := sdui.WithAction(sdui.Form(s.id, rows...), action)
	form.Props["sheet"] = true
	return form
}

func (s *sheet) pickRows() []sdui.Node {
	f := s.imp
	rows := []sdui.Node{sheetTitle("Import a .env file")}
	if !f.looked {
		return append(rows, propertyRow("File", sdui.MutedText("Looking in your workspaces…")))
	}
	if len(f.found) > 0 {
		options := append(slices.Clone(f.found), sdui.Option{Value: otherFile, Label: "Another file…"})
		pick := sdui.WithAction(sdui.Select(fieldEnvFile, options, f.pick), actPickEnv)
		if text := s.errs[fieldEnvPath]; text != "" && f.pick != otherFile {
			pick = sdui.WithError(pick, text)
		}
		rows = append(rows, propertyRow("File", pick), captionRow("Found in your workspaces: "+count(len(f.found), "file")+". For another one, pick “Another file…”."))
	}
	if len(f.found) == 0 || f.pick == otherFile {
		rows = append(rows, s.field("Path", sdui.WithDrop(sdui.TextField(fieldEnvPath, f.path, "Drop the file, or type its path")))...)
	}
	return rows
}

func (pg page) lineRows() []sdui.Node {
	s, f := pg.sheet, pg.sheet.imp
	name := filepath.Base(f.file.path)
	rows := []sdui.Node{sheetTitle("Import " + filepath.Join(filepath.Base(filepath.Dir(f.file.path)), name)), sdui.MutedText("Each ticked line becomes a secret. Values are not shown.")}
	variable := false
	for i, l := range f.file.lines {
		variable = variable || l.Why == whyVariable
		rows = append(rows, f.lineRow(i, l))
	}
	rows = append(rows, s.field("Profile", sdui.TextField(fieldProfile, f.profile, defaultProfile), "Agents run a program with it: cm secrets run --profile "+cmp.Or(f.profile, defaultProfile))...)
	rows = append(rows, s.field("Served as", sdui.TextField(fieldServed, f.served, name))...)
	rows = append(rows, propertyRow("Ask me", sdui.Select(fieldPolicy, policyOptions, f.policy)))
	take := "Take the lines out of " + name
	if !variable {
		take += "; delete it when empty"
	}
	rows = append(rows, sdui.Checkbox(fieldTakeOut, take, f.takeOut))
	if !f.ignored {
		rows = append(rows, sdui.Checkbox(fieldIgnore, "Add "+name+" to .gitignore", f.ignore))
	}
	return rows
}

func (f *importForm) lineRow(i int, l envLine) sdui.Node {
	at := strconv.Itoa(i)
	if l.Why != "" {
		return sdui.WithGap(sdui.HStack(sdui.Text(clipLine(l.Name, maxNameShown)), sdui.MutedText(l.Why+", "+staysText), sdui.Spacer()), rowGap)
	}
	cells := []sdui.Node{sdui.WithAction(sdui.Checkbox(linePrefix+at, clipLine(l.Name, maxNameShown), f.ticks[i]), actTickEnv)}
	if note := f.note(l); note != "" {
		cells = append(cells, sdui.MutedText(note))
	}
	end := sdui.MutedText(staysText)
	if f.ticks[i] {
		end = sdui.Checkbox(maskPrefix+at, "mask", f.masks[i])
	}
	return sdui.WithGap(sdui.HStack(append(cells, sdui.Spacer(), end)...), rowGap)
}

func (f *importForm) note(l envLine) string {
	v, first := f.saved[l.Name], importName(l.Name, "", 0)
	var notes []string
	if l.plain() {
		notes = append(notes, "plain setting")
	}
	switch {
	case v.stored:
		notes = append(notes, "stored already as "+v.Secret)
	case v.Secret != first:
		notes = append(notes, "name taken, saved as "+v.Secret)
	case first != l.Name:
		notes = append(notes, "saved as "+v.Secret)
	}
	return strings.Join(notes, " · ")
}
