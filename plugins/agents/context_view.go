package main

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/internal/claudectx"
	"clubmate/plugins/internal/claudecli"
)

const (
	actContext  = "context"
	contextNode = "context"
	contextKey  = "cmd+i"

	ctxGroup        = "g:"
	ctxInstructions = "instructions"
	ctxChat         = "chat"
	ctxChatItem     = "c:"
	contextLabel    = "Context"
	transcriptLabel = "Transcript"
	chatGroupLabel  = "Next message"
	chipNote        = "Goes with your next message. × on the chip leaves it out."
	noContextLog    = "Claude has not written a log for this session yet."
	deferredNote    = "Loaded on demand through ToolSearch; the log has no description for it."
	notUsed         = "Not used in this session."
)

type contextScreen struct {
	Data     claudectx.Context
	Problem  string
	Selected string
	Open     map[string]bool
	Worktree string
	// Whole is the sheet of a client: it folds the groups itself and asks for an item with the param item.
	Whole bool
}

type contextGroup struct {
	id    string
	label string
	icon  string
	items []contextItem
	used  int
}

type contextItem struct {
	id       string
	label    string
	detail   string
	icon     string
	tone     string
	muted    bool
	truncate string
	title    string
	meta     string
	body     string
	note     string
}

func contextButton(sc screen) (sdui.Node, bool) {
	rec := sc.View.Session
	if !hasContext(rec) {
		return sdui.Node{}, false
	}
	label, icon := contextLabel, "list.bullet.rectangle"
	if sc.Context != nil {
		label, icon = transcriptLabel, "bubble.left"
	}
	return sdui.WithShortcut(sdui.WithAction(sdui.Button(rec.ID+"/"+contextNode+"/toggle", label, icon), actContext), contextKey), true
}

func hasContext(rec record) bool {
	return agent.Can(agentOf(rec)).Context && rec.AgentSessionID != ""
}

func contextView(sc screen) sdui.Node {
	c := sc.Context
	var groups []contextGroup
	if sc.Code != nil && len(sc.Code.Chips) > 0 {
		groups = append(groups, chipGroup(sc.Code.Chips))
	}
	switch {
	case c.Problem == "":
		groups = append(groups, contextGroups(*c)...)
	case len(groups) == 0:
		return sdui.EmptyState(c.Problem, sdui.EmptyProps{Icon: "doc.text.magnifyingglass"})
	}
	selected := c.Selected
	if selected == "" && len(groups[0].items) > 0 {
		selected = groups[0].items[0].id
	}
	var items []sdui.TreeItem
	var body sdui.Node
	for _, g := range groups {
		open := c.Open[g.id]
		if _, set := c.Open[g.id]; !set {
			open = g.id == ctxInstructions || g.id == ctxChat
		}
		gi := sdui.TreeItem{ID: ctxGroup + g.id, Label: g.label, Icon: g.icon, Detail: groupDetail(g), HasChildren: len(g.items) > 0, Expanded: open}
		for _, it := range g.items {
			if open || c.Whole {
				gi.Children = append(gi.Children, sdui.TreeItem{ID: it.id, Label: it.label, Detail: it.detail, Icon: it.icon, Tone: it.tone, Muted: it.muted, Truncate: it.truncate})
			}
			if it.id == selected {
				body = itemBody(it)
			}
		}
		if gi.ID == selected {
			body = sdui.MutedText(g.label + ": " + groupDetail(g))
		}
		items = append(items, gi)
	}
	if body.Type == "" {
		body = sdui.MutedText("Pick an item to read what the session sees.")
	}
	tree := sdui.Tree(sc.View.Session.ID+"/"+contextNode, items, selected)
	if c.Whole {
		tree = onEvent(tree, sdui.OnSelect, sdui.Action{Do: sdui.DoReplace, Route: routeContext, Params: map[string]any{paramSession: sc.View.Session.ID, paramItem: sdui.X("item.id")}})
	}
	split := sdui.Split("vertical", tree, sdui.Scroll(body))
	var head []sdui.Node
	for _, line := range []string{contextLine(sc.View.Session, sc.View.Usage, sc.HandoffLimit), c.Problem} {
		if line != "" {
			head = append(head, sdui.MutedText(line))
		}
	}
	if len(head) == 0 {
		return split
	}
	return sdui.VStack(append(head, split)...)
}

