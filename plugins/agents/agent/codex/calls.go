package codex

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"strings"

	"clubmate/plugins/agents/harness"
	"clubmate/plugins/internal/toolgate"
)

// The names that Codex gives its hook, and the names of the same work in the rules of Clubmate.
const (
	hookPatch = "apply_patch"
	hookSpawn = "spawn_agent"

	useEdit  = "Edit"
	useWrite = "Write"
	useAgent = "Agent"
	useTask  = "Task"

	patchBegin  = "*** Begin Patch"
	patchEnd    = "*** End Patch"
	patchAdd    = "*** Add File: "
	patchUpdate = "*** Update File: "
	patchDelete = "*** Delete File: "
	patchMove   = "*** Move to: "
	patchTail   = "*** End of File"
)

type commandInput struct {
	Command string `json:"command"`
	Cwd     string `json:"cwd,omitempty"`
}

// Uses speaks the words of the rules, which are Claude's. A patch becomes an Edit or a Write of each file.
func (Direct) Uses(tool string, input json.RawMessage, cwd string) []toolgate.Use {
	switch {
	case tool == hookPatch:
		var in commandInput
		if json.Unmarshal(input, &in) != nil {
			return unreadPatch()
		}
		return patchUses(in.Command, cmp.Or(in.Cwd, cwd))
	case strings.HasSuffix(tool, hookSpawn) && !strings.HasPrefix(tool, "mcp__"):
		return []toolgate.Use{{Tool: useAgent, Input: input}, {Tool: useTask, Input: input}, {Tool: tool, Input: input}}
	}
	return []toolgate.Use{{Tool: tool, Input: input}}
}

func unreadPatch() []toolgate.Use {
	return []toolgate.Use{{Tool: useEdit, Unread: true}, {Tool: useWrite, Unread: true}}
}

type patchFile struct {
	tool        string
	path, moved string
	old, new    []string
}

func patchUses(text, cwd string) []toolgate.Use {
	files, ok := readPatch(text)
	if !ok {
		return unreadPatch()
	}
	var out []toolgate.Use
	for _, f := range files {
		out = append(out, f.uses(cwd)...)
	}
	return out
}

func (f patchFile) uses(cwd string) []toolgate.Use {
	at := func(path string) string {
		if filepath.IsAbs(path) {
			return filepath.Clean(path)
		}
		return filepath.Join(cwd, path)
	}
	after := strings.Join(f.new, "\n")
	if f.tool == useWrite {
		return []toolgate.Use{use(useWrite, map[string]string{"file_path": at(f.path), "content": after})}
	}
	out := []toolgate.Use{use(useEdit, map[string]string{"file_path": at(f.path), "old_string": strings.Join(f.old, "\n"), "new_string": after})}
	if f.moved != "" {
		out = append(out, use(useWrite, map[string]string{"file_path": at(f.moved), "content": after}))
	}
	return out
}

func use(tool string, input any) toolgate.Use {
	raw, _ := json.Marshal(input)
	return toolgate.Use{Tool: tool, Input: raw}
}

// readPatch reads the format of Codex. It says no to each line that it does not know, so that a rule never misses a file.
func readPatch(text string) ([]patchFile, bool) {
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n")), "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != patchBegin || strings.TrimSpace(lines[len(lines)-1]) != patchEnd {
		return nil, false
	}
	var files []patchFile
	for _, line := range lines[1 : len(lines)-1] {
		if f, ok := patchHead(line); ok {
			if strings.HasPrefix(line, " ") {
				// It is a head or a line of the file: only Codex knows.
				return nil, false
			}
			files = append(files, f)
			continue
		}
		if len(files) == 0 || !files[len(files)-1].take(line) {
			return nil, false
		}
	}
	return files, len(files) > 0
}

func patchHead(line string) (patchFile, bool) {
	line = strings.TrimSpace(line)
	for mark, tool := range map[string]string{patchAdd: useWrite, patchUpdate: useEdit, patchDelete: useEdit} {
		if path, ok := strings.CutPrefix(line, mark); ok && strings.TrimSpace(path) != "" {
			return patchFile{tool: tool, path: strings.TrimSpace(path)}, true
		}
	}
	return patchFile{}, false
}

func (f *patchFile) take(line string) bool {
	if to, ok := strings.CutPrefix(strings.TrimSpace(line), patchMove); ok {
		f.moved = strings.TrimSpace(to)
		return f.moved != "" && f.tool == useEdit
	}
	switch {
	case strings.HasPrefix(line, "+"):
		f.new = append(f.new, line[1:])
	case strings.HasPrefix(line, "-"):
		f.old = append(f.old, line[1:])
	case strings.HasPrefix(line, " "), line == "":
		line = strings.TrimPrefix(line, " ")
		f.old, f.new = append(f.old, line), append(f.new, line)
	default:
		return strings.HasPrefix(line, "@@") || strings.TrimSpace(line) == patchTail
	}
	return true
}

// HeldCall is the row of a call that waits for Clubmate. Codex tells about a call only when it starts.
func (Direct) HeldCall(id, tool string, input json.RawMessage, cwd string) json.RawMessage {
	var in commandInput
	_ = json.Unmarshal(input, &in)
	call := body{"sessionUpdate": harness.UpdateToolCall, "toolCallId": id, "status": "pending", "name": tool, "rawInput": input}
	switch tool {
	case toolgate.Bash:
		call["kind"], call["title"], call["rawInput"] = "execute", in.Command, commandInput{Command: in.Command, Cwd: cwd}
	case hookPatch:
		call["kind"], call["title"], call["rawInput"] = "edit", "Editing files", commandInput{Command: in.Command, Cwd: cwd}
	default:
		call["kind"], call["title"] = "other", tool
	}
	raw, _ := json.Marshal(call)
	return raw
}
