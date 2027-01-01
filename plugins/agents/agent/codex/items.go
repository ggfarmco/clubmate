package codex

import (
	"cmp"
	"encoding/json"
	"regexp"
	"strings"

	"clubmate/plugins/agents/harness"
)

const (
	actionRead   = "read"
	actionList   = "listFiles"
	actionSearch = "search"
)

type item struct {
	Type   string          `json:"type"`
	ID     string          `json:"id"`
	Status string          `json:"status"`
	Text   string          `json:"text"`
	Path   string          `json:"path"`
	Tool   string          `json:"tool"`
	Error  json.RawMessage `json:"error"`
	Result json.RawMessage `json:"result"`

	Summary []string        `json:"summary"`
	Content json.RawMessage `json:"content"`

	Command  string          `json:"command"`
	Cwd      string          `json:"cwd"`
	Source   string          `json:"source"`
	Actions  []commandAction `json:"commandActions"`
	Output   string          `json:"aggregatedOutput"`
	ExitCode *int            `json:"exitCode"`

	Changes []fileChange `json:"changes"`

	Server       string          `json:"server"`
	Namespace    string          `json:"namespace"`
	Arguments    json.RawMessage `json:"arguments"`
	ContentItems json.RawMessage `json:"contentItems"`

	Query  string     `json:"query"`
	Action *webAction `json:"action"`

	AgentThreadID string   `json:"agentThreadId"`
	AgentPath     string   `json:"agentPath"`
	Receivers     []string `json:"receiverThreadIds"`
	Prompt        string   `json:"prompt"`

	Delivery  string          `json:"delivery"`
	Questions []laterQuestion `json:"questions"`
}

type commandAction struct {
	Type  string `json:"type"`
	Path  string `json:"path"`
	Query string `json:"query"`
}

type webAction struct {
	Type    string `json:"type"`
	URL     string `json:"url"`
	Query   string `json:"query"`
	Pattern string `json:"pattern"`
}

type fileChange struct {
	Path string `json:"path"`
	Diff string `json:"diff"`
	Kind struct {
		Type string `json:"type"`
	} `json:"kind"`
}

// item gives the updates for the start or the end of an item.
func (j *journal) item(thread string, raw json.RawMessage, done bool) []event {
	var it item
	if json.Unmarshal(raw, &it) != nil || it.ID == "" {
		return nil
	}
	switch it.Type {
	case "agentMessage":
		if isLater(it) {
			// The question itself shows the text.
			return nil
		}
		return j.said(thread, harness.UpdateAgentMessageChunk, it.ID, it.Text, done)
	case "reasoning":
		return j.said(thread, harness.UpdateAgentThoughtChunk, it.ID, thoughts(it), done)
	case "plan":
		// Its parts do not have to match the whole text, so only the whole goes out.
		return j.said(thread, harness.UpdateAgentMessageChunk, it.ID, it.Text, done)
	case "contextCompaction":
		up := harness.CompactionUpdate{CompactionID: it.ID, Status: statusRunning}
		j.compactions[thread] = it.ID
		if done {
			up.Status = statusCompleted
			delete(j.compactions, thread)
		}
		return one(thread, compaction(up))
	case "subAgentActivity":
		return j.announce(thread, it.AgentThreadID, titleOf(it.AgentPath))
	case "collabAgentToolCall":
		return j.collaborates(thread, it, done)
	}
	call := callOf(it, raw)
	if call == nil {
		return nil
	}
	known := j.open(it.ID)
	var out []event
	if !known.called {
		known.called, known.item = true, it
		out = one(thread, call)
	}
	if !done {
		return out
	}
	delete(j.items, it.ID)
	return append(out, event{thread: thread, body: resultOf(it, known.content)})
}

// said sends the whole text of an item only when no part of it went out before.
func (j *journal) said(thread, kind, id, text string, done bool) []event {
	if !done {
		return nil
	}
	sent := j.items[id] != nil && j.items[id].text
	delete(j.items, id)
	if sent || text == "" {
		return nil
	}
	return one(thread, chunk(kind, id, text))
}

func thoughts(it item) string {
	if len(it.Summary) > 0 {
		return strings.Join(it.Summary, "\n\n")
	}
	var parts []string
	_ = json.Unmarshal(it.Content, &parts)
	return strings.Join(parts, "\n\n")
}

// collaborates tells about the subagents of a call and what they were told.
func (j *journal) collaborates(thread string, it item, done bool) []event {
	var out []event
	for _, child := range it.Receivers {
		out = append(out, j.announce(thread, child, "Agent")...)
		if done && it.Prompt != "" && it.Status == turnCompleted {
			m := harness.SessionMessage{MessageID: it.ID, SenderSessionID: thread, RecipientSessionID: j.name(child), Content: []harness.ContentBlock{{Type: "text", Text: it.Prompt}}}
			out = append(out, event{thread: thread, body: struct {
				harness.UpdateHeader
				harness.SessionMessage
			}{harness.UpdateHeader{SessionUpdate: harness.UpdateSessionMessage}, m}})
		}
	}
	return out
}

