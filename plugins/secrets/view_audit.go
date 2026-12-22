package main

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/secrets/sign"
)

const (
	auditStep     = 50
	auditMost     = 1000
	auditSessions = 50

	moreRow    = "more"
	recordForm = "record/"
	fieldPath  = "path"

	wordChanged = "changed"
	wordLeak    = "leak seen"
)

var (
	auditWords = []sdui.Option{
		{Value: "", Label: "Every decision"},
		{Value: decisionAllowed, Label: "Allowed"},
		{Value: decisionDenied, Label: "Denied"},
		{Value: decisionRefused, Label: "Refused"},
		{Value: wordLeak, Label: "Leak seen"},
		{Value: wordChanged, Label: "Changed"},
	}
	keepOptions = []sdui.Option{{Value: "30", Label: "30 days"}, {Value: "90", Label: "90 days"}, {Value: "365", Label: "1 year"}}
	modeIcons   = map[string]string{modeProxy: "globe", modeRun: "terminal", modeSign: "signature", modeFetch: "arrow.down", modeChange: "pencil", modeLeak: "eye"}
	modeWords   = map[string]string{modeProxy: "Request", modeRun: "Command", modeSign: "Signature", modeFetch: "Read by a plugin", modeChange: "Change", modeLeak: "Transcript"}
	callerWords = map[string]string{callerUser: "You", callerTerminal: "User terminal", callerTest: "Test run", callerVoice: "Voice plugin"}
	whyWords    = map[string]string{
		whyOnce:         "Allowed once by you",
		whySession:      "Allowed by the grant of this session",
		whyAlways:       "Allowed, it never asks",
		whyUserTerminal: "Allowed, a terminal of the user",
		whyUserTest:     "Allowed, a test run of the user",
		whyHook:         "Allowed by your hook",
		whyHookRefuse:   "Refused by your hook",
	}
	deviceWords = map[string]string{"mac": "Mac", "phone": "iPhone"}
)

type auditView struct {
	secret   string
	session  string
	decision string
	limit    int
	record   string
}

type auditPage struct {
	records  []Record
	total    int
	secrets  []string
	sessions []sdui.Option
	days     int
}

func (v auditView) with(change func(*auditView)) auditView {
	v.limit, v.record = auditStep, ""
	change(&v)
	return v
}

func (v auditView) filter() auditFilter {
	f := auditFilter{Secret: v.secret, Session: v.session}
	if v.decision != "" {
		f.words = []string{v.decision}
	}
	return f
}

func (v auditView) filtered() bool { return v.secret != "" || v.session != "" || v.decision != "" }

func (l auditPage) record(id string) (Record, bool) {
	i := slices.IndexFunc(l.records, func(r Record) bool { return r.ID == id })
	if i < 0 {
		return Record{}, false
	}
	return l.records[i], true
}

func (p *plugin) auditPage(ctx context.Context, v auditView) (auditPage, error) {
	set, err := p.settings(ctx)
	if err != nil {
		return auditPage{}, err
	}
	out := auditPage{days: set.AuditDays}
	names, sessions := map[string]bool{}, map[string]bool{}
	for _, s := range p.all() {
		names[s.Name] = true
	}
	out.records, out.total, err = p.auditPart(v.filter(), v.limit, func(d dayDigest) {
		for k := range d.counts {
			names[k.secret] = true
		}
		for _, o := range d.sessions {
			if !sessions[o.Value] && (len(sessions) < auditSessions || o.Value == v.session) {
				sessions[o.Value] = true
				out.sessions = append(out.sessions, o)
			}
		}
	})
	out.secrets = slices.Sorted(maps.Keys(names))
	return out, err
}

func (r Record) sessionOption() sdui.Option {
	return sdui.Option{Value: r.Session, Label: cmp.Or(r.SessionTitle, r.Session)}
}

func (p *plugin) showInAudit(_ context.Context, ev pluginsdk.UIEvent) error {
	name := textOf(ev.Value)
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	if s := p.view.sheet; name == "" && s != nil && s.edit != nil && strings.HasPrefix(ev.NodeID, s.id) {
		name = s.edit.Name
	}
	if name == "" {
		return errBadEvent
	}
	p.view.tab, p.view.sheet, p.view.audit = tabAudit, nil, auditView{secret: name, limit: auditStep}
	return nil
}

func (p *plugin) openRecord(_ context.Context, ev pluginsdk.UIEvent) error {
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	if id := textOf(ev.Value); id != moreRow {
		p.view.audit.record = id
		return nil
	}
	p.view.audit.limit = min(p.view.audit.limit+auditStep, auditMost)
	return nil
}

