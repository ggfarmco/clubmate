package codex

import (
	"bytes"
	"cmp"
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"clubmate/plugins/agents/harness"
)

const (
	askCommand     = "item/commandExecution/requestApproval"
	askFileChange  = "item/fileChange/requestApproval"
	askPermissions = "item/permissions/requestApproval"

	allowOnce    = "allow_once"
	allowAlways  = "allow_always"
	rejectOnce   = "reject_once"
	rejectAlways = "reject_always"

	decisionAccept  = "accept"
	decisionSession = "acceptForSession"
	decisionDecline = "decline"
	decisionCancel  = "cancel"
	decisionPrefix  = "acceptWithExecpolicyAmendment"
	decisionNetwork = "applyNetworkPolicyAmendment"

	refuseAndGoOn = "No, continue without running it"
	refuseAndStop = "No, and tell Codex what to do differently"

	grantTurn    = "turn"
	grantSession = "session"

	mcpApproval = "mcp_tool_call"
)

// choice is an option of the user with the answer that Codex gets for it.
type choice struct {
	id, name, kind string
	reply          any
}

// permission is a request of Codex for one call. None is the answer when nobody chose.
type permission struct {
	call    body
	choices []choice
	none    any
	// rights are the words for what the sandbox would let through.
	rights string
}

func (p permission) request(id, thread string) (harness.PermissionRequest, error) {
	call, err := json.Marshal(p.call)
	if err != nil {
		return harness.PermissionRequest{}, err
	}
	r := harness.PermissionRequest{ID: id, SessionID: thread, ToolCall: call}
	for _, c := range p.choices {
		r.Options = append(r.Options, harness.PermissionOption{OptionID: c.id, Name: c.name, Kind: c.kind})
	}
	return r, nil
}

func (p permission) reply(out harness.PermissionOutcome) any {
	if out.Outcome == harness.OutcomeSelected {
		for _, c := range p.choices {
			if c.id == out.OptionID {
				return c.reply
			}
		}
	}
	return p.none
}

type decision struct {
	Decision any `json:"decision"`
}

type approvalParams struct {
	ThreadID string `json:"threadId"`
	ItemID   string `json:"itemId"`
	Reason   string `json:"reason"`

	Command   string            `json:"command"`
	Cwd       string            `json:"cwd"`
	Decisions []json.RawMessage `json:"availableDecisions"`
	Prefix    []string          `json:"proposedExecpolicyAmendment"`
	Network   *struct {
		Host     string `json:"host"`
		Protocol string `json:"protocol"`
	} `json:"networkApprovalContext"`
	Additional json.RawMessage `json:"additionalPermissions"`

	Permissions struct {
		Network    json.RawMessage `json:"network"`
		FileSystem json.RawMessage `json:"fileSystem"`
	} `json:"permissions"`
}

// rightsOf names each path and the network of a permission profile. The user decides on these words.
func rightsOf(network, files json.RawMessage) string {
	var net struct {
		Enabled bool `json:"enabled"`
	}
	var fs struct {
		Read    []string `json:"read"`
		Write   []string `json:"write"`
		Entries []struct {
			Access string `json:"access"`
			Path   struct {
				Path    string `json:"path"`
				Pattern string `json:"pattern"`
				Value   struct {
					Kind    string `json:"kind"`
					Path    string `json:"path"`
					Subpath string `json:"subpath"`
				} `json:"value"`
			} `json:"path"`
		} `json:"entries"`
	}
	_, _ = json.Unmarshal(network, &net), json.Unmarshal(files, &fs)
	var out []string
	if net.Enabled {
		out = append(out, "network access")
	}
	for _, e := range fs.Entries {
		v := e.Path.Value
		out = append(out, e.Access+" "+cmp.Or(e.Path.Path, e.Path.Pattern, joined("/", cmp.Or(v.Path, v.Kind), v.Subpath)))
	}
	if len(fs.Entries) == 0 {
		// Older versions have only the two lists.
		for _, path := range fs.Read {
			out = append(out, "read "+path)
		}
		for _, path := range fs.Write {
			out = append(out, "write "+path)
		}
	}
	if len(out) == 0 {
		return ""
	}
	return "(Asks for: " + strings.Join(out, ", ") + ")"
}

func joined(sep string, parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), sep)
}

