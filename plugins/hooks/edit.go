package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/sdui"
	"clubmate/plugins/hooks/claudehooks"
	"clubmate/plugins/internal/claudecli"
)

const (
	fieldPrefix  = "f/"
	fEvent       = "event"
	fMatcher     = "matcher"
	fDoes        = "does"
	fText        = "text"
	fTimeout     = "timeout"
	fSaveTo      = "saveto"
	fAction      = "action"
	fSession     = "session"
	formID       = "hookForm"
	scriptLines  = 8
	textLines    = 4
	previewLines = 24
)

var (
	errNoCommand = errors.New("type a command")
	errNoPrompt  = errors.New("type a prompt")
	errNoScript  = errors.New("type a script")
	errNoAction  = errors.New("type the text of the action")
	errTimeout   = errors.New("timeout: type a number of seconds, or leave it empty")
)

type formDraft struct {
	Replace string
	Group   string
	Values  map[string]string
	Err     string
	Orig    *Row
}

func fieldID(key string) string { return fieldPrefix + key }

func newDraft(reply ListReply, ev EventRow) *formDraft {
	d := &formDraft{Group: ev.Group, Values: map[string]string{fEvent: ev.ID}}
	if ev.Group == groupClubmate {
		d.Values[fDoes] = kindScript
		d.Values[fAction] = actionPrompt
		return d
	}
	d.Values[fDoes] = claudehooks.KindCommand
	d.Values[fSaveTo] = string(claudehooks.SourceUser)
	return d
}

func editDraft(ev EventRow, r Row) *formDraft {
	d := &formDraft{Replace: r.ID, Group: ev.Group, Orig: &r, Values: map[string]string{fEvent: ev.ID, fText: r.Text}}
	if ev.Group == groupClubmate {
		d.Values[fDoes] = r.Kind
		d.Values[fAction] = cmp.Or(r.Action, actionPrompt)
		d.Values[fSession] = r.Session
		return d
	}
	d.Values[fMatcher] = r.Matcher
	d.Values[fDoes] = r.Kind
	d.Values[fSaveTo] = r.Source
	if r.Timeout > 0 {
		d.Values[fTimeout] = strconv.Itoa(r.Timeout)
	}
	return d
}

func (d *formDraft) apply(values map[string]any) {
	for key, v := range values {
		if s, ok := v.(string); ok {
			d.Values[strings.TrimPrefix(key, fieldPrefix)] = s
		}
	}
}

func (d *formDraft) editing() bool { return d.Replace != "" }

func (d *formDraft) event() string { return d.Values[fEvent] }

func (d *formDraft) title() string {
	if d.editing() {
		return "Edit hook"
	}
	return "New hook"
}

func (d *formDraft) saveLabel() string {
	if d.Group == groupClubmate {
		return "Save"
	}
	return "Save to " + d.Values[fSaveTo]
}

func (d *formDraft) target(reply ListReply) string {
	if d.Group == groupClubmate {
		if d.Values[fDoes] == kindAction {
			return "a trigger of this workspace"
		}
		return "this Mac"
	}
	switch claudehooks.Source(d.Values[fSaveTo]) {
	case claudehooks.SourceProject:
		return filepath.Join(reply.Project, ".claude", "settings.json")
	case claudehooks.SourceLocal:
		return filepath.Join(reply.Project, ".claude", "settings.local.json")
	}
	return filepath.Join(claudecli.ConfigDir(), "settings.json")
}

func labelled(label string, control sdui.Node) sdui.Node {
	return sdui.HStack(sdui.MutedText(label), control)
}

func selectField(key string, options []sdui.Option, value string) sdui.Node {
	return sdui.Select(fieldID(key), options, value)
}

func eventOptions(reply ListReply, group string) []sdui.Option {
	var out []sdui.Option
	for _, ev := range reply.Events {
		if ev.Group == group {
			out = append(out, sdui.Option{Value: ev.ID, Label: ev.Name})
		}
	}
	return out
}

func formView(reply ListReply, st viewState) sdui.Node {
	d := st.Form
	var rows []sdui.Node
	if d.Group == groupClubmate {
		rows = clubFields(reply, d)
	} else {
		rows = agentFields(reply, d)
	}
	if d.Err != "" {
		rows = append(rows, labelled("", sdui.WithTone(sdui.Text(d.Err), "danger")))
	}
	form := sdui.WithAutosave(sdui.WithAction(sdui.Form(formID, rows...), actDraft))
	cancel := sdui.WithAction(sdui.Button("f/cancel", "Cancel", ""), actCancel)
	save := sdui.WithShortcut(sdui.WithAction(sdui.WithVariant(sdui.Button("f/save", d.saveLabel(), "checkmark"), sdui.VariantPrimary), actSave), keySave)
	bar := sdui.WithGap(sdui.HStack(sdui.MutedText("Writes to "+d.target(reply)), sdui.Spacer(), cancel, save), stripGap)
	header := sdui.Header(d.title(), sdui.HeaderProps{Icon: "pencil", Meta: eventName(reply, d.event())})
	diff := sdui.DiffLines("preview", previewDiff(reply, d), false)
	return sdui.Scroll(sdui.VStack(header, sdui.HStack(form, sdui.VStack(diff, sdui.Spacer())), sdui.Divider(), bar))
}

