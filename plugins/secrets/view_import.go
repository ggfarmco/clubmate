package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/gitrepo"
)

const (
	actReadEnv       = "readEnv"
	actSaveEnv       = "saveEnv"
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

// importLook is what the form shows of a .env file. It has no value of a line, and nothing made from one.
type importLook struct {
	path     string
	lines    []lookLine
	variable bool
	ignored  bool
	seen     string
}

type lookLine struct {
	name  string
	why   string
	note  string
	plain bool
}

func (p *plugin) findEnvFiles(ctx context.Context) ([]sdui.Option, error) {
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
	return out[:min(len(out), findMost)], nil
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

func (p *plugin) importScreen(_ context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	if text := p.view.notes.get(r.Params[paramNote]); text != "" {
		return importPage(sdui.VStack(sheetTitle("Import a .env file"), sdui.Text(text), sdui.HStack(closeButton("Close")))), nil
	}
	path := r.Params[paramFile]
	if path == "" {
		found, looked, err := p.view.files.get(p, struct{}{}, p.findEnvFiles)
		logError("look for .env files", err)
		return importPage(pickNode(found, looked)), nil
	}
	look, looked, err := p.view.looks.get(p, path, func(ctx context.Context) (importLook, error) { return p.lookAt(ctx, path) })
	switch {
	case err != nil:
		return sdui.Screen{}, pressError(err)
	case !looked:
		return importPage(sdui.VStack(sheetTitle("Import a .env file"), sdui.MutedText("Reading…"), sdui.HStack(closeButton("Cancel")))), nil
	}
	return importPage(look.node()), nil
}

func importPage(n sdui.Node) sdui.Screen {
	return sdui.Screen{Tree: sdui.Scroll(n), Meta: sdui.ScreenMeta{Title: "Import a .env file"}}
}

func (p *plugin) readEnv(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	in, err := pressed[struct {
		File string `json:"envFile"`
		Path string `json:"envPath"`
	}](ev)
	if err != nil {
		return sdui.Result{}, err
	}
	path := in.File
	if path == "" || path == otherFile {
		path = strings.TrimSpace(in.Path)
	}
	f, err := readEnvFile(path)
	if err != nil {
		return sdui.Result{}, err
	}
	p.view.looks.stale()
	return replaced(routeImport, sdui.Params{paramFile: f.path}), nil
}

func (p *plugin) lookAt(ctx context.Context, path string) (importLook, error) {
	file, err := readEnvFile(path)
	if err != nil {
		return importLook{}, err
	}
	out := importLook{path: file.path, ignored: ignored(ctx, file.path)}
	out.seen, err = file.seen()
	if err != nil {
		return importLook{}, err
	}
	in := importArgs{Policy: policySession}
	var clear []envLine
	for _, l := range file.lines {
		if l.Why == "" {
			clear = append(clear, l)
			if l.plain() {
				in.NoMask = append(in.NoMask, l.Name)
			}
		}
	}
	vars, err := p.planVars(ctx, clear, defaultProfile, in)
	if err != nil {
		return importLook{}, err
	}
	planned := map[string]plannedVar{}
	for _, v := range vars {
		planned[v.Env] = v
	}
	for _, l := range file.lines {
		line := lookLine{name: l.Name, why: l.Why, plain: l.plain()}
		if l.Why == "" {
			line.note = l.note(planned[l.Name])
		}
		out.variable = out.variable || l.Why == whyVariable
		out.lines = append(out.lines, line)
	}
	return out, nil
}

// seen tells one reading of the file from the next by its names, its size and its time: a mark made from a value would let a short one be guessed.
func (f *envFile) seen() (string, error) {
	info, err := os.Stat(f.real)
	if err != nil {
		return "", errors.New("the file cannot be read")
	}
	names := make([]string, 0, len(f.lines))
	for _, l := range f.lines {
		names = append(names, l.Name+" "+l.Why)
	}
	return pluginsdk.Seen(f.real, names, info.Size(), info.ModTime())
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

type importSubmit struct {
	File    string `json:"file"`
	Seen    string `json:"seen"`
	Profile string `json:"profile"`
	Served  string `json:"served"`
	Policy  string `json:"policy"`
	TakeOut bool   `json:"takeOut"`
	Ignore  bool   `json:"ignore"`
}

// saveEnv takes the whole choice from the submit: the file, each tick and each mask by the name of its line.
func (p *plugin) saveEnv(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveWait)
	defer cancel()
	var values map[string]any
	in, err := pressed[importSubmit](ev)
	if err != nil || json.Unmarshal(ev.Value, &values) != nil || in.File == "" || in.Seen == "" {
		return sdui.Result{}, errNoObject
	}
	defer p.view.looks.stale()
	file, err := readEnvFile(in.File)
	if err != nil {
		return sdui.Result{}, err
	}
	seen, err := file.seen()
	if err != nil {
		return sdui.Result{}, err
	}
	if seen != in.Seen {
		return sdui.Result{}, pluginsdk.WithReason(contract.ReasonStale, errFileChanged)
	}
	args := importArgs{Profile: strings.TrimSpace(in.Profile), File: strings.TrimSpace(in.Served), Policy: in.Policy, KeepFile: !in.TakeOut, Gitignore: in.Ignore}
	for _, l := range file.lines {
		if l.Why != "" || values[linePrefix+l.Name] != true {
			continue
		}
		args.Lines = append(args.Lines, l.Name)
		if values[maskPrefix+l.Name] != true {
			args.NoMask = append(args.NoMask, l.Name)
		}
	}
	reply, err := p.importEnv(ctx, file, args)
	if errors.Is(err, errFileChanged) {
		err = pluginsdk.WithReason(contract.ReasonStale, err)
	}
	if err != nil {
		return sdui.Result{}, err
	}
	return replaced(routeImport, sdui.Params{paramNote: p.view.notes.add(reply.words())}), nil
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

func (p *plugin) profileOf(key string) (Profile, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pf, ok := p.profiles[key]
	if !ok {
		return Profile{}, pluginsdk.ErrGone
	}
	return pf, nil
}

func (p *plugin) deleteProfile(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	in, err := pressed[struct {
		Profile string `json:"profile"`
	}](ev)
	if err != nil || in.Profile == "" {
		return sdui.Result{}, errNoObject
	}
	defer p.lockName(in.Profile)()
	pf, err := p.profileOf(in.Profile)
	if err != nil {
		return sdui.Result{}, err
	}
	return popped(), p.dropProfile(ctx, pf)
}

func (p *plugin) profileScreen(_ context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	pf, err := p.profileOf(r.Params[paramProfile])
	if err != nil {
		return sdui.Screen{}, err
	}
	return sdui.Screen{Tree: sdui.Scroll(profileNode(pf, p.all())), Meta: sdui.ScreenMeta{Title: pf.label()}}, nil
}

func (pg page) profileRows() []sdui.Node {
	if len(pg.profiles) == 0 {
		return nil
	}
	items := make([]sdui.Item, 0, len(pg.profiles))
	for _, pf := range pg.profiles {
		items = append(items, sdui.Item{ID: pf.key(), Label: pf.label(), Icon: "doc.text", Caption: count(len(pf.Vars), "value") + " · served as " + pf.File, Detail: pg.profileUse(pf)})
	}
	list := sdui.WithOn(sdui.List("profiles", items, ""), sdui.OnSelect, present(routeProfile, map[string]any{paramProfile: sdui.X("item.id")}))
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

func profileNode(pf Profile, secrets []Secret) sdui.Node {
	command := "cm secrets run --profile " + pf.Name + " -- npm run dev"
	rows := []sdui.Node{
		sheetTitle(pf.label()),
		propertyRow("Served as", sdui.Text(pf.File)),
		propertyRow("Run with", sdui.MonoText(command), sdui.WithCopy(sdui.WithVariant(sdui.Button("copy", "Copy", ""), sdui.VariantGhost), command)),
	}
	stored := map[string]bool{}
	for _, one := range secrets {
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
	drop := sdui.WithOn(sdui.WithVariant(sdui.WithConfirmMessage(sdui.Button("delete", "Delete profile…", ""), "Delete "+pf.label()+"?", "The secrets stay."), sdui.VariantDanger), sdui.OnTap, event(actDeleteProfile, map[string]any{paramProfile: pf.key()}))
	return sdui.VStack(append(rows, propertyRow("", drop), captionRow("The secrets stay."), sdui.HStack(closeButton("Close")))...)
}

func pickNode(found []sdui.Option, looked bool) sdui.Node {
	rows := []sdui.Node{sheetTitle("Import a .env file")}
	path := propertyRow("Path", sdui.WithDrop(sdui.TextField(fieldEnvPath, "", "Drop the file, or type its path")))
	switch {
	case !looked:
		rows = append(rows, propertyRow("File", sdui.MutedText("Looking in your workspaces…")))
	case len(found) > 0:
		options := append(slices.Clone(found), sdui.Option{Value: otherFile, Label: "Another file…"})
		rows = append(rows, propertyRow("File", sdui.Select(fieldEnvFile, options, found[0].Value)), captionRow("Found in your workspaces: "+count(len(found), "file")+". For another one, pick “Another file…”."), showIf(path, is(fieldEnvFile, otherFile)))
	default:
		rows = append(rows, path)
	}
	bar := sdui.HStack(closeButton("Cancel"), submitButton("Read file"))
	return sdui.WithOn(sdui.Form("import/file", append(rows, bar)...), sdui.OnSubmit, sdui.Event(actReadEnv))
}

func (l importLook) node() sdui.Node {
	name := filepath.Base(l.path)
	rows := []sdui.Node{sheetTitle("Import " + filepath.Join(filepath.Base(filepath.Dir(l.path)), name)), sdui.MutedText("Each ticked line becomes a secret. Values are not shown.")}
	for _, line := range l.lines {
		rows = append(rows, line.row())
	}
	take := "Take the lines out of " + name
	if !l.variable {
		take += "; delete it when empty"
	}
	const command = "Agents run a program with it: cm secrets run --profile "
	rows = append(rows, propertyRow("Profile", sdui.TextField(fieldProfile, defaultProfile, defaultProfile)),
		sdui.WithGap(sdui.HStack(sdui.MutedText(""), bound(sdui.MutedText(command+defaultProfile), "text", "'"+command+"' + "+field(fieldProfile))), rowGap),
		propertyRow("Served as", sdui.TextField(fieldServed, name, name)),
		propertyRow("Ask me", sdui.Select(fieldPolicy, policyOptions, policySession)),
		sdui.Checkbox(fieldTakeOut, take, true))
	if !l.ignored {
		rows = append(rows, sdui.Checkbox(fieldIgnore, "Add "+name+" to .gitignore", true))
	}
	bar := sdui.HStack(closeButton("Cancel"), submitButton("Import"))
	return sdui.WithOn(sdui.Form("import/lines", append(rows, bar)...), sdui.OnSubmit, event(actSaveEnv, map[string]any{paramFile: l.path, valueSeen: l.seen}))
}

func (l lookLine) row() sdui.Node {
	shown := clipLine(l.name, maxNameShown)
	if l.why != "" {
		return sdui.WithGap(sdui.HStack(sdui.Text(shown), sdui.MutedText(l.why+", "+staysText), sdui.Spacer()), rowGap)
	}
	cells := []sdui.Node{sdui.Checkbox(linePrefix+l.name, shown, true)}
	if l.note != "" {
		cells = append(cells, sdui.MutedText(l.note))
	}
	on := field(linePrefix + l.name)
	return sdui.WithGap(sdui.HStack(append(cells, sdui.Spacer(), showIf(sdui.MutedText(staysText), "!"+on), showIf(sdui.Checkbox(maskPrefix+l.name, "mask", !l.plain), on))...), rowGap)
}

func (l envLine) note(v plannedVar) string {
	first := importName(l.Name, "", 0)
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
