package main

import (
	"cmp"
	"encoding/json"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/automation"
	"clubmate/plugins/internal/plural"
)

const (
	sidebarSlot   = "cron.sidebar"
	listRoute     = "cron.list"
	jobRoute      = "cron.job"
	jobParam      = "id"
	jobsList      = "jobs"
	historyID     = "history"
	actDuplicate  = "duplicate"
	actSelect     = "select"
	actRunMissed  = "runMissed"
	actMissed     = "missed"
	clockLayout   = "15:04"
	dayLayout     = "Jan 2 15:04"
	nextLayout    = "Mon, Jan 2 · 15:04"
	pausedLayout  = "Jan 2"
	doesFormID    = "runs"
	runJSONFormID = "runJson"
	actShowLog    = "showLog"
	helpTitle     = "How cron works"
)

var missedOptions = []sdui.Option{
	{Value: missedOnce, Label: "Run once when Clubmate is back"},
	{Value: missedSkip, Label: "Skip it and wait for the next run"},
}

func listScreen(jobs []*Job, now time.Time) sdui.Screen {
	first := automation.HelpID
	if len(jobs) > 0 {
		first = jobs[0].ID
	}
	return sdui.Screen{Tree: sidebarView(jobs, now), Meta: sdui.ScreenMeta{Title: "Cron", DefaultParam: first}}
}

func jobScreen(j *Job, jobs []*Job, titles, statuses map[string]string, open automation.Open, runs automation.RunsView, d draft, cat agentpick.Catalog, now time.Time) sdui.Screen {
	title := helpTitle
	if j != nil {
		title = j.Name
	}
	return sdui.Screen{Tree: mainView(j, jobs, titles, statuses, open, runs, d, cat, now), Meta: sdui.ScreenMeta{Title: title}}
}

func sidebarView(jobs []*Job, now time.Time) sdui.Node {
	items := []sdui.TreeItem{automation.HelpItem(helpTitle)}
	for _, j := range jobs {
		icon, tone := automation.ListIcon(j.Enabled, j.History, "clock")
		items = append(items, sdui.TreeItem{
			ID:       j.ID,
			Activity: jobActivityID(sectionID, j.ID),
			Label:    j.Name,
			Detail:   jobDetail(j, now),
			Icon:     icon,
			Tone:     tone,
			Menu:     jobMenu(j),
		})
	}
	tree := sdui.Tree(jobsList, items, "")
	open := sdui.Push(jobRoute, map[string]any{jobParam: sdui.X("item.id")}, nil)
	tree.On = map[string]sdui.Action{sdui.OnSelect: sdui.Seq(open, sdui.Event(actSelect))}
	return tree
}

func mainView(j *Job, jobs []*Job, titles, statuses map[string]string, open automation.Open, runs automation.RunsView, d draft, cat agentpick.Catalog, now time.Time) sdui.Node {
	if j == nil {
		return helpView(jobs)
	}
	if open.Edit {
		return editView(j, d, cat)
	}
	var actions []sdui.Node
	for _, act := range automation.StateActions(j.Enabled, true) {
		actions = append(actions, automation.ActionNode(j.ID, act))
	}
	actions = append(actions,
		automation.ActionNode(j.ID, automation.DetailAction{Action: automation.ActEdit, Label: "Edit", Icon: "pencil", Variant: sdui.VariantGhost, Shortcut: "e"}),
		automation.ActionNode(j.ID, automation.DetailAction{Action: actDuplicate, Label: "Duplicate", Icon: "plus.square.on.square", Variant: sdui.VariantGhost}),
	)
	if _, ok := titles[j.Owner]; ok {
		actions = append(actions, automation.ActionNode(j.ID, automation.DetailAction{Action: automation.ActReveal, Label: "Show session", Icon: "sparkles", Variant: sdui.VariantGhost}))
	}
	actions = append(actions, automation.ActionNode(j.ID, automation.DeleteAction("Delete cron job “"+j.Name+"”?")))
	badges := automation.StateBadges(j.Enabled, j.History)
	missed, last := missedRuns(j.History)
	if missed > 0 {
		badges = append(badges, sdui.HeaderBadge{Text: plural.Count(missed, "missed 1 run", "missed %d runs"), Tone: "warning"})
	}
	header := sdui.Header(j.Name, sdui.HeaderProps{Icon: headerIcon(j), Badges: badges}, actions...)
	loc := jobLocation(j)
	rows := []sdui.Node{automation.Property("Schedule", automation.Capitalize(j.Schedule.Describe()), j.Schedule.Cron)}
	switch {
	case !j.Enabled:
		rows = append(rows, automation.Property("Next run", "none while paused", pausedLine(j, loc)))
	case !j.NextRun.IsZero():
		rows = append(rows, automation.Property("Next run", j.NextRun.In(loc).Format(nextLayout), automation.Until(j.NextRun, now)))
	}
	policy := sdui.WithAction(sdui.Select(j.ID+"/"+actMissed, missedOptions, cmp.Or(j.Missed, missedOnce)), actMissed)
	rows = append(rows, sdui.HStack(sdui.MutedText("When missed"), policy))
	words := ""
	if j.Command == agentNewCommand {
		pick := agentpick.FromArgs(j.Args)
		words = cat.Words(pick)
		rows = append(rows, sdui.HStack(sdui.MutedText("Agent"), agentpick.Control(cat, pick, agentpick.Panel{Owner: j.ID, Action: agentpick.Action})))
	}
	if branch, ok := worktree(j); ok {
		rows = append(rows, automation.Property("Worktree", branch, ""))
	}
	rows = append(rows, automation.Property("Owner", automation.OwnerLabel(j.Owner, titles), ""), automation.Property("Does", "", ""))
	does := automation.Does(j.ID, j.Command, j.Args, titles, open, words)[1:]
	if len(j.History) == 0 {
		does = append(does, automation.Property("Runs", noRuns(j, now), ""))
		return sdui.VStack(header, sdui.Scroll(sdui.VStack(automation.Properties(rows...), doesFlow(j, titles, statuses, words), sdui.Form(doesFormID, does...))))
	}
	body := []sdui.Node{automation.Properties(rows...), doesFlow(j, titles, statuses, words), sdui.Form(doesFormID, does...)}
	if missed > 0 {
		body = append(body, missedBanner(j, last.In(loc)))
	}
	cells := func(r Run) ([]string, string) { return nil, automation.Words(j.Command, j.Args, r, titles) }
	table, run, picked := automation.RunsTable(j.History, loc, nil, cells, showLog, runs)
	marked := run
	if !picked {
		marked = Run{}
	}
	strip := runStrip(j, j.History, marked, titles, now)
	strip.Children = []sdui.Node{table, sdui.Form(runJSONFormID, automation.RunJSONRows(j.ID, run, picked, open.RunJSON)...)}
	body = append(body, strip)
	return sdui.VStack(header, sdui.Scroll(sdui.VStack(body...)))
}