func eventName(reply ListReply, id string) string {
	if ev, ok := findEvent(reply, id); ok {
		return ev.Name
	}
	return id
}

func agentFields(reply ListReply, d *formDraft) []sdui.Node {
	events := eventOptions(reply, groupClaude)
	event := d.event()
	rows := []sdui.Node{labelled("Event", selectField(fEvent, events, event))}
	if claudehooks.TakesMatcher(event) {
		hint := claudehooks.MatcherHint(event)
		rows = append(rows, labelled("Matcher", sdui.TextField(fieldID(fMatcher), d.Values[fMatcher], "Empty for all · "+hint)))
	}
	does := []sdui.Option{{Value: claudehooks.KindCommand, Label: "Command"}, {Value: claudehooks.KindPrompt, Label: "Prompt"}}
	rows = append(rows, labelled("Does", selectField(fDoes, does, d.Values[fDoes])))
	label, hint := "Command", "The shell command to run"
	if d.Values[fDoes] == claudehooks.KindPrompt {
		label, hint = "Prompt", "What Claude should check or do"
	}
	rows = append(rows, labelled(label, sdui.WithLines(sdui.TextField(fieldID(fText), d.Values[fText], hint), textLines)))
	rows = append(rows, labelled("Timeout", sdui.TextField(fieldID(fTimeout), d.Values[fTimeout], "Seconds; empty for Claude Code’s default")))
	saveTo := []sdui.Option{
		{Value: string(claudehooks.SourceUser), Label: "user · every project"},
		{Value: string(claudehooks.SourceProject), Label: "project · your team"},
		{Value: string(claudehooks.SourceLocal), Label: "local · this project"},
	}
	if d.editing() {
		rows = append(rows, labelled("Save to", sdui.Text(d.Values[fSaveTo])))
	} else {
		rows = append(rows, labelled("Save to", selectField(fSaveTo, saveTo, d.Values[fSaveTo])))
	}
	if claudehooks.Source(d.Values[fSaveTo]) == claudehooks.SourceProject {
		rows = append(rows, labelled("", sdui.WithTone(sdui.MutedText("in git"), "warning")))
	}
	return rows
}

func clubFields(reply ListReply, d *formDraft) []sdui.Node {
	var rows []sdui.Node
	if d.editing() && d.Orig != nil && d.Orig.Source == sourceMac {
		rows = append(rows, labelled("Event", sdui.Text(eventName(reply, d.event()))))
	} else {
		events := eventOptions(reply, groupClubmate)
		if d.Values[fDoes] == kindAction {
			events = slices.DeleteFunc(events, func(o sdui.Option) bool { return onlyScript(o.Value) })
		}
		rows = append(rows, labelled("Event", selectField(fEvent, events, d.event())))
	}
	if d.editing() {
		rows = append(rows, labelled("Does", sdui.Text(d.Values[fDoes])))
	} else {
		does := []sdui.Option{{Value: kindScript, Label: "Script"}, {Value: kindAction, Label: "Action"}}
		if onlyScript(d.event()) {
			does = does[:1]
		}
		rows = append(rows, labelled("Does", selectField(fDoes, does, d.Values[fDoes])))
	}
	if d.Values[fDoes] == kindAction {
		kinds := []sdui.Option{{Value: actionPrompt, Label: "Prompt an agent"}, {Value: actionNew, Label: "Start a session"}, {Value: actionNotify, Label: "Notify"}}
		rows = append(rows, labelled("Action", selectField(fAction, kinds, d.Values[fAction])))
		if d.Values[fAction] == actionPrompt {
			rows = append(rows, labelled("Session", sdui.TextField(fieldID(fSession), d.Values[fSession], "Empty for the event’s own session")))
		}
		return append(rows, labelled("Text", sdui.WithLines(sdui.TextField(fieldID(fText), d.Values[fText], "What to send"), textLines)))
	}
	lives := "runs for every repo of the workspace"
	if ev, _ := clubEventByID(d.event()); ev.secret {
		lives = "runs for this workspace"
	}
	rows = append(rows, labelled("Lives in", sdui.Text("this Mac · kept by Clubmate, "+lives)))
	if onlyScript(d.event()) {
		rows = append(rows, labelled("", sdui.MutedText(decisionHint)))
	}
	return append(rows, labelled("Script", sdui.WithLines(sdui.TextField(fieldID(fText), d.Values[fText], "#!/bin/bash"), scriptLines)))
}

func onlyScript(event string) bool {
	ev, ok := clubEventByID(event)
	return ok && ev.Topic == ""
}

type hookGroup struct {
	Matcher string           `json:"matcher,omitempty"`
	Hooks   []map[string]any `json:"hooks"`
}