func contextGroups(c contextScreen) []contextGroup {
	d := c.Data
	instructions := contextGroup{id: ctxInstructions, label: "Instructions", icon: "doc.text"}
	for _, f := range d.Instructions {
		kind := strings.ToLower(f.Kind)
		if f.Kind == "AutoMem" {
			kind = "memory"
		}
		if f.Nested {
			kind += " · nested"
		}
		path := displayPath(f.Path, c.Worktree)
		instructions.items = append(instructions.items, contextItem{id: "i:" + f.Path, label: path, detail: kind, truncate: "middle", title: path, meta: f.Path, body: f.Content})
	}
	mcp := contextGroup{id: "mcp", label: "MCP servers", icon: "server.rack"}
	for _, e := range d.MCP {
		mcp.items = append(mcp.items, contextItem{id: "m:" + e.Name, label: e.Name, title: e.Name, body: e.Text, note: "The server sent no instructions."})
	}
	for _, n := range d.NeedsAuth {
		mcp.items = append(mcp.items, contextItem{id: "mx:" + n, label: n, detail: "needs sign-in", icon: "exclamationmark.triangle", tone: "warning", title: n, note: "Its tools are unavailable until it is authorised."})
	}
	for _, n := range d.Failed {
		mcp.items = append(mcp.items, contextItem{id: "mx:" + n, label: n, detail: "failed", icon: "xmark.octagon", tone: "danger", title: n, note: "The server did not start; its tools are unavailable."})
	}
	hooks := contextGroup{id: "hooks", label: "Hooks", icon: "bolt"}
	for _, e := range d.Hooks {
		hooks.items = append(hooks.items, contextItem{id: "h:" + e.Name, label: e.Name, title: e.Name, meta: "Context added by the " + e.Name + " hook", body: e.Text})
	}
	return []contextGroup{
		instructions,
		usedGroup("skills", "Skills", "sparkles", "s:", d.Skills, ""),
		mcp,
		hooks,
		usedGroup("subagents", "Subagents", "person.2", "a:", d.Subagents, ""),
		usedGroup("tools", "Tools", "wrench.and.screwdriver", "t:", d.Tools, ""),
		usedGroup("deferred", "Deferred tools", "clock", "d:", d.Deferred, deferredNote),
	}
}

func chipGroup(chips []contextChip) contextGroup {
	g := contextGroup{id: ctxChat, label: chatGroupLabel, icon: "paperclip"}
	for _, c := range chips {
		it := contextItem{id: ctxChatItem + c.chip.ID, label: c.chip.Path, title: c.chip.Path, meta: chipNote, body: c.att.Text, truncate: "middle"}
		if c.att.Kind == "file" {
			it.label, it.body = filepath.Base(c.att.Path), c.att.Path
		}
		g.items = append(g.items, it)
	}
	return g
}

func usedGroup(id, label, icon, prefix string, entries []claudectx.Entry, note string) contextGroup {
	g := contextGroup{id: id, label: label, icon: icon}
	for _, e := range entries {
		it := contextItem{id: prefix + e.Name, label: e.Name, title: e.Name, body: e.Text, note: note, muted: e.Uses == 0, meta: notUsed}
		if e.Uses > 0 {
			g.used++
			it.detail = "×" + strconv.Itoa(e.Uses)
			it.meta = "Used " + times(e.Uses) + " in this session."
		}
		g.items = append(g.items, it)
	}
	return g
}

func times(n int) string {
	if n == 1 {
		return "once"
	}
	return strconv.Itoa(n) + " times"
}

