package main

import (
	"cmp"
	"context"
	"maps"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/secretsapi"
	"clubmate/plugins/secrets/sign"
)

const (
	tabSecrets = "secrets"
	tabAudit   = "audit"

	actEdit     = "edit"
	actDelete   = "delete"
	actShow     = "showInAudit"
	actKeyWrite = "exportKey"
	actSave     = "save"
	actDays     = "days"
	actExport   = "export"

	actAllowRefused = "allowRefused"
	actDismiss      = "dismiss"
	actRemoveJob    = "removeJob"
	actAllowJob     = "allowJob"

	saveKey  = "cmd+return"
	rowGap   = 8
	saveWait = 2 * time.Minute

	pageText = "Keeps values out of agent transcripts. An agent that tries can still read the Keychain until agent sandboxing is on."
)

var (
	policyChange = map[string]string{policySession: "once per session", policyEach: "every use", policyAuto: "auto"}
	policyWords  = map[string]string{policySession: "per session", policyEach: "every use", policyAuto: "auto"}
	kindWords    = map[string]string{kindHTTP: "API token", kindEnv: "Env value", kindSSH: "SSH key", kindFile: "File", kindSigner: "Signing key", kindReference: "Name only"}
	kindIcons    = map[string]string{kindHTTP: "globe", kindEnv: "terminal", kindSSH: "key", kindFile: "doc", kindSigner: "signature", kindReference: "tag"}
)

// viewState is what the pages show that is not in the storage; what is open, picked or typed is on the client.
type viewState struct {
	mu    sync.Mutex
	uses  map[string]Record
	kept  []secretsapi.KeptNames
	dirty chan struct{}
	notes notes

	audits  reads[auditView, auditPage]
	records reads[string, *Record]
	names   reads[struct{}, []sdui.Option]
	files   reads[struct{}, []sdui.Option]
	looks   reads[string, importLook]
}

type page struct {
	now        time.Time
	secrets    []Secret
	workspaces []pluginsdk.Workspace
	uses       map[string]Record
	kept       []secretsapi.KeptNames
	found      []string
	refused    []jobUse
	standing   []jobUse
	jobs       []job
	profiles   []Profile

	params  sdui.Params
	problem string
	days    int
	log     auditPage
	read    bool
}

func newViewState() viewState {
	return viewState{
		uses: map[string]Record{}, dirty: make(chan struct{}, 1),
		names: reads[struct{}, []sdui.Option]{fresh: readRetry}, files: reads[struct{}, []sdui.Option]{fresh: readRetry}, looks: reads[string, importLook]{fresh: readRetry},
	}
}

// facts is what more than one page shows of the secrets.
func (p *plugin) facts(ctx context.Context) page {
	pg := page{now: p.now(), secrets: p.all()}
	list, err := p.h.ListWorkspaces(ctx)
	logError("read the workspaces", err)
	pg.workspaces = list
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	pg.kept, pg.uses = p.view.kept, maps.Clone(p.view.uses)
	return pg
}

func (p *plugin) settingsScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	pg := p.facts(ctx)
	pg.params, pg.profiles, pg.found = r.Params, p.allProfiles(), foundInEnv(pg.secrets)
	pg.refused, pg.standing, pg.jobs = p.openRefusals(), p.jobUses(standingPrefix), p.jobs.all()
	if r.Params[paramTab] == tabAudit {
		set, err := p.settings(ctx)
		if err != nil {
			return sdui.Screen{}, err
		}
		pg.days = set.AuditDays
		pg.log, pg.read, err = p.audits(auditViewOf(r.Params))
		if err != nil {
			pg.problem = "The audit log was not read. Restart the plugin with the button above."
		}
	} else if p.jobs.age() > jobsOld {
		go p.readJobs(p.bg, false)
	}
	return sdui.Screen{Tree: pg.node(p.view.notes.get(r.Params[paramNote])), Meta: sdui.ScreenMeta{Title: "Secrets"}}, nil
}

// place is this page with one thing of it changed: what is picked is in the address of the page, so each window has its own.
func (pg page) place(change map[string]any) sdui.Action {
	params := map[string]any{}
	for _, name := range []string{paramTab, paramSecret, paramSession, paramDecision} {
		if v := pg.params[name]; v != "" {
			params[name] = v
		}
	}
	for name, value := range change {
		params[name] = value
	}
	return sdui.Action{Do: sdui.DoReplace, Route: routeSettings, Params: params}
}

