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

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/hooks/claudehooks"
	"clubmate/plugins/internal/claudecli"
)

const (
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

	stateNoMatcher = "noMatcher"
	stateSecret    = "secretEvents"

	isScript = "field('" + fDoes + "') == '" + kindScript + "' || field('" + fEvent + "') == '" + eventSecretAsked + "'"
	isAction = "field('" + fDoes + "') == '" + kindAction + "' && field('" + fEvent + "') != '" + eventSecretAsked + "'"
)

var (
	errNoCommand = errors.New("type a command")
	errNoPrompt  = errors.New("type a prompt")
	errNoScript  = errors.New("type a script")
	errNoAction  = errors.New("type the text of the action")
	errTimeout   = errors.New("timeout: type a number of seconds, or leave it empty")
	errNoEvent   = errors.New("event: pick an event of the list")
)

type form struct {
	reply ListReply
	event EventRow
	row   *Row
}

func formOf(reply ListReply, params sdui.Params) (form, error) {
	if id := params[paramHook]; id != "" {
		ev, row, ok := findRow(reply, id)
		switch {
		case !ok:
			return form{}, errHookGone
		case !row.On && row.Kind != kindAction && row.Source != sourceMac:
			return form{}, errTurnOnFirst
		case readOnly(row) || !row.Editable:
			return form{}, errNotEditable
		}
		return form{reply: reply, event: ev, row: &row}, nil
	}
	ev, ok := findEvent(reply, cmp.Or(params[paramEvent], pickedEvent(reply, ""), defaultEvent))
	if !ok {
		return form{}, pluginsdk.ErrGone
	}
	return form{reply: reply, event: ev}, nil
}

func formValues(ev EventRow, r *Row) map[string]string {
	values := map[string]string{fEvent: ev.ID, fText: ""}
	if ev.Group == groupClubmate {
		values[fDoes], values[fAction], values[fSession] = kindScript, actionPrompt, ""
		if r != nil {
			values[fText], values[fDoes], values[fAction], values[fSession] = r.Text, r.Kind, cmp.Or(r.Action, actionPrompt), r.Session
		}
		return values
	}
	values[fDoes], values[fSaveTo], values[fMatcher], values[fTimeout] = claudehooks.KindCommand, string(claudehooks.SourceUser), "", ""
	if r != nil {
		values[fText], values[fDoes], values[fSaveTo], values[fMatcher] = r.Text, r.Kind, r.Source, r.Matcher
		if r.Timeout > 0 {
			values[fTimeout] = strconv.Itoa(r.Timeout)
		}
	}
	return values
}

func (f form) title() string {
	if f.row != nil {
		return "Edit hook"
	}
	return "New hook"
}

func (f form) state() map[string]sdui.StateDef {
	secret, plain := []string{}, []string{}
	for _, ev := range clubEvents {
		if ev.secret {
			secret = append(secret, ev.ID)
		}
	}
	for _, ev := range f.reply.Events {
		if !ev.TakesMatcher {
			plain = append(plain, ev.ID)
		}
	}
	return map[string]sdui.StateDef{stateNoMatcher: {Type: "list", Default: plain}, stateSecret: {Type: "list", Default: secret}}
}

func labelled(label string, control sdui.Node) sdui.Node {
	return sdui.HStack(sdui.MutedText(label), control)
}