// permissionOf translates a request about an item. The item is the one that runs, or empty when Codex did not name it before.
func permissionOf(method string, p approvalParams, it item) permission {
	var out permission
	switch method {
	case askCommand:
		out = commandPermission(p)
	case askFileChange:
		out = filePermission(p, it)
	default:
		out = accessPermission(p)
	}
	if input, ok := out.call["rawInput"].(body); ok {
		if text := joined(" ", p.Reason, out.rights); text != "" {
			input["description"] = text
		}
	}
	if p.Reason != "" {
		content, _ := out.call["content"].([]body)
		out.call["content"] = append([]body{{"type": "content", "content": harness.ContentBlock{Type: "text", Text: p.Reason}}}, content...)
	}
	return out
}

func pendingCall(id, kind, title string, input any) body {
	call := body{"toolCallId": id, "status": "pending", "kind": kind, "title": title}
	if input != nil {
		call["rawInput"] = input
	}
	return call
}

func commandPermission(p approvalParams) permission {
	title, input := withoutShell(p.Command), body{"command": p.Command, "cwd": p.Cwd}
	if p.Network != nil {
		title = cmp.Or(p.Network.Protocol, "network") + " access to " + p.Network.Host
		input["url"] = p.Network.Host
	}
	rights := ""
	if given(p.Additional) {
		input["additionalPermissions"] = p.Additional
		var more approvalParams
		if json.Unmarshal(p.Additional, &more.Permissions) == nil {
			rights = rightsOf(more.Permissions.Network, more.Permissions.FileSystem)
		}
	}
	return permission{rights: rights, call: pendingCall(p.ItemID, "execute", title, input), choices: commandChoices(p), none: decision{decisionCancel}}
}

// commandChoices keeps the decisions that Codex offers. The refusal that lets the turn go on is always one of them: Codex takes it also when it does not offer it.
func commandChoices(p approvalParams) []choice {
	offered := p.Decisions
	if offered == nil {
		offered = []json.RawMessage{quoted(decisionAccept), quoted(decisionSession)}
		if len(p.Prefix) > 0 {
			raw, _ := json.Marshal(map[string]any{decisionPrefix: map[string]any{"execpolicy_amendment": p.Prefix}})
			offered = append(offered, raw)
		}
		offered = append(offered, quoted(decisionCancel))
	}
	out := []choice{{decisionDecline, refuseAndGoOn, rejectOnce, decision{decisionDecline}}}
	for _, raw := range offered {
		if c, ok := commandChoice(raw, p.Network != nil); ok {
			out = append(out, c)
		}
	}
	rank := []string{allowOnce, allowAlways, rejectOnce, rejectAlways}
	slices.SortStableFunc(out, func(a, b choice) int { return cmp.Compare(slices.Index(rank, a.kind), slices.Index(rank, b.kind)) })
	return out
}

func commandChoice(raw json.RawMessage, network bool) (choice, bool) {
	reply := decision{raw}
	var word string
	if json.Unmarshal(raw, &word) == nil {
		switch {
		case word == decisionAccept && network:
			return choice{word, "Yes, just this once", allowOnce, reply}, true
		case word == decisionAccept:
			return choice{word, "Yes, proceed", allowOnce, reply}, true
		case word == decisionSession && network:
			return choice{word, "Yes, and allow this host for this conversation", allowAlways, reply}, true
		case word == decisionSession:
			return choice{word, "Yes, and don't ask again for this command in this session", allowAlways, reply}, true
		case word == decisionCancel:
			return choice{word, refuseAndStop, rejectOnce, reply}, true
		}
		return choice{}, false
	}
	var rule struct {
		Prefix *struct {
			Words []string `json:"execpolicy_amendment"`
		} `json:"acceptWithExecpolicyAmendment"`
		Network *struct {
			Amendment struct {
				Action string `json:"action"`
				Host   string `json:"host"`
			} `json:"network_policy_amendment"`
		} `json:"applyNetworkPolicyAmendment"`
	}
	if json.Unmarshal(raw, &rule) != nil {
		return choice{}, false
	}
	switch {
	case rule.Prefix != nil:
		words := strings.Join(rule.Prefix.Words, " ")
		if words == "" || strings.ContainsAny(words, "\r\n") {
			return choice{}, false
		}
		return choice{decisionPrefix, "Yes, and don't ask again for commands that start with `" + words + "`", allowAlways, reply}, true
	case rule.Network != nil && rule.Network.Amendment.Action == "allow":
		return choice{decisionNetwork + ":allow", "Yes, and allow this host in the future", allowAlways, reply}, true
	case rule.Network != nil:
		return choice{decisionNetwork + ":deny", "No, and block this host in the future", rejectAlways, reply}, true
	}
	return choice{}, false
}

