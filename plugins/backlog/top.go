package main

import (
	"cmp"
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/automation"
	"clubmate/plugins/internal/backlogapi"
)

const (
	toneWarning = "warning"

	placeDiscuss = "discuss"
	placeBoard   = "board"

	startDetail   = "An agent starts the work now, in its own session."
	discussDetail = "An agent reads the task and asks you. It changes no files until you agree."
	discussBrief  = "No file changes until you agree."
	sendDetail    = "The task becomes a card. The board's agents do it step by step."
	sendText      = "The board takes over the task. You can return it to the backlog."
	discussText   = "%s reads the task and asks you. It changes no files until you agree."
	chatStays     = "The chat stays in Agents, under Closed."
	factoryOff    = "Factory is off"
)

type topView struct {
	State   *stateLine       `json:"state,omitempty"`
	Actions []backlogapi.Way `json:"actions"`
	More    []backlogapi.Way `json:"more,omitempty"`
	Discuss *startChoices    `json:"discuss,omitempty"`
}

type stateLine struct {
	Place string `json:"place"`
	Text  string `json:"text,omitempty"`
	Tone  string `json:"tone,omitempty"`
}

func (s *stateLine) header() *sdui.HeaderState {
	if s == nil {
		return nil
	}
	return &sdui.HeaderState{Place: s.Place, Text: s.Text, Tone: s.Tone}
}

type placeMark struct {
	Word     string `json:"word"`
	NeedsYou bool   `json:"needsYou,omitempty"`
}

func topOf(t *Task, owners map[string]owner, at places, linked map[int]Task) topView {
	out := topView{State: stateOf(t, owners, at.on), Actions: ways(t, owners[t.ClaimedBy], at), More: moreWays(t, at)}
	if i := slices.IndexFunc(out.Actions, func(w backlogapi.Way) bool { return w.ID == backlogapi.WaySend }); i >= 0 {
		out.Actions[i].Send = sendChoices(*t, linked, at.send)
	}
	return out
}

func (t *Task) place() *placeMark {
	switch {
	case t.Board != nil:
		return &placeMark{Word: placeBoard, NeedsYou: t.Board.NeedsYou}
	case t.Discussion != nil:
		return &placeMark{Word: placeDiscuss, NeedsYou: t.Discussion.NeedsYou}
	}
	return nil
}

func ways(t *Task, cur owner, at places) []backlogapi.Way {
	start := backlogapi.Way{ID: backlogapi.WayStart, Label: "Start agent", Icon: "play.fill", Key: "cmd+return", Detail: startDetail, Primary: true}
	send := backlogapi.Way{ID: backlogapi.WaySend, Label: "Send to board", Icon: backlogapi.BoardIcon, Key: "f", Detail: sendDetail}
	takeBack := backlogapi.Way{ID: backlogapi.WayTakeBack, Label: "Take back", Icon: "arrow.uturn.backward", Key: "x"}
	var out []backlogapi.Way
	switch {
	case t.Board != nil && t.Board.closed():
	case t.Board != nil && at.on:
		out = []backlogapi.Way{{ID: backlogapi.WayOpenCard, Label: "Open card", Icon: backlogapi.BoardIcon, Key: "cmd+return", Primary: true, Card: t.Board.Card}, returnWay(t)}
	case t.Board != nil:
		out = []backlogapi.Way{returnWay(t)}
	case t.Discussion != nil:
		out = talkWays(t, send)
	case t.Status == statusTodo || t.Status == statusIdea:
		out = []backlogapi.Way{start, {ID: backlogapi.WayDiscuss, Label: "Discuss first", Icon: "bubble.left", Key: "t", Detail: discussDetail, Brief: discussBrief}, send}
	case t.Status == statusNotNow:
		out = []backlogapi.Way{send}
	case t.Status != statusInProgress:
	case heldByPerson(t.ClaimedBy):
		out = []backlogapi.Way{start, send, {ID: backlogapi.WayRelease, Label: "Release", Icon: "arrow.uturn.backward", Key: "x"}}
	case cur.session && cur.stale:
		out = []backlogapi.Way{start, send, takeBack}
	case cur.session:
		open := backlogapi.Way{ID: backlogapi.WayOpenSession, Label: "Open session", Icon: "sparkles", Key: "cmd+return", Primary: true, Session: t.ClaimedBy, Run: cur.run}
		if cur.run != "" {
			open.Label, open.Icon = "Open run", graphIcon
		}
		out = []backlogapi.Way{open, takeBack}
	default:
		out = []backlogapi.Way{takeBack}
	}
	return slices.DeleteFunc(out, func(w backlogapi.Way) bool {
		return w.ID == backlogapi.WaySend && len(at.send) == 0 || at.reads && !opens(w)
	})
}

// opens reports whether the way only shows a place. A reader has no other way.
func opens(w backlogapi.Way) bool { return strings.HasPrefix(wayActions[w.ID], openPrefix) }

