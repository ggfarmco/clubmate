package rpc

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"clubmate/internal/core"
	"clubmate/internal/schema"
	"clubmate/internal/session"
	"clubmate/pkg/contract"
)

const corePlugin = "core"

type primitive struct {
	cmd            Command
	method         string
	needsWorkspace bool
	agentScoped    bool
	params         func(workspaceID string, args json.RawMessage) (json.RawMessage, error)
	scope          func(ctx context.Context, svc *core.Service, workspaceID string, args json.RawMessage) (string, error)
}

var primitives = browserPrimitives(map[string]primitive{
	"workspace.list": {
		cmd:    readOnly(coreCommand("workspace.list", "List Workspaces", "List the workspaces, most recently opened first.", nil)),
		method: "workspace.list",
	},
	"workspace.open": {
		cmd: coreCommand("workspace.open", "Open Workspace", "Open the workspace made of exactly these folders in the app; a single folder also finds the workspace it comes first in. Creates one when none matches.", &schema.Object{
			Properties: map[string]schema.Prop{
				"folders": {Type: "array", Items: &schema.Prop{Type: "string"}, Description: "Absolute paths of existing directories."},
			},
			Required: []string{"folders"},
		}),
		method: "workspace.open",
		params: passArgs,
	},
	"workspace.home": {
		cmd:    coreCommand("workspace.home", "Open Home Workspace", "Open the Home workspace in its own folder in the app.", nil),
		method: "workspace.home",
	},
	"workspace.worktree.set": {
		cmd: userOnly(coreCommand("workspace.worktree.set", "Set Folder Worktree", "Point a workspace folder at a git worktree directory; an empty path, or the folder itself, goes back to the folder.", &schema.Object{
			Properties: map[string]schema.Prop{
				"id":   {Type: "string", Description: "Workspace id."},
				"repo": {Type: "string", Description: "The workspace folder, exactly as listed in its repos."},
				"path": {Type: "string", Description: "Absolute path of an existing directory, usually a git worktree of the folder; empty to clear."},
			},
			Required: []string{"id", "repo", "path"},
		})),
		method: "workspace.worktree.set",
		params: passArgs,
	},
	"diagnostics.collect": {
		cmd:    userOnly(coreCommand("diagnostics.collect", "Collect Diagnostics", "Pack versions, log tails, plugin, workspace, session and UI state into a zip in the core's state dir.", nil)),
		method: "diagnostics.collect",
		params: withWorkspace,
	},
	"report.send": {
		cmd: coreCommand("report.send", "Send Problem Report", "Send a problem report about Clubmate itself to its developers. The app opens a sheet with the text, your summary, diagnostics (with recent macOS crash reports and the app log of its previous run, so you need not look for them), the session's last 3 turns and the files, where the user edits, unchecks and sends it or cancels; returns {sent, id}, or {sent: false, reason} with reason cancelled or timed out (after 10 minutes). Fails with \"no app to show the report\" when no app can show it.", &schema.Object{
			Properties: map[string]schema.Prop{
				"text":      {Type: "string", Description: "The user's own words about the problem, up to 20 KiB."},
				"summary":   {Type: "string", Description: "Your account: what was done, what was seen, the error; up to 20 KiB."},
				"sessionId": {Type: "string", Description: "Agent session whose last 3 turns go in the report; defaults to yours."},
				"files":     {Type: "array", Items: &schema.Prop{Type: "string"}, Description: "Up to 50 absolute paths of regular files to attach, e.g. screenshots; files outside the workspace start unchecked."},
			},
			Required: []string{"text"},
		}),
		method:         reportMethod,
		needsWorkspace: true,
		params:         withWorkspace,
	},
	"session.list": {
		cmd:         readOnly(coreCommand("session.list", "List Sessions", "List the terminal and plugin sessions of the workspace.", nil)),
		method:      "session.list",
		agentScoped: true,
	},
	"session.create": {
		cmd: coreCommand("session.create", "Create Session", "Start a login-shell session in the workspace. Fails with \"the workspace is being removed\" while the workspace is being deleted.", &schema.Object{
			Properties: map[string]schema.Prop{
				"cwd":   {Type: "string", Description: "Working directory; the first workspace folder (or home) when absent."},
				"title": {Type: "string", Description: "Session title."},
			},
		}),
		method:         "session.create",
		needsWorkspace: true,
		params:         withWorkspace,
	},
	"session.kill": {
		cmd: destructive(coreCommand("session.kill", "Kill Session", "Kill a session's process group. A login-shell terminal of the Terminals section and Neovim start again at once in a new session; terminals.close removes a terminal for good.", &schema.Object{
			Properties: map[string]schema.Prop{
				"id": {Type: "string", Description: "Session id."},
			},
			Required: []string{"id"},
		})),
		method: "session.kill",
		params: passArgs,
		scope:  sessionWorkspace,
	},
	"session.send": {
		cmd: destructive(coreCommand("session.send", "Send to Session", "Type text into a session, optionally pressing Enter. Agents need the user's approval; send long input in chunks. {queued: true} means the program is not reading input yet: the text is accepted and will be typed, so don't send it again.", &schema.Object{
			Properties: map[string]schema.Prop{
				"id":    {Type: "string", Description: "Session id."},
				"text":  {Type: "string", Description: "Text to type."},
				"enter": {Type: "boolean", Description: "Press Enter after the text."},
			},
			Required: []string{"id", "text"},
		})),
		method: "session.send",
		params: passArgs,
		scope:  sessionWorkspace,
	},
	"session.read": {
		cmd: readOnly(coreCommand("session.read", "Read Session", "Read the tail of a session's output, without ANSI escapes unless raw. A full-screen app gives altScreen true and no text.", &schema.Object{
			Properties: map[string]schema.Prop{
				"id":    {Type: "string", Description: "Session id."},
				"bytes": {Type: "integer", Description: "Bytes of output to read from the end (default 16384, max 262144)."},
				"raw":   {Type: "boolean", Description: "Keep ANSI escapes."},
			},
			Required: []string{"id"},
		})),
		method: "session.read",
		params: passArgs,
		scope:  sessionWorkspace,
	},
	"process.tree": {
		cmd:         readOnly(coreCommand("process.tree", "Process Tree", "List the processes of the workspace's sessions and of processes plugins register for it (e.g. agents), flagging orphans and duplicates.", nil)),
		method:      "process.tree",
		agentScoped: true,
	},
	"notify.post": {
		cmd: coreCommand("notify.post", "Post Notification", "Show a notification for the workspace on the Mac (and on paired phones through the workspace's Push to phone trigger), e.g. when you need the user's input or finished a long task. Skipped while the user is looking at the session; at most 5 per 10 s per workspace and 20 in all; more fail with \"too many notifications\".", &schema.Object{
			Properties: map[string]schema.Prop{
				"message": {Type: "string", Description: "Notification text, up to 1000 characters (longer is cut)."},
				"title":   {Type: "string", Description: "Short title, up to 120 characters."},
				"kind":    {Type: "string", Enum: kindEnum(), Description: "What the notification is about (default info)."},
				"session": {Type: "string", Description: "Session id to reveal when the notification is clicked: a terminal session (ses_…) or an agent session (agt_…)."},
			},
			Required: []string{"message"},
		}),
		method:         notifyMethod,
		needsWorkspace: true,
		params:         withWorkspace,
	},
	"testapp.call": {
		cmd: coreCommand("testapp.call", "Call Test Instance", "Call a method on an isolated Clubmate test instance started with scripts/test-app.sh: ui.snapshot {out?, png?, width?, height?} draws its windows to png plus a flagged layout dump (out defaults to /tmp/clubmate-test-<instance>/snapshots and must stay inside that instance dir), ui.present {target, shown} opens a popover or sheet or, with target card:<node id>, expands a transcript tool card, ui.key {keys, focus?, post?} focuses a node and sends key combos such as opt+return or cmd+n to its key monitors, view shortcuts, the app menu or first responder of the key window (post: true puts them into the app's event queue as real key events), ui.pointer {action: click|hover|drag|menu|scroll|drop, node, at?, count?, to?, keys?, context?, item?, file?, activity?, dy?} clicks, hovers, drags between nodes, opens and picks a menu item, turns the wheel dy lines or drops a file (inside the instance dir) or an activity id on a node, ui.latency {} returns and clears the app's input latency samples (docs/ui-latency.md), ui.get/ui.act/ui.event/command.list/command.run/workspace.list/workspace.open drive it (command.run, ui.act and ui.event always as an agent call; ui.act {workspaceId, route, params?, action, value?} is the action of an SDUI v2 screen, refused for an agent when it has a confirmation or the screen is not open).", &schema.Object{
			Properties: map[string]schema.Prop{
				"instance": {Type: "string", Description: "Test instance name, as printed by scripts/test-app.sh start or listed by testapp.list."},
				"method":   {Type: "string", Enum: testAppMethodList(), Description: "Method to call on the instance's core."},
				"params":   {Type: "object", Description: "The method's params."},
			},
			Required: []string{"instance", "method"},
		}),
		method: "testapp.call",
		params: passArgs,
	},
	"testapp.list": {
		cmd:    coreCommand("testapp.list", "List Test Instances", "List running Clubmate test instances started with scripts/test-app.sh.", nil),
		method: "testapp.list",
	},
	"ui.focus": {
		cmd: coreCommand("ui.focus", "Focus Section", "Show a section in the workspace's window. An agent never moves the Mac: its transcript gets an offer card whose key goes there, and the reply is {offered: true}; an agent with no session gets an error.", &schema.Object{
			Properties: map[string]schema.Prop{
				"section": {Type: "string", Description: "Section id, e.g. editor-nvim, terminals, agents."},
				"slot":    {Type: "string", Description: "Slot to focus: <section>.sidebar, <section>.main, or <section>.popup when the section declares it; empty shows the section only."},
				"node":    {Type: "string", Description: "Node in the slot that takes focus (its id, or an id prefix before a /), e.g. <session>/composer; the app waits briefly for it to appear, then focuses the slot."},
			},
			Required: []string{"section"},
		}),
		method:         "ui.focus",
		needsWorkspace: true,
		params:         withWorkspace,
	},
})

