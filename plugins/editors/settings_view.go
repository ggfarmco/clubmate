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
	settingsSlot = "editors.settings"

	actPick   = "pick-"
	actType   = "type-"
	actRunsIn = "runs-in"
	actAsk    = "ask-"

	inTerminal = "terminal"
	inWindow   = "window"
)

var (
	errSettingsUser  = errors.New("only the user changes the editor settings")
	errSettingsEvent = errors.New("unknown settings event")
)

func renderSettings(ctx context.Context, h *pluginsdk.Host, now launch.Settings) error {
	_, err := h.Render(ctx, "", settingsSlot, settingsView(now))
	return err
}

func (a *app) settingsEvent(ctx context.Context, _ *pluginsdk.Host, ev pluginsdk.UIEvent) (any, error) {
	if ev.Slot != settingsSlot {
		return nil, errSettingsEvent
	}
	if !ev.ByUser() {
		return nil, errSettingsUser
	}
	switch ev.Action {
	case actAsk + launch.ForFiles:
		return nil, a.launch.AskAgent(ctx, launch.Who{User: true}, ev.WorkspaceID, launch.ForFiles)
	case actAsk + launch.ForReviews:
		return nil, a.launch.AskAgent(ctx, launch.Who{User: true}, ev.WorkspaceID, launch.ForReviews)
	}
	var value string
	if err := json.Unmarshal(ev.Value, &value); err != nil {
		return nil, fmt.Errorf("%s: %w", ev.Action, err)
	}
	switch ev.Action {
	case actPick + launch.ForFiles:
		return nil, a.launch.Pick(ctx, launch.ForFiles, value)
	case actPick + launch.ForReviews:
		return nil, a.launch.Pick(ctx, launch.ForReviews, value)
	case actType + launch.ForFiles:
		return nil, a.launch.Type(ctx, launch.ForFiles, value)
	case actType + launch.ForReviews:
		return nil, a.launch.Type(ctx, launch.ForReviews, value)
	case actRunsIn:
		return nil, a.launch.RunsIn(ctx, value == inTerminal)
	}
	return nil, errSettingsEvent
}

func settingsView(now launch.Settings) sdui.Node {
	return sdui.VStack(sdui.SettingsMain(filesCard(now.Files)...), sdui.SettingsMain(reviewsCard(now.Reviews)...))
}

func filesCard(s launch.Setting) []sdui.Node {
	rows := []sdui.Node{pickRow(launch.ForFiles, "Open files in", "Choose an editor", "editor vs code cursor zed goland idea vim", s, filesCaption(s))}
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
		sdui.SettingRowUnder("Runs in", sdui.WithAction(runs, actRunsIn), warning...),
	)
	return append(rows, askRow(launch.ForFiles, "editor", s.Field)...)
}

func reviewsCard(s launch.Setting) []sdui.Node {
	rows := []sdui.Node{pickRow(launch.ForReviews, "Open reviews in", "Choose a command", "review diff full diff", s, []sdui.Node{sdui.MutedText(reviewsCaption(s))})}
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
	custom := "Custom command…"
	if s.Picked == launch.CommandID {
		custom = "Custom command"
	}
	options = append(options, sdui.Option{Value: launch.CommandID, Label: custom})
	control := sdui.WithAction(sdui.Select(actPick+what, options, s.Picked), actPick+what)
	return sdui.WithKeywords(sdui.SettingRowUnder(label, control, caption...), keywords)
}

func commandRow(what, label, example string, f *launch.Field, hint ...sdui.Node) sdui.Node {
	if f.Refusal != nil && f.Command != "" {
		hint = toned(sdui.ToneDanger, f.Refusal.Lead, f.Refusal.Rest)
	}
	return sdui.SettingRowUnder(label, sdui.WithAction(sdui.TextField(actType+what, f.Command, example), actType+what), hint...)
}

func askRow(what, noun string, f *launch.Field) []sdui.Node {
	if f.Refusal == nil {
		return nil
	}
	caption := "Name your " + noun + " in the chat. The agent finds the command, and you turn it on."
	return []sdui.Node{sdui.SettingRow("Command from an agent", caption, sdui.WithAction(sdui.Button(actAsk+what, "Ask an agent", ""), actAsk+what))}
}

func filesCaption(s launch.Setting) []sdui.Node {
	text := ""
	switch {
	case s.Field != nil && s.Field.Refusal != nil:
		text = untilItWorks("Files open", "Files don’t open", s)
	case s.Gone:
		return toned(sdui.ToneWarning, s.Name+" is not on this Mac any more.", "Choose another editor.")
	case s.Picked == "":
		text = "Neovim is off. Choose another editor to open files from Clubmate."
	case s.Picked == editorapi.NeovimID:
		text = "Files open here in Clubmate, on the Neovim screen."
	case s.Field != nil:
		text = "Save in " + s.Name + " before you switch branches: Clubmate can’t see unsaved changes."
	case s.Linked:
		text = "Files open in " + s.Name + ", outside Clubmate. An unsaved file there stops a branch switch."
	default:
		text = "Files open in " + s.Name + ", outside Clubmate. Save there before you switch branches: Clubmate can’t see unsaved changes."
	}
	return []sdui.Node{sdui.MutedText(text)}
}

func reviewsCaption(s launch.Setting) string {
	switch {
	case s.Field != nil && s.Field.Refusal != nil:
		return untilItWorks("Reviews open", "Reviews don’t open", s)
	case s.Picked == "":
		return "Neovim is off, so Full diff and the review buttons are hidden. Choose a command to show them."
	case s.Field == nil:
		return "Full diff opens there too. You can comment on lines, and Clubmate counts the files you viewed."
	case s.Field.ComparesItself:
		return "Review buttons open " + s.Name + " in a Clubmate terminal. No comments on lines, no count of viewed files. Write comments in the chat."
	}
	return "Full diff opens there too, in a Clubmate terminal. No comments on lines, no count of viewed files. Write comments in the chat."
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