func talkWays(t *Task, send backlogapi.Way) []backlogapi.Way {
	out := []backlogapi.Way{{ID: backlogapi.WayOpenDiscuss, Label: "Open discussion", Icon: "bubble.left", Key: "cmd+return", Primary: true, Session: t.Discussion.Session}}
	if t.Discussion.Updated.IsZero() {
		return append(out, backlogapi.Way{ID: backlogapi.WayEndDiscuss, Label: "End discussion", Icon: "xmark", Key: "x", Confirm: &backlogapi.Confirm{
			Title:   fmt.Sprintf("End the discussion of #%d?", t.ID),
			Message: fmt.Sprintf("The description is unchanged. The task stays in %s.", statusLabels[t.Status]),
			Detail:  chatStays,
			Button:  "End discussion",
		}})
	}
	return append(out,
		backlogapi.Way{ID: backlogapi.WayWorkHere, Label: "Start work here", Icon: "play.fill", Key: "n", Session: t.Discussion.Session},
		send,
		backlogapi.Way{ID: backlogapi.WayKeep, Label: "Keep in backlog", Icon: "xmark", Key: "x"},
	)
}

func returnWay(t *Task) backlogapi.Way {
	return backlogapi.Way{ID: backlogapi.WayReturn, Label: "Return to backlog", Icon: "rectangle.portrait.and.arrow.right", Key: "x", Confirm: &backlogapi.Confirm{
		Title:   fmt.Sprintf("Return #%d to %s?", t.ID, statusLabels[t.home()]),
		Message: t.Board.stopWords() + " The task stays open.",
		Detail:  t.Board.branchWords("What is written so far stays on the branch %s."),
		Button:  t.Board.stopButton("return", "Return"),
		Danger:  true,
	}}
}

func moreWays(t *Task, at places) []backlogapi.Way {
	if at.reads {
		return nil
	}
	done := backlogapi.Way{ID: backlogapi.WayDone, Label: "Done", Icon: "checkmark", Key: "d"}
	wont := backlogapi.Way{ID: backlogapi.WayWontDo, Label: "Won't do", Icon: statusIcons[statusWontDo], Key: "w", Confirm: &backlogapi.Confirm{Title: fmt.Sprintf("Won't do #%d?", t.ID), Button: "Close", Reason: true}}
	remove := backlogapi.Way{ID: backlogapi.WayDelete, Label: "Delete", Icon: "trash", Key: "cmd+delete", Confirm: &backlogapi.Confirm{Title: fmt.Sprintf("Delete #%d?", t.ID), Button: "Delete", Danger: true}}
	switch {
	case t.Board != nil && t.Board.closed():
		return nil
	case t.Board != nil:
		b := t.Board
		stays := b.branchWords("Work that has not landed stays on the branch %s.")
		done.Confirm = &backlogapi.Confirm{Title: fmt.Sprintf("Mark #%d done?", t.ID), Message: b.stopWords(), Detail: stays, Button: b.stopButton("mark done", "Mark done"), Danger: true}
		wont.Confirm.Message, wont.Confirm.Detail, wont.Confirm.Button, wont.Confirm.Danger = b.stopWords(), stays, b.stopButton("close", "Close"), true
		remove.Confirm.Message, remove.Confirm.Button = b.stopWords()+" The card stays in the board's journal.", b.stopButton("delete", "Delete")
	case t.Discussion != nil:
		wont.Confirm.Message, wont.Confirm.Detail = "This ends the discussion.", chatStays
		remove.Confirm.Message, remove.Confirm.Detail = "This ends the discussion.", chatStays
	}
	var out []backlogapi.Way
	if t.Status != statusDone {
		out = append(out, done)
	}
	if !closed(t.Status) {
		out = append(out, wont)
	}
	return append(out, remove)
}

func (c BoardCard) stopWords() string {
	what := fmt.Sprintf("closes card #%d on %s.", c.Number, c.Title)
	if c.Working {
		return "This stops the agent and " + what
	}
	return "This " + what
}

func (c BoardCard) stopButton(verb, plain string) string {
	if c.Working {
		return "Stop and " + verb
	}
	return plain
}

func (c BoardCard) branchWords(format string) string {
	if c.Branch == "" {
		return ""
	}
	return fmt.Sprintf(format, c.Branch)
}

func stateOf(t *Task, owners map[string]owner, boards bool) *stateLine {
	switch {
	case t.Board != nil:
		return cardState(*t.Board, boards)
	case t.Discussion != nil:
		return talkState(*t.Discussion, owners[t.Discussion.Session])
	case t.Status == statusInProgress:
		return workState(t, owners[t.ClaimedBy])
	case closed(t.Status):
		return nil
	}
	history := ownerHistory(*t)
	if m := history[len(history)-1]; m.failed() {
		return &stateLine{Place: "Last attempt", Text: owners[t.LastClaimedBy].agentLabel() + " · stopped, " + m.Failure, Tone: toneDanger}
	}
	return nil
}

func cardState(c BoardCard, boards bool) *stateLine {
	line := &stateLine{Place: c.owner(), Text: c.State}
	switch {
	case !boards:
		line.Text = factoryOff
	case c.NeedsYou:
		line.Tone = toneWarning
	}
	return line
}