func present(route string, params map[string]any) sdui.Action {
	return sdui.Action{Do: sdui.DoPresent, Route: route, Params: params}
}

func (pg page) node(note string) sdui.Node {
	rows := []sdui.Node{pg.top()}
	if pg.problem != "" {
		rows = append(rows, sdui.WithTone(sdui.Text(pg.problem), "danger"))
	}
	if note != "" {
		rows = append(rows, sdui.MutedText(note))
	}
	if pg.params[paramTab] == tabAudit {
		rows = append(rows, pg.auditRows()...)
	} else {
		rows = append(rows, pg.secretRows()...)
	}
	return sdui.WithGap(sdui.VStack(rows...), 12)
}

func (pg page) top() sdui.Node {
	tab := cmp.Or(pg.params[paramTab], tabSecrets)
	tabs := sdui.WithOn(sdui.WithSegmented(sdui.Tabs("tabs", []sdui.Item{{ID: tabSecrets, Label: "Secrets"}, {ID: tabAudit, Label: "Audit"}}, tab)), sdui.OnSelect, sdui.Action{Do: sdui.DoReplace, Route: routeSettings, Params: map[string]any{paramTab: sdui.X("item.id")}})
	row := []sdui.Node{tabs, sdui.Spacer()}
	switch {
	case tab == tabAudit:
		return sdui.WithGap(sdui.HStack(append(row, pg.exportButton())...), rowGap)
	case len(pg.secrets) == 0:
		row = append(row, importButton(), sdui.WithVariant(addButton("add"), sdui.VariantSecondary))
	default:
		row = append(row, importButton(), addButton("add"))
	}
	return sdui.WithGap(sdui.HStack(row...), rowGap)
}

func importButton() sdui.Node {
	return sdui.WithOn(sdui.WithVariant(sdui.Button("importEnv", "Import .env…", ""), sdui.VariantSecondary), sdui.OnTap, present(routeImport, nil))
}

func addButton(id string) sdui.Node {
	return sdui.WithOn(sdui.WithVariant(sdui.Button(id, "Add secret…", ""), sdui.VariantPrimary), sdui.OnTap, present(routeEdit, nil))
}

func (pg page) secretRows() []sdui.Node {
	note := pageText
	if runtime.GOOS == "linux" {
		note = "Clubmate encrypts stored values with the service key. Processes running as the same user can still read them."
	}
	rows := []sdui.Node{sdui.MutedText(note)}
	if len(pg.secrets) == 0 {
		add := addButton("addFirst")
		return append(append(rows, sdui.EmptyState("Add a token or a key. Agents use it by name and never see the value.", sdui.EmptyProps{Title: "No secrets yet", Icon: "key", Action: &add})), append(pg.foundRows(), pg.profileRows()...)...)
	}
	rows = append(rows, pg.refusedRows()...)
	items := make([]sdui.Item, 0, len(pg.secrets))
	for _, s := range pg.secrets {
		items = append(items, pg.item(s))
	}
	list := sdui.WithOn(sdui.List("secrets", items, ""), sdui.OnSelect, present(routeEdit, map[string]any{paramName: sdui.X("item.id")}))
	list.Props["focus"] = items[0].ID
	list.Props["filter"] = map[string]any{"placeholder": "Filter secrets", "minRows": 8}
	return slices.Concat(rows, []sdui.Node{list}, pg.foundRows(), pg.profileRows(), pg.jobRows())
}