func filePermission(p approvalParams, it item) permission {
	call := pendingCall(p.ItemID, "edit", "Edit files", nil)
	if it.Type == "fileChange" && len(it.Changes) > 0 {
		places, paths := make([]body, 0, len(it.Changes)), make([]string, 0, len(it.Changes))
		for _, c := range it.Changes {
			places, paths = append(places, body{"path": c.Path}), append(paths, c.Path)
		}
		call["content"], call["locations"] = callOf(it, nil)["content"], places
		call["title"] = "Edit " + strings.Join(paths, ", ")
	}
	return permission{call: call, none: decision{decisionCancel}, choices: []choice{
		{decisionAccept, "Yes, proceed", allowOnce, decision{decisionAccept}},
		{decisionSession, "Yes, and don't ask again for these files", allowAlways, decision{decisionSession}},
		{decisionDecline, "No, continue without this change", rejectOnce, decision{decisionDecline}},
		{decisionCancel, refuseAndStop, rejectOnce, decision{decisionCancel}},
	}}
}

type grant struct {
	Permissions map[string]json.RawMessage `json:"permissions"`
	Scope       string                     `json:"scope"`
	Strict      bool                       `json:"strictAutoReview"`
}

// accessPermission is about more rights for the sandbox. The answer gives what was asked for, or nothing.
func accessPermission(p approvalParams) permission {
	wanted := map[string]json.RawMessage{}
	for name, raw := range map[string]json.RawMessage{"network": p.Permissions.Network, "fileSystem": p.Permissions.FileSystem} {
		if given(raw) {
			wanted[name] = raw
		}
	}
	call := pendingCall(p.ItemID, "other", "Additional sandbox permissions", body{"permissions": wanted, "cwd": p.Cwd})
	call["name"] = "request_permissions"
	no := grant{Permissions: map[string]json.RawMessage{}, Scope: grantTurn}
	return permission{rights: rightsOf(p.Permissions.Network, p.Permissions.FileSystem), call: call, none: no, choices: []choice{
		{grantTurn, "Yes, grant these permissions for this turn", allowOnce, grant{Permissions: wanted, Scope: grantTurn}},
		{grantTurn + "-strict", "Yes, grant for this turn with strict auto review", allowOnce, grant{Permissions: wanted, Scope: grantTurn, Strict: true}},
		{grantSession, "Yes, grant these permissions for this session", allowAlways, grant{Permissions: wanted, Scope: grantSession}},
		{decisionDecline, "No, continue without permissions", rejectOnce, no},
	}}
}

type mcpMeta struct {
	Kind    string          `json:"codex_approval_kind"`
	Persist json.RawMessage `json:"persist"`
	Tool    string          `json:"tool_name"`
	Params  json.RawMessage `json:"tool_params"`
}

type mcpReply struct {
	Action  string         `json:"action"`
	Content map[string]any `json:"content"`
	Meta    any            `json:"_meta"`
}

// mcpPermission is about a call of an MCP tool. Codex sends it as a form with a mark and nothing to fill in.
func mcpPermission(id, server string, m mcpMeta) permission {
	yes := func(persist string) mcpReply {
		return mcpReply{Action: harness.AnswerAccept, Meta: map[string]string{"persist": persist}}
	}
	call := callOf(item{Type: "mcpToolCall", ID: id, Server: server, Tool: m.Tool, Arguments: m.Params}, nil)
	delete(call, "sessionUpdate")
	call["status"] = "pending"
	out := permission{call: call, none: mcpReply{Action: harness.AnswerCancel}, choices: []choice{{allowOnce, "Allow", allowOnce, mcpReply{Action: harness.AnswerAccept}}}}
	if offers(m.Persist, "session") {
		out.choices = append(out.choices, choice{"session", "Allow for this session", allowAlways, yes("session")})
	}
	if offers(m.Persist, "always") {
		out.choices = append(out.choices, choice{"always", "Always allow", allowAlways, yes("always")})
	}
	out.choices = append(out.choices, choice{decisionCancel, "Cancel", rejectOnce, out.none})
	return out
}

// offers reads a word or a list of words.
func offers(raw json.RawMessage, word string) bool {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return one == word
	}
	var list []string
	_ = json.Unmarshal(raw, &list)
	return slices.Contains(list, word)
}

func given(raw json.RawMessage) bool { return len(raw) > 0 && !bytes.Equal(raw, []byte("null")) }

// runs finds the item of a call that waits for its permission: the request of an MCP tool does not name it.
func (j *journal) runs(server, tool string, args json.RawMessage) string {
	for id, open := range j.items {
		it := open.item
		if it.Type == "mcpToolCall" && it.Server == server && (tool == "" || it.Tool == tool && sameJSON(it.Arguments, args)) {
			return id
		}
	}
	return ""
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}