func bound(n sdui.Node, prop, expr string) sdui.Node {
	bind := map[string]sdui.Expr{prop: sdui.Expr(expr)}
	for name, e := range n.Bind {
		bind[name] = e
	}
	n.Bind = bind
	return n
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

func (f form) view() sdui.Node {
	values, fixed := formValues(f.event, f.row), map[string]any{paramProject: f.reply.Project}
	if f.row != nil {
		fixed[paramHook], fixed[valueSeen] = f.row.ID, seenOf(*f.row)
	}
	fields := f.agentFields
	if f.event.Group == groupClubmate {
		fields = f.clubFields
	}
	rows := fields(values, fixed)
	header := sdui.Header(f.title(), sdui.HeaderProps{Icon: "pencil", Meta: f.event.Name})
	cancel := withOn(sdui.Button("cancel", "Cancel", ""), sdui.OnTap, sdui.Action{Do: sdui.DoDismiss})
	save := sdui.WithShortcut(sdui.WithVariant(sdui.Button("submit", "Save", "checkmark"), sdui.VariantPrimary), keySave)
	if f.event.Group == groupClaude {
		save.Props["label"] = "Save to " + values[fSaveTo]
		if f.row == nil {
			save = bound(save, "label", "'Save to ' + field('"+fSaveTo+"')")
		}
	}
	bar := sdui.WithGap(sdui.HStack(sdui.VStack(f.writesTo(values)...), sdui.Spacer(), cancel, save), stripGap)
	submit := sdui.Event(actSave)
	submit.Value = fixed
	body := sdui.HStack(sdui.VStack(rows...), sdui.VStack(append(f.preview(), sdui.Spacer())...))
	return sdui.Scroll(withOn(sdui.Form(formID, header, body, sdui.Divider(), bar), sdui.OnSubmit, submit))
}

func (f form) writesTo(values map[string]string) []sdui.Node {
	writes := func(target string) sdui.Node { return sdui.MutedText("Writes to " + target) }
	if f.event.Group == groupClubmate {
		mac, action := writes("this Mac"), writes("a trigger of this workspace")
		switch {
		case f.row == nil:
			return []sdui.Node{showIf(mac, isScript), showIf(action, isAction)}
		case f.row.Kind == kindAction:
			return []sdui.Node{action}
		}
		return []sdui.Node{mac}
	}
	file := func(source string) sdui.Node {
		switch claudehooks.Source(source) {
		case claudehooks.SourceProject, claudehooks.SourceLocal:
			return writes(claudehooks.ProjectPath(f.reply.Project, claudehooks.Source(source)))
		}
		return writes(filepath.Join(claudecli.ConfigDir(), "settings.json"))
	}
	if f.row != nil {
		return []sdui.Node{file(values[fSaveTo])}
	}
	var out []sdui.Node
	for _, o := range f.saveTo() {
		out = append(out, showIf(file(o.Value), "field('"+fSaveTo+"') == '"+o.Value+"'"))
	}
	return out
}

func (f form) saveTo() []sdui.Option {
	out := []sdui.Option{{Value: string(claudehooks.SourceUser), Label: "user · every project"}}
	if f.reply.Project == "" {
		return out
	}
	return append(out,
		sdui.Option{Value: string(claudehooks.SourceProject), Label: "project · your team"},
		sdui.Option{Value: string(claudehooks.SourceLocal), Label: "local · this project"},
	)
}

func (f form) agentFields(values map[string]string, fixed map[string]any) []sdui.Node {
	const prompt = "field('" + fDoes + "') == '" + claudehooks.KindPrompt + "'"
	matcher := sdui.TextField(fMatcher, values[fMatcher], "Empty for all")
	if hint := claudehooks.MatcherHint(f.event.ID); hint != "" {
		matcher = bound(matcher, "placeholder", fmt.Sprintf("field('%s') == '%s' ? 'Empty for all · %s' : 'Empty for all'", fEvent, f.event.ID, hint))
	}
	command, hint := "Command", "The shell command to run"
	text := bound(sdui.WithLines(sdui.TextField(fText, values[fText], hint), textLines), "placeholder", prompt+" ? 'What Claude should check or do' : '"+hint+"'")
	rows := []sdui.Node{
		labelled("Event", sdui.Select(fEvent, eventOptions(f.reply, groupClaude), f.event.ID)),
		showIf(labelled("Matcher", matcher), "!contains("+stateNoMatcher+", field('"+fEvent+"'))"),
		labelled("Does", sdui.Select(fDoes, []sdui.Option{{Value: claudehooks.KindCommand, Label: command}, {Value: claudehooks.KindPrompt, Label: "Prompt"}}, values[fDoes])),
		sdui.HStack(bound(sdui.MutedText(command), "text", prompt+" ? 'Prompt' : '"+command+"'"), text),
		labelled("Timeout", sdui.TextField(fTimeout, values[fTimeout], "Seconds; empty for Claude Code’s default")),
	}
	inGit := labelled("", sdui.WithTone(sdui.MutedText("in git"), "warning"))
	if f.row == nil {
		return append(rows, labelled("Save to", sdui.Select(fSaveTo, f.saveTo(), values[fSaveTo])), showIf(inGit, "field('"+fSaveTo+"') == '"+string(claudehooks.SourceProject)+"'"))
	}
	fixed[fSaveTo] = values[fSaveTo]
	rows = append(rows, labelled("Save to", sdui.Text(values[fSaveTo])))
	if claudehooks.Source(values[fSaveTo]) == claudehooks.SourceProject {
		rows = append(rows, inGit)
	}
	return rows
}

func (f form) clubFields(values map[string]string, fixed map[string]any) []sdui.Node {
	events := eventOptions(f.reply, groupClubmate)
	action := func(n sdui.Node) sdui.Node { return showIf(n, isAction) }
	script := func(n sdui.Node) sdui.Node { return showIf(n, isScript) }
	var rows []sdui.Node
	if f.row == nil {
		rows = append(rows, labelled("Event", sdui.Select(fEvent, events, f.event.ID)),
			labelled("Does", sdui.Select(fDoes, []sdui.Option{{Value: kindScript, Label: "Script"}, {Value: kindAction, Label: "Action"}}, values[fDoes])))
	} else {
		fixed[fDoes] = f.row.Kind
		plain := func(n sdui.Node) sdui.Node { return n }
		none := func(sdui.Node) sdui.Node { return sdui.Node{} }
		if f.row.Kind == kindAction {
			action, script = plain, none
			events = slices.DeleteFunc(events, func(o sdui.Option) bool { return onlyScript(o.Value) })
			rows = append(rows, labelled("Event", sdui.Select(fEvent, events, f.event.ID)))
		} else {
			action, script = none, plain
			fixed[fEvent] = f.event.ID
			rows = append(rows, labelled("Event", sdui.Text(f.event.Name)))
		}
		rows = append(rows, labelled("Does", sdui.Text(f.row.Kind)))
	}
	kinds := []sdui.Option{{Value: actionPrompt, Label: "Prompt an agent"}, {Value: actionNew, Label: "Start a session"}, {Value: actionNotify, Label: "Notify"}}
	session := labelled("Session", sdui.TextField(fSession, values[fSession], "Empty for the event’s own session"))
	rows = append(rows, action(labelled("Action", sdui.Select(fAction, kinds, values[fAction]))), action(sdui.VStack(showIf(session, "field('"+fAction+"') == '"+actionPrompt+"'"))))
	rows = append(rows, script(labelled("Lives in", f.livesIn())))
	hint := labelled("", sdui.MutedText(decisionHint))
	switch {
	case f.row == nil:
		rows = append(rows, showIf(hint, "field('"+fEvent+"') == '"+eventSecretAsked+"'"))
	case onlyScript(f.event.ID):
		rows = append(rows, hint)
	}
	rows = append(rows, f.textRow(values))
	return slices.DeleteFunc(rows, func(n sdui.Node) bool { return n.Type == "" })
}

const (
	livesRepo      = "this Mac · kept by Clubmate, runs for every repo of the workspace"
	livesWorkspace = "this Mac · kept by Clubmate, runs for this workspace"
)

func (f form) livesIn() sdui.Node {
	if f.row == nil {
		return bound(sdui.Text(livesRepo), "text", "contains("+stateSecret+", field('"+fEvent+"')) ? '"+livesWorkspace+"' : '"+livesRepo+"'")
	}
	if ev, _ := clubEventByID(f.event.ID); ev.secret {
		return sdui.Text(livesWorkspace)
	}
	return sdui.Text(livesRepo)
}

// textRow is one field for the script and for the text of an action, so what was typed stays when "Does" changes.
func (f form) textRow(values map[string]string) sdui.Node {
	const script, text, shebang, what = "Script", "Text", "#!/bin/bash", "What to send"
	switch {
	case f.row == nil:
		field := bound(sdui.WithLines(sdui.TextField(fText, values[fText], shebang), scriptLines), "placeholder", isAction+" ? '"+what+"' : '"+shebang+"'")
		return sdui.HStack(bound(sdui.MutedText(script), "text", isAction+" ? '"+text+"' : '"+script+"'"), field)
	case f.row.Kind == kindAction:
		return labelled(text, sdui.WithLines(sdui.TextField(fText, values[fText], what), textLines))
	}
	return labelled(script, sdui.WithLines(sdui.TextField(fText, values[fText], shebang), scriptLines))
}

func onlyScript(event string) bool {
	ev, ok := clubEventByID(event)
	return ok && ev.Topic == ""
}

// preview shows the hook that goes and the one that comes: the typed text is only on the client, so the new line is an expression of the fields.
func (f form) preview() []sdui.Node {
	var out []sdui.Node
	if f.event.Group == groupClubmate {
		if f.row != nil {
			out = append(out, sdui.MutedText("Now"), sdui.DiffLines("preview", contextLines(f.row.Text), true))
		}
		return out
	}
	if f.row != nil {
		out = append(out, sdui.DiffLines("preview", []sdui.DiffLine{{Sign: sdui.DiffRemoved, Text: hookLine(*f.row)}}, false))
	}
	all := "(contains(" + stateNoMatcher + ", field('" + fEvent + "')) || empty(trim(field('" + fMatcher + "'))) ? 'all' : trim(field('" + fMatcher + "')))"
	return append(out, bound(sdui.MonoText(""), "text", "'+ ' + "+all+" + ' · ' + field('"+fDoes+"') + ' · ' + field('"+fText+"')"))
}

func contextLines(text string) []sdui.DiffLine {
	var out []sdui.DiffLine
	for line := range strings.Lines(text) {
		out = append(out, sdui.DiffLine{Text: strings.TrimRight(line, "\r\n")})
		if len(out) == previewLines {
			break
		}
	}
	return out
}

type submitted struct {
	Project *string `json:"project"`
	Hook    string  `json:"hook"`
	Seen    string  `json:"seen"`
	Event   string  `json:"event"`
	Matcher string  `json:"matcher"`
	Does    string  `json:"does"`
	Text    *string `json:"text"`
	Timeout string  `json:"timeout"`
	SaveTo  string  `json:"saveto"`
	Action  string  `json:"action"`
	Session string  `json:"session"`
}

func formArgs(raw json.RawMessage) (saveArgs, error) {
	var v submitted
	if err := json.Unmarshal(raw, &v); err != nil {
		return saveArgs{}, fmt.Errorf("invalid_params: the form: %w", err)
	}
	if v.Project == nil || v.Text == nil || v.Hook != "" && v.Seen == "" {
		return saveArgs{}, errNoHook
	}
	args := saveArgs{Project: *v.Project, Replace: v.Hook, Seen: v.Seen, saveRow: saveRow{Event: v.Event, Text: *v.Text}}
	empty := strings.TrimSpace(args.Text) == ""
	if claudeEvent(v.Event) {
		return v.agentArgs(args, empty)
	}
	if !isClubEvent(v.Event) {
		return saveArgs{}, errNoEvent
	}
	if v.Does == kindAction && !onlyScript(v.Event) {
		args.Source, args.Action, args.Session = sourceWorkspace, v.Action, strings.TrimSpace(v.Session)
		if empty {
			return saveArgs{}, errNoAction
		}
		return args, nil
	}
	args.Source = sourceMac
	if empty {
		return saveArgs{}, errNoScript
	}
	return args, nil
}

func (v submitted) agentArgs(args saveArgs, empty bool) (saveArgs, error) {
	args.Source, args.Kind = v.SaveTo, v.Does
	if claudehooks.TakesMatcher(v.Event) {
		args.Matcher = strings.TrimSpace(v.Matcher)
	}
	switch {
	case empty && args.Kind == claudehooks.KindPrompt:
		return saveArgs{}, errNoPrompt
	case empty:
		return saveArgs{}, errNoCommand
	}
	if t := strings.TrimSpace(v.Timeout); t != "" {
		n, err := strconv.Atoi(t)
		if err != nil || n < 0 {
			return saveArgs{}, errTimeout
		}
		args.Timeout = n
	}
	return args, nil
}

func sentenceError(err error) error {
	msg := strings.TrimSpace(err.Error())
	if msg == "" {
		return err
	}
	if !strings.HasSuffix(msg, ".") {
		msg += "."
	}
	return pluginsdk.WithReason(pluginsdk.ReasonOf(err), errors.New(strings.ToUpper(msg[:1])+msg[1:]))
}
