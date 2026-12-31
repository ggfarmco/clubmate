package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/metrics"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/plural"
	"clubmate/plugins/internal/relayaddr"
)

const (
	routeSettings = "metrics.settings"
	actionShare   = "share"
	openReport    = "open-report"
	previewLines  = 400
	previewShown  = 10
	policyURL     = "https://github.com/ggfarmco/clubmate/blob/main/docs/privacy-mac.md"
	shareWords    = "telemetry analytics tracking usage diagnostics statistics privacy"

	shareCaption = "Share daily counts and timings for app starts, screens, clicks and keystrokes with Clubmate’s developers. No text or key names. Sent data stays on the server for up to 90 days. You can’t delete it sooner."
	devCaption   = "Measurements stay on this Mac. Only release builds can send them."
	noDayYet     = "No full day of use yet"
)

type dayPreview struct {
	Day   string
	Body  string
	State string
}

type settingsView struct {
	Sends   bool
	Share   sharing
	Preview dayPreview
	Report  *reportConfig
	Machine machine
	Host    string
	Now     time.Time
}

func (a *app) addRoutes(h *pluginsdk.Host) {
	h.Route(routeSettings, func(context.Context, pluginsdk.ScreenRequest) (sdui.Screen, error) { return a.settings(), nil })
	h.On(routeSettings, actionShare, a.pressShare)
}

func (a *app) pressShare(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	if !ev.IsOwnerHere() {
		return sdui.Result{}, errUserOnly
	}
	var in struct {
		On *bool `json:"on"`
	}
	if err := json.Unmarshal(ev.Value, &in); err != nil || in.On == nil {
		return sdui.Result{}, fmt.Errorf("%s: want {on}", ev.Action)
	}
	return sdui.Result{}, a.setConsent(ctx, consentArgs{Kind: metrics.KindSpeed, On: *in.On})
}