// callOf is the first update of a tool, or nil for an item that is no tool.
func callOf(it item, raw json.RawMessage) body {
	call := body{"sessionUpdate": harness.UpdateToolCall, "toolCallId": it.ID, "status": statusRunning}
	set := func(kind, title string) { call["kind"], call["title"] = kind, title }
	switch it.Type {
	case "commandExecution":
		commandCall(call, it, set)
	case "fileChange":
		set("edit", "Editing files")
		diffs := []body{}
		for _, c := range it.Changes {
			diffs = append(diffs, diffsOf(c)...)
		}
		call["content"] = diffs
	case "mcpToolCall":
		set("execute", "mcp."+it.Server+"."+it.Tool)
		call["rawInput"] = body{"server": it.Server, "tool": it.Tool, "arguments": it.Arguments}
		call["_meta"] = body{"is_mcp_tool_call": true}
	case "dynamicToolCall":
		name := it.Tool
		if it.Namespace != "" {
			name = it.Namespace + "." + name
		}
		set("other", name)
		call["rawInput"] = body{"tool": name, "arguments": it.Arguments}
	case "webSearch":
		set("search", webTitle(it))
		call["rawInput"] = raw
	case "imageView":
		set("read", "View image")
		call["name"], call["locations"] = "view_image", []body{{"path": it.Path}}
	case "imageGeneration":
		set("other", "Image generation")
	default:
		return nil
	}
	return call
}

func commandCall(call body, it item, set func(kind, title string)) {
	switch it.Source {
	case "unifiedExecStartup":
		call["name"] = "exec_command"
	case "unifiedExecInteraction":
		call["name"] = "write_stdin"
	}
	if kind, title := lookup(it.Actions); kind != "" {
		set(kind, title)
		if it.Actions[0].Type == actionRead {
			call["locations"] = []body{{"path": it.Actions[0].Path}}
		}
		return
	}
	set("execute", withoutShell(it.Command))
	call["content"] = []body{{"type": "terminal", "terminalId": it.ID}}
	call["rawInput"] = body{"command": it.Command, "cwd": it.Cwd}
	call["_meta"] = body{"terminal_info": body{"cwd": it.Cwd, "terminal_id": it.ID}}
}

// lookup names a command that only reads, lists or searches. The journal shows it with no terminal.
func lookup(actions []commandAction) (kind, title string) {
	if len(actions) != 1 {
		return "", ""
	}
	a := actions[0]
	in := ""
	if a.Path != "" {
		in = " in '" + a.Path + "'"
	}
	switch a.Type {
	case actionRead:
		return "read", "Read file '" + a.Path + "'"
	case actionList:
		return "read", "List files" + in
	case actionSearch:
		if a.Query == "" {
			return "search", "Search" + in
		}
		return "search", "Search for '" + a.Query + "'" + in
	}
	return "", ""
}

// resultOf is the last update of a tool.
func resultOf(it item, streamed bool) body {
	res := body{"sessionUpdate": harness.UpdateToolCallUpdate, "toolCallId": it.ID, "status": statusCompleted}
	if it.Status == turnFailed || it.Status == "declined" {
		res["status"] = statusFailed
	}
	switch it.Type {
	case "commandExecution":
		meta := body{}
		if it.Output != "" && !streamed {
			meta["terminal_output_delta"] = body{"data": it.Output, "terminal_id": it.ID}
		}
		if kind, _ := lookup(it.Actions); kind != "" {
			res["rawOutput"] = body{"exit_code": it.ExitCode}
		} else {
			meta["terminal_exit"] = body{"exit_code": it.ExitCode, "signal": nil, "terminal_id": it.ID}
		}
		if len(meta) > 0 {
			res["_meta"] = meta
		}
	case "mcpToolCall":
		res["rawOutput"] = body{"result": it.Result, "error": it.Error}
	case "dynamicToolCall":
		res["rawOutput"] = it.ContentItems
	case "webSearch":
		res["title"] = webTitle(it)
	}
	if text := failText(it); res["status"] == statusFailed && text != "" {
		res["content"] = []body{{"type": "content", "content": body{"type": "text", "text": text}}}
	}
	return res
}

// failText is what a tool said when it failed. The journal keeps the content of a call and not its raw output.
func failText(it item) string {
	var said struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(it.Error, &said) == nil && said.Message != "" {
		return said.Message
	}
	type part struct {
		Text string `json:"text"`
	}
	var result struct {
		Content []part `json:"content"`
	}
	_, _ = json.Unmarshal(it.Result, &result), json.Unmarshal(it.ContentItems, &result.Content)
	texts := make([]string, 0, len(result.Content))
	for _, p := range result.Content {
		if p.Text != "" {
			texts = append(texts, p.Text)
		}
	}
	return strings.Join(texts, "\n")
}

func webTitle(it item) string {
	var a webAction
	if it.Action != nil {
		a = *it.Action
	}
	switch q := cmp.Or(a.Query, it.Query); {
	case a.Type == "openPage" && a.URL != "":
		return "Open page: " + a.URL
	case a.Type == "findInPage":
		return "Find in page: " + a.Pattern
	case q != "":
		return "Web search: " + q
	}
	return "Web search"
}

