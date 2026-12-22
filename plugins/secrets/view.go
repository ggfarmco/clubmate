package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	settingsSlot = "secrets.settings"

	tabSecrets = "secrets"
	tabAudit   = "audit"

	actTab      = "tab"
	actAdd      = "add"
	actOpen     = "open"
	actDelete   = "delete"
	actShow     = "showInAudit"
	actKind     = "kind"
	actAsk      = "ask"
	actWorks    = "works"
	actSent     = "sent"
	actReplace  = "replace"
	actKeep     = "keepValue"
	actKeyMode  = "keyMode"
	actKeyFrom  = "keyFrom"
	actKeyAlg   = "keyAlgorithm"
	actKeyOpen  = "exportKeyForm"
	actKeyWrite = "exportKey"
	actSave     = "save"
	actCancel   = "cancel"
	actBySecret = "bySecret"
	actBySess   = "bySession"
	actByWhat   = "byDecision"
	actClear    = "clearFilters"
	actRecord   = "record"
	actDays     = "days"
	actExport   = "export"

	actAllowRefused = "allowRefused"
	actDismiss      = "dismiss"
	actRemoveJob    = "removeJob"
	actJobForm      = "jobForm"
	actAllowJob     = "allowJob"

	saveKey = "cmd+return"
	rowGap  = 8

	renderWait  = 5 * time.Second
	renderEvery = time.Minute
	saveWait    = 2 * time.Minute

	pageText = "Keeps values out of agent transcripts. An agent that tries can still read the Keychain until agent sandboxing is on."
)

var (
	errBadEvent = errors.New("the Secrets page changed, try again")

	policyChange = map[string]string{policySession: "once per session", policyEach: "every use", policyAuto: "auto"}
	policyWords  = map[string]string{policySession: "per session", policyEach: "every use", policyAuto: "auto"}
	kindWords    = map[string]string{kindHTTP: "API token", kindEnv: "Env value", kindSSH: "SSH key", kindFile: "File", kindSigner: "Signing key", kindReference: "Name only"}
	kindIcons    = map[string]string{kindHTTP: "globe", kindEnv: "terminal", kindSSH: "key", kindFile: "doc", kindSigner: "signature", kindReference: "tag"}
)

type viewState struct {
	mu      sync.Mutex
	tab     string
	focus   string
	problem string
	note    string
	sheet   *sheet
	sheets  int
	rules   *rulesForm
	audit   auditView
	uses    map[string]Record
	kept    []secretsapi.KeptNames

	jobForm    bool
	jobProblem string

	renderMu sync.Mutex
	drawn    []byte
	dirty    chan struct{}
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
	jobForm    bool
	jobProblem string

	tab     string
	focus   string
	problem string
	note    string
	sheet   *sheet
	rules   *rulesForm
	ruled   bool
	today   map[string]string
	audit   auditView
	log     auditPage
}

type uiAction func(ctx context.Context, ev pluginsdk.UIEvent) error

func newViewState() viewState {
	return viewState{tab: tabSecrets, uses: map[string]Record{}, dirty: make(chan struct{}, 1), audit: auditView{limit: auditStep}}
}

func (p *plugin) uiEvent(ctx context.Context, ev pluginsdk.UIEvent) (any, error) {
	select {
	case <-p.ready:
	case <-ctx.Done():
		return nil, errNotReady
	}
	if ev.Slot == auditSidebar || ev.Slot == auditMain {
		return nil, p.trailEvent(ctx, ev)
	}
	if ev.Agent || ev.Caller != "" || ev.Device != "" || ev.Via != "" && ev.Via != viaCore {
		return nil, errUserOnly
	}
	act, ok := p.uiActions()[ev.Action]
	if ev.Slot != settingsSlot || !ok {
		return nil, fmt.Errorf("unknown action %q", ev.Action)
	}
	p.view.mu.Lock()
	p.view.problem, p.view.note = "", ""
	p.view.mu.Unlock()
	err := act(ctx, ev)
	p.render(ctx)
	return nil, err
}

