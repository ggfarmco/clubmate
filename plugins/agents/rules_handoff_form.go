package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/runtime"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/backlogapi"
)

const (
	handoffLabel     = "Hand Off to New Session"
	handoffAct       = "Hand off"
	handoffAnyway    = "Hand off anyway"
	handoffIcon      = "arrow.turn.down.right"
	handoffTitle     = "Hand off to a new session"
	handoffShort     = "New session" // it must fit the bar of a phone beside the button
	handoffGives     = "The new session gets the task, decisions, branch, file changes, open questions, queued messages and a link to this chat. Workspace permissions still apply."
	handoffCloses    = "This session closes. Its transcript stays here."
	handoffStops     = "This session closes and won’t resume "
	handoffSaved     = "Your messages are saved. Retry to finish the same handoff"
	handoffHalf      = "Handoff not finished"
	handoffStopped   = "It stopped: "
	handoffOwnerAsks = "The owner must allow a handoff to another agent."
	handoffChanged   = "The account or its limit changed. Look at the form and hand off again."
	accountUnknown   = "Account unavailable"

	askedHandoffNode  = "handoff-ask"
	handoffFormNode   = "handoff-form"
	handoffFormAgent  = "agent"
	handoffFormModel  = "model"
	handoffFormEffort = "effort"
	handoffFormSeen   = "seen"
	pickDefault       = "auto" // the agent picks
	exprRoom          = 200
)

// handoffWhys are the reasons on a screen. They are shorter than the texts of the command, and each one says what helps.
var handoffWhys = map[error]string{
	errHandoffRunning:    "Hand off when this turn ends.",
	errHandoffSubagents:  "Hand off when the background subagents finish.",
	errHandoffUnfinished: "The handoff is on its way.",
	errHandedOff:         "This session goes on in a new one.",
	errReviewerHandoff:   "This reviewer must finish the review in this session.",
	errAsideHandoff:      "Keep this Aside first, then hand it off.",
	errDiscussHandoff:    "Start the work or end the discussion first.",
	errCardTalkHandoff:   "A discussion of a card stays in this session.",
	errNightHandoff:      "A night session stays in this session.",
	errRestrictedHandoff: "This session has limits that a new session would not have.",
	errCardHandoff:       "The card goes on without this session.",
}

// handoffReason is why the session can't be handed off now, or empty. The rule is handoffRefused, only the words are of the screen.
func handoffReason(rec record, subagents int) string {
	err := handoffRefused(rec)
	switch {
	case rec.stuck && rec.handingOff():
		return ""
	case err == nil && subagents > 0:
		err = errHandoffSubagents
	case err == nil:
		return ""
	}
	return cmp.Or(handoffWhys[err], upperFirst(strings.TrimSuffix(err.Error(), "."))+".")
}

// handoffButton stands in the header also when it is off: its help says why.
func handoffButton(row sessionRow, rec record) []sdui.Node {
	if rec.HandoffTo != "" {
		return nil
	}
	subagents := 0
	if row.Menu != nil {
		subagents = row.Menu.Subagents
	}
	b := sdui.WithVariant(sdui.WithAction(sdui.Button(rec.ID+"/"+actHandoff, handoffAct, handoffIcon), actContinue), sdui.VariantGhost)
	if why := handoffReason(rec, subagents); why != "" {
		b = sdui.WithHelp(sdui.WithDisabled(b), why)
	}
	return []sdui.Node{forPrompter(b)}
}

// handoffHalfway is the line under the header of a session whose handoff stopped. Its button finishes the same one.
func handoffHalfway(sid string) sdui.Node {
	retry := failureButton(sid, failureAction{ID: recoverContinue, Label: "Retry", Icon: "arrow.clockwise", action: actContinue})
	return sdui.HStack(sdui.WithTone(sdui.Text(handoffHalf), "danger"), sdui.MutedText(handoffSaved+"."), sdui.WithVariant(retry, sdui.VariantPrimary))
}

// closesLine tells the person what the handoff ends.
func closesLine(rec record, now time.Time) string {
	if w := rec.LimitWait; w.pausing() && !w.Paused {
		return handoffStops + limitWhen(w.At, now) + "."
	}
	return handoffCloses
}

