package main_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
)

type scenario struct {
	Name  string         `json:"name"`
	Steps []scenarioStep `json:"steps"`
}

type scenarioStep struct {
	Kind    string         `json:"kind"`
	Line    int            `json:"line"`
	Of      string         `json:"of"`
	Outcome string         `json:"outcome"`
	Values  any            `json:"values"`
	Who     string         `json:"who"`
	Actor   string         `json:"actor"`
	Caller  map[string]any `json:"caller"`
	Command string         `json:"command"`
	Args    map[string]any `json:"args"`
	Answer  map[string]any `json:"answer"`
	Emits   []struct {
		Values map[string]any `json:"values"`
	} `json:"emits"`
}

type stage struct {
	env

	manifest string
	fence    env
	stuck    *bool
	mcp      bool
	seq      int64
	told     map[string]scenarioStep
	sessions map[string]string
	closed   map[string]bool
	real     map[string]any
	model    map[string]string
}

var refusals = map[string]string{
	"already_done":     "move it back with backlog_update",
	"bad_option":       "invalid_params",
	"claim_instead":    "set by backlog.claim",
	"claimed_by_other": "pick another task|claimed by someone else",
	"close_instead":    "set by backlog.close",
	"forbidden":        "unknown command",
	"link_to_itself":   "cannot link to itself",
	"no_reason":        "reason must not be empty",
	"not_claimable":    "cannot be claimed",
	"not_claimed":      "task is not in progress",
	"not_holder":       "only the owner, an ancestor",
	"not_startable":    "cannot get an agent",
	"not_taken":        "not owned by someone else",
	"stale":            "changed since you saw it",
	"task_not_found":   "task not found",
	"title_empty":      "title must not be empty",
}

var wireWords = map[string]string{
	"kind finished":    "done",
	"why finished":     "done",
	"why taken_back":   "taken back",
	"why wont_be_done": "won't do",
}

func TestModelScenarios(t *testing.T) {
	raw, err := os.ReadFile("testdata/scenarios.json")
	require.NoError(t, err)
	var all []scenario
	require.NoError(t, json.Unmarshal(raw, &all))
	require.NotEmpty(t, all)

	agents := testutil.EchoPluginDirAs(t, agentsManifest)
	base := newEnv(t, agents)
	fence := base
	fence.p = base.h.CreateWorkspace(t, "fence").ID
	stuck := false
	for _, by := range []string{"mcp", "cm"} {
		for _, sc := range all {
			t.Run(by+"/"+sc.Name, func(t *testing.T) {
				if stuck {
					t.Skip("a closed session no longer gives its task back, so no later step can be timed")
				}
				require.NotEqual(t, "answers", sc.Steps[len(sc.Steps)-1].Kind, "scenarios.json is cut short")
				s := &stage{
					env: base, fence: fence, stuck: &stuck, mcp: by == "mcp", manifest: filepath.Join(agents, "agents", "plugin.json"),
					told: map[string]scenarioStep{}, sessions: map[string]string{}, closed: map[string]bool{},
					real: map[string]any{}, model: map[string]string{},
				}
				s.t, s.fence.t = t, t
				s.p = base.h.CreateWorkspace(t, "scenario").ID
				for _, st := range sc.Steps {
					if wrong := s.play(st); len(wrong) > 0 {
						t.Fatalf("model/plugins/backlog_scenarios.roots2:%d, %s %s: %s (model/README.md § Scenarios)", st.Line, st.Who, st.Command, strings.Join(wrong, "; "))
					}
				}
			})
		}
	}
}

func (s *stage) play(st scenarioStep) []string {
	switch st.Kind {
	case "answers":
		s.told[st.Of] = st
		return nil
	case "asks":
		return s.ask(st)
	case "happens":
		return s.happen(st)
	}
	return []string{"no way to run a step of kind " + st.Kind}
}