func groupDetail(g contextGroup) string {
	n := strconv.Itoa(len(g.items))
	if g.used > 0 {
		return strconv.Itoa(g.used) + " of " + n + " used"
	}
	return n
}

func itemBody(it contextItem) sdui.Node {
	children := []sdui.Node{{Type: "text", Props: map[string]any{"text": it.title, "style": "title"}}}
	if it.meta != "" && it.meta != it.title {
		children = append(children, sdui.MutedText(it.meta))
	}
	switch {
	case it.body != "":
		children = append(children, sdui.Markdown(it.body))
	case it.note != "":
		children = append(children, sdui.MutedText(it.note))
	}
	return sdui.VStack(children...)
}

func displayPath(path, worktree string) string {
	if rel, err := filepath.Rel(worktree, path); err == nil && worktree != "" && !strings.HasPrefix(rel, "..") {
		return rel
	}
	if home, err := os.UserHomeDir(); err == nil {
		if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
			path = "~/" + rest
		}
	}
	parts := strings.Split(path, string(filepath.Separator))
	if len(parts) <= 4 {
		return path
	}
	return strings.Join([]string{parts[0], "…", parts[len(parts)-2], parts[len(parts)-1]}, string(filepath.Separator))
}

func (v *sessionUI) contextEvent(action, id string) {
	switch action {
	case actContext:
		if id != "" {
			v.context, v.contextSelected = true, ctxChatItem+id
			if v.contextOpen == nil {
				v.contextOpen = map[string]bool{}
			}
			v.contextOpen[ctxChat] = true
			return
		}
		v.context = !v.context
	case actSelect:
		v.contextSelected = id
	case actExpand, actCollapse:
		if v.contextOpen == nil {
			v.contextOpen = map[string]bool{}
		}
		v.contextOpen[strings.TrimPrefix(id, ctxGroup)] = action == actExpand
	}
}

func isContextEvent(ev pluginsdk.UIEvent) (string, bool) {
	sid, rest, ok := strings.Cut(ev.NodeID, "/")
	if ok && ev.Action == actContext && strings.HasPrefix(rest, "composer/") {
		return sid, true
	}
	if !ok || (rest != contextNode && !strings.HasPrefix(rest, contextNode+"/")) {
		return "", false
	}
	return sid, true
}

func (u *uiState) contextScreen(st *sessionUI, rec record) *contextScreen {
	u.uiMu.Lock()
	open, selected, reader := st.context, st.contextSelected, st.contextReader
	expanded := maps.Clone(st.contextOpen)
	u.uiMu.Unlock()
	if !open || !hasContext(rec) {
		return nil
	}
	c := &contextScreen{Selected: selected, Open: expanded, Worktree: rec.Worktree}
	if reader == nil {
		path, err := claudectx.Find(claudecli.ConfigDir(), rec.AgentSessionID)
		if err != nil {
			c.Problem = problemText(err)
			return c
		}
		reader = claudectx.NewReader(path)
		u.uiMu.Lock()
		st.contextReader = reader
		u.uiMu.Unlock()
	}
	data, err := reader.Read()
	if err != nil {
		c.Problem = problemText(err)
		return c
	}
	c.Data = data
	return c
}

func problemText(err error) string {
	if errors.Is(err, claudectx.ErrNoLog) || errors.Is(err, os.ErrNotExist) {
		return noContextLog
	}
	return err.Error()
}

func (a *app) contextAct(ev pluginsdk.UIEvent, sid string) error {
	if _, err := a.lookup(ev.WorkspaceID, sid); err != nil {
		return err
	}
	id := chipTarget(ev)
	if ev.Action != actContext {
		var err error
		if id, err = itemID(ev); err != nil {
			return err
		}
	}
	st := a.sessionState(ev.WorkspaceID, sid)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	st.contextEvent(ev.Action, id)
	return nil
}

func chipTarget(ev pluginsdk.UIEvent) string {
	var id string
	if json.Unmarshal(ev.Value, &id) != nil {
		return ""
	}
	return id
}