func (p *plugin) uiActions() map[string]uiAction {
	return map[string]uiAction{
		actTab:      p.onView(func(v *viewState, tab string) { v.tab, v.sheet, v.rules = tab, nil, nil }),
		actAdd:      p.openAdd,
		actImport:   p.openImport,
		actOpen:     p.openEdit,
		actDelete:   p.deleteFromPage,
		actShow:     p.showInAudit,
		actKind:     p.pickKind,
		actAsk:      p.onSheet(func(s *sheet, v string) { s.draft.policy = v }),
		actWorks:    p.onSheet(func(s *sheet, v string) { s.draft.works = v }),
		actSent:     p.onSheet(func(s *sheet, v string) { s.draft.sent = v }),
		actReplace:  p.onSheet(func(s *sheet, _ string) { s.replace = true }),
		actKeep:     p.onSheet(func(s *sheet, _ string) { s.replace = false }),
		actKeyMode:  p.onSheet((*sheet).pickMode),
		actKeyFrom:  p.onSheet((*sheet).pickFrom),
		actKeyAlg:   p.onSheet((*sheet).pickAlgorithm),
		actKeyOpen:  p.openKeyExport,
		actKeyWrite: p.exportFromSheet,
		actSave:     p.saveSheet,
		actCancel:   p.closeSheet,
		actBySecret: p.onView(func(v *viewState, name string) { v.audit = v.audit.with(func(a *auditView) { a.secret = name }) }),
		actBySess:   p.onView(func(v *viewState, id string) { v.audit = v.audit.with(func(a *auditView) { a.session = id }) }),
		actByWhat:   p.onView(func(v *viewState, d string) { v.audit = v.audit.with(func(a *auditView) { a.decision = d }) }),
		actClear:    p.onView(func(v *viewState, _ string) { v.audit = auditView{limit: auditStep} }),
		actRecord:   p.openRecord,
		actDays:     p.keepDays,
		actExport:   p.exportFromPage,

		actAllowRefused: p.allowRefused,
		actDismiss:      p.dismissRefused,
		actRemoveJob:    p.removeJob,
		actJobForm:      p.openJobForm,
		actAllowJob:     p.allowFromForm,

		actImportEnv:     p.openImportEnv,
		actPickEnv:       p.onSheet(func(s *sheet, v string) { s.pickFile(v) }),
		actTickEnv:       p.tickEnv,
		actReadEnv:       p.readEnv,
		actSaveEnv:       p.saveEnv,
		actOpenProfile:   p.openProfile,
		actDeleteProfile: p.deleteProfile,

		actRules:       p.openRules,
		actRulesFormat: p.onRules((*rulesForm).tick),
		actAddAsset:    p.onRules((*rulesForm).add),
		actDropAsset:   p.onRules((*rulesForm).drop),
		actSaveRules:   p.saveRulesPage,
		actCloseRules:  p.closeRules,
	}
}

func (p *plugin) onView(change func(v *viewState, value string)) uiAction {
	return func(_ context.Context, ev pluginsdk.UIEvent) error {
		p.view.mu.Lock()
		defer p.view.mu.Unlock()
		change(&p.view, textOf(ev.Value))
		return nil
	}
}

func (p *plugin) renderLoop(ctx context.Context) {
	p.loadUses()
	t := time.NewTicker(renderEvery)
	defer t.Stop()
	for {
		p.render(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-p.view.dirty:
		}
	}
}

func (p *plugin) redraw() {
	select {
	case p.view.dirty <- struct{}{}:
	default:
	}
}

func (p *plugin) render(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, renderWait)
	defer cancel()
	p.view.renderMu.Lock()
	defer p.view.renderMu.Unlock()
	node := p.page(ctx).node()
	raw, err := json.Marshal(node)
	if err != nil {
		logError("draw the Secrets page", err)
		return
	}
	if bytes.Equal(raw, p.view.drawn) {
		return
	}
	if _, err := p.h.Render(ctx, "", settingsSlot, node); err != nil {
		logError("draw the Secrets page", err)
		return
	}
	p.view.drawn = raw
}