func (s *stage) ask(st scenarioStep) []string {
	caller, _ := s.wire(st.Caller["session"]).(string)
	args, _ := s.wire(st.Args).(map[string]any)
	delete(args, "workspace")
	s.tellAgents(caller)
	var got map[string]any
	err := s.h.Client(s.t).Call(s.t.Context(), "command.run", map[string]any{
		"id": "backlog." + st.Command, "workspaceId": s.p, "args": args, "agent": s.mcp && st.Actor == "agent", "caller": caller,
	}, &got)
	if st.Outcome != "done" {
		text, known := refusals[st.Outcome]
		switch {
		case !known:
			return []string{"no text is known for the refusal " + st.Outcome}
		case err == nil:
			return []string{"the model refuses with " + st.Outcome + ", the plugin accepts"}
		case !slices.ContainsFunc(strings.Split(text, "|"), func(part string) bool { return strings.Contains(err.Error(), part) }):
			return []string{fmt.Sprintf("the model refuses with %s, the plugin with %q", st.Outcome, err)}
		}
		return s.events(st)
	}
	if err != nil {
		return []string{fmt.Sprintf("the model accepts, the plugin refuses with %q", err)}
	}
	return append(s.differ("answer", st.Answer, got), s.events(st)...)
}

func (s *stage) happen(st scenarioStep) []string {
	values, _ := s.wire(st.Values).(map[string]any)
	session, _ := values["session"].(string)
	s.closed[session] = values["state"] == "closed" || values["what"] == "deleted"
	s.tellAgents("")
	s.publish(map[string]any{"workspace": s.p, "session": session, "kind": values["what"], "status": values["state"]})
	s.pass()
	return s.events(st)
}

func (s *stage) publish(payload map[string]any) {
	raw, err := json.Marshal(payload)
	require.NoError(s.t, err)
	_, err = s.h.Bus.Publish(s.t.Context(), "agents.changed", "agents", raw)
	require.NoError(s.t, err)
}

func (s *stage) pass() {
	tk := s.fence.add("fence", nil)
	s.fence.must(s.fence.agent("agt_fence", "backlog.claim", map[string]any{"id": tk.ID}))
	s.publish(map[string]any{"workspace": s.fence.p, "session": "agt_fence", "kind": "status", "status": "closed"})
	*s.stuck = true
	testutil.WaitEvents(s.t, s.h.Bus, "backlog.changed", func(events []bus.Event) bool {
		return slices.ContainsFunc(events, func(ev bus.Event) bool {
			var p map[string]any
			return json.Unmarshal(ev.Payload, &p) == nil && p["workspace"] == s.fence.p && p["id"] == float64(tk.ID) && p["kind"] == "released"
		})
	})
	*s.stuck = false
}

func (s *stage) tellAgents(caller string) {
	look, leads := s.told["AgentList.look"].Outcome, s.told["AgentList.leads"].Outcome
	list := []map[string]any{{"id": "agt_fence", "status": "running"}}
	for _, id := range s.sessions {
		one := map[string]any{"id": id, "status": "running"}
		if s.closed[id] || look == "gone" && id != caller {
			one["status"] = "closed"
		}
		if leads == "yes" && caller != "" && id != caller {
			one["parentSession"] = caller
		}
		list = append(list, one)
	}
	slices.SortFunc(list, func(a, b map[string]any) int { return strings.Compare(a["id"].(string), b["id"].(string)) })
	var m map[string]any
	require.NoError(s.t, json.Unmarshal([]byte(agentsManifest), &m))
	results := m["echoResults"].(map[string]any)
	results["agents.sessions"] = list
	if made, ok := s.told["Agents.new"].Values.([]any); ok && len(made) > 0 {
		results["agents.new"] = map[string]any{"session": s.wire(made[0])}
	}
	if look == "unreachable" || look == "no answer" {
		m["echoErrors"] = map[string]string{"agents.sessions": "unreachable"}
	}
	raw, err := json.Marshal(m)
	require.NoError(s.t, err)
	old, err := os.ReadFile(s.manifest)
	require.NoError(s.t, err)
	if string(old) == string(raw) {
		return
	}
	require.NoError(s.t, os.WriteFile(s.manifest+".new", raw, 0o600))
	require.NoError(s.t, os.Rename(s.manifest+".new", s.manifest))
	s.publish(map[string]any{"workspace": s.p, "kind": "status"})
	s.pass()
}