// shortly is the verdict of receives in the words of a screen.
func (r receiver) shortly() (warning, refusal string) {
	warning, err := receives(r)
	switch {
	case err != nil && (r.SignedOut || slices.Contains([]runtime.State{runtime.StateSignIn, runtime.StateSignInFailed, runtime.StateSigningIn}, r.State)):
		return "", "Sign in to " + r.Label + " on the workspace’s computer before handing off."
	case err != nil:
		return "", upperFirst(strings.TrimSuffix(err.Error(), ".")) + "."
	case warning == "":
		return "", ""
	}
	text := "The " + strings.Join(nonEmpty(r.Label, r.Window), " ") + " limit is reached. The new session will wait"
	if r.Resets == "" {
		return text + " for it.", ""
	}
	return text + " until " + r.Resets + ".", ""
}

// heirChoice is one agent of the form with what the person must know before it gets the session.
type heirChoice struct {
	ID        string
	Label     string
	Provider  string
	Account   string // the address of the account: only the owner sees it
	Known     string // the id of the account, empty when nobody could tell it
	Current   bool
	SignedOut bool
	Models    []sdui.Option
	Efforts   []sdui.Option
	Model     string
	Effort    string
	Refused   string
	Warnings  map[string]string // by model
}

// seen marks what the form said of the agent and the model. A press with another mark is refused: the person agreed to something else.
func (c heirChoice) seen(model string) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{c.ID, c.Known, c.Refused, model, c.Warnings[model]}, "\x00")))
	return hex.EncodeToString(sum[:6])
}

func (c heirChoice) when() string {
	return "field('" + handoffFormAgent + "') == '" + c.ID + "'"
}

// models are the values that the form can send for this agent. An agent that never ran lists none.
func (c heirChoice) models() []string {
	if len(c.Models) == 0 {
		return []string{""}
	}
	out := make([]string, 0, len(c.Models))
	for _, o := range c.Models {
		out = append(out, o.Value)
	}
	return out
}

// warned gives each warning with the condition that shows it.
func (c heirChoice) warned() (texts, whens []string) {
	models := c.models()
	for _, m := range models {
		if w := c.Warnings[m]; w != "" && !slices.Contains(texts, w) {
			texts = append(texts, w)
		}
	}
	for _, text := range texts {
		var of []string
		for _, m := range models {
			if c.Warnings[m] == text {
				of = append(of, "field('"+handoffFormModel+"."+c.ID+"') == '"+m+"'")
			}
		}
		when := c.when() + " && (" + strings.Join(of, " || ") + ")"
		if len(of) == len(models) || len(when) > exprRoom {
			when = c.when()
		}
		whens = append(whens, when)
	}
	return texts, whens
}

// picks are the rows of the agent. The client shows only those of the picked one.
func (c heirChoice) picks() []sdui.Node {
	var out []sdui.Node
	for _, row := range []struct {
		label, field, value string
		options             []sdui.Option
	}{{"Model", handoffFormModel, c.Model, c.Models}, {"Effort", handoffFormEffort, c.Effort, c.Efforts}} {
		if len(row.options) > 0 {
			out = append(out, showIf(sdui.HStack(sdui.MutedText(row.label), sdui.Select(row.field+"."+c.ID, row.options, row.value)), c.when()))
		}
	}
	return out
}

// notes say why the agent can't go on, or that it must wait first. whens tell when to name the button after the warning.
func (c heirChoice) notes(room int) (rows []sdui.Node, whens []string) {
	if c.Refused != "" {
		return []sdui.Node{showIf(sdui.WithTone(sdui.Text(c.Refused), "danger"), c.when())}, nil
	}
	texts, whens := c.warned()
	for i, text := range texts {
		rows = append(rows, showIf(sdui.WithTone(sdui.Text(text), "warning"), whens[i]))
	}
	if len(strings.Join(whens, "")) > room {
		whens = []string{c.when()}
	}
	return rows, whens
}

func (c heirChoice) about(owner bool) string {
	if !owner {
		return c.Provider
	}
	name := c.Account
	if c.Known == "" {
		name = accountUnknown
	}
	return strings.Join(nonEmpty(c.Provider, name), " · ")
}

// formOf is a handoff before the person sends it.
type formOf struct {
	Session string
	Request string
	Rec     record
	Place   string
	Owner   bool
	Now     time.Time
	Why     string // the session can't be handed off now
	Agents  []heirChoice
}

// limitWhen says when a session that waits for its limit goes on.
func limitWhen(at, now time.Time) string {
	if at.Sub(now) < 24*time.Hour {
		return "at " + limitClock(at, now)
	}
	return "on " + at.Local().Format("Monday")
}

func (f formOf) line() string {
	return strings.Join(nonEmpty(agentLabel(agentOf(f.Rec).ID()), f.Place), " · ")
}