func talkState(d Discussion, cur owner) *stateLine {
	line := &stateLine{Place: "Discussion"}
	what := "open"
	switch {
	case !d.Updated.IsZero():
		what = "task updated " + clock(d.Updated)
	case d.NeedsYou:
		what = "asks you"
	case cur.status == sessionRunning:
		what = "working"
	case cur.status == sessionError:
		what, line.Tone = "stopped, "+cmp.Or(cur.failure, sessionError), toneDanger
	}
	if d.NeedsYou {
		line.Tone = toneWarning
	}
	line.Text = d.Agent + " · " + what
	return line
}

func workState(t *Task, cur owner) *stateLine {
	line := &stateLine{Place: statusLabels[statusInProgress]}
	since := "since " + clock(t.ClaimedAt)
	if t.ClaimedAt.IsZero() {
		since = ""
	}
	who, what := t.ClaimedBy, since
	switch {
	case heldByPerson(t.ClaimedBy):
		who = automation.Capitalize(cur.label)
	case !cur.session:
	case cur.stale:
		who, what = cur.agentLabel(), "session closed"
	case cur.needsYou:
		who, what, line.Tone = cur.agentLabel(), "asks you", toneWarning
	case cur.status == sessionError:
		who, what, line.Tone = cur.agentLabel(), "stopped, "+cmp.Or(cur.failure, sessionError), toneDanger
	case cur.status == sessionRunning:
		who, what = cur.agentLabel(), strings.TrimSpace("working "+since)
	default:
		who, what = cur.agentLabel(), cmp.Or(sessionStates[cur.status], cur.status)
	}
	if cur.run != "" {
		who = cur.runTitle
	}
	line.Text = who
	if what != "" {
		line.Text += " · " + what
	}
	return line
}

func (o owner) agentLabel() string {
	return cmp.Or(automation.Capitalize(o.agent), "Agent")
}

func clock(at time.Time) string {
	at = at.Local()
	if now := time.Now(); now.YearDay() == at.YearDay() && now.Year() == at.Year() {
		return at.Format(timeLayout)
	}
	return at.Format(dayLayout)
}

func sendChoices(t Task, linked map[int]Task, boards []backlogapi.Board) *backlogapi.SendChoices {
	src := backlogapi.Source{ID: t.ID, Title: t.Title, Description: t.Description, Note: t.Note}
	for _, l := range t.Links {
		src.Links = append(src.Links, backlogapi.Link{Kind: l.Kind, Task: l.Task, Title: linked[l.Task].Title, Status: linked[l.Task].Status})
	}
	for _, a := range t.Attachments {
		path := a.Ref
		if webURL(path) {
			path = ""
		}
		src.Attachments = append(src.Attachments, backlogapi.Attachment{Kind: a.Kind, Ref: a.Ref, Title: a.Title, Path: path})
	}
	out := &backlogapi.SendChoices{Boards: boards, Includes: includes(&t), Text: sendText}
	if _, cuts := backlogapi.CardText(src); len(cuts) > 0 {
		out.Text, out.Cut = cutWords(cuts), true
	}
	return out
}

func cutWords(cuts []backlogapi.Cut) string {
	parts := make([]string, 0, len(cuts))
	for _, c := range cuts {
		words := map[string]string{backlogapi.CutDescription: "the first %s of %s characters", backlogapi.CutNote: "the first %s of %s characters of the note", backlogapi.CutLines: "%s of %s links and files"}[c.What]
		parts = append(parts, fmt.Sprintf(words, backlogapi.Count(c.Kept), backlogapi.Count(c.Of)))
	}
	return "The card gets " + strings.Join(parts, ", ") + " and a link to the full task."
}

func includes(t *Task) string {
	parts := strings.Split(startSummary(t), ", ")
	if parts[0] == "" {
		parts = nil
	}
	if strings.TrimSpace(t.Note) != "" {
		parts = append(parts, "a note")
	}
	if len(parts) == 0 {
		return "The title"
	}
	text := strings.Join(parts, ", ")
	return strings.ToUpper(text[:1]) + text[1:]
}

func discussChoicesFor(t *Task, cat agentpick.Catalog) *startChoices {
	out := startChoicesFor(t, nil, cat.ForTalk())
	out.Modes, out.Prompt = nil, ""
	out.Owns = fmt.Sprintf(discussText, "The agent")
	for i := range out.Agents {
		out.Agents[i].Modes = nil
	}
	return out
}

func (b *backlog) discussWays(ctx context.Context, ws string, t Task) []backlogapi.Way {
	if t.Discussion == nil || t.Discussion.Updated.IsZero() {
		return nil
	}
	linked, err := b.linked(ctx, ws, t)
	logError(fmt.Sprintf("read the links of #%d", t.ID), err)
	return topOf(&t, nil, sightOf(pluginsdk.AsPlugin(ctx, "the ways of a discussion are kept for all who see it"), b.boardsOf(ws)).places, linked).Actions[1:]
}

func hasWay(ways []backlogapi.Way, id string) bool {
	return slices.ContainsFunc(ways, func(w backlogapi.Way) bool { return w.ID == id })
}

func sameWays(a, b []backlogapi.Way) bool {
	return len(a) == 0 && len(b) == 0 || reflect.DeepEqual(a, b)
}