func groupJSON(matcher, kind, text string, timeout int) string {
	hook := map[string]any{"type": kind}
	if kind == claudehooks.KindPrompt {
		hook["prompt"] = text
	} else {
		hook["command"] = text
	}
	if timeout > 0 {
		hook["timeout"] = timeout
	}
	raw, _ := json.Marshal(hookGroup{Matcher: matcher, Hooks: []map[string]any{hook}})
	return string(raw)
}

func previewDiff(reply ListReply, d *formDraft) []sdui.DiffLine {
	switch {
	case d.Group == groupClubmate && d.Values[fDoes] == kindAction:
		return []sdui.DiffLine{{Text: "trigger on " + eventName(reply, d.event())}, {Sign: sdui.DiffAdded, Text: cmp.Or(firstLine(d.Values[fText]), "…")}}
	case d.Group == groupClubmate:
		return scriptDiff(d)
	}
	timeout, _ := strconv.Atoi(strings.TrimSpace(d.Values[fTimeout]))
	matcher := ""
	if claudehooks.TakesMatcher(d.event()) {
		matcher = strings.TrimSpace(d.Values[fMatcher])
	}
	out := []sdui.DiffLine{{Text: d.target(reply) + " · hooks." + d.event()}}
	if d.Orig != nil {
		out = append(out, sdui.DiffLine{Sign: sdui.DiffRemoved, Text: groupJSON(d.Orig.Matcher, d.Orig.Kind, d.Orig.Text, d.Orig.Timeout)})
	}
	return append(out, sdui.DiffLine{Sign: sdui.DiffAdded, Text: groupJSON(matcher, d.Values[fDoes], d.Values[fText], timeout)})
}

func scriptDiff(d *formDraft) []sdui.DiffLine {
	out := []sdui.DiffLine{{Text: "script of this Mac · " + d.event()}}
	var before []string
	if d.Orig != nil {
		before = lines(d.Orig.Text)
	}
	after := lines(d.Values[fText])
	head := 0
	for head < len(before) && head < len(after) && before[head] == after[head] {
		head++
	}
	tail := 0
	for tail < len(before)-head && tail < len(after)-head && before[len(before)-1-tail] == after[len(after)-1-tail] {
		tail++
	}
	for _, line := range before[:head] {
		out = append(out, sdui.DiffLine{Text: line})
	}
	for _, line := range before[head : len(before)-tail] {
		out = append(out, sdui.DiffLine{Sign: sdui.DiffRemoved, Text: line})
	}
	for _, line := range after[head : len(after)-tail] {
		out = append(out, sdui.DiffLine{Sign: sdui.DiffAdded, Text: line})
	}
	for _, line := range after[len(after)-tail:] {
		out = append(out, sdui.DiffLine{Text: line})
	}
	return out
}

func lines(text string) []string {
	var out []string
	for line := range strings.Lines(text) {
		out = append(out, strings.TrimRight(line, "\r\n"))
		if len(out) == previewLines {
			break
		}
	}
	return out
}

func (d *formDraft) saveArgs(project string) (saveArgs, error) {
	text := strings.TrimSpace(d.Values[fText])
	args := saveArgs{Project: project, Replace: d.Replace}
	args.Event = d.event()
	args.Text = d.Values[fText]
	switch {
	case d.Group == groupClubmate && d.Values[fDoes] == kindAction:
		args.Source = sourceWorkspace
		args.Action = d.Values[fAction]
		args.Session = strings.TrimSpace(d.Values[fSession])
		if text == "" {
			return saveArgs{}, errNoAction
		}
	case d.Group == groupClubmate:
		args.Source = sourceMac
		if text == "" {
			return saveArgs{}, errNoScript
		}
	default:
		args.Source = d.Values[fSaveTo]
		args.Kind = d.Values[fDoes]
		if claudehooks.TakesMatcher(args.Event) {
			args.Matcher = strings.TrimSpace(d.Values[fMatcher])
		}
		switch {
		case text == "" && args.Kind == claudehooks.KindPrompt:
			return saveArgs{}, errNoPrompt
		case text == "":
			return saveArgs{}, errNoCommand
		}
		if t := strings.TrimSpace(d.Values[fTimeout]); t != "" {
			n, err := strconv.Atoi(t)
			if err != nil || n < 0 {
				return saveArgs{}, errTimeout
			}
			args.Timeout = n
		}
	}
	return args, nil
}

func sentence(err error) string {
	msg := strings.TrimSpace(err.Error())
	if msg == "" {
		return ""
	}
	if !strings.HasSuffix(msg, ".") {
		msg += "."
	}
	return strings.ToUpper(msg[:1]) + msg[1:]
}

func formEventKnown(reply ListReply, group, id string) bool {
	return slices.ContainsFunc(reply.Events, func(e EventRow) bool { return e.Group == group && e.ID == id })
}

var errNoEvent = errors.New("event: pick an event of the list")

func (d *formDraft) check(reply ListReply) error {
	if !formEventKnown(reply, d.Group, d.event()) {
		return fmt.Errorf("%w", errNoEvent)
	}
	return nil
}
