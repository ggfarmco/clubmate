package main_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

type scenario struct {
	Module string         `json:"module"`
	Name   string         `json:"name"`
	Steps  []scenarioStep `json:"steps"`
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
	Seconds int            `json:"seconds"`
	Asks    []struct {
		Of     string         `json:"of"`
		Values map[string]any `json:"values"`
	} `json:"asks"`
	Answer map[string]any `json:"answer"`
	Emits  []struct {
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
	asked    int64
	now      int
	factory  string
	cards    map[string]string
	told     map[string]scenarioStep
	sessions map[string]string
	closed   map[string]bool
	real     map[string]any
	model    map[string]string
}

var refusals = map[string]string{
	"agreed_not_yours":  "agreed is only for the agent session",
	"already_done":      "move it back with backlog_update",
	"bad_option":        "invalid_params",
	"claim_instead":     "set by backlog.claim",
	"claimed_by_other":  "pick another task|claimed by someone else|take it back first",
	"close_instead":     "set by backlog.close",
	"forbidden":         "unknown command",
	"in_discussion":     "open it, or end it first",
	"link_to_itself":    "cannot link to itself",
	"no_reason":         "reason must not be empty",
	"not_agreed":        "write the agreed result first",
	"not_claimable":     "cannot be claimed",
	"not_claimed":       "task is not in progress",
	"not_holder":        "only the owner, an ancestor",
	"not_discussable":   "can be discussed",
	"not_in_discussion": "not in a discussion",
	"not_on_a_board":    "not on a board",
	"not_placeable":     "cannot go to a board",
	"not_startable":     "cannot get an agent",
	"not_taken":         "not owned by someone else",
	"on_a_board":        "return it first",
	"only_user_moves":   "the user moves it",
	"stale":             "changed since you saw it",
	"task_not_found":    "task not found",
	"title_empty":       "title must not be empty",
	"use_agreed":        "in a discussion pass agreed",
}

var wireWords = map[string]string{
	"kind finished":    "done",
	"why finished":     "done",
	"why sent":         "sent to a board",
	"why taken_back":   "taken back",
	"why wont_be_done": "won't do",
}

var wireAsks = map[string]string{
	"Agents.discussion_end":   "agents.discussion-end",
	"Agents.discussion_set":   "agents.discussion-set",
	"Agents.new":              "agents.new",
	"Cards.card_end":          "factory.card-end",
	"Cards.card_from_backlog": "factory.card-from-backlog",
}

var scenarioFactory = strings.NewReplacer(
	`{"id":"factory.boards",`, `{"id":"factory.card-end","title":"End","hidden":true},{"id":"factory.boards",`,
	`"echoResults":{`, `"echoResults":{"factory.card-end":null,`,
).Replace(boardFactoryManifest)

var askArgs = []string{"board", "card", "reason", "session", "start", "task", "why"}

var agreedText = regexp.MustCompile(`(?s)^\*\*Agreed on [^*]+\*\*\n\n(.*?)(?:\n\n---\n\n(.*))?$`)

func TestModelScenarios(t *testing.T) {
	if os.Getenv("CLUBMATE_MODEL_SCENARIOS") == "" {
		t.Skip("set CLUBMATE_MODEL_SCENARIOS=1 to compare the plugin with the model (about 2 minutes)")
	}
	raw, err := os.ReadFile("testdata/scenarios.json")
	require.NoError(t, err)
	var all []scenario
	require.NoError(t, json.Unmarshal(raw, &all))
	all = slices.DeleteFunc(all, func(sc scenario) bool { return sc.Module != "Backlog" })
	require.NotEmpty(t, all)

	agents, factory := testutil.EchoPluginDirAs(t, talkManifest), testutil.EchoPluginDirAs(t, scenarioFactory)
	base := newFactoryEnv(t, agents, factory)
	fence := base
	fence.p = base.h.CreateWorkspace(t, "fence").ID
	stuck, asked := false, int64(0)
	for _, by := range []string{"mcp", "cm"} {
		for _, sc := range all {
			t.Run(by+"/"+sc.Name, func(t *testing.T) {
				if stuck {
					t.Skip("a closed session no longer gives its task back, so no later step can be timed")
				}
				require.NotEqual(t, "answers", sc.Steps[len(sc.Steps)-1].Kind, "scenarios.json is cut short")
				s := &stage{
					env: base, fence: fence, stuck: &stuck, mcp: by == "mcp", manifest: filepath.Join(agents, "agents", "plugin.json"),
					factory: filepath.Join(factory, "factory", "plugin.json"), cards: map[string]string{},
					told: map[string]scenarioStep{}, sessions: map[string]string{}, closed: map[string]bool{},
					real: map[string]any{}, model: map[string]string{},
				}
				s.t, s.fence.t = t, t
				s.p = base.h.CreateWorkspace(t, "scenario").ID
				s.asked = asked
				defer func() { asked = s.asked }()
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
	case "passes":
		s.now += st.Seconds
		return nil
	case "asks":
		defer func() { s.now++ }()
		return append(s.ask(st), s.asks(st)...)
	case "happens":
		defer func() { s.now++ }()
		return append(s.happen(st), s.asks(st)...)
	}
	return []string{"no way to run a step of kind " + st.Kind}
}

func (s *stage) ask(st scenarioStep) []string {
	caller, _ := s.wire(st.Caller["session"]).(string)
	args, _ := s.wire(st.Args).(map[string]any)
	delete(args, "workspace")
	s.tellAgents(caller)
	s.tellFactory(st)
	var got map[string]any
	call := map[string]any{
		"id": "backlog." + strings.ReplaceAll(st.Command, "_", "-"), "workspaceId": s.p, "args": args, "agent": s.mcp && st.Actor == "agent", "caller": caller,
	}
	var err error
	if plugin, _ := st.Caller["plugin"].(map[string]any); plugin != nil {
		args["boards"] = []map[string]any{{"id": s.wire(st.Args["boards"].([]any)[0]), "title": "Board"}}
		err = s.h.PluginCallResult(s.t, plugin["id"].(string), "command.run", call, &got)
	} else {
		err = s.h.Client(s.t).Call(s.t.Context(), "command.run", call, &got)
	}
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
	if parts := agreedText.FindStringSubmatch(fmt.Sprint(got["description"])); parts != nil {
		got["agreed"], got["description"] = parts[1], parts[2]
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
	made, _ := s.wire(s.told["Agents.new"].Values).([]any)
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
	require.NoError(s.t, json.Unmarshal([]byte(talkManifest), &m))
	results := m["echoResults"].(map[string]any)
	results["agents.sessions"] = list
	if len(made) > 0 {
		results["agents.new"] = map[string]any{"session": made[0]}
	}
	silent := s.silent("agents.")
	if look == "unreachable" || look == "no answer" {
		silent["agents.sessions"] = "unreachable"
	}
	m["echoErrors"] = silent
	if s.rewrite(s.manifest, m) {
		s.publish(map[string]any{"workspace": s.p, "kind": "status"})
		s.pass()
	}
}

func (s *stage) tellFactory(st scenarioStep) {
	var m map[string]any
	require.NoError(s.t, json.Unmarshal([]byte(scenarioFactory), &m))
	if card, _ := s.wire(s.told["Cards.card_from_backlog"].Values).([]any); len(card) == 4 {
		placed := map[string]any{"task": s.wire(st.Args["id"]), "board": s.wire(st.Args["board"]), "card": card[0], "number": card[1], "title": card[2], "state": card[3]}
		s.nameCard(placed)
		m["echoResults"].(map[string]any)["factory.card-from-backlog"] = map[string]any{"placed": placed}
	}
	m["echoErrors"] = s.silent("factory.")
	s.rewrite(s.factory, m)
}

func (s *stage) silent(plugin string) map[string]string {
	out := map[string]string{}
	for of, id := range wireAsks {
		if s.told[of].Outcome == "no answer" && strings.HasPrefix(id, plugin) {
			out[id] = "unreachable"
		}
	}
	return out
}

func (s *stage) rewrite(path string, m map[string]any) bool {
	raw, err := json.Marshal(m)
	require.NoError(s.t, err)
	old, err := os.ReadFile(path)
	require.NoError(s.t, err)
	if string(old) == string(raw) {
		return false
	}
	require.NoError(s.t, os.WriteFile(path+".new", raw, 0o600))
	require.NoError(s.t, os.Rename(path+".new", path))
	return true
}

func (s *stage) nameCard(card map[string]any) {
	if id, ok := card["card"].(string); ok && card["title"] != nil {
		s.cards[id] = fmt.Sprintf("%v · card #%v", card["title"], card["number"])
	}
}

func (s *stage) asks(st scenarioStep) []string {
	var want []any
	for _, a := range st.Asks {
		id, seen := wireAsks[a.Of]
		if !seen {
			continue
		}
		one := map[string]any{"ask": id}
		for _, name := range askArgs {
			if v := s.wire(a.Values[name]); v != nil && v != false {
				one[name] = v
			}
		}
		want = append(want, one)
	}
	var got []any
	last := s.asked
	testutil.Poll(func() bool {
		got = nil
		for _, ev := range testutil.WaitEvents(s.t, s.h.Bus, "echo.command", func([]bus.Event) bool { return true }) {
			var p struct {
				ID   string         `json:"id"`
				Args map[string]any `json:"args"`
			}
			require.NoError(s.t, json.Unmarshal(ev.Payload, &p))
			if ev.Seq <= s.asked || !slices.Contains(slices.Collect(maps.Values(wireAsks)), p.ID) {
				continue
			}
			last = ev.Seq
			one := map[string]any{"ask": p.ID}
			for _, name := range askArgs {
				if v := p.Args[name]; v != nil && v != false {
					one[name] = v
				}
			}
			got = append(got, one)
		}
		return len(got) >= len(want)
	}, 2*time.Second)
	s.asked = last
	if !assert.ObjectsAreEqual(want, got) {
		return []string{fmt.Sprintf("the model asks %v, the plugin %v", want, got)}
	}
	return nil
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
			if at, timed := v["time"].(float64); timed {
				return time.Now().Add(time.Duration(int(at)-s.now) * time.Second)
			}
			for name, x := range v {
				out[camel(name)] = s.wire(x)
			}
			s.nameCard(out)
			return out
		case "WorkspaceId":
			return s.p
		case "SessionId":
			if s.sessions[id] == "" {
				s.sessions[id] = "agt_" + strings.NewReplacer(".", "_").Replace(id)
			}
			return s.sessions[id]
		case "CardId":
			return "fc_" + id
		case "BoardId":
			return "fb_" + id
		case "CommitId":
			return id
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
	case bool:
		if got != want && (want || got != nil) {
			return wrong
		}
		return nil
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
	if kind, isOwner := want["kind"].(string); isOwner && len(want) == 4 {
		switch kind {
		case "you":
			return s.differ(path, "user", got)
		case "agent_session":
			return s.differ(path, want["session"], got)
		case "external":
			return s.differ(path, want["name"], got)
		case "board_card":
			return s.differ(path, s.cards[fmt.Sprint(s.wire(want["card"]))], got)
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
	case "WorkspaceId", "SessionId", "CardId", "BoardId", "CommitId":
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

func TestARepeatAfterALostReplyChangesTheTaskOnce(t *testing.T) {
	e := newEnv(t)
	e.add("One", nil)
	client := e.h.ScreenClient(t)
	attach := func() {
		var got contract.ScreenActed
		act := contract.ScreenAct{Workspace: e.p, Route: "backlog.task", Params: sdui.Params{"id": "1"}, Node: "attach-form", Action: "attach", Value: json.RawMessage(`{"task":1,"attachText":"a.go"}`), RequestID: "rq_1"}
		require.NoError(t, client.Call(t.Context(), "ui.act", act, &got))
		require.True(t, got.OK, "%+v", got)
	}
	attach()
	e.must(e.user("backlog.update", map[string]any{"id": 1, "attachments": []any{}}))
	_, err := e.h.KV.DB().Exec(`UPDATE requests SET done = 0, answer = ''`)
	require.NoError(t, err)
	require.NoError(t, e.h.Sup.Restart("backlog"))
	testutil.WaitEvents(t, e.h.Bus, "backlog.ready", func(events []bus.Event) bool { return len(events) > 1 })
	attach()
	require.Empty(t, e.must(e.user("backlog.get", map[string]any{"id": 1})).Attachments)
}

func TestTheNextSaveOfAFormKeepsWhatAnAgentWrote(t *testing.T) {
	e := newEnv(t)
	e.add("One", map[string]any{"description": "old"})
	client := e.h.ScreenClient(t)
	drawn, err := client.Open(t.Context(), e.p, "backlog.edit", sdui.Params{"id": "1"})
	require.NoError(t, err)
	seen := regexp.MustCompile(`f1:title=[^"]+`).FindString(string(drawn.Tree()))
	require.NotEmpty(t, seen)
	save := func(request, title, description, priority, status string) contract.ScreenActed {
		value, err := json.Marshal(map[string]any{"task": 1, "title": title, "description": description, "priority": priority, "status": status, "seen": seen})
		require.NoError(t, err)
		var got contract.ScreenActed
		act := contract.ScreenAct{Workspace: e.p, Route: "backlog.edit", Params: sdui.Params{"id": "1"}, Node: "edit", Action: "save", Value: value, Seen: seen, RequestID: request}
		require.NoError(t, client.Call(t.Context(), "ui.act", act, &got))
		var current struct {
			Seen string `json:"seen"`
		}
		require.NoError(t, json.Unmarshal(got.Current, &current))
		if got.OK {
			seen = current.Seen
		}
		return got
	}

	e.must(e.agent("agt_1", "backlog.update", map[string]any{"id": 1, "description": "NEW from agent"}))
	require.True(t, save("rq_1", "Two", "old", "normal", "todo").OK)
	require.True(t, save("rq_2", "Two", "old", "high", "idea").OK)
	require.True(t, save("rq_3", "Three", "old", "high", "todo").OK)
	got := e.must(e.user("backlog.get", map[string]any{"id": 1}))
	require.Equal(t, []string{"Three", "NEW from agent", "high", "todo"}, []string{got.Title, got.Description, got.Priority, got.Status})
	require.Equal(t, "stale", save("rq_4", "Three", "mine", "high", "todo").Code)

	e.must(e.agent("agt_1", "backlog.claim", map[string]any{"id": 1}))
	working, err := client.Open(t.Context(), e.p, "backlog.edit", sdui.Params{"id": "1"})
	require.NoError(t, err)
	require.Contains(t, string(working.Tree()), "In progress")
}
