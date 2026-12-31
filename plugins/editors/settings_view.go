package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/editors/internal/launch"
	"clubmate/plugins/internal/editorapi"
)

const (
	routeSettings = "editors.settings"

	actPick   = "pick-"
	actType   = "type-"
	actRunsIn = "runs-in"
	actAsk    = "ask-"

	inTerminal = "terminal"
	inWindow   = "window"
)

var (
	errSettingsUser = errors.New("only the user changes the editor settings")
	errWhichAsk     = errors.New("Show one workspace in Clubmate first: the agent works in it.")
)

func (a *app) addRoutes(h *pluginsdk.Host) {
	h.Route(routeSettings, func(ctx context.Context, _ pluginsdk.ScreenRequest) (sdui.Screen, error) { return a.settings(ctx) })
	for _, what := range []string{launch.ForFiles, launch.ForReviews} {
		h.On(routeSettings, actPick+what, pressed(func(ctx context.Context, value string) error { return a.launch.Pick(ctx, what, value) }))
		h.On(routeSettings, actType+what, pressed(func(ctx context.Context, value string) error { return a.launch.Type(ctx, what, value) }))
		h.On(routeSettings, actAsk+what, func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
			return sdui.Result{}, a.ask(ctx, h, ev, what)
		})
	}
	h.On(routeSettings, actRunsIn, pressed(func(ctx context.Context, value string) error { return a.launch.RunsIn(ctx, value == inTerminal) }))
}

func (a *app) settings(ctx context.Context) (sdui.Screen, error) {
	now, err := a.launch.Drawn(ctx)
	if err != nil {
		return sdui.Screen{}, err
	}
	return sdui.Screen{Tree: settingsView(now), Meta: sdui.ScreenMeta{Title: "Editors"}}, nil
}

func pressed(run func(ctx context.Context, value string) error) pluginsdk.ActionFunc {
	return func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
		if !ev.IsOwnerHere() {
			return sdui.Result{}, errSettingsUser
		}
		var in struct {
			Value *string `json:"value"`
		}
		if err := json.Unmarshal(ev.Value, &in); err != nil || in.Value == nil {
			return sdui.Result{}, fmt.Errorf("%s: want {value}", ev.Action)
		}
		return sdui.Result{}, run(ctx, *in.Value)
	}
}

// ask starts the chat in the workspace that the pressing device shows: the settings page itself belongs to none.
func (a *app) ask(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent, what string) error {
	if !ev.IsOwnerHere() {
		return errSettingsUser
	}
	if ev.By.Device == "" {
		return errWhichAsk
	}
	screens, err := h.ClientScreens(ctx, ev.By.Device)
	if err != nil {
		return err
	}
	front := ""
	for _, s := range screens {
		if s.Workspace == "" || s.Workspace == front {
			continue
		}
		if front != "" {
			return errWhichAsk
		}
		front = s.Workspace
	}
	if front == "" {
		return errWhichAsk
	}
	return a.launch.AskAgentAt(ctx, front, what)
}

func changes(n sdui.Node) sdui.Node {
	n.On = map[string]sdui.Action{sdui.OnChange: {Do: sdui.DoEvent, Action: n.ID, Value: map[string]any{"value": sdui.X("field('" + n.ID + "')")}}}
	return n
}

func settingsView(now launch.Settings) sdui.Node {
	return sdui.VStack(sdui.SettingsMain(filesCard(now.Files)...), sdui.SettingsMain(reviewsCard(now.Reviews)...))
}

func filesCard(s launch.Setting) []sdui.Node {
	rows := []sdui.Node{pickRow(launch.ForFiles, "Open files in", "Choose an editor", "editor editors neovim nvim vs code cursor zed goland idea vim", s, filesCaption(s))}
	if s.Field == nil {
		return rows
	}
	runs := sdui.WithSegmented(sdui.Select(actRunsIn, []sdui.Option{{Value: inTerminal, Label: "Clubmate terminal"}, {Value: inWindow, Label: "Its own window"}}, runsIn(s.Field.Terminal)))
	var warning []sdui.Node
	if name := s.Field.NeedsTerminal; name != "" {
		warning = toned(sdui.ToneWarning, name+" needs a terminal.", "Set Runs in to Clubmate terminal.")
	}
	rows = append(rows,
		commandRow(launch.ForFiles, "File command", "vi +{line} {file}", s.Field, sdui.MutedText("Clubmate fills in {file}, {line}, {col} and {root}, the worktree folder.")),
		sdui.SettingRowUnder("Runs in", changes(runs), warning...),
	)
	return append(rows, askRow(launch.ForFiles, "editor", s.Field)...)
}