// diffsOf gives one change of text for each hunk of a file.
func diffsOf(c fileChange) []body {
	diff := func(before, after any) body {
		return body{"type": "diff", "path": c.Path, "oldText": before, "newText": after, "_meta": body{"kind": c.Kind.Type}}
	}
	switch c.Kind.Type {
	case "add":
		return []body{diff(nil, c.Diff)}
	case "delete":
		return []body{diff(c.Diff, "")}
	}
	text, _, _ := strings.Cut(c.Diff, "\n\nMoved to: ")
	var out []body
	var before, after []string
	flush := func() {
		if len(before)+len(after) > 0 {
			out = append(out, diff(strings.Join(before, "\n"), strings.Join(after, "\n")))
		}
		before, after = nil, nil
	}
	for line := range strings.Lines(text) {
		line = strings.TrimSuffix(line, "\n")
		switch {
		case strings.HasPrefix(line, "@@"):
			flush()
		case strings.HasPrefix(line, "-"):
			before = append(before, line[1:])
		case strings.HasPrefix(line, "+"):
			after = append(after, line[1:])
		case strings.HasPrefix(line, `\`):
		default:
			line = strings.TrimPrefix(line, " ")
			before, after = append(before, line), append(after, line)
		}
	}
	flush()
	return out
}

var (
	shellPrefix  = regexp.MustCompile(`^(?:/(?:[^\s/]+/)*)?(?:bash|zsh|sh)\s+(?:-[lc]+\s+)?`)
	singleQuoted = regexp.MustCompile(`^'[^']*'$`)
	doubleQuoted = regexp.MustCompile(`(?s)^"(?:[^"\\]|\\.)*"$`)
	shellEscape  = regexp.MustCompile("(?s)\\\\([$`\"\\\\\\n])")
)

// withoutShell is the command that the agent wrote, without the shell that Codex puts around it.
func withoutShell(command string) string {
	head := shellPrefix.FindString(command)
	rest := command[len(head):]
	switch {
	case head == "" || strings.HasPrefix(rest, "-"):
		return command
	case singleQuoted.MatchString(rest):
		return rest[1 : len(rest)-1]
	case doubleQuoted.MatchString(rest):
		return shellEscape.ReplaceAllStringFunc(rest[1:len(rest)-1], func(s string) string { return strings.TrimSuffix(s[1:], "\n") })
	}
	return rest
}

type review struct {
	ReviewID string `json:"reviewId"`
	Review   struct {
		Status            string `json:"status"`
		RiskLevel         string `json:"riskLevel"`
		UserAuthorization string `json:"userAuthorization"`
		Rationale         string `json:"rationale"`
	} `json:"review"`
	Action struct {
		Type     string   `json:"type"`
		Command  string   `json:"command"`
		Argv     []string `json:"argv"`
		Server   string   `json:"server"`
		ToolName string   `json:"toolName"`
		Target   string   `json:"target"`
		Files    []string `json:"files"`
		Reason   string   `json:"reason"`
	} `json:"action"`
}

var reviewStatus = map[string]string{"inProgress": "In progress", "approved": "Approved", "denied": "Denied", "timedOut": "Timed out", "aborted": "Aborted"}

// guardian is the automatic check that Codex makes instead of a question to the user.
func guardian(raw json.RawMessage, done bool) body {
	var r review
	_ = json.Unmarshal(raw, &r)
	lines := []string{"Status: " + cmp.Or(reviewStatus[r.Review.Status], r.Review.Status), "Action: " + reviewedAction(r)}
	for _, l := range [][2]string{{"Risk", r.Review.RiskLevel}, {"Authorization", r.Review.UserAuthorization}, {"Rationale", r.Review.Rationale}} {
		if l[1] != "" {
			lines = append(lines, l[0]+": "+l[1])
		}
	}
	b := body{"toolCallId": "guardian_assessment:" + r.ReviewID, "content": []body{{"type": "content", "content": harness.ContentBlock{Type: "text", Text: strings.Join(lines, "\n")}}}}
	if !done {
		b["sessionUpdate"], b["kind"], b["title"], b["status"], b["rawInput"] = harness.UpdateToolCall, "think", "Guardian Review", statusRunning, raw
		return b
	}
	b["sessionUpdate"], b["status"], b["rawOutput"] = harness.UpdateToolCallUpdate, statusCompleted, raw
	if r.Review.Status != "approved" {
		b["status"] = statusFailed
	}
	return b
}

func reviewedAction(r review) string {
	a := r.Action
	switch a.Type {
	case "command":
		return a.Command
	case "execve":
		return strings.Join(a.Argv, " ")
	case "mcpToolCall":
		return "MCP " + a.ToolName + " on " + a.Server
	case "applyPatch":
		return "Edit " + strings.Join(a.Files, ", ")
	case "networkAccess":
		return "Network access to " + a.Target
	}
	return cmp.Or(a.Reason, a.Type)
}
