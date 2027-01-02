package main

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/sdui"
)

const (
	entryQuestion = "question"

	dayLayout        = "Jan 2"
	transcriptBadge  = "transcript"
	postedSuffix     = " · posted"
	timelinePostLen  = 280
	clippedPostChars = 200
)

func dayLabel(at, now time.Time) string {
	at, now = at.In(time.Local), now.In(time.Local)
	day := at.Format(dayLayout)
	switch at.Format(time.DateOnly) {
	case now.Format(time.DateOnly):
		return "Today · " + day
	case now.AddDate(0, 0, -1).Format(time.DateOnly):
		return "Yesterday · " + day
	}
	return day
}

func (a *app) daySection(e Entry) sdui.Item {
	return sdui.Item{ID: "day:" + e.ID, Label: dayLabel(e.At, a.now()), Section: true}
}

func stepName(b Board, id string) string {
	if s, ok := stepOf(b, id); ok {
		return holderTitle(b, s)
	}
	return id
}

func (a *app) entryWho(ws string, e Entry) string {
	if kind, _, _ := ParseAddress(string(e.By)); kind == addrSession && e.From != "" {
		return "from " + e.From
	}
	who := a.whoName(ws, e.By)
	if who == plainYou {
		return "You"
	}
	return cmp.Or(who, "An agent")
}

var userWaitMarks = strings.NewReplacer("no longer waits for ", "took away the wait for ", "waits for #", "set it to wait for #")

func waitMark(e Entry) bool {
	return len(e.Cards) > 0 || strings.HasPrefix(e.Text, "waits for #") || strings.HasPrefix(e.Text, "#") && strings.Contains(e.Text, " for this card")
}

func landingMark(text string) bool {
	return prMarked(text) || strings.HasPrefix(text, markLanded) || strings.HasPrefix(text, markRefused) || strings.HasPrefix(text, strings.TrimSpace(markRevertLanded)) || text == markReverted
}

func prMarked(text string) bool {
	return slices.ContainsFunc([]string{markPROpened, markPRUpdated, markPRClosed, markPRAgain, markPRMerged, markUndoOpen, markUndoEnded}, func(mark string) bool {
		rest, ok := strings.CutPrefix(text, mark)
		return ok && (strings.HasPrefix(rest, "PR #") || strings.HasPrefix(rest, "MR !"))
	})
}

// readable gives the entries as this person may read them.
func (a *app) readable(entries ...Entry) []Entry {
	if a.seesWork() {
		return entries
	}
	out := make([]Entry, len(entries))
	for i, e := range entries {
		out[i] = e.withoutWork()
	}
	return out
}