func (pg page) item(s Secret) sdui.Item {
	facts := []string{kindWords[s.Kind]}
	switch {
	case s.Kind == kindReference:
		facts = append(facts, s.Target)
	case s.Kind == kindHTTP:
		facts = append(facts, s.HTTP.host())
		if len(s.HTTP.Methods) > 0 {
			facts = append(facts, strings.Join(s.HTTP.Methods, ", "))
		}
	case s.Kind == kindSigner:
		facts = append(facts, slices.DeleteFunc([]string{sign.Name(s.Algorithm), shortAddress(s.Address), s.Rules.short()}, func(t string) bool { return t == "" })...)
	case s.Kind == kindSSH:
		facts = append(facts, "for "+strings.Join(s.Hosts, ", "))
	case s.Kind == kindFile:
		facts = append(facts, "its path goes to "+s.Env)
	case len(s.Programs) == 0:
		facts = append(facts, "any program")
	default:
		facts = append(facts, strings.Join(s.Programs, ", "))
	}
	if label := pg.keeper(s.Env); label != "" && s.Env != "" {
		facts = append(facts, label+" keeps it for its own sign-in")
	}
	if scope := pg.scopeWords(s.Scope); scope != "" {
		facts = append(facts, scope)
	}
	detail := pg.lastUse(s)
	if s.Kind == kindSigner {
		detail = s.Rules.policy() + " · " + detail
	} else if s.Kind != kindReference {
		detail = policyWords[s.Policy] + " · " + detail
	}
	item := sdui.Item{
		ID: s.Name, Label: s.Name, Icon: kindIcons[s.Kind], Caption: strings.Join(facts, " · "), Detail: detail,
		Menu: []sdui.MenuEntry{
			{Action: actEdit, Label: "Edit…"},
			{Action: actShow, Label: "Show in Audit"},
			{Action: actDelete, Label: "Delete…", Divider: true, Destructive: true, Confirm: "Delete " + s.Name + "? " + s.deleteWords()},
		},
	}
	if s.Kind == kindSigner && len(rulesFormats(s.Algorithm)) > 0 {
		item.Menu = slices.Insert(item.Menu, 1, sdui.MenuEntry{Action: actRules, Label: "Rules…"})
	}
	if s.short() {
		item.Badge, item.Tone = "short", "warning"
	}
	return item
}

func (s Secret) deleteWords() string {
	if s.Kind == kindSigner {
		return "Agents lose it at once. Without a copy of the key you lose what its address holds."
	}
	return "Agents lose it at once. The value cannot be brought back."
}

func (s Secret) short() bool { return s.Kind != kindReference && s.Short && !s.NoMask }

func (pg page) scopeWords(scope []string) string {
	if len(scope) == 0 {
		return ""
	}
	name := pg.workspaceName(scope[0])
	if name == "" {
		return "only " + strconv.Itoa(len(scope)) + " chosen"
	}
	if len(scope) == 1 {
		return "only " + name
	}
	return "only " + name + " + " + strconv.Itoa(len(scope)-1)
}

func (pg page) workspaceName(id string) string {
	i := slices.IndexFunc(pg.workspaces, func(w pluginsdk.Workspace) bool { return w.ID == id })
	if i < 0 {
		return ""
	}
	return pg.workspaces[i].Name
}

func (pg page) lastUse(s Secret) string {
	r, ok := pg.uses[s.Name]
	if !ok || r.At.Before(s.Created) {
		return "never used"
	}
	return ago(r.At, pg.now)
}

func (p *plugin) loadUses() {
	uses := map[string]Record{}
	err := p.scanAudit(auditFilter{}, func(r Record) error {
		if _, ok := uses[r.Secret]; !ok && r.used() {
			uses[r.Secret] = r
		}
		return nil
	})
	logError("read the last uses", err)
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	for name, r := range uses {
		if now, ok := p.view.uses[name]; !ok || now.At.Before(r.At) {
			p.view.uses[name] = r
		}
	}
}

func (p *plugin) noteUse(r Record) {
	if r.used() {
		p.view.mu.Lock()
		p.view.uses[r.Secret] = r
		p.view.mu.Unlock()
	}
	p.redraw()
}

func (r Record) used() bool {
	return r.Decision == decisionAllowed && r.Mode != modeChange && r.Mode != modeLeak
}

func ago(at, now time.Time) string {
	d := now.Sub(at)
	days := int(d / (24 * time.Hour))
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + " min ago"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + " h ago"
	case days == 1:
		return "yesterday"
	case days < 30:
		return strconv.Itoa(days) + " d ago"
	}
	return at.Local().Format("2 Jan 2006")
}

func propertyRow(key string, controls ...sdui.Node) sdui.Node {
	return sdui.WithGap(sdui.HStack(append([]sdui.Node{sdui.MutedText(key)}, controls...)...), rowGap)
}

func captionRow(text string) sdui.Node { return propertyRow("", sdui.MutedText(text)) }
