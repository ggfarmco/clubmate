package main

import "strings"

type named struct {
	Action  string
	Label   string
	Subject string
	Heading string
	Short   string
	Still   string
	Slowest string
	Acts    string
}

const (
	kept    = "kept"
	content = "content"
	frame   = "local"
	jump    = "session.jump."
)

var partWords = map[string]string{kept: "loaded", content: "content", frame: "frame"}

var actionNames = []named{
	{Action: "input", Label: "Click or key", Subject: "Clicking and typing", Heading: "Clicks and keys", Short: "input", Still: "input", Slowest: "clicks and keystrokes", Acts: "Clicks and keystrokes"},
	{Action: "type", Label: "Typing", Subject: "Typing", Heading: "Typing", Short: "typing", Still: "typing", Slowest: "letters typed", Acts: "Letters typed"},
	{Action: "palette.open.local", Label: "Command palette", Subject: "Opening the command palette", Heading: "Command palette", Short: "command palette", Still: "palette", Slowest: "openings of the command palette"},
	{Action: "session.switch.kept", Label: "Session · loaded", Subject: "Switching to a loaded session", Heading: "Switching sessions", Short: "session switch", Still: "sessions", Slowest: "switches to a loaded session", Acts: "Switches"},
	{Action: "session.switch.content", Label: "Session · content", Subject: "Loading a session’s content", Heading: "Session content", Short: "session content", Still: "content", Slowest: "loads of session content"},
	{Action: "session.switch.local", Label: "Session · frame", Subject: "Showing a session’s frame", Heading: "Session frame", Short: "session frame", Still: "frames", Slowest: "session frames"},
	{Action: jump + kept, Label: "Session jump · loaded"},
	{Action: jump + content, Label: "Session jump · content"},
	{Action: jump + frame, Label: "Session jump · frame"},
	{Action: "session.new.kept", Label: "New session · loaded", Subject: "Opening a new session with loaded data", Heading: "New sessions with loaded data", Short: "loaded session", Still: "new sessions", Slowest: "new sessions with loaded data"},
	{Action: "session.new.content", Label: "New session · content", Subject: "Loading a new session’s content", Heading: "New session content", Short: "new session data", Still: "session data", Slowest: "loads of new session content"},
	{Action: newSession, Label: "New session · frame", Subject: "Opening a new session", Heading: "New sessions", Short: "new session", Still: "new sessions", Slowest: "new sessions"},
	{Action: "workspace.switch.kept", Label: "Workspace · loaded", Subject: "Switching to a loaded workspace", Heading: "Switching workspaces", Short: "workspace", Still: "workspaces", Slowest: "switches to a loaded workspace", Acts: "Switches"},
	{Action: "workspace.switch.content", Label: "Workspace · content", Subject: "Loading a workspace’s content", Heading: "Workspace content", Short: "workspace data", Still: "workspaces", Slowest: "loads of workspace content"},
	{Action: "workspace.switch.local", Label: "Workspace · frame", Subject: "Showing a workspace’s frame", Heading: "Workspace frame", Short: "workspace frame", Still: "workspaces", Slowest: "workspace frames"},
}

var screenNames = func() []named {
	var out []named
	for _, s := range [][2]string{
		{"agents", "Agents"}, {"factory", "Factory"}, {"editor-nvim", "Neovim"}, {"backlog", "Backlog"}, {"wiki", "Wiki"}, {"terminals", "Terminals"},
		{"cron", "Cron"}, {"triggers", "Triggers"}, {"processes", "Processes"}, {"docs", "Docs"}, {"hooks", "Hooks"}, {"secrets", "Secrets"},
		{"lazygit", "Lazygit"}, {"editor-vscode", "VS Code"}, {"other", "Other"},
	} {
		id, title := s[0], s[1]
		screen := title
		if id == "other" {
			screen = "other screens"
		}
		for _, part := range []string{kept, content, frame} {
			label := title + " · " + partWords[part]
			subject := map[string]string{kept: "Opening " + screen + " with loaded data", content: "Loading the content of " + screen, frame: "Showing the frame of " + screen}[part]
			slowest := map[string]string{kept: "openings of " + screen, content: "loads of " + screen, frame: "frames of " + screen}[part]
			out = append(out, named{Action: "screen." + id + "." + part, Label: label, Subject: subject, Heading: label, Short: title, Still: title, Slowest: slowest})
		}
	}
	return out
}()

func followed() []named {
	var out []named
	for _, list := range [][]named{actionNames, screenNames} {
		for _, name := range list {
			if !strings.HasPrefix(name.Action, jump) {
				out = append(out, name)
			}
		}
	}
	return out
}