func (s *stage) events(st scenarioStep) []string {
	want := make([]any, 0, len(st.Emits))
	for _, e := range st.Emits {
		want = append(want, e.Values)
	}
	var got []any
	last := s.seq
	testutil.Poll(func() bool {
		got = nil
		for _, ev := range testutil.WaitEvents(s.t, s.h.Bus, "backlog.changed", func([]bus.Event) bool { return true }) {
			var p map[string]any
			require.NoError(s.t, json.Unmarshal(ev.Payload, &p))
			if ev.Seq > s.seq && p["workspace"] == s.p {
				got = append(got, p)
				last = ev.Seq
			}
		}
		return len(got) >= len(want)
	}, 2*time.Second)
	s.seq = last
	return s.differ("events", want, got)
}

func (s *stage) wire(v any) any {
	switch v := v.(type) {
	case []any:
		out := make([]any, 0, len(v))
		for _, x := range v {
			out = append(out, s.wire(x))
		}
		return out
	case map[string]any:
		id, kind := idOf(v)
		switch kind {
		case "":
			out := make(map[string]any, len(v))
			for name, x := range v {
				out[camel(name)] = s.wire(x)
			}
			return out
		case "WorkspaceId":
			return s.p
		case "SessionId":
			if s.sessions[id] == "" {
				s.sessions[id] = "agt_" + strings.NewReplacer(".", "_").Replace(id)
			}
			return s.sessions[id]
		}
		return s.real[kind+" "+id]
	}
	return v
}

func (s *stage) differ(path string, want, got any) []string {
	wrong := []string{fmt.Sprintf("%s: the model says %v, the plugin %v", path, want, got)}
	switch want := want.(type) {
	case nil:
		if got == nil || got == "" || fmt.Sprint(got) == "[]" {
			return nil
		}
		return wrong
	case []any:
		list, _ := got.([]any)
		if len(list) != len(want) {
			return wrong
		}
		var out []string
		for i := range want {
			out = append(out, s.differ(fmt.Sprintf("%s[%d]", path, i), want[i], list[i])...)
		}
		return out
	case map[string]any:
		return s.differRecord(path, want, got)
	case string:
		field := path[strings.LastIndex(path, ".")+1:]
		if word, ok := wireWords[field+" "+want]; ok {
			want = word
		}
		if got != want {
			return wrong
		}
		return nil
	}
	if got != want {
		return wrong
	}
	return nil
}

func (s *stage) differRecord(path string, want map[string]any, got any) []string {
	if _, timed := want["time"]; timed {
		return nil
	}
	if id, kind := idOf(want); kind != "" {
		return s.bind(path, id, kind, got)
	}
	if kind, isOwner := want["kind"].(string); isOwner && len(want) == 3 {
		switch kind {
		case "you":
			return s.differ(path, "user", got)
		case "agent_session":
			return s.differ(path, want["session"], got)
		case "external":
			return s.differ(path, want["name"], got)
		}
	}
	fields, ok := got.(map[string]any)
	if !ok {
		return []string{fmt.Sprintf("%s: the model says %v, the plugin %v", path, want, got)}
	}
	var out []string
	for name, x := range want {
		out = append(out, s.differ(path+"."+camel(name), x, fields[camel(name)])...)
	}
	return out
}

func (s *stage) bind(path, id, kind string, got any) []string {
	key := kind + " " + id
	switch kind {
	case "WorkspaceId", "SessionId":
		return s.differ(path, s.wire(map[string]any{"id": id, "type": kind}), got)
	}
	if got == nil || got == "" {
		return []string{path + ": the plugin gives no " + kind}
	}
	place := fmt.Sprintf("%s %v", kind, got)
	if was, ok := s.model[place]; ok && was != key {
		return []string{fmt.Sprintf("%s: the plugin gives %v again, the model a new one", path, got)}
	}
	if was, ok := s.real[key]; ok && was != got {
		return []string{fmt.Sprintf("%s: the model gives the same one as before, the plugin %v after %v", path, got, was)}
	}
	s.model[place], s.real[key] = key, got
	return nil
}

func idOf(v map[string]any) (string, string) {
	id, _ := v["id"].(string)
	kind, _ := v["type"].(string)
	if len(v) != 2 {
		return "", ""
	}
	return id, kind
}

func camel(name string) string {
	parts := strings.Split(name, "_")
	for i, p := range parts[1:] {
		parts[i+1] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, "")
}