func (p *plugin) page(ctx context.Context) page {
	pg := page{now: p.now(), secrets: p.all(), profiles: p.allProfiles()}
	list, err := p.h.ListWorkspaces(ctx)
	logError("read the workspaces", err)
	pg.workspaces = list
	pg.found = foundInEnv(pg.secrets)
	pg.refused, pg.standing, pg.jobs = p.openRefusals(), p.jobUses(standingPrefix), p.jobs.all()
	v := &p.view
	v.mu.Lock()
	pg.kept, pg.jobForm, pg.jobProblem = v.kept, v.jobForm, v.jobProblem
	pg.tab, pg.focus, pg.problem, pg.note, pg.audit = v.tab, v.focus, v.problem, v.note, v.audit
	pg.uses = make(map[string]Record, len(v.uses))
	for name, r := range v.uses {
		pg.uses[name] = r
	}
	if v.sheet != nil {
		pg.sheet = v.sheet.clone()
	}
	if v.rules != nil {
		pg.rules = v.rules.clone()
	}
	v.mu.Unlock()
	if pg.rules != nil {
		s, _, _ := p.secret(ctx, pg.rules.key)
		pg.ruled = !s.Rules.empty()
		pg.today, err = p.signedToday(ctx, pg.rules.key)
		logError("read the day count", err)
	}
	if pg.tab == tabAudit {
		pg.log, err = p.auditPage(ctx, pg.audit)
		if err != nil {
			logError("read the audit for the page", err)
			pg.problem = "The audit log was not read. Restart the plugin with the button above."
		}
	}
	return pg
}

func (pg page) node() sdui.Node {
	if pg.rules != nil {
		return pg.rulesNode()
	}
	rows := []sdui.Node{pg.top()}
	if pg.problem != "" {
		rows = append(rows, sdui.WithTone(sdui.Text(pg.problem), "danger"))
	}
	if pg.note != "" {
		rows = append(rows, sdui.MutedText(pg.note))
	}
	if pg.tab == tabAudit {
		rows = append(rows, pg.auditRows()...)
	} else {
		rows = append(rows, pg.secretRows()...)
	}
	switch {
	case pg.sheet != nil:
		rows = append(rows, pg.sheetNode())
	case pg.audit.record != "" && pg.tab == tabAudit:
		if r, ok := pg.log.record(pg.audit.record); ok {
			rows = append(rows, recordView(r, pg.workspaceName(r.Workspace), pg.now, true))
		}
	}
	return sdui.WithGap(sdui.VStack(rows...), 12)
}

func (pg page) top() sdui.Node {
	tabs := sdui.WithSegmented(sdui.WithAction(sdui.Tabs("tabs", []sdui.Item{{ID: tabSecrets, Label: "Secrets"}, {ID: tabAudit, Label: "Audit"}}, pg.tab), actTab))
	button := addButton("add")
	switch {
	case pg.tab == tabAudit:
		button = pg.exportButton()
	case len(pg.secrets) == 0:
		button = sdui.WithVariant(button, sdui.VariantSecondary)
	}
	row := []sdui.Node{tabs, sdui.Spacer()}
	if pg.tab != tabAudit {
		row = append(row, sdui.WithVariant(sdui.WithAction(sdui.Button("importEnv", "Import .env…", ""), actImportEnv), sdui.VariantSecondary))
	}
	return sdui.WithGap(sdui.HStack(append(row, button)...), rowGap)
}

func addButton(id string) sdui.Node {
	return sdui.WithVariant(sdui.WithAction(sdui.Button(id, "Add secret…", ""), actAdd), sdui.VariantPrimary)
}

func (pg page) secretRows() []sdui.Node {
	rows := []sdui.Node{sdui.MutedText(pageText)}
	if len(pg.secrets) == 0 {
		add := addButton("addFirst")
		return append(append(rows, sdui.EmptyState("Add a token or a key. Agents use it by name and never see the value.", sdui.EmptyProps{Title: "No secrets yet", Icon: "key", Action: &add})), append(pg.foundRows(), pg.profileRows()...)...)
	}
	rows = append(rows, pg.refusedRows()...)
	items := make([]sdui.Item, 0, len(pg.secrets))
	focus := pg.secrets[0].Name
	for _, s := range pg.secrets {
		items = append(items, pg.item(s))
		if s.Name == pg.focus {
			focus = s.Name
		}
	}
	list := sdui.WithAction(sdui.List("secrets", items, ""), actOpen)
	list.Props["focus"] = focus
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
			{Action: actOpen, Label: "Edit…"},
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

func textOf(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

func propertyRow(key string, controls ...sdui.Node) sdui.Node {
	return sdui.WithGap(sdui.HStack(append([]sdui.Node{sdui.MutedText(key)}, controls...)...), rowGap)
}

func captionRow(text string) sdui.Node { return propertyRow("", sdui.MutedText(text)) }