func (f formOf) screen() sdui.Screen {
	switch {
	case f.Rec.HandoffTo != "":
		return f.moved()
	case f.Rec.stuck && f.Rec.handingOff():
		return f.half()
	}
	agents := make([]sdui.Option, 0, len(f.Agents))
	current := ""
	var picks, texts, notes []sdui.Node
	var bad, warned []string
	for _, c := range f.Agents {
		label := c.Label
		if c.Current {
			current, label = c.ID, label+" · current"
		}
		agents = append(agents, sdui.Option{Value: c.ID, Label: label})
		picks = append(picks, c.picks()...)
		texts = append(texts, showIf(sdui.StrongText(c.about(f.Owner)), c.when()))
		said, whens := c.notes(exprRoom / len(f.Agents))
		notes, warned = append(notes, said...), append(warned, whens...)
		if c.Refused != "" {
			bad = append(bad, c.when())
		}
		if !f.Owner && !c.Current {
			notes = append(notes, showIf(sdui.MutedText(handoffOwnerAsks), c.when()))
		}
	}
	rows := append([]sdui.Node{titleFor("pointer", handoffTitle), titleFor("touch", handoffShort), sdui.MutedText(f.line()),
		sdui.HStack(sdui.MutedText("Agent"), sdui.Select(handoffFormAgent, agents, current))}, picks...)
	rows = append(append(rows, sdui.Divider()), texts...)
	rows = append(append(rows, sdui.Text(handoffGives), sdui.MutedText(closesLine(f.Rec, f.Now))), notes...)
	foot := backlogapi.Footer(handoffFormNode, handoffAct, sdui.VariantPrimary)
	send := sdui.WithShortcut(foot.Children[1], flowSendKey)
	send.Bind = map[string]sdui.Expr{}
	if len(warned) > 0 {
		send.Bind["label"] = sdui.Expr("(" + strings.Join(slices.Compact(warned), ") || (") + ") ? '" + handoffAnyway + "' : '" + handoffAct + "'")
	}
	switch {
	case f.Why != "":
		rows, send = append(rows, sdui.WithTone(sdui.Text(f.Why), "warning")), sdui.WithDisabled(send)
	case len(bad) > 0:
		send.Bind["disabled"] = sdui.Expr(strings.Join(bad, " || "))
	}
	foot.Children[1] = send
	submit := sdui.Event(actHandoffSubmit)
	submit.Offline, submit.Title, submit.Value = sdui.OfflineRefuse, handoffTitle, map[string]any{handoffFormSeen: seenModels(f.Agents...)}
	return f.page(append(rows, foot), submit)
}

func titleFor(input, text string) sdui.Node {
	title := backlogapi.FormTitle(handoffIcon, text)
	title.When = &sdui.When{Input: input}
	return title
}

func (f formOf) page(rows []sdui.Node, submit sdui.Action) sdui.Screen {
	return sdui.Screen{Tree: sdui.WithOn(sdui.Form(handoffFormNode, rows...), sdui.OnSubmit, submit), Meta: sdui.ScreenMeta{Title: handoffTitle}}
}

func (f formOf) half() sdui.Screen {
	foot := backlogapi.Footer(handoffFormNode, "Retry", sdui.VariantPrimary)
	foot.Children[1] = sdui.WithShortcut(foot.Children[1], flowSendKey)
	retry := sdui.Event(actHandoffRetry)
	retry.Offline, retry.Title = sdui.OfflineRefuse, handoffTitle
	return f.page([]sdui.Node{backlogapi.FormTitle(handoffIcon, handoffHalf), sdui.MutedText(f.line()), sdui.Text(handoffSaved + "."), foot}, retry)
}

func (f formOf) moved() sdui.Screen {
	foot := backlogapi.Footer(handoffFormNode, continuedOpen, sdui.VariantPrimary)
	foot.Children[1] = sdui.WithShortcut(foot.Children[1], flowSendKey)
	open := sdui.Action{Do: sdui.DoReplace, Route: routeSession, Params: map[string]any{paramSession: f.Rec.HandoffTo}}
	return f.page([]sdui.Node{backlogapi.FormTitle(handoffIcon, continuedText), sdui.MutedText(f.line()), foot}, open)
}

