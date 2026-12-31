package main

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/selfrepo"
)

const (
	nightTitle = "Night review"

	reportMessageID    = "night-report"
	reportQuiet        = "Nothing to change tonight."
	reportNone         = "Nothing to change"
	reportNoLanding    = "Nothing landed, see the report"
	reportCut          = "\n… %d more bytes cut"
	reportMinFence     = 3
	reportRefused      = "- Refused: %d"
	reportStopped      = "Stopped: "
	reportEarly        = ", stopped early"
	reportFromChat     = ". Undo from any chat"
	reportMaxLines     = 10
	reportWhyRunes     = 200
	reportDiffCap      = 4 << 10
	reportMore         = "- +%d more"
	reportMoreProblems = "- +%d more dropped or skipped"
	reportProblems     = 3
	reportFold         = "Undo: %d changes"
	reportUndo         = "Undo: "
	reportTomorrow     = "**Tomorrow**\n\n"
	reportNotes        = "Notes for tomorrow"
	reportAndNotes     = ", notes for tomorrow"
)

type nightResult struct {
	Applied  []applied
	Skipped  []string
	Diffs    map[string]string
	Refused  int
	Tomorrow string
}

type reportUpdate struct {
	SessionUpdate string `json:"sessionUpdate"`
	harness.ContentChunk
}

func renderReport(date string, res nightResult) string {
	problems, landed := problemLines(res), landedLines(res)
	if len(problems)+len(landed) == 0 && res.Tomorrow == "" {
		return reportQuiet
	}
	if len(problems) > reportProblems {
		problems = append(slices.Clip(problems[:reportProblems-1]), fmt.Sprintf(reportMoreProblems, len(problems)-reportProblems+1))
	}
	if room := reportMaxLines - 2 - len(problems); len(landed) > room {
		landed = append(slices.Clip(landed[:room-1]), fmt.Sprintf(reportMore, len(landed)-room+1))
	}
	body := strings.Join(slices.Concat(problems, landed), "\n")
	if body == "" {
		body = reportQuiet
	}
	parts := []string{"**" + nightTitle + ", " + date + "**", body}
	for _, c := range res.changes() {
		if diff := res.Diffs[c.ID]; diff != "" {
			parts = append(parts, diffBlock(diff))
		}
	}
	if res.Tomorrow != "" {
		parts = append(parts, reportTomorrow+res.Tomorrow)
	}
	return strings.Join(parts, "\n\n")
}

func diffBlock(diff string) string {
	shown := capBytes(diff, reportDiffCap)
	if cut := len(diff) - len(shown); cut > 0 {
		shown += fmt.Sprintf(reportCut, cut)
	}
	fence := strings.Repeat("`", longestRun(shown)+1)
	return fence + "diff\n" + shown + "\n" + fence
}

func longestRun(text string) int {
	longest := reportMinFence - 1
	for _, run := range strings.FieldsFunc(text, func(r rune) bool { return r != '`' }) {
		longest = max(longest, len(run))
	}
	return longest
}

func reportItems(res nightResult) []openItem {
	var edits, reverts []selfChange
	for _, c := range res.changes() {
		switch {
		case c.Lessons:
		case c.Kind == selfrepo.KindRevert:
			reverts = append(reverts, c)
		default:
			edits = append(edits, c)
		}
	}
	return slices.Concat(undoItems(edits, selfrepo.MaxEditsPerNight), undoItems(reverts, 1))
}

func (res nightResult) edited() int {
	n := 0
	for _, c := range res.changes() {
		if !c.Lessons {
			n++
		}
	}
	return n
}

func (ns *nightShift) reportNight(ctx context.Context, date, workspace string, host *session, res nightResult, stop error) {
	ctx, cancel := context.WithTimeout(ctx, selfTimeout)
	defer cancel()
	ns.core.refreshSettings(ctx)
	note := notifyPost{WorkspaceID: workspace, Title: nightTitle, Message: res.message(stop), Kind: notifyDone, Always: true}
	if stop != nil && !res.landed() && res.Tomorrow == "" {
		ns.notes.post(ctx, note)
		return
	}
	text := renderReport(date, res)
	if err := ns.self.SaveReport(ctx, date, workspace, nightTitle, text); err != nil {
		fmt.Fprintln(os.Stderr, "agents: night report:", err)
	}
	session := ""
	if host != nil {
		session = host.snapshot().ID
		host.notice(nightTitle, date)
		host.recordReport(text)
		if items := reportItems(res); len(items) > 0 {
			host.postOpen(items, itemOpen)
		}
		note.Session = session
	}
	ns.core.nightNews(ctx, date, workspace, session, res.edited())
	ns.notes.post(ctx, note)
}