func (a *app) refreshPreview() {
	s := a.sharing()
	c := &consent{ID: previewID}
	if s.consent != nil {
		c.ID = s.consent.ID
	}
	days, err := a.outgoing(c)
	logError("prepare the preview", err)
	var p dayPreview
	if len(days) > 0 {
		d := days[len(days)-1]
		p = dayPreview{Day: d.day, Body: string(d.body), State: "Preview"}
		switch {
		case s.consent == nil || d.day < s.consent.SinceDay:
		case s.sent[d.day] == d.hash:
			p.State = "Sent"
		case s.reject[d.day] == a.build.version:
			p.State = "Refused"
		default:
			p.State = "Waiting"
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.shown = p
}

func (a *app) changed() {
	ctx, cancel := context.WithTimeout(a.bg, callTimeout)
	defer cancel()
	logError("draw the settings", a.h.Invalidate(ctx, "", routeSettings, nil))
}

func (a *app) settings() sdui.Screen {
	a.mu.Lock()
	preview := a.shown
	a.mu.Unlock()
	base, err := relayaddr.Base()
	if err != nil {
		base = relayaddr.Default()
	}
	v := settingsView{Sends: a.sends(), Share: a.sharing(), Preview: preview, Report: a.current(), Machine: a.machine, Now: a.now()}
	if u, err := url.Parse(base); err == nil {
		v.Host = u.Host
	}
	return sdui.Screen{Tree: settingsPage(v), Meta: sdui.ScreenMeta{Title: "Speed data"}}
}

func settingsPage(v settingsView) sdui.Node {
	rows := []sdui.Node{sdui.SettingsMain(v.shareRow()), v.whatIsSent(), v.dailyData()}
	if v.Report != nil {
		rows = append(rows, v.reportRow())
	}
	return sdui.VStack(append(rows, sdui.Markdown("[Privacy policy for Mac]("+policyURL+")"))...)
}

func (v settingsView) shareRow() sdui.Node {
	if !v.Sends {
		return sdui.WithKeywords(sdui.SettingRow("Speed data", devCaption, sdui.MutedText("Development build")), shareWords)
	}
	icon, text, tone := v.state()
	mark, line := sdui.Icon(icon), sdui.Text(text)
	if tone != "" {
		mark, line = sdui.WithTone(mark, tone), sdui.WithTone(line, tone)
	}
	toggle := sdui.Toggle(actionShare, v.Share.consent != nil)
	toggle.On = map[string]sdui.Action{sdui.OnChange: {Do: sdui.DoEvent, Action: actionShare, Value: map[string]any{"on": sdui.X("field('" + actionShare + "')")}}}
	return sdui.WithKeywords(sdui.SettingRowUnder("Send speed data", toggle, sdui.MutedText(shareCaption), sdui.WithGap(sdui.HStack(mark, line), 6)), shareWords)
}

func (v settingsView) state() (icon, text, tone string) {
	s, last := v.Share, v.Share.last
	switch {
	case s.failed && s.consent != nil:
		return "exclamationmark.triangle", "Couldn’t save your choice. Sending is paused and will resume when Clubmate restarts. Turn the switch off again to retry.", "danger"
	case s.failed:
		return "exclamationmark.triangle", "Couldn’t save your choice. Nothing is sent. Turn the switch on again to retry.", "danger"
	case s.consent == nil && v.stored(last.Upto):
		return "desktopcomputer", "Off. Nothing more is sent. The server will delete all previously sent data by " + date(dayAfter(last.Upto, metrics.KeepDays)) + ".", ""
	case s.consent == nil:
		return "desktopcomputer", "Off. Nothing is sent. Measurements stay on this Mac for 90 days.", ""
	case !last.FailedSince.IsZero():
		return "exclamationmark.triangle", v.silence(), "warning"
	}
	if day := newest(s.reject); day >= s.consent.SinceDay && day > last.Day {
		return "exclamationmark.triangle", "The server refused the data for " + date(day) + ". Clubmate tries again after an update.", "warning"
	}
	if last.Day >= s.consent.SinceDay {
		return "checkmark", "Data for " + date(last.Day) + " was sent " + v.when(last.At) + ".", ""
	}
	first, err := time.Parse(metrics.DayFormat, dayAfter(s.consent.SinceDay, 1))
	if at := first.Add(sendAfter).In(v.Now.Location()); err == nil && v.Now.Before(at) {
		return "clock", fmt.Sprintf("First upload after %s on %s. It will cover %s.", at.Format("15:04"), at.Format("Jan"+space+"2"), date(s.consent.SinceDay)), ""
	}
	return "clock", "First upload after the next full day of use.", ""
}

func (v settingsView) silence() string {
	verb := "responded"
	if v.Share.last.Answered {
		verb = "accepted data"
	}
	text := "The server hasn’t " + verb + " since " + v.Share.last.FailedSince.In(v.Now.Location()).Format("Jan"+space+"2") + "."
	switch n := v.Share.waiting; {
	case n == 1:
		text += " One day of data is waiting on this Mac."
	case n > 1 && n < len(numberWords):
		text += " " + strings.ToUpper(numberWords[n][:1]) + numberWords[n][1:] + " days of data are waiting on this Mac."
	case n > 1:
		text += " " + strconv.Itoa(n) + " days of data are waiting on this Mac."
	}
	return text + " Clubmate retries every hour."
}

func (v settingsView) stored(day string) bool {
	return day != "" && dayAfter(day, metrics.KeepDays) >= v.Now.UTC().Format(metrics.DayFormat)
}

func (v settingsView) when(at time.Time) string {
	at = at.In(v.Now.Location())
	if at.Format(time.DateOnly) == v.Now.Format(time.DateOnly) {
		return "today at " + at.Format("15:04")
	}
	return "on " + at.Format("Jan"+space+"2") + " at " + at.Format("15:04")
}

func (v settingsView) whatIsSent() sdui.Node {
	system := "macOS"
	if v.Machine.os != "" {
		system += " " + v.Machine.os
	}
	chip := map[string]string{"intel": "Intel chip", "other": "chip family"}[v.Machine.chip]
	if chip == "" {
		chip = strings.ToUpper(v.Machine.chip) + " chip"
	}
	var rows []sdui.Node
	for _, fact := range [][2]string{
		{"Actions", "Counts by time range. For example, 12 session switches took 83–91 ms. Clicks and keystrokes are grouped the same way."},
		{"Device", "Clubmate version, " + system + ", " + chip + " and system load."},
		{"Random ID", "Links daily reports from this Mac. Turning off sharing deletes the ID from this Mac."},
		{"Never sent", "Text, key names, file paths, project, session or Mac names, the time or order of your actions."},
		{"Server", v.Host + ". Our server stores no IP address and deletes each day after 90 days."},
	} {
		rows = append(rows, sdui.SettingRow(fact[0], fact[1], sdui.Spacer()))
	}
	return sdui.SettingsGroup("sent", "What is sent", "Actions, device details and a random ID", rows...)
}

func (v settingsView) dailyData() sdui.Node {
	p := v.Preview
	if p.Day == "" {
		return sdui.SettingsGroup("daily", "Daily data", noDayYet, sdui.SettingRow("Nothing to show yet", "The data of a day shows here once that day has ended in UTC.", sdui.Spacer()))
	}
	size := strconv.Itoa(max(1, (len(p.Body)+512)/1024)) + " KB"
	lines := strings.Split(p.Body, "\n")
	shown := lines[:min(len(lines), previewLines)]
	rows := []sdui.Node{
		sdui.SettingRow(date(p.Day), v.about(), sdui.WithCopy(sdui.Button("copy-preview", "Copy preview", "doc.on.doc"), p.Body)),
		sdui.WithLines(sdui.BlockText(strings.Join(shown, "\n")), previewShown),
	}
	if rest := len(lines) - len(shown); rest > 0 {
		rows = append(rows, sdui.MutedText(plural.N(rest, "more line")+". Copy preview has them all."))
	}
	return sdui.SettingsGroup("daily", "Daily data", date(p.Day)+" · "+p.State+" · "+size, rows...)
}

func (v settingsView) about() string {
	switch day := date(v.Preview.Day); {
	case v.Preview.State == "Sent":
		return "This is the exact data for " + day + " that was sent."
	case v.Preview.State == "Refused":
		return "This is the exact data for " + day + ". The server refused it."
	case v.Preview.State == "Waiting":
		return "This is the exact data for " + day + ". It waits to be sent."
	case v.Share.sent[v.Preview.Day] != "":
		return "This is a preview. The data for " + day + " was sent before you turned sharing off, with another random ID."
	case v.Share.consent != nil:
		return "This preview for " + day + " was never sent."
	default:
		return "This preview for " + day + " was never sent. Clubmate creates a random ID when you turn on sharing."
	}
}

func (v settingsView) reportRow() sdui.Node {
	r := v.Report
	switch {
	case r.Error != "":
		return sdui.SettingRowUnder("Speed report", v.openReport(), sdui.WithTone(sdui.MutedText("Couldn’t update the page. Clubmate tries again within an hour."), "warning"))
	case r.PageID == "":
		return sdui.SettingRow("Speed report", readyMessage, sdui.Spacer())
	}
	slower, faster := 0, 0
	for _, s := range r.Actions {
		if s.Open != nil && s.Open.Slow {
			slower++
		}
		if s.Open != nil && !s.Open.Slow {
			faster++
		}
	}
	for _, start := range r.Starts {
		if strings.HasPrefix(start, "Slower") {
			slower++
		} else {
			faster++
		}
	}
	var news []string
	if slower > 0 {
		news = append(news, strconv.Itoa(slower)+" slower")
	}
	if faster > 0 {
		news = append(news, strconv.Itoa(faster)+" faster")
	}
	if len(news) == 0 {
		news = []string{"No clear change"}
	}
	updated := strings.TrimPrefix(v.when(r.Updated), "today ")
	return sdui.SettingRow("Speed report", "Updated "+updated+" · "+strings.Join(news, ", ")+".", v.openReport())
}

func (v settingsView) openReport() sdui.Node {
	if v.Report.PageID == "" {
		return sdui.Spacer()
	}
	return sdui.WithOpenPage(sdui.Button(openReport, "Open", ""), v.Report.Workspace, "wiki", v.Report.PageID)
}

func dayAfter(day string, days int) string {
	t, err := time.Parse(metrics.DayFormat, day)
	if err != nil {
		return day
	}
	return t.AddDate(0, 0, days).Format(metrics.DayFormat)
}

func newest(days map[string]string) string {
	latest := ""
	for day := range days {
		latest = max(latest, day)
	}
	return latest
}