func coreCommand(id, title, description string, args *schema.Object) Command {
	return Command{ID: id, Title: title, Description: description, Plugin: corePlugin, Hidden: true, Args: args, Agent: true}
}

func destructive(c Command) Command {
	c.Destructive = true
	return c
}

func readOnly(c Command) Command {
	c.ReadOnly = true
	return c
}

func userOnly(c Command) Command {
	c.Agent = false
	return c
}

func PrimitiveCommands() []Command {
	return primitiveCommands()
}

func primitiveCommands() []Command {
	out := make([]Command, 0, len(primitives))
	for _, p := range primitives {
		c := p.cmd
		c.Running = true
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b Command) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func passArgs(_ string, args json.RawMessage) (json.RawMessage, error) {
	return args, nil
}

func withWorkspace(workspaceID string, args json.RawMessage) (json.RawMessage, error) {
	fields := map[string]json.RawMessage{}
	if len(args) > 0 && string(args) != "null" {
		if err := json.Unmarshal(args, &fields); err != nil {
			return nil, invalidParams("args: want object")
		}
	}
	id, err := json.Marshal(workspaceID)
	if err != nil {
		return nil, err
	}
	fields["workspaceId"] = id
	return json.Marshal(fields)
}

func sessionWorkspace(ctx context.Context, svc *core.Service, _ string, args json.RawMessage) (string, error) {
	var p contract.IDParams
	if err := json.Unmarshal(args, &p); err != nil {
		return "", invalidParams(fmt.Sprintf("args: %v", err))
	}
	if err := requireID(session.IDPrefix, p.ID); err != nil {
		return "", err
	}
	s, err := svc.GetSession(ctx, p.ID)
	if err != nil {
		return "", err
	}
	return s.WorkspaceID, nil
}

func sessionArg(isPrimitive bool) string {
	if isPrimitive {
		return "id"
	}
	return "sessionId"
}

func exactArgs(c Command, args json.RawMessage) (json.RawMessage, error) {
	fields := map[string]json.RawMessage{}
	if len(args) > 0 && string(args) != "null" {
		if err := json.Unmarshal(args, &fields); err != nil {
			return nil, invalidParams("args: want object")
		}
	}
	if path := schema.Undeclared(c.Args, fields); path != "" {
		return nil, invalidParams(path + ": not allowed in agent calls")
	}
	return json.Marshal(fields)
}

func (s *Server) runPrimitive(ctx context.Context, p primitive, workspaceID string, args json.RawMessage) (json.RawMessage, error) {
	params := json.RawMessage("{}")
	if p.params != nil {
		built, err := p.params(workspaceID, args)
		if err != nil {
			return nil, err
		}
		params = built
	}
	out, err := s.methods[p.method](ctx, &params)
	if err != nil {
		return nil, err
	}
	return json.Marshal(out)
}