func (ns *nightShift) reportRestart(ctx context.Context, ledger nightLedger, refused int) {
	workspaces, err := ns.host.ListWorkspaces(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: night restart report:", err)
		return
	}
	if len(workspaces) == 0 {
		return
	}
	home := nightHome(workspaces)
	res, err := ns.landedSince(ctx, ledger.Base)
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: night restart report:", err)
	}
	if !res.landed() {
		ns.notes.post(ctx, notifyPost{WorkspaceID: home, Title: nightTitle, Message: reportStopped + errNightRestart.Error(), Kind: notifyDone})
		return
	}
	res.Refused = refused
	res.Skipped = append(res.Skipped, nightEndedEarly+errNightRestart.Error()+reportFromChat)
	ns.reportNight(ctx, ledger.Date, home, nil, res, errNightRestart)
}

func (ns *nightShift) landedSince(ctx context.Context, base string) (nightResult, error) {
	var res nightResult
	if base == "" {
		return res, nil
	}
	ctx, cancel := context.WithTimeout(ctx, selfTimeout)
	defer cancel()
	list, err := ns.self.HistoryOf(ctx, base+"..HEAD")
	if err != nil {
		return res, err
	}
	var changes []selfChange
	for _, c := range slices.Backward(list) {
		lessons, err := ns.self.LessonsOnly(ctx, c)
		if err != nil {
			return res, err
		}
		c.Lessons = lessons
		changes = append(changes, c)
	}
	res.Applied = []applied{{Changes: changes}}
	ns.addDiffs(ctx, changes, &res)
	return res, nil
}

func (s *session) recordReport(text string) {
	s.mu.Lock()
	s.loadLocked()
	s.recordLocked(actorClubmate, kindUpdate, reportUpdate{
		SessionUpdate: harness.UpdateAgentMessageChunk,
		ContentChunk:  harness.ContentChunk{Content: harness.ContentBlock{Type: "text", Text: text}, MessageID: reportMessageID},
	})
	s.mu.Unlock()
	s.changed(changeUpdate, true)
}

func (r nightResult) changes() []selfChange {
	var out []selfChange
	for _, got := range r.Applied {
		out = append(out, got.Changes...)
	}
	return out
}

func (r nightResult) dropped() []string {
	var out []string
	for _, got := range r.Applied {
		out = append(out, got.Dropped...)
	}
	return out
}

func (r nightResult) landed() bool {
	return r.count() > 0
}

func (r nightResult) count() int {
	return len(r.changes())
}

func (r nightResult) message(stop error) string {
	n := r.count()
	var msg string
	switch {
	case n == 0 && stop != nil:
		return reportStopped + titleOf(stop.Error())
	case n == 0 && len(r.Skipped)+len(r.dropped())+r.Refused > 0:
		return reportNoLanding
	case n == 0 && r.Tomorrow != "":
		return reportNotes
	case n == 0:
		return reportNone
	case r.Tomorrow != "":
		msg = counted(n, "change") + reportAndNotes
	default:
		msg = counted(n, "change")
	}
	if stop != nil {
		msg += reportEarly
	}
	return msg
}

func problemLines(res nightResult) []string {
	var lines []string
	if res.Refused > 0 {
		lines = append(lines, fmt.Sprintf(reportRefused, res.Refused))
	}
	for _, dropped := range res.dropped() {
		lines = append(lines, "- Dropped: "+dropped)
	}
	for _, skipped := range res.Skipped {
		lines = append(lines, "- Skipped: "+skipped)
	}
	return lines
}

func landedLines(res nightResult) []string {
	var lines []string
	for _, c := range res.changes() {
		lines = append(lines, changeLine(c))
	}
	return lines
}

func changeLine(c selfChange) string {
	if c.Kind == selfrepo.KindRevert {
		return "- Reverted: " + c.Summary
	}
	line := "- Changed: " + c.Summary
	if why := oneLine(c.Why); why != "" {
		line += ". Why: " + clipRunes(why, reportWhyRunes)
	}
	return line
}

func undoItems(changes []selfChange, room int) []openItem {
	var items []openItem
	for i, c := range changes {
		if i == room-1 && len(changes) > room {
			rest := changes[i:]
			return append(items, openItem{Kind: itemOffer, Label: fmt.Sprintf(reportFold, len(rest)), Quote: c.Summary, Changes: changeIDs(rest)})
		}
		items = append(items, openItem{Kind: itemOffer, Label: reportUndo + c.Summary, Description: oneLine(c.Why), Quote: c.Summary, Changes: []string{c.ID}})
	}
	return items
}

func changeIDs(changes []selfChange) []string {
	ids := make([]string, 0, len(changes))
	for _, c := range changes {
		ids = append(ids, c.ID)
	}
	return ids
}