// askedHandoff asks the owner with the same facts as the form, since the text of the session goes to the same place.
func askedHandoff(rec record, c heirChoice, place string, now time.Time) sdui.Node {
	ask := rec.HandoffAsk
	name := func(options []sdui.Option, value string) string {
		if i := slices.IndexFunc(options, func(o sdui.Option) bool { return o.Value == value }); i >= 0 {
			return options[i].Label
		}
		return value
	}
	rows := []sdui.Node{
		sdui.StrongText("Hand off “" + cutTitle(cmp.Or(rec.Title, newSessionLabel), continuedTitleAt) + "” to " + c.Label + "?"),
		sdui.StrongText(c.about(true)),
		sdui.MutedText(strings.Join(nonEmpty(name(c.Models, ask.Model), name(c.Efforts, ask.Effort), place), " · ")),
		sdui.Text(handoffGives), sdui.MutedText(closesLine(rec, now)),
	}
	model := cmp.Or(ask.Model, c.Model)
	why := cmp.Or(ask.Why, c.Refused)
	allow := handoffAct
	switch {
	case why != "":
		rows = append(rows, sdui.WithTone(sdui.Text(why), "danger"))
	case c.Warnings[model] != "":
		rows, allow = append(rows, sdui.WithTone(sdui.Text(c.Warnings[model]), "warning")), handoffAnyway
	}
	button := func(action, label, cant, key, variant string) sdui.Node {
		press := sdui.Event(action)
		press.Value, press.Offline, press.Title = map[string]any{"session": rec.ID, "id": ask.ID}, sdui.OfflineRefuse, label
		return sdui.WithShortcut(sdui.WithVariant(onTap(sdui.Button(rec.ID+"/"+action, label, ""), sdui.WithCant(press, cant)), variant), key)
	}
	yes := button(actHandoffAllow, allow, "hand off this session", "opt+1", sdui.VariantPrimary)
	if c.Refused != "" {
		yes = sdui.WithDisabled(yes)
	}
	rows = append(rows, sdui.WithGap(sdui.HStack(yes, button(actHandoffDeny, "Don’t hand off", "decline this handoff", "opt+2", sdui.VariantSecondary)), discussGap))
	card := sdui.WithDock(sdui.Form(rec.ID+"/"+askedHandoffNode, discussRows(rows...)))
	card.Right = contract.RightOwner
	return card
}

// handoffBelow is the request of a handoff under another question, whose answers have the same keys.
func handoffBelow(card sdui.Node, busy bool) sdui.Node {
	if !busy {
		return card
	}
	return onEach(card, func(n sdui.Node) sdui.Node {
		n.Props = maps.Clone(n.Props)
		delete(n.Props, "shortcut")
		return n
	})
}

var errHandoffChanged = errors.New(handoffChanged)

// handoffSent is what the form sends. The client puts the visible fields beside seen.
type handoffSent map[string]any

func (s handoffSent) field(name string) string {
	text, _ := s[name].(string)
	return text
}

// args reads the choice of the person. The agents are those of now, so a press on an old form does not hand off to something that the
// person did not see.
func (s handoffSent) args(session, request string, agents []heirChoice) (handoffArgs, error) {
	id := s.field(handoffFormAgent)
	at := slices.IndexFunc(agents, func(c heirChoice) bool { return c.ID == id })
	if at < 0 {
		return handoffArgs{}, errors.New("invalid_params: pick an agent")
	}
	c := agents[at]
	model, effort := s.field(handoffFormModel+"."+id), s.field(handoffFormEffort+"."+id)
	seen, _ := s[handoffFormSeen].(map[string]any)
	if mark, _ := seen[id+"."+model].(string); mark != c.seen(model) {
		return handoffArgs{}, errHandoffChanged
	}
	if c.Refused != "" {
		return handoffArgs{}, errors.New(c.Refused)
	}
	return handoffArgs{Session: session, Agent: id, Model: unpicked(model), Effort: unpicked(effort), Request: request}, nil
}

func unpicked(value string) string {
	if value == pickDefault {
		return ""
	}
	return value
}

// heirOptions keep the choice of the session also when the agent does not list it any more. fallback is what the agent takes by itself.
func heirOptions(listed []agentsapi.Option, picked, fallback string) ([]sdui.Option, string) {
	var out []sdui.Option
	for _, o := range listed {
		out = append(out, sdui.Option{Value: cmp.Or(o.Value, pickDefault), Label: cmp.Or(o.Label, o.Value, "Default")})
	}
	value := cmp.Or(picked, fallback)
	has := slices.ContainsFunc(out, func(o sdui.Option) bool { return o.Value == value })
	switch {
	case value == "" && len(out) == 0, has:
		return out, value
	case picked != "":
		return append(out, sdui.Option{Value: picked, Label: picked}), picked
	}
	if !slices.ContainsFunc(out, func(o sdui.Option) bool { return o.Value == pickDefault }) {
		out = slices.Insert(out, 0, sdui.Option{Value: pickDefault, Label: "Default"})
	}
	return out, pickDefault
}