func missedBanner(j *Job, at time.Time) sdui.Node {
	text := "Missed " + at.Format(nextLayout) + " — not run: Clubmate was closed or the Mac asleep"
	run := automation.ActionNode(j.ID, automation.DetailAction{Action: actRunMissed, Label: "Run it now", Variant: sdui.VariantSecondary})
	return sdui.Card("warning", "exclamationmark.circle", sdui.HStack(sdui.WithTone(sdui.Text(text), "warning"), sdui.Spacer(), run))
}

func showLog(r Run) (string, string) {
	if r.Status != automation.StatusError {
		return "", ""
	}
	return actShowLog, "Show log"
}

func pausedLine(j *Job, loc *time.Location) string {
	span, open := automation.OpenSpan(j.Paused)
	why := automation.ErrorWords(cmp.Or(span.Reason, j.LastError))
	line := "paused by you"
	if why != "" {
		line = "paused"
	}
	if open {
		line += ", " + span.From.In(loc).Format(pausedLayout)
	}
	if why != "" {
		line += " · " + why
	}
	return line
}

func missedRuns(history []Run) (int, time.Time) {
	runs := automation.NewestFirst(history)
	n := 0
	for n < len(runs) && runs[n].Reason == reasonMissed {
		n++
	}
	if n == 0 {
		return 0, time.Time{}
	}
	return n, runs[0].At
}

func worktree(j *Job) (string, bool) {
	if j.Command != agentNewCommand {
		return "", false
	}
	var args struct {
		Branch string `json:"branch"`
	}
	_ = json.Unmarshal(j.Args, &args)
	switch {
	case args.Branch != "":
		return "new worktree " + args.Branch, true
	case j.Owner != "":
		return "the owner's worktree", true
	}
	return "the main checkout", true
}

func noRuns(j *Job, now time.Time) string {
	if !j.Enabled || j.NextRun.IsZero() {
		return "No runs yet."
	}
	return "No runs yet. The first one is " + automation.Until(j.NextRun, now) + "."
}

func jobDetail(j *Job, now time.Time) string {
	if !j.Enabled {
		return "paused"
	}
	if j.NextRun.IsZero() {
		return j.Schedule.Describe()
	}
	next := j.NextRun.In(jobLocation(j))
	if next.Sub(now) < 24*time.Hour {
		return next.Format(clockLayout)
	}
	return next.Format(dayLayout)
}

func headerIcon(j *Job) string {
	if j.Enabled {
		return "clock"
	}
	return "pause.circle"
}

func jobMenu(j *Job) []sdui.MenuEntry {
	run, toggle := sdui.MenuEntry{Action: automation.ActRun, Label: "Run now"}, sdui.MenuEntry{Action: automation.ActPause, Label: "Pause"}
	if !j.Enabled {
		run.Label, toggle = "Run once", sdui.MenuEntry{Action: automation.ActResume, Label: "Resume"}
	}
	return []sdui.MenuEntry{
		run,
		toggle,
		{Action: automation.ActEdit, Label: "Edit"},
		{Action: actDuplicate, Label: "Duplicate"},
		{Action: automation.ActDelete, Label: "Delete", Confirm: "Delete cron job “" + j.Name + "”?"},
	}
}

func jobLocation(j *Job) *time.Location {
	loc, err := loadLocation(j.Schedule.Timezone)
	if err != nil {
		return time.Local
	}
	return loc
}
