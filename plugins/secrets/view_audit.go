package main

import (
	"cmp"
	"context"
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

	fieldPath = "path"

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

// auditView names one part of the log; words holds the decisions with a comma between them.
type auditView struct {
	secret  string
	session string
	words   string
	limit   int
}

type auditPage struct {
	records  []Record
	total    int
	leaks    int
	secrets  []string
	sessions []sdui.Option
}

func auditLimit(params sdui.Params) int {
	n, _ := strconv.Atoi(params[paramLimit])
	return max(auditStep, min(n, auditMost))
}

func auditViewOf(params sdui.Params) auditView {
	return auditView{secret: params[paramSecret], session: params[paramSession], words: params[paramDecision], limit: auditLimit(params)}
}

func (v auditView) filter() auditFilter {
	f := auditFilter{Secret: v.secret, Session: v.session}
	if v.words != "" {
		f.words = strings.Split(v.words, ",")
	}
	return f
}

func (l auditPage) more(limit int) int { return min(limit+auditStep, auditMost) }

func (p *plugin) audits(v auditView) (auditPage, bool, error) {
	return p.view.audits.get(p, v, func(context.Context) (auditPage, error) { return p.auditPage(v) })
}

func (p *plugin) auditPage(v auditView) (auditPage, error) {
	var out auditPage
	names, sessions := map[string]bool{}, map[string]bool{}
	leaks := auditFilter{words: []string{wordLeak}}
	var err error
	out.records, out.total, err = p.auditPart(v.filter(), v.limit, func(d dayDigest) {
		out.leaks += d.count(leaks)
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

func (p *plugin) showInAudit(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	name, err := nameOf(ev)
	if err != nil {
		return sdui.Result{}, err
	}
	params := sdui.Params{paramTab: tabAudit, paramSecret: name}
	if ev.Route == routeSettings {
		return replaced(routeSettings, params), nil
	}
	return sdui.Result{}, p.h.ShowPlace(ctx, "", routeSettings, params)
}

func (p *plugin) keepDays(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	in, err := pressed[struct {
		Days string `json:"days"`
	}](ev)
	if err != nil || !slices.ContainsFunc(keepOptions, func(o sdui.Option) bool { return o.Value == in.Days }) {
		return sdui.Result{}, errNoObject
	}
	set, err := p.settings(ctx)
	if err != nil {
		return sdui.Result{}, err
	}
	if set.AuditDays, err = strconv.Atoi(in.Days); err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{}, p.h.StorageSet(ctx, settingsKey, set)
}

// exportFromPage writes the records of the filters that the page of this window had.
func (p *plugin) exportFromPage(_ context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	in, err := pressed[struct {
		Path     string  `json:"path"`
		Secret   *string `json:"secret"`
		Session  *string `json:"session"`
		Decision *string `json:"decision"`
	}](ev)
	if err != nil || in.Secret == nil || in.Session == nil || in.Decision == nil {
		return sdui.Result{}, errNoObject
	}
	view := auditView{secret: *in.Secret, session: *in.Session, words: *in.Decision}
	reply, err := p.export(exportArgs{auditFilter: view.filter(), Path: in.Path})
	if err != nil {
		return sdui.Result{}, err
	}
	note := p.view.notes.add(plural(reply.Records, "record") + " written to " + reply.Path)
	return replaced(routeSettings, sdui.Params{paramTab: tabAudit, paramSecret: *in.Secret, paramSession: *in.Session, paramDecision: *in.Decision, paramNote: note}), nil
}

func (pg page) auditRows() []sdui.Node {
	names := append([]string{}, pg.log.secrets...)
	for _, s := range pg.secrets {
		names = append(names, s.Name)
	}
	slices.Sort(names)
	secrets := []sdui.Option{{Value: "", Label: "All secrets"}}
	for _, name := range slices.Compact(names) {
		secrets = append(secrets, sdui.Option{Value: name, Label: name})
	}
	sessions := append([]sdui.Option{{Value: "", Label: "All sessions"}}, pg.log.sessions...)
	pick := func(id, param string, options []sdui.Option) sdui.Node {
		return sdui.WithOn(sdui.Select(id, options, pg.params[param]), sdui.OnChange, pg.place(map[string]any{param: sdui.X(field(id))}))
	}
	rows := []sdui.Node{sdui.WithGap(sdui.HStack(
		pick("bySecret", paramSecret, secrets), pick("bySession", paramSession, sessions), pick("byDecision", paramDecision, auditWords)), rowGap)}
	limit := auditLimit(pg.params)
	switch left := pg.log.total - len(pg.log.records); {
	case !pg.read:
		rows = append(rows, sdui.MutedText("Reading…"))
	case pg.log.total > 0:
		list := sdui.WithOn(sdui.List("records", auditItems(pg.log.records, pg.now), ""), sdui.OnSelect, present(routeRecord, map[string]any{paramRecord: sdui.X("item.id")}))
		list.Props["focus"] = pg.log.records[0].ID
		rows = append(rows, list)
		if left > 0 && limit >= auditMost {
			rows = append(rows, sdui.MutedText(strconv.Itoa(left)+" older: use a filter or Export"))
		} else if left > 0 {
			rows = append(rows, moreButton(left, pg.place(map[string]any{paramLimit: strconv.Itoa(pg.log.more(limit))})))
		}
	case pg.params[paramSecret] != "" || pg.params[paramSession] != "" || pg.params[paramDecision] != "":
		clear := sdui.WithOn(sdui.WithVariant(sdui.Button("clear", "Clear filters", ""), sdui.VariantSecondary), sdui.OnTap, sdui.Action{Do: sdui.DoReplace, Route: routeSettings, Params: map[string]any{paramTab: tabAudit}})
		rows = append(rows, sdui.EmptyState("No records match these filters.", sdui.EmptyProps{Icon: "line.3.horizontal.decrease", Action: &clear}))
	default:
		rows = append(rows, noRecords(pg.days))
	}
	keep := sdui.WithOn(sdui.Select(actDays, keepOptions, strconv.Itoa(pg.days)), sdui.OnChange, event(actDays, map[string]any{"days": sdui.X(field(actDays))}))
	return append(rows, sdui.SettingRow("Keep", "Not here: uses outside Clubmate, such as your own gh or ssh sign-in.", keep))
}

func moreButton(left int, more sdui.Action) sdui.Node {
	return sdui.HStack(sdui.WithOn(sdui.WithVariant(sdui.Button("more", moreText(left), ""), sdui.VariantGhost), sdui.OnTap, more), sdui.Spacer())
}

func noRecords(days int) sdui.Node {
	return sdui.EmptyState("Each use of a secret shows here for "+strconv.Itoa(days)+" days.", sdui.EmptyProps{Title: "No records yet", Icon: "list.bullet"})
}

func moreText(left int) string {
	return "Show " + strconv.Itoa(min(left, auditStep)) + " more · " + strconv.Itoa(left) + " left"
}

func (pg page) exportButton() sdui.Node {
	button := sdui.WithVariant(sdui.Button("export", "Export…", ""), sdui.VariantSecondary)
	if pg.log.total == 0 {
		return sdui.WithDisabled(button)
	}
	form := sdui.WithOn(sdui.Form("export/form",
		propertyRow("Path", sdui.TextField(fieldPath, "~/Downloads/clubmate-secrets-audit-"+pg.now.Local().Format(time.DateOnly)+auditFileExt, "")),
		captionRow(plural(pg.log.total, "record")+", no values"),
		sdui.HStack(sdui.WithVariant(sdui.Button("export/write", "Export", ""), sdui.VariantPrimary)),
	), sdui.OnSubmit, event(actExport, map[string]any{paramSecret: pg.params[paramSecret], paramSession: pg.params[paramSession], paramDecision: pg.params[paramDecision]}))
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
	rows = append(rows, r.signRows(asSheet)...)
	if asSheet {
		rows = append(rows, sdui.HStack(closeButton("Close")))
	}
	return sdui.VStack(rows...)
}

func (r Record) signRows(short bool) []sdui.Node {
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
			rows = append(rows, copyRow(row.label, row.key, row.text))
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