func (p *plugin) keepDays(ctx context.Context, ev pluginsdk.UIEvent) error {
	text := textOf(ev.Value)
	if !slices.ContainsFunc(keepOptions, func(o sdui.Option) bool { return o.Value == text }) {
		return errBadEvent
	}
	set, err := p.settings(ctx)
	if err != nil {
		return err
	}
	if set.AuditDays, err = strconv.Atoi(text); err != nil {
		return err
	}
	return p.h.StorageSet(ctx, settingsKey, set)
}

func (p *plugin) exportFromPage(_ context.Context, ev pluginsdk.UIEvent) error {
	var values map[string]any
	if json.Unmarshal(ev.Value, &values) != nil {
		return errBadEvent
	}
	p.view.mu.Lock()
	f := p.view.audit.filter()
	p.view.mu.Unlock()
	reply, err := p.export(exportArgs{auditFilter: f, Path: textIn(values, fieldPath)})
	if err != nil {
		return err
	}
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	p.view.note = plural(reply.Records, "record") + " written to " + reply.Path
	return nil
}

func (pg page) auditRows() []sdui.Node {
	secrets := []sdui.Option{{Value: "", Label: "All secrets"}}
	for _, name := range pg.log.secrets {
		secrets = append(secrets, sdui.Option{Value: name, Label: name})
	}
	sessions := append([]sdui.Option{{Value: "", Label: "All sessions"}}, pg.log.sessions...)
	rows := []sdui.Node{sdui.WithGap(sdui.HStack(
		sdui.WithAction(sdui.Select("bySecret", secrets, pg.audit.secret), actBySecret),
		sdui.WithAction(sdui.Select("bySession", sessions, pg.audit.session), actBySess),
		sdui.WithAction(sdui.Select("byDecision", auditWords, pg.audit.decision), actByWhat),
	), rowGap)}
	switch {
	case pg.log.total > 0:
		items := auditItems(pg.log.records, pg.now)
		if left := pg.log.total - len(pg.log.records); left > 0 {
			items = append(items, moreItem(left, pg.audit.limit))
		}
		list := sdui.WithAction(sdui.List("records", items, ""), actRecord)
		list.Props["focus"] = cmp.Or(pg.audit.record, pg.log.records[0].ID)
		rows = append(rows, list)
	case pg.audit.filtered():
		clear := sdui.WithVariant(sdui.WithAction(sdui.Button("clear", "Clear filters", ""), actClear), sdui.VariantSecondary)
		rows = append(rows, sdui.EmptyState("No records match these filters.", sdui.EmptyProps{Icon: "line.3.horizontal.decrease", Action: &clear}))
	default:
		rows = append(rows, noRecords(pg.log.days))
	}
	keep := sdui.WithAction(sdui.Select(actDays, keepOptions, strconv.Itoa(pg.log.days)), actDays)
	return append(rows, sdui.SettingRow("Keep", "Not here: uses outside Clubmate, such as your own gh or ssh sign-in.", keep))
}

func noRecords(days int) sdui.Node {
	return sdui.EmptyState("Each use of a secret shows here for "+strconv.Itoa(days)+" days.", sdui.EmptyProps{Title: "No records yet", Icon: "list.bullet"})
}

func moreItem(left, limit int) sdui.Item {
	if limit >= auditMost {
		return sdui.Item{ID: "end", Label: strconv.Itoa(left) + " older: use a filter or Export", Section: true}
	}
	return sdui.Item{ID: moreRow, Label: moreText(left), Faint: true}
}

func moreText(left int) string {
	return "Show " + strconv.Itoa(min(left, auditStep)) + " more · " + strconv.Itoa(left) + " left"
}

func (pg page) exportButton() sdui.Node {
	form := sdui.WithAction(sdui.Form("export/form",
		propertyRow("Path", sdui.TextField(fieldPath, "~/Downloads/clubmate-secrets-audit-"+pg.now.Local().Format(time.DateOnly)+auditFileExt, "")),
		captionRow(plural(pg.log.total, "record")+", no values"),
		sdui.HStack(sdui.WithVariant(sdui.Button("export/write", "Export", ""), sdui.VariantPrimary)),
	), actExport)
	button := sdui.WithVariant(sdui.WithAction(sdui.Button("export", "Export…", ""), "openExport"), sdui.VariantSecondary)
	if pg.log.total == 0 {
		return sdui.WithDisabled(button)
	}
	return sdui.WithPopover(button, form)
}

func auditItems(records []Record, now time.Time) []sdui.Item {
	var items []sdui.Item
	day := ""
	for _, r := range records {
		if d := r.At.Local().Format(time.DateOnly); d != day {
			day = d
			items = append(items, sdui.Item{ID: "day/" + d, Label: dayWord(r.At, now), Section: true})
		}
		items = append(items, r.item())
	}
	return items
}