func (a *app) eventRow(ws string, b Board, e Entry) sdui.Item {
	e = a.readable(e)[0]
	who := a.entryWho(ws, e)
	if e.Kind == entryPost {
		who += a.handleOf(ws, e.By)
	}
	row := sdui.Item{ID: e.ID, Lead: e.At.In(time.Local).Format(clockLayout), Icon: entryIcon(e)}
	why := func(text string) string {
		if e.Why == "" {
			return text
		}
		return strings.TrimPrefix(text+" · "+e.Why, " · ")
	}
	switch e.Kind {
	case entryMove:
		row.Label = who + " · moved it"
		row.Detail = why(stepName(b, e.From) + " → " + stepName(b, e.To))
		if e.Back {
			row.Label, row.Strong = who+" · sent it back", true
		}
		if e.Back && len(e.Cards) > 0 {
			row.Label = "Sent back"
		}
	case entryVerdict:
		row.Label, row.Strong = who+" · "+verdictWord(e.Text), true
		text := "at " + stepName(b, e.Step)
		if e.ByFallback {
			row.Badge = a.decidedBadge()
			if e.Ran != "" {
				row.Label = shortWho(e.By, who) + " not available · " + titleCase(e.Ran) + " decided"
				text = verdictWord(e.Text) + " " + text
			}
		}
		if e.To != "" {
			text += " → " + stepName(b, e.To)
		}
		row.Detail = plain(why(text))
	case entryOpinion, entryVote:
		title := e.Role
		if r, ok := roleOf(b, e.Role); ok {
			title = r.Title
		}
		row.Label, row.Excerpt = title+" · "+strings.ToLower(wordText(e.Word, e.Kind == entryVote)), clip(excerptLines(plain(e.Text)), clippedPostChars)
	case entryMark:
		if councilMark(e) {
			head, rest, _ := strings.Cut(a.markWords(e.Text), ". ")
			row.Label, row.Detail, row.Strong, row.Icon = strings.TrimSuffix(head, "."), rest, true, iconExperts
			return row
		}
		if a.closingRow(&row, b, e, who) {
			break
		}
		if strings.HasPrefix(e.Text, unansweredMark) {
			row.Label, row.Detail = who+keySeparator+e.Text, e.Why
			break
		}
		if isTalkMark(e.Text) {
			row.Label = e.Text
			if e.Text != markTalkOver {
				row.Label = who + " " + e.Text
			}
			break
		}
		if isDocMark(e.Text) {
			row.Label, row.Strong = who+" "+e.Text, true
			break
		}
		if waitMark(e) {
			text := e.Text
			if isHuman(e.By) {
				text = userWaitMarks.Replace(text)
			}
			row.Label, row.Excerpt = who+keySeparator+text, clip(excerptLines(e.Why), clippedPostChars)
			if strings.HasPrefix(e.Text, "#") {
				row.Label = e.Text
			}
			break
		}
		row.Label, row.Detail, row.Strong = strings.TrimPrefix(stepName(b, e.Step)+" · "+a.markWords(e.Text), " · "), e.Why, landingMark(e.Text)
	case entryRetro:
		row.Label, row.Detail = who+" · retro", why(e.Text)
		if e.Run != "" {
			row.Badge = transcriptBadge
		}
	case entryQuestion:
		row.Label, row.Detail, row.Strong, row.Tone = who+a.voice(" · asks you", " · asks %s"), e.Text, true, a.alert(toneWarning)
	default:
		row.Label, row.Excerpt = who+postedSuffix, clip(excerptLines(plain(e.Text)), clippedPostChars)
	}
	return row
}

func verdictWord(kind string) string {
	switch kind {
	case verdictApprove:
		return "approved"
	case verdictRevise:
		return "asked to revise"
	case verdictSendBack:
		return "sent it back"
	}
	return kind
}

func entryIcon(e Entry) string {
	switch e.Kind {
	case entryMove:
		if e.Back {
			return "arrow.uturn.backward"
		}
		return "arrow.right"
	case entryVerdict:
		return "checkmark.seal"
	case entryMark:
		if prMarked(e.Text) {
			return iconPR
		}
		if waitMark(e) {
			return "clock"
		}
		return markIcon(e.Text)
	case entryOpinion, entryVote:
		return "text.bubble"
	case entryRetro:
		return "arrow.triangle.2.circlepath"
	case entryQuestion:
		return "questionmark.bubble"
	}
	return "text.bubble"
}

func wholePost(row sdui.Item, text string) sdui.Item {
	row.Label = strings.TrimSuffix(row.Label, postedSuffix)
	row.Strong = true
	row.Excerpt = ""
	row.Detail = strings.TrimSpace(plain(text))
	return row
}

var listMarker = regexp.MustCompile(`^(\d+[.)]|[-*•])\s`)

func excerptLines(text string) string {
	lines := strings.Split(text, "\n")
	kept := make([]string, 0, len(lines))
	listed := false
	for _, line := range lines {
		if line = strings.TrimSpace(line); line != "" {
			kept = append(kept, strings.Join(strings.Fields(line), " "))
			listed = listed || listMarker.MatchString(line)
		}
	}
	if listed {
		return strings.Join(kept, "\n")
	}
	return strings.Join(strings.Fields(text), " ")
}