func reviewsCard(s launch.Setting) []sdui.Node {
	rows := []sdui.Node{pickRow(launch.ForReviews, "Open reviews in", "Choose a command", "review diff full diff", s, reviewsCaption(s))}
	if s.Field == nil {
		return rows
	}
	hint := []sdui.Node{sdui.MutedText("Clubmate fills in {range}, the changes to review, and {root}.")}
	if s.Field.ComparesItself {
		hint = toned(sdui.ToneWarning, s.Name+" doesn’t get the changes to review.", "It opens on the worktree, where committed work may not show. A command with {range} gets them.")
	}
	rows = append(rows, commandRow(launch.ForReviews, "Review command", "git diff {range}", s.Field, hint...))
	return append(rows, askRow(launch.ForReviews, "review tool", s.Field)...)
}

func pickRow(what, label, none, keywords string, s launch.Setting, caption []sdui.Node) sdui.Node {
	var options []sdui.Option
	if s.Picked == "" {
		options = append(options, sdui.Option{Label: none})
	}
	for _, e := range s.Editors {
		options = append(options, sdui.Option{Value: e.ID, Label: e.Name})
	}
	options = append(options, sdui.Option{Value: launch.CommandID, Label: "Custom command"})
	control := changes(sdui.Select(actPick+what, options, s.Picked))
	return sdui.WithKeywords(sdui.SettingRowUnder(label, control, caption...), keywords)
}

func commandRow(what, label, example string, f *launch.Field, hint ...sdui.Node) sdui.Node {
	if f.Refusal != nil && f.Command != "" {
		hint = toned(sdui.ToneDanger, f.Refusal.Lead, f.Refusal.Rest)
	}
	return sdui.SettingRowUnder(label, changes(sdui.TextField(actType+what, f.Command, example)), hint...)
}

func askRow(what, noun string, f *launch.Field) []sdui.Node {
	if f.Refusal == nil {
		return nil
	}
	caption := "Name your " + noun + " in the chat. The agent finds the command, and you turn it on."
	button := sdui.Button(actAsk+what, "Ask an agent", "")
	button.On = map[string]sdui.Action{sdui.OnTap: sdui.Event(actAsk + what)}
	return []sdui.Node{sdui.SettingRow("Command from an agent", caption, button)}
}

func filesCaption(s launch.Setting) []sdui.Node {
	text := ""
	switch {
	case s.Field != nil && s.Field.Refusal != nil:
		text = untilItWorks("Files open", "Files don’t open", s)
	case s.Gone && s.Name == editorapi.NeovimName:
		return neovimMissing("editor")
	case s.Gone:
		return toned(sdui.ToneWarning, s.Name+" is not on this Mac any more.", "Choose another editor.")
	case s.Picked == "":
		text = editorapi.NoEditorChosen + " Choose one to open files from Clubmate."
	case s.Picked == editorapi.NeovimID:
		text = "Files open in a Clubmate terminal with your Neovim settings."
	case s.Field != nil:
		text = "Save in " + s.Name + " before you switch branches: Clubmate can’t see unsaved changes."
	case s.Linked:
		text = "Files open in " + s.Name + ", outside Clubmate. An unsaved file there stops a branch switch."
	default:
		text = "Files open in " + s.Name + ", outside Clubmate. Save there before you switch branches: Clubmate can’t see unsaved changes."
	}
	return []sdui.Node{sdui.MutedText(text)}
}

func reviewsCaption(s launch.Setting) []sdui.Node {
	text := "Full diff opens there too, in a Clubmate terminal. No comments on lines, no count of viewed files. Write comments in the chat."
	switch {
	case s.Field != nil && s.Field.Refusal != nil:
		text = untilItWorks("Reviews open", "Reviews don’t open", s)
	case s.Gone && s.Name == editorapi.NeovimName:
		return neovimMissing("command")
	case s.Picked == "":
		text = "No command is chosen, so Full diff and the review buttons are hidden. Choose one to show them."
	case s.Field == nil:
		text = "Full diff opens there too, in a Clubmate terminal. You can comment on lines, and Clubmate counts the files you viewed."
	case s.Field.ComparesItself:
		text = "Review buttons open " + s.Name + " in a Clubmate terminal. No comments on lines, no count of viewed files. Write comments in the chat."
	}
	return []sdui.Node{sdui.MutedText(text)}
}

func neovimMissing(other string) []sdui.Node {
	return toned(sdui.ToneWarning, editorapi.NotFound(editorapi.NeovimName), "Install it or choose another "+other+".")
}

func untilItWorks(open, closed string, s launch.Setting) string {
	if s.Name == "" || s.Gone {
		return closed + " until this command works."
	}
	return open + " in " + s.Name + " until this command works."
}

func toned(tone, lead, rest string) []sdui.Node {
	return []sdui.Node{sdui.WithTone(sdui.MutedText(lead), tone), sdui.MutedText(rest)}
}

func runsIn(terminal bool) string {
	if terminal {
		return inTerminal
	}
	return inWindow
}