func (r Record) item() sdui.Item {
	caption := r.who()
	for _, more := range []string{r.what(), r.refusal()} {
		if more != "" {
			caption += " · " + more
		}
	}
	item := sdui.Item{ID: r.ID, Label: r.Secret, Icon: modeIcons[r.Mode], Caption: caption, Detail: r.word() + " · " + r.At.Local().Format("15:04")}
	switch {
	case r.Mode == modeLeak:
		item.Tone = "danger"
	case r.Decision == decisionRefused && r.Why == whyNoGrant:
		item.Tone = "warning"
	}
	return item
}

func recordView(r Record, workspace string, now time.Time, asSheet bool) sdui.Node {
	who := r.who()
	if workspace != "" {
		who += " · " + workspace
	}
	rows := []sdui.Node{sheetTitle(r.Secret)}
	for _, row := range []struct {
		key  string
		text string
	}{
		{"When", dayWord(r.At, now) + " " + r.At.Local().Format("15:04:05")},
		{"Who", who},
		{"How", r.how()},
		{"What", r.what()},
		{"Decision", r.decision()},
		{"Hook", r.hook()},
		{"Result", r.Result},
		{"Took", took(r.DurationMS)},
	} {
		switch {
		case row.text == "":
		case row.key == "What":
			rows = append(rows, propertyRow(row.key, sdui.BlockText(row.text)))
		default:
			rows = append(rows, propertyRow(row.key, sdui.Text(row.text)))
		}
	}
	id := recordForm + r.ID
	rows = append(rows, r.signRows(id, asSheet)...)
	if !asSheet {
		return sdui.Form(id, rows...)
	}
	shut := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/close", "Close", ""), actCancel), sdui.VariantSecondary)
	form := sdui.Form(id, append(rows, sdui.HStack(shut))...)
	form.Props = map[string]any{"sheet": true}
	return form
}

func (r Record) signRows(id string, short bool) []sdui.Node {
	if r.Sign == nil {
		return nil
	}
	var rows []sdui.Node
	if details := summaryText(r.Sign.Summary); details != "" {
		rows = append(rows, propertyRow("Content", sdui.BlockText(details)))
	}
	for _, row := range []struct{ label, key, text string }{
		{"Payload hash", "hash", r.Sign.PayloadHash},
		{"Signature", "signature", r.Sign.Signature},
		{"Transaction", "tx", r.Sign.TxHash},
	} {
		switch {
		case row.text == "":
		case short:
			rows = append(rows, copyRow(id, row.label, row.key, row.text))
		default:
			rows = append(rows, propertyRow(row.label, sdui.BlockText(row.text)))
		}
	}
	return rows
}

func (r Record) how() string {
	mode := cmp.Or(modeWords[r.Mode], r.Mode)
	if r.Sign != nil {
		mode += " · " + sign.FormatName(r.Sign.Format)
	}
	return mode
}

func (r Record) word() string {
	switch r.Mode {
	case modeChange:
		return wordChanged
	case modeLeak:
		return wordLeak
	}
	return r.Decision
}

func (r Record) who() string {
	if r.Session != "" {
		return cmp.Or(r.SessionTitle, r.Session)
	}
	return cmp.Or(callerWords[r.Caller], r.Caller)
}

func (r Record) what() string {
	switch r.Mode {
	case modeChange:
		return cmp.Or(r.Target, r.Decision)
	}
	return r.Target
}

func (r Record) refusal() string {
	if r.Decision != decisionRefused {
		return ""
	}
	return r.Why
}

func (r Record) decision() string {
	text := ""
	switch {
	case r.Mode == modeChange || r.Mode == modeLeak:
		return ""
	case r.Decision == decisionDenied:
		text = "Denied by you"
	case r.Decision == decisionRefused:
		text = cmp.Or(whyWords[r.Why], "Refused: "+r.Why)
	default:
		text = cmp.Or(whyWords[r.Why], strings.TrimSuffix("Allowed: "+r.Why, ": "))
	}
	if device := cmp.Or(deviceWords[r.Device], r.Device); device != "" {
		text += " · " + device
	}
	return text
}

func (r Record) hook() string {
	if r.HookHash == "" {
		return r.Reason
	}
	return strings.TrimPrefix(r.Reason+" · script "+r.HookHash[:min(8, len(r.HookHash))], " · ")
}

func took(ms int64) string {
	switch {
	case ms == 0:
		return ""
	case ms < 1000:
		return strconv.FormatInt(ms, 10) + " ms"
	}
	return (time.Duration(ms) * time.Millisecond).Round(100 * time.Millisecond).String()
}

func dayWord(at, now time.Time) string {
	at, now = at.Local(), now.Local()
	switch at.Format(time.DateOnly) {
	case now.Format(time.DateOnly):
		return "Today"
	case now.AddDate(0, 0, -1).Format(time.DateOnly):
		return "Yesterday"
	}
	return at.Format("2 Jan 2006")
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}
