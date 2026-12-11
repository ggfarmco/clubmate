package main_test

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/plugin"
	"clubmate/internal/rpc"
	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/session"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	wait             = 10 * time.Second
	restartWait      = 15 * time.Second
	diffviewManifest = `{"id":"editor-nvim","name":"Code","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"editor-nvim.diffview","title":"Diffview","hidden":true}]},"echoResults":{"editor-nvim.diffview":{}}}`
	editorManifest   = `{"id":"editor-nvim","name":"Code","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"editor-nvim.checktime","title":"Checktime","hidden":true}]},"echoResults":{"editor-nvim.checktime":{}}}`
	wikiManifest     = `{"id":"wiki","name":"Wiki","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"sections":[{"id":"wiki","title":"Wiki","icon":"book","order":28}]}}`
	codeManifest     = `{"id":"editor-nvim","name":"Code","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"sections":[{"id":"editor-nvim","title":"Code","icon":"code","order":10}],"commands":[{"id":"editor-nvim.open","provides":["editor.open"],"title":"Open File","hidden":true}]},"echoResults":{"editor-nvim.open":{}}}`
	docsManifest     = `{"id":"docs","name":"Docs","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"docs.open","title":"Open Doc","hidden":true}]},"echoResults":{"docs.open":{}}}`
	stopManifest     = `{"id":"editor-nvim","name":"Code","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"editor-nvim.stop-root","title":"Stop","hidden":true,"handles":["git.worktree.removing"]},{"id":"editor-nvim.release-root","title":"Release","hidden":true,"handles":["git.worktree.released"]}]},"echoResults":{"editor-nvim.stop-root":{},"editor-nvim.release-root":{}}}`
)

type record struct {
	ID             string        `json:"id"`
	Workspace      string        `json:"workspace"`
	Worktree       string        `json:"worktree"`
	Night          string        `json:"night"`
	Agent          string        `json:"agent"`
	AgentLabel     string        `json:"agentLabel"`
	Can            agentsapi.Can `json:"can"`
	AgentSessionID string        `json:"agentSessionId"`
	Title          string        `json:"title"`
	ParentSession  string        `json:"parentSession"`
	HandoffFrom    string        `json:"handoffFrom"`
	HandoffTo      string        `json:"handoffTo"`
	Chain          string        `json:"chainId"`
	ImportedFrom   string        `json:"importedFrom"`
	Notify         string        `json:"notify"`
	Advisor        string        `json:"advisor"`
	Status         string        `json:"status"`
	UpdatedAt      time.Time     `json:"updatedAt"`
	Turns          int           `json:"turns"`
	Mode           string        `json:"mode"`
	Finish         string        `json:"finish"`
	Handoff        string        `json:"handoff"`
	AFK            bool          `json:"afk"`
	AFKBy          string        `json:"afkBy"`
	StartedBy      string        `json:"startedBy"`
	StartNotice    string        `json:"startNotice"`
	CronJob        string        `json:"cronJob"`
	Error          string        `json:"error"`
	Pending        []string      `json:"pending"`
	CardRequests   []string      `json:"cardRequests"`
	Asks           bool          `json:"asks"`
	PendingSummary *struct {
		Kind string `json:"kind"`
		Text string `json:"text"`
	} `json:"pendingSummary"`
	Suspended bool `json:"suspended"`
	Hooked    bool `json:"hooked"`
	Ungated   *struct {
		Chip  string `json:"chip"`
		Badge string `json:"badge"`
		Line  string `json:"line"`
	} `json:"ungated"`
	AutoClosed    bool     `json:"autoClosed"`
	CleanupOnSeen bool     `json:"cleanupOnSeen"`
	ClosedStatus  string   `json:"closedStatus"`
	ClosedBranch  string   `json:"closedBranch"`
	Service       bool     `json:"service"`
	Review        bool     `json:"review"`
	NeedsYou      bool     `json:"needsYou"`
	AskDocs       []string `json:"askDocs"`
	AskDocLine    string   `json:"askDocLine"`
	AskHoldUntil  string   `json:"askHoldUntil"`
	AskHoldWord   string   `json:"askHoldWord"`
	AskHeaderWord string   `json:"askHeaderWord"`
	Suggestion    string   `json:"suggestion"`
	Gate          string   `json:"gate"`
	Hidden        bool     `json:"hidden"`
	Kind          string   `json:"kind"`
	RowUnder      string   `json:"rowUnder"`
	TurnHeld      bool     `json:"turnHeld"`
	DocsWaiting   []struct {
		Path  string `json:"path"`
		Title string `json:"title"`
	} `json:"docsWaiting"`
	CallHeld  bool `json:"callHeld"`
	HeldRound *struct {
		Text string `json:"text"`
		Run  string `json:"run"`
	} `json:"heldRound"`
	Landing *struct {
		Round    int    `json:"round"`
		Of       int    `json:"of"`
		Verdict  string `json:"verdict"`
		Words    string `json:"words"`
		Tone     string `json:"tone"`
		Reviewer string `json:"reviewer"`
		Ask      string `json:"ask"`
		Line     string `json:"line"`
		Ungated  bool   `json:"ungated"`
		Badge    string `json:"badge"`
		Held     string `json:"held"`
		Hint     string `json:"hint"`
		Phone    string `json:"phoneHint"`
		Header   string `json:"header"`
		Accent   string `json:"headerAccent"`
		Glyph    string `json:"glyph"`
		GlyphOf  string `json:"glyphTone"`
	} `json:"landing"`
	Calls           []callRow `json:"calls"`
	AsksParent      bool      `json:"asksParent"`
	ChildStatus     string    `json:"childStatus"`
	DisallowedTools []string  `json:"disallowedTools"`
	StartModel      string    `json:"startModel"`
	GateFor         *struct {
		Gate    string `json:"gate"`
		Lander  string `json:"lander"`
		Point   string `json:"point"`
		Key     string `json:"key"`
		Tree    string `json:"tree"`
		Run     string `json:"run"`
		Verdict bool   `json:"verdict"`
		Done    bool   `json:"done"`
	} `json:"gateFor"`
	Failure *struct {
		Badge   string `json:"badge"`
		Actions []struct {
			ID      string            `json:"id"`
			Label   string            `json:"label"`
			Command string            `json:"command"`
			Args    map[string]string `json:"args"`
		} `json:"actions"`
	} `json:"failure"`
	LimitWait *struct {
		At    string `json:"at"`
		Job   string `json:"job"`
		Fired bool   `json:"fired"`
	} `json:"limitWait"`
	Reopen *struct {
		ID      string            `json:"id"`
		Command string            `json:"command"`
		Args    map[string]string `json:"args"`
	} `json:"reopen"`
	ModeLabel       string           `json:"modeLabel"`
	Group           string           `json:"group"`
	Paused          bool             `json:"paused"`
	PausedUntil     *int64           `json:"pausedUntil"`
	MayAsk          bool             `json:"mayAsk"`
	OpenCount       int              `json:"openCount"`
	OpenDecisions   int              `json:"openDecisions"`
	OpenOffers      int              `json:"openOffers"`
	OpenSince       string           `json:"openSince"`
	Repo            string           `json:"repo"`
	RepoPath        string           `json:"repoPath"`
	Task            *taskRecord      `json:"task"`
	ConnectRequests []connectRequest `json:"connectRequests"`
	Aside           *asideView       `json:"aside"`
	CanAside        bool             `json:"canAside"`
	ForkedFrom      string           `json:"forkedFrom"`
	ComposerDraft   *struct {
		Text string `json:"text"`
		Rev  int64  `json:"rev"`
	} `json:"composerDraft"`
}

type callRow struct {
	Gate    string `json:"gate"`
	Tool    string `json:"tool"`
	Input   string `json:"input"`
	Caption string `json:"caption"`
	Round   int    `json:"round"`
	Of      int    `json:"of"`
	Held    bool   `json:"held"`
	Request string `json:"request"`
	Run     string `json:"run"`
	Wait    string `json:"wait"`
}

type entry struct {
	Kind        string `json:"kind"`
	ID          string `json:"id"`
	Elicitation struct {
		NeedsAnswer bool `json:"needsAnswer"`
	} `json:"elicitation"`
	Turn      int                        `json:"turn"`
	Text      string                     `json:"text"`
	Tool      map[string]json.RawMessage `json:"tool"`
	Outcome   json.RawMessage            `json:"outcome"`
	Notice    json.RawMessage            `json:"notice"`
	Subagent  string                     `json:"subagent"`
	Stoppable bool                       `json:"stoppable"`
	Voice     json.RawMessage            `json:"voice"`
	Review    json.RawMessage            `json:"review"`
	DocCards  []sdui.DocCard             `json:"docCards"`
	AskDocs   []sdui.DocCard             `json:"questionDocs"`
	Items     []openItem                 `json:"items"`
	Overflow  []int                      `json:"overflow"`
	Later     bool                       `json:"later"`
	Gate      json.RawMessage            `json:"gateMessage"`
}

type transcript struct {
	Session record `json:"session"`
	Advisor string `json:"advisor"`
	Modes   []struct {
		ID string `json:"id"`
	} `json:"modes"`
	Commands []struct {
		Name string `json:"name"`
	} `json:"commands"`
	Turns []struct {
		Turn          int    `json:"turn"`
		CheckpointSha string `json:"checkpointSha"`
		StopReason    string `json:"stopReason"`
	} `json:"turns"`
	Entries []entry `json:"entries"`
}

type fakeCall struct {
	PID    int             `json:"pid"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

var harnesses = make(chan struct{}, 6)

type fixture struct {
	h       *testutil.PluginHarness
	fakeLog string
	subs    map[string]string
}

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "agents-git")
	if err != nil {
		panic(err)
	}
	config := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(config, []byte("[maintenance]\n\tauto = false\n"), 0o600); err != nil {
		panic(err)
	}
	os.Setenv("GIT_CONFIG_GLOBAL", config)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	os.Setenv("SHELL", "/bin/sh")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func git(t *testing.T, repo string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

func newRepo(t *testing.T) string {
	t.Helper()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "config", "user.name", "t")
	git(t, repo, "config", "user.email", "t@t")
	write(t, filepath.Join(repo, "a.go"), "one\n")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "init")
	return repo
}

func repoIn(t *testing.T, parent, rel string) string {
	t.Helper()
	repo := filepath.Join(parent, rel)
	require.NoError(t, os.MkdirAll(repo, 0o700))
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init")
	return repo
}

func write(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func start(t *testing.T, script map[string]any, dirs ...string) *fixture {
	t.Helper()
	return startEnv(t, nil, script, dirs...)
}

func startEnv(t *testing.T, env []string, script map[string]any, dirs ...string) *fixture {
	t.Helper()
	return startSeeded(t, env, script, nil, dirs...)
}

func startSeeded(t *testing.T, env []string, script map[string]any, seed func(h *testutil.PluginHarness), dirs ...string) *fixture {
	t.Helper()
	raw, err := json.Marshal(script)
	require.NoError(t, err)
	scriptPath := filepath.Join(t.TempDir(), "script.json")
	require.NoError(t, os.WriteFile(scriptPath, raw, 0o600))
	f := &fixture{fakeLog: filepath.Join(t.TempDir(), "fake.jsonl"), subs: map[string]string{}}
	env = append([]string{
		"CLUBMATE_AGENTS_COMMAND=" + testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakeagent"),
		"FAKEAGENT_SCRIPT=" + scriptPath,
		"FAKEAGENT_LOG=" + f.fakeLog,
		"CLUBMATE_TEST_MODE=1",
		"CLUBMATE_AGENTS_END_HOLD=0s",
		"CLUBMATE_ASKDOC_HOLD_MS=0",
		"CLUBMATE_AGENTS_SLOTS_DEFAULT=off",
		"CLUBMATE_AGENTS_SHUTDOWN_FLUSH=" + testutil.Timeout(1500*time.Millisecond).String(),
	}, env...)
	harnesses <- struct{}{}
	t.Cleanup(func() { <-harnesses })
	f.h = testutil.NewHarness(t, plugin.WithEnv(env...))
	if seed != nil {
		seed(f.h)
	}
	f.h.Start(t, append([]string{testutil.BuildPluginDir(t, "clubmate/plugins/agents", "plugins/agents/plugin.json")}, dirs...)...)
	f.waitReady(t, restartWait)
	return f
}

func (f *fixture) waitReady(t *testing.T, timeout time.Duration) {
	t.Helper()
	testutil.Eventually(t, func() bool {
		events, err := f.h.Bus.Read(t.Context(), "agents.ready", 0, 10)
		starting := slices.ContainsFunc(f.h.Sup.Statuses(), func(s plugin.Status) bool { return s.State != plugin.StateRunning })
		return err == nil && len(events) > 0 && !starting
	}, timeout)
}

func (f *fixture) workspace(t *testing.T, repo string) string {
	t.Helper()
	p, err := f.h.Svc.CreateWorkspace(t.Context(), "demo", []string{repo})
	require.NoError(t, err)
	f.subscribe(t, p.ID)
	return p.ID
}

func (f *fixture) subscribe(t *testing.T, workspace string) {
	t.Helper()
	var out struct {
		Subscription string `json:"subscription"`
	}
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": workspace}, &out))
	f.subs[workspace] = out.Subscription
}

func (f *fixture) run(t *testing.T, workspace, command string, args, out any) error {
	t.Helper()
	return f.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": command, "workspaceId": workspace, "args": args}, out)
}

func (f *fixture) runAs(t *testing.T, workspace, caller, command string, args, out any) error {
	t.Helper()
	return f.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": command, "workspaceId": workspace, "args": args, "agent": true, "caller": caller}, out)
}

func (f *fixture) answerPermission(t *testing.T, workspace, session, request string) {
	t.Helper()
	f.h.Event(t, workspace, "agents.main", session+"/permission/"+request, "permission", map[string]any{"request": request, "option": "allow"})
}

func (f *fixture) newSession(t *testing.T, workspace string) string {
	t.Helper()
	var out struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{}, &out))
	require.NotEmpty(t, out.Session)
	return out.Session
}

func (f *fixture) newLander(t *testing.T, workspace string) string {
	t.Helper()
	var out struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"finish": "merge"}, &out))
	require.NotEmpty(t, out.Session)
	return out.Session
}

func (f *fixture) prompt(t *testing.T, workspace, session, text string) {
	t.Helper()
	require.NoError(t, f.run(t, workspace, "agents.prompt", map[string]any{"session": session, "text": text}, nil))
}

func (f *fixture) session(t *testing.T, workspace, session string) record {
	t.Helper()
	var list []record
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &list))
	for _, r := range list {
		if r.ID == session {
			return r
		}
	}
	return record{}
}

func (f *fixture) waitStatus(t *testing.T, workspace, session, status string) record {
	t.Helper()
	return f.waitRecord(t, workspace, session, "status "+status, func(r record) bool { return r.Status == status })
}

func (f *fixture) waitRecord(t *testing.T, workspace, session, want string, cond func(record) bool) record {
	t.Helper()
	var got record
	reached := testutil.Poll(func() bool {
		got = f.session(t, workspace, session)
		return cond(got)
	}, wait)
	require.True(t, reached, "session %s never reached %s: status %q, pending %v, calls %+v, error %q, start notice %q", session, want, got.Status, got.Pending, got.Calls, got.Error, got.StartNotice)
	return got
}

func (f *fixture) waitStarted(t *testing.T, workspace, session string) {
	t.Helper()
	f.waitRecord(t, workspace, session, "an agent session", func(r record) bool { return r.AgentSessionID != "" })
	path := filepath.Join(f.h.Dirs.PluginState("agents"), "sessions", session+".jsonl")
	var data []byte
	logged := testutil.Poll(func() bool {
		data, _ = os.ReadFile(path)
		return strings.Contains(string(data), `"kind":"session/new"`)
	}, wait)
	require.True(t, logged, "%s never logged session/new; last read:\n%s", path, data)
}

func (f *fixture) waitBranchChildDone(t *testing.T, workspace, session string) record {
	t.Helper()
	testutil.Eventually(t, func() bool { return f.session(t, workspace, session).AgentSessionID != "" }, restartWait)
	return f.waitStatus(t, workspace, session, "done")
}

func (f *fixture) transcript(t *testing.T, workspace, session string) transcript {
	t.Helper()
	var out transcript
	require.NoError(t, f.run(t, workspace, "agents.transcript", map[string]any{"session": session}, &out))
	return out
}

func (f *fixture) calls(t *testing.T, method string) []fakeCall {
	t.Helper()
	data, err := os.ReadFile(f.fakeLog)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	require.NoError(t, err)
	var out []fakeCall
	for line := range strings.Lines(string(data)) {
		if !strings.HasSuffix(line, "\n") {
			break
		}
		var c fakeCall
		require.NoError(t, json.Unmarshal([]byte(line), &c))
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

func (f *fixture) waitCall(t *testing.T, method string, match func(fakeCall) bool) fakeCall {
	t.Helper()
	var got fakeCall
	testutil.Eventually(t, func() bool {
		i := slices.IndexFunc(f.calls(t, method), match)
		if i < 0 {
			return false
		}
		got = f.calls(t, method)[i]
		return true
	}, wait)
	return got
}

func (f *fixture) logLines(t *testing.T, session string) []map[string]json.RawMessage {
	t.Helper()
	file, err := os.Open(filepath.Join(f.h.Dirs.PluginState("agents"), "sessions", session+".jsonl"))
	require.NoError(t, err)
	defer file.Close()
	var out []map[string]json.RawMessage
	r := bufio.NewReader(file)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			var m map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(line, &m))
			out = append(out, m)
		}
		if err != nil {
			return out
		}
	}
}

func (f *fixture) logText(t *testing.T, session string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.h.Dirs.PluginState("agents"), "sessions", session+".jsonl"))
	require.NoError(t, err)
	return string(data)
}

func updates(t *testing.T, lines []map[string]json.RawMessage, kind string) []json.RawMessage {
	t.Helper()
	var out []json.RawMessage
	for _, l := range lines {
		if string(l["kind"]) != `"session/update"` {
			continue
		}
		var head struct {
			SessionUpdate string `json:"sessionUpdate"`
		}
		require.NoError(t, json.Unmarshal(l["payload"], &head))
		if head.SessionUpdate == kind {
			out = append(out, l["payload"])
		}
	}
	return out
}

func ofKind(e []entry, kind string) []entry {
	var out []entry
	for _, x := range e {
		if x.Kind == kind {
			out = append(out, x)
		}
	}
	return out
}

func permissionScript() map[string]any {
	return map[string]any{
		"toolCall": map[string]any{"toolCallId": "bg1", "title": "Run tests", "kind": "execute"},
		"options": []map[string]string{
			{"optionId": "allow", "name": "Allow", "kind": "allow_once"},
			{"optionId": "deny", "name": "Deny", "kind": "reject_once"},
		},
	}
}

func TestSessionRowCarriesAgentCan(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)

	got := f.session(t, workspace, session)

	assert.Equal(t, "Claude", got.AgentLabel)
	assert.Equal(t, agentsapi.Can{CallGates: true, Slots: true, Advisor: true, Context: true, Usage: true, Aside: true, Finish: true}, got.Can)
}

func TestNewTitleSurvivesAgentTitle(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{
		{"update": map[string]any{"sessionUpdate": "session_info_update", "title": "Agent title"}},
	}})
	workspace := f.workspace(t, newRepo(t))
	var out struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"title": "Mine", "prompt": "go"}, &out))
	assert.Equal(t, "Mine", f.waitStatus(t, workspace, out.Session, "done").Title)
}

func TestRenameSticksAndStopsAsking(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{
		{"update": map[string]any{"sessionUpdate": "session_info_update", "title": "Agent title"}},
	}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "before rename")
	f.waitStatus(t, workspace, parent, "done")

	assert.ErrorContains(t, f.runAs(t, workspace, parent, "agents.rename", map[string]any{"title": strings.Repeat("я", 25)}, nil), "1 to 24 characters")
	assert.ErrorContains(t, f.runAs(t, workspace, parent, "agents.rename", map[string]any{"title": "a\tb"}, nil), "control characters")
	require.NoError(t, f.runAs(t, workspace, parent, "agents.rename", map[string]any{"title": "Короткое имя"}, nil))
	f.prompt(t, workspace, parent, "after rename")
	assert.Equal(t, "Короткое имя", f.waitStatus(t, workspace, parent, "done").Title)

	asked := map[string]bool{}
	for _, c := range f.calls(t, "session/prompt") {
		for _, text := range []string{"before rename", "after rename"} {
			if strings.Contains(string(c.Params), text) {
				asked[text] = strings.Contains(string(c.Params), "[Clubmate title]")
			}
		}
	}
	assert.Equal(t, map[string]bool{"before rename": true, "after rename": false}, asked)

	kid := f.newChild(t, workspace, parent, map[string]any{"title": "Given", "prompt": "hi"}).Session
	var kept struct {
		Title string `json:"title"`
	}
	require.NoError(t, f.runAs(t, workspace, kid, "agents.rename", map[string]any{"title": "Mine"}, &kept))
	assert.Equal(t, "Given", kept.Title)
	require.NoError(t, f.runAs(t, workspace, parent, "agents.rename", map[string]any{"session": kid, "title": "Renamed"}, nil))
	assert.Equal(t, "Renamed", f.session(t, workspace, kid).Title)
}

func TestTitleAskStopsAfterThreePromptsAcrossARestart(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	for _, text := range []string{"ask 1", "ask 2"} {
		f.prompt(t, workspace, session, text)
		f.waitStatus(t, workspace, session, "done")
	}
	f.restartPlugin(t, workspace)
	for _, text := range []string{"ask 3", "ask 4"} {
		f.prompt(t, workspace, session, text)
		f.waitStatus(t, workspace, session, "done")
	}

	asked := map[string]bool{}
	for _, c := range f.calls(t, "session/prompt") {
		for _, text := range []string{"ask 1", "ask 2", "ask 3", "ask 4"} {
			if strings.Contains(string(c.Params), text) {
				asked[text] = strings.Contains(string(c.Params), "[Clubmate title]")
			}
		}
	}
	assert.Equal(t, map[string]bool{"ask 1": true, "ask 2": true, "ask 3": true, "ask 4": false}, asked)
}

func TestAgentTitleIgnoresSenderTitle(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{
		{"update": map[string]any{"sessionUpdate": "session_info_update", "title": "orchestrate"}},
	}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "orchestrate")
	f.waitStatus(t, workspace, parent, "done")

	out := f.newChild(t, workspace, parent, map[string]any{"prompt": "hi"})

	assert.Equal(t, "hi", f.waitStatus(t, workspace, out.Session, "done").Title)
}

func TestPromptStreamsAndLogs(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	toolCall := map[string]any{
		"sessionUpdate": "tool_call", "toolCallId": "e1", "title": "Edit a.go", "kind": "edit", "status": "pending",
		"content":   []map[string]any{{"type": "diff", "path": filepath.Join(repo, "a.go"), "oldText": "one\n", "newText": "two\n"}},
		"locations": []map[string]any{{"path": filepath.Join(repo, "a.go"), "line": 1}},
	}
	chunk := func(text string) map[string]any {
		return map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": text}}}
	}
	f := start(t, map[string]any{"prompt": []map[string]any{
		chunk("Hel"), chunk("lo "), chunk("world"),
		{"update": toolCall},
		{"update": map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "e1", "status": "completed"}},
	}}, testutil.EchoPluginDirAs(t, editorManifest))
	workspace := f.workspace(t, repo)
	session := f.newSession(t, workspace)

	var started struct {
		Turn int `json:"turn"`
	}
	require.NoError(t, f.run(t, workspace, "agents.prompt", map[string]any{"session": session, "text": "hi"}, &started))
	assert.Equal(t, 1, started.Turn)
	f.waitStatus(t, workspace, session, "done")

	tr := f.transcript(t, workspace, session)
	agent := ofKind(tr.Entries, "agent")
	require.Len(t, agent, 1)
	assert.Equal(t, "Hello world", agent[0].Text)
	tools := ofKind(tr.Entries, "tool")
	require.Len(t, tools, 1)
	assert.Equal(t, "e1", tools[0].ID)
	assert.JSONEq(t, `"completed"`, string(tools[0].Tool["status"]))
	assert.Contains(t, string(tools[0].Tool["content"]), `"diff"`)

	lines := f.logLines(t, session)
	chunks := updates(t, lines, "agent_message_chunk")
	require.Len(t, chunks, 1)
	assert.Contains(t, string(chunks[0]), `"text":"Hello world"`)
	logged := updates(t, lines, "tool_call")
	require.Len(t, logged, 1)
	want, err := json.Marshal(toolCall)
	require.NoError(t, err)
	assert.JSONEq(t, string(want), string(logged[0]))
	for i, l := range lines {
		for _, k := range []string{"workspace", "worktree", "session", "parentSession", "role", "turn", "seq", "actor", "ts", "kind", "payload"} {
			assert.Contains(t, l, k)
		}
		assert.JSONEq(t, `"`+session+`"`, string(l["session"]))
		assert.JSONEq(t, `"`+workspace+`"`, string(l["workspace"]))
		var seq int
		require.NoError(t, json.Unmarshal(l["seq"], &seq))
		assert.Equal(t, i+1, seq)
	}
	actors := map[string]string{}
	for _, l := range lines {
		actors[string(l["kind"])] = string(l["actor"])
	}
	assert.Equal(t, `"user"`, actors[`"session/prompt"`])
	assert.Equal(t, `"agent:claude"`, actors[`"session/update"`])

	changed := testutil.WaitEvents(t, f.h.Bus, "agents.changed", func(e []bus.Event) bool { return len(e) > 0 })
	for _, e := range changed {
		assert.Contains(t, string(e.Payload), `"session":"`+session+`"`)
		assert.Less(t, len(e.Payload), 1024)
	}
	testutil.WaitEvents(t, f.h.Bus, "echo.command", func(events []bus.Event) bool {
		return slices.ContainsFunc(events, func(e bus.Event) bool {
			return strings.Contains(string(e.Payload), `"editor-nvim.checktime"`) && strings.Contains(string(e.Payload), repo)
		})
	})
}

func TestStoppedTranscriptClosesOpenToolsWithoutRawOutputAndCompactDropsImages(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{
		{"update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "w1", "title": "Wait", "kind": "other", "status": "in_progress", "rawOutput": "partial", "_meta": map[string]any{"claudeCode": map[string]any{"toolResponse": "partial"}},
			"content": []map[string]any{{"type": "content", "content": map[string]any{"type": "image", "data": "AAAA", "mimeType": "image/png"}}, {"type": "content", "content": map[string]any{"type": "text", "text": "seen"}}}}},
	}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "go")
	f.waitStatus(t, workspace, session, "done")

	full := ofKind(f.transcript(t, workspace, session).Entries, "tool")
	require.Len(t, full, 1)
	assert.JSONEq(t, `"cancelled"`, string(full[0].Tool["status"]))
	assert.NotContains(t, full[0].Tool, "rawOutput")
	assert.NotContains(t, full[0].Tool, "_meta")

	var compact transcript
	require.NoError(t, f.run(t, workspace, "agents.transcript", map[string]any{"session": session, "compact": true}, &compact))
	tools := ofKind(compact.Entries, "tool")
	require.Len(t, tools, 1)
	assert.JSONEq(t, `[{"type":"content","content":{"type":"text","text":"seen"}}]`, string(tools[0].Tool["content"]))
}

func TestTranscriptLastKeepsOnlyTheLastTurnWithoutCatalogs(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{
		"prompt":   []map[string]any{{"echo": true}},
		"modes":    map[string]any{"currentModeId": "default", "availableModes": []map[string]string{{"id": "default", "name": "Manual"}}},
		"commands": []map[string]string{{"name": "review", "description": "Review the diff"}},
	})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	for _, text := range []string{"one", "two"} {
		f.prompt(t, workspace, session, text)
		f.waitStatus(t, workspace, session, "done")
	}
	require.NotEmpty(t, f.transcript(t, workspace, session).Modes)

	var last transcript
	require.NoError(t, f.run(t, workspace, "agents.transcript", map[string]any{"session": session, "last": true}, &last))
	require.Len(t, last.Turns, 1)
	agent := ofKind(last.Entries, "agent")
	require.Len(t, agent, 1)
	assert.Equal(t, "two", agent[0].Text)
	for _, en := range last.Entries {
		assert.Equal(t, last.Turns[0].Turn, en.Turn)
	}
	assert.Empty(t, last.Modes)
	assert.Empty(t, last.Commands)
}

func TestReaderNeverBlocks(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"burst": 5000}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)

	f.prompt(t, workspace, session, "flood")
	for range 5 {
		began := time.Now()
		f.session(t, workspace, session)
		assert.Less(t, time.Since(began), testutil.Timeout(time.Second))
	}
	f.waitStatus(t, workspace, session, "done")

	assert.Len(t, updates(t, f.logLines(t, session), "tool_call"), 5000)
	changed := testutil.WaitEvents(t, f.h.Bus, "agents.changed", func(e []bus.Event) bool { return len(e) > 0 })
	assert.Less(t, len(changed), 10)
	for _, e := range changed {
		assert.NotContains(t, string(e.Payload), `"kind":"update"`)
	}
}

func TestDocsAnAgentOpensOrPresentsBecomePresentedCards(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	for _, name := range []string{"spec.md", "plan.md"} {
		write(t, filepath.Join(repo, name), "# "+name+"\n")
	}
	f := start(t, map[string]any{"prompt": []map[string]any{
		{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "Wrote `spec.md`."}}},
	}})
	workspace := f.workspace(t, repo)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "hi")
	f.waitStatus(t, workspace, session, "done")

	c := f.h.Client(t)
	for topic, name := range map[string]string{"docs.opened": "spec.md", "docs.presented": "plan.md"} {
		require.NoError(t, c.Call(t.Context(), "bus.publish", map[string]any{"topic": topic, "payload": map[string]string{"workspace": workspace, "session": session, "path": filepath.Join(repo, name)}}, nil))
	}

	testutil.Eventually(t, func() bool {
		agent := ofKind(f.transcript(t, workspace, session).Entries, "agent")
		return len(agent) == 1 && len(agent[0].DocCards) == 2 && agent[0].DocCards[0].Presented && agent[0].DocCards[1].Presented
	}, wait)
}

func TestPermissionOutsidePrompt(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"after": []map[string]any{{"permission": permissionScript()}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)

	f.prompt(t, workspace, session, "go")
	waiting := f.waitStatus(t, workspace, session, "waiting")
	perms := ofKind(f.transcript(t, workspace, session).Entries, "permission")
	require.Len(t, perms, 1)
	assert.Equal(t, []string{perms[0].ID}, waiting.Pending)
	f.answerPermission(t, workspace, session, perms[0].ID)

	got := f.waitCall(t, "permission_response", func(fakeCall) bool { return true })
	assert.JSONEq(t, `{"outcome":{"outcome":"selected","optionId":"allow"}}`, string(got.Params))
	f.waitStatus(t, workspace, session, "done")
}

func TestAnsweredPermissionPublishesResolved(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"after": []map[string]any{{"permission": permissionScript()}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)

	f.prompt(t, workspace, session, "go")
	f.waitStatus(t, workspace, session, "waiting")
	perms := ofKind(f.transcript(t, workspace, session).Entries, "permission")
	require.Len(t, perms, 1)
	testutil.WaitEvents(t, f.h.Bus, "notify.posted", func(events []bus.Event) bool {
		return len(events) > 0
	})
	f.answerPermission(t, workspace, session, perms[0].ID)

	f.waitResolved(t, agentsapi.Changed{Workspace: workspace, Session: session, Kind: agentsapi.ChangeResolved, Request: perms[0].ID, RequestKind: agentsapi.RequestPermission})
}

func TestPendingRequestsPostNotifications(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"permission": permissionScript()}, {"elicitation": askScript(false)}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)

	f.prompt(t, workspace, session, "go")
	f.waitStatus(t, workspace, session, "waiting")
	perms := ofKind(f.transcript(t, workspace, session).Entries, "permission")
	require.Len(t, perms, 1)
	testutil.WaitEvents(t, f.h.Bus, "notify.posted", func(events []bus.Event) bool {
		return len(events) == 1
	})
	f.answerPermission(t, workspace, session, perms[0].ID)
	f.waitRecord(t, workspace, session, "the question pending", func(r record) bool {
		return r.Status == "waiting" && len(r.Pending) == 1 && r.Pending[0] != perms[0].ID
	})

	title := f.session(t, workspace, session).Title
	type posted struct {
		Workspace, Session, Collapse, Title, Message, Kind string
	}
	want := []posted{
		{workspace, session, session, title, "Wants to run a command", "permission"},
		{workspace, session, session, title, "Has a question", "question"},
	}
	var got []posted
	testutil.WaitEvents(t, f.h.Bus, "notify.posted", func(events []bus.Event) bool {
		got = got[:0]
		for _, e := range events {
			var p posted
			require.NoError(t, json.Unmarshal(e.Payload, &p))
			got = append(got, p)
		}
		return len(got) == len(want)
	})
	assert.Equal(t, want, got)
}

func (f *fixture) waitResolved(t *testing.T, want agentsapi.Changed) {
	t.Helper()
	testutil.WaitEvents(t, f.h.Bus, agentsapi.TopicChanged, func(events []bus.Event) bool {
		return slices.ContainsFunc(events, func(e bus.Event) bool {
			var got agentsapi.Changed
			err := json.Unmarshal(e.Payload, &got)
			got.Status = ""
			return err == nil && got == want
		})
	})
}

func TestCancelAnswersPendingPermission(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"permission": permissionScript()}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)

	f.prompt(t, workspace, session, "go")
	f.waitStatus(t, workspace, session, "waiting")
	require.NoError(t, f.run(t, workspace, "agents.cancel", map[string]any{"session": session}, nil))

	got := f.waitCall(t, "permission_response", func(fakeCall) bool { return true })
	assert.JSONEq(t, `{"outcome":{"outcome":"cancelled"}}`, string(got.Params))
	f.waitStatus(t, workspace, session, "done")
	tr := f.transcript(t, workspace, session)
	require.Len(t, tr.Turns, 1)
	assert.Equal(t, "cancelled", tr.Turns[0].StopReason)
}

func TestCancelForEndedTurnIsStale(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"permission": permissionScript(), "match": "ask"}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	stale := func(turn int) {
		t.Helper()
		var remote *rpc.RemoteError
		require.ErrorAs(t, f.run(t, workspace, "agents.cancel", map[string]any{"session": session, "turn": turn}, nil), &remote)
		assert.Equal(t, contract.ReasonStale, contract.ReasonIn(&remote.Data), remote.Message)
	}
	f.prompt(t, workspace, session, "hello")
	f.waitStatus(t, workspace, session, "done")
	stale(1)
	f.prompt(t, workspace, session, "ask")
	f.waitStatus(t, workspace, session, "waiting")

	stale(1)

	assert.Equal(t, "waiting", f.session(t, workspace, session).Status)
	require.NoError(t, f.run(t, workspace, "agents.cancel", map[string]any{"session": session, "turn": 2}, nil))
	f.waitStatus(t, workspace, session, "done")
}

func TestAgentCrash(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{
		{"child": true},
		{"stderr": "fatal: adapter blew up"},
		{"exit": 3},
	}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)

	f.prompt(t, workspace, session, "go")
	got := f.waitStatus(t, workspace, session, "error")

	assert.Contains(t, got.Error, "fatal: adapter blew up")
	require.NotNil(t, got.Failure)
	assert.Contains(t, got.Failure.Badge, "Stopped · ")
	require.Len(t, got.Failure.Actions, 1)
	assert.Equal(t, "agents.handoff", got.Failure.Actions[0].Command)
	assert.Equal(t, map[string]string{"session": session}, got.Failure.Actions[0].Args)
	starts := f.calls(t, "start")
	require.Len(t, starts, 1)
	child := f.calls(t, "child")
	require.Len(t, child, 1)
	testutil.Eventually(t, func() bool {
		return errors.Is(syscall.Kill(-starts[0].PID, 0), syscall.ESRCH)
	}, wait)
}

func TestTwoWorktrees(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	tree := filepath.Join(t.TempDir(), "feat")
	git(t, repo, "worktree", "add", "-q", "-b", "feat", tree)
	tree, err := filepath.EvalSymlinks(tree)
	require.NoError(t, err)
	f := start(t, map[string]any{"prompt": []map[string]any{{"echo": true}}})
	first, second := f.workspace(t, repo), f.workspace(t, tree)
	a, b := f.newSession(t, first), f.newSession(t, second)

	f.prompt(t, first, a, "alpha")
	f.prompt(t, second, b, "beta")
	f.waitStatus(t, first, a, "done")
	f.waitStatus(t, second, b, "done")

	news := f.calls(t, "session/new")
	require.Len(t, news, 2)
	assert.NotEqual(t, news[0].PID, news[1].PID)
	assert.Equal(t, "alpha", ofKind(f.transcript(t, first, a).Entries, "agent")[0].Text)
	assert.Equal(t, "beta", ofKind(f.transcript(t, second, b).Entries, "agent")[0].Text)
	assert.NotContains(t, f.logText(t, a), "beta")
	assert.NotContains(t, f.logText(t, b), "alpha")
	assert.Equal(t, tree, f.session(t, second, b).Worktree)
}

func TestWorkspacesOnOneRootGetOwnAgents(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	f := start(t, map[string]any{})
	first, second := f.workspace(t, repo), f.workspace(t, repo)
	a, b := f.newSession(t, first), f.newSession(t, second)

	testutil.Eventually(t, func() bool {
		return f.session(t, first, a).AgentSessionID != "" && f.session(t, second, b).AgentSessionID != ""
	}, wait)

	starts := f.calls(t, "start")
	require.Len(t, starts, 2)
	assert.NotEqual(t, starts[0].PID, starts[1].PID)
	var workspaces []string
	for _, s := range starts {
		var p struct {
			Workspace string `json:"workspace"`
		}
		require.NoError(t, json.Unmarshal(s.Params, &p))
		workspaces = append(workspaces, p.Workspace)
	}
	assert.ElementsMatch(t, []string{first, second}, workspaces)
}

func TestCheckpointPerTurn(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	write(t, filepath.Join(repo, "a.go"), "two\n")
	write(t, filepath.Join(repo, "b.go"), "staged\n")
	git(t, repo, "add", "b.go")
	write(t, filepath.Join(repo, "u.txt"), "untracked\n")
	head, status, index := git(t, repo, "rev-parse", "HEAD"), git(t, repo, "status", "--porcelain"), git(t, repo, "ls-files", "-s")
	f := start(t, map[string]any{})
	workspace := f.workspace(t, repo)
	session := f.newSession(t, workspace)

	f.prompt(t, workspace, session, "go")
	f.waitStatus(t, workspace, session, "done")

	tr := f.transcript(t, workspace, session)
	require.Len(t, tr.Turns, 1)
	sha := tr.Turns[0].CheckpointSha
	assert.Equal(t, sha, git(t, repo, "rev-parse", "refs/clubmate/cp/"+session+"/1"))
	assert.Equal(t, head, git(t, repo, "rev-parse", sha+"^"))
	assert.Contains(t, strings.Fields(git(t, repo, "ls-tree", "-r", "--name-only", sha)), "u.txt")
	assert.Equal(t, "two", git(t, repo, "show", sha+":a.go"))
	assert.Equal(t, head, git(t, repo, "rev-parse", "HEAD"))
	assert.Equal(t, status, git(t, repo, "status", "--porcelain"))
	assert.Equal(t, index, git(t, repo, "ls-files", "-s"))

	require.NoError(t, f.run(t, workspace, "agents.delete", map[string]any{"session": session}, nil))
	assert.Empty(t, git(t, repo, "for-each-ref", "refs/clubmate/cp/"+session+"/"))
}

type storedState struct {
	Status string          `json:"status"`
	Turns  int             `json:"turns"`
	Held   json.RawMessage `json:"held"`
	Exp    *expView        `json:"exp"`
}

func (s storedState) String() string {
	exp := "nil"
	if s.Exp != nil {
		exp = s.Exp.Kind + "/" + s.Exp.KindBy
	}
	return fmt.Sprintf("status %q, turns %d, held %t, exp %s", s.Status, s.Turns, len(s.Held) > 0 && string(s.Held) != "null", exp)
}

func (f *fixture) waitSaved(t *testing.T, workspace string) {
	t.Helper()
	var diff string
	saved := testutil.Poll(func() bool {
		var live []struct {
			ID string `json:"id"`
			storedState
		}
		if err := f.run(t, workspace, "agents.sessions", map[string]any{}, &live); err != nil {
			diff = err.Error()
			return false
		}
		for _, l := range live {
			if !strings.HasPrefix(l.ID, "agt_") {
				continue
			}
			raw, found, err := f.h.KV.Get(t.Context(), "agents", "session/"+workspace+"/"+l.ID)
			require.NoError(t, err)
			var got storedState
			if found {
				require.NoError(t, json.Unmarshal(raw, &got))
			}
			if !found || got.String() != l.storedState.String() {
				diff = fmt.Sprintf("session %s: live %s, stored %s (found %t)", l.ID, l.storedState, got, found)
				return false
			}
		}
		return true
	}, wait)
	require.True(t, saved, "the stored sessions never matched the live ones: %s", diff)
}

func (f *fixture) restartPlugin(t *testing.T, workspace string) {
	t.Helper()
	f.waitSaved(t, workspace)
	old := f.agentsPID(t)
	require.NotZero(t, old)
	require.NoError(t, syscall.Kill(old, syscall.SIGKILL))
	now := 0
	testutil.Eventually(t, func() bool {
		now = f.agentsPID(t)
		return now != 0 && now != old && f.run(t, workspace, "agents.sessions", map[string]any{}, nil) == nil
	}, restartWait)
	parent := strconv.Itoa(now)
	testutil.Eventually(t, func() bool {
		return !slices.ContainsFunc(f.calls(t, "start"), func(c fakeCall) bool {
			var p struct {
				PPID string `json:"ppid"`
			}
			_ = json.Unmarshal(c.Params, &p)
			return p.PPID != parent && !errors.Is(syscall.Kill(c.PID, 0), syscall.ESRCH)
		})
	}, wait)
}

func (f *fixture) editStoredRecord(t *testing.T, workspace, session string, edit func(map[string]any)) {
	t.Helper()
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", false))
	key := "session/" + workspace + "/" + session
	raw, found, err := f.h.KV.Get(t.Context(), "agents", key)
	require.NoError(t, err)
	require.True(t, found)
	var rec map[string]any
	require.NoError(t, json.Unmarshal(raw, &rec))
	edit(rec)
	raw, err = json.Marshal(rec)
	require.NoError(t, err)
	require.NoError(t, f.h.KV.Set(t.Context(), "agents", key, raw))
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", true))
	testutil.Eventually(t, func() bool { return f.run(t, workspace, "agents.sessions", map[string]any{}, nil) == nil }, restartWait)
}

func TestClosedSessionOffersReopen(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitStatus(t, workspace, session, "done")
	assert.Nil(t, f.session(t, workspace, session).Reopen)
	require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": session}, nil))

	reopen := f.waitStatus(t, workspace, session, "closed").Reopen
	require.NotNil(t, reopen)
	assert.Equal(t, []string{"reopen", "agents.resume"}, []string{reopen.ID, reopen.Command})
	require.NoError(t, f.run(t, workspace, reopen.Command, map[string]any{"session": reopen.Args["session"]}, nil))
	f.waitStatus(t, workspace, session, "idle")
}

func TestResume(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	stored := f.waitStatus(t, workspace, session, "done").AgentSessionID

	f.restartPlugin(t, workspace)
	require.NoError(t, f.run(t, workspace, "agents.resume", map[string]any{"session": session}, nil))

	got := f.waitCall(t, "session/resume", func(fakeCall) bool { return true })
	var params struct {
		SessionID string `json:"sessionId"`
	}
	require.NoError(t, json.Unmarshal(got.Params, &params))
	assert.Equal(t, stored, params.SessionID)
	for _, call := range []fakeCall{f.calls(t, "session/new")[0], got} {
		var meta struct {
			Meta struct {
				ClaudeCode struct {
					Options struct {
						Env map[string]string `json:"env"`
					} `json:"options"`
				} `json:"claudeCode"`
			} `json:"_meta"`
		}
		require.NoError(t, json.Unmarshal(call.Params, &meta))
		assert.Equal(t, session, meta.Meta.ClaudeCode.Options.Env["CLUBMATE_AGENT_SESSION"], call.Method)
		assert.NotContains(t, meta.Meta.ClaudeCode.Options.Env, "CLUBMATE_LAND_PROTECT", call.Method)
	}
}

func TestUnpromptedSessionStartsFreshAfterRestart(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	testutil.Eventually(t, func() bool { return f.session(t, workspace, session).AgentSessionID != "" }, wait)

	f.restartPlugin(t, workspace)
	f.prompt(t, workspace, session, "hi")

	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return promptText(t, c) == "hi" })
	assert.Len(t, f.calls(t, "session/new"), 2)
	assert.Empty(t, f.calls(t, "session/resume"))
}

func TestFailedAttachKeepsPrompt(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"match": "one", "sleep": 120000}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return promptText(t, c) == "one" })
	starts := f.calls(t, "start")
	require.Len(t, starts, 1)
	require.NoError(t, syscall.Kill(starts[0].PID, syscall.SIGKILL))
	f.waitStatus(t, workspace, session, "error")

	f.prompt(t, workspace, session, "two")

	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(buttonsWith(n, "unqueue")) == 1 })
	f.waitRecord(t, workspace, session, "the resume error", func(r record) bool {
		return r.Status == "error" && r.Error == "the agent cannot resume this session"
	})
}

func TestModeAndCommands(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{
		"modes":    map[string]any{"currentModeId": "default", "availableModes": []map[string]string{{"id": "default", "name": "Manual"}, {"id": "plan", "name": "Plan"}}},
		"commands": []map[string]string{{"name": "review", "description": "Review the diff"}},
	})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)

	testutil.Eventually(t, func() bool {
		tr := f.transcript(t, workspace, session)
		return len(tr.Commands) == 1 && len(tr.Modes) == 2
	}, wait)
	tr := f.transcript(t, workspace, session)
	assert.Equal(t, "review", tr.Commands[0].Name)
	assert.Equal(t, []string{"default", "plan"}, []string{tr.Modes[0].ID, tr.Modes[1].ID})
	assert.Equal(t, "default", tr.Session.Mode)

	require.NoError(t, f.run(t, workspace, "agents.mode", map[string]any{"session": session, "mode": "plan"}, nil))

	got := f.waitCall(t, "session/set_mode", func(fakeCall) bool { return true })
	assert.Contains(t, string(got.Params), `"modeId":"plan"`)
	testutil.Eventually(t, func() bool { return f.transcript(t, workspace, session).Session.Mode == "plan" }, wait)
	assert.Equal(t, "Plan", f.session(t, workspace, session).ModeLabel)
}

func TestConfigOptionsAndAdvisor(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"configs": []map[string]any{
		{"id": "mode", "name": "Mode", "category": "mode", "type": "select", "currentValue": "default", "options": []map[string]string{{"value": "default", "name": "Manual"}}},
		{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": "default", "options": []map[string]string{{"value": "default", "name": "Default"}, {"value": "opus", "name": "Opus"}}},
	}})
	workspace := f.workspace(t, newRepo(t))
	first := f.newSession(t, workspace)
	pickers := func(session string, want map[string]string) sdui.Node {
		return f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
			composers := cardsOf(n, "composer")
			if len(composers) != 1 || !strings.HasPrefix(composers[0].ID, session+"/") {
				return false
			}
			got := map[string]string{}
			list, _ := composers[0].Props["pickers"].([]any)
			for _, p := range list {
				m, _ := p.(map[string]any)
				id, _ := m["id"].(string)
				got[id], _ = m["value"].(string)
			}
			return assert.ObjectsAreEqual(want, got)
		})
	}
	composer := cardsOf(pickers(first, map[string]string{"model": "default", "advisor": "", "finish": "ask", "handoff": "context", "afk": "false"}), "composer")[0].ID

	f.h.Event(t, workspace, "agents.main", composer, "config", map[string]string{"id": "model", "value": "opus"})
	f.h.Event(t, workspace, "agents.main", composer, "config", map[string]string{"id": "advisor", "value": "opus"})
	f.h.Event(t, workspace, "agents.main", composer, "config", map[string]string{"id": "afk", "value": "true"})
	f.h.Event(t, workspace, "agents.main", composer, "config", map[string]string{"id": "handoff", "value": "landed"})
	pickers(first, map[string]string{"model": "opus", "advisor": "opus", "finish": "ask", "handoff": "landed", "afk": "true"})
	assert.Equal(t, "opus", f.transcript(t, workspace, first).Advisor)

	second := f.newSession(t, workspace)
	pickers(second, map[string]string{"model": "opus", "advisor": "opus", "finish": "ask", "handoff": "context", "afk": "false"})
	sets := f.calls(t, "session/set_config_option")
	require.Len(t, sets, 2)
	assert.JSONEq(t, `{"sessionId":"`+f.session(t, workspace, second).AgentSessionID+`","configId":"model","value":"opus"}`, string(sets[1].Params))
	news := f.calls(t, "session/new")
	require.Len(t, news, 2)
	assert.NotContains(t, string(news[0].Params), "advisorModel")
	assert.Contains(t, string(news[1].Params), `"settings":{"advisorModel":"opus"}`)
}

func TestFinishMode(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	first := f.newSession(t, workspace)
	require.NoError(t, f.run(t, workspace, "agents.finish-default", map[string]any{"value": "merge"}, nil))
	second := f.newSession(t, workspace)
	assert.Equal(t, []string{"ask", "merge"}, []string{f.session(t, workspace, first).Finish, f.session(t, workspace, second).Finish})

	f.prompt(t, workspace, first, "one")
	f.waitStatus(t, workspace, first, "done")
	require.NoError(t, f.run(t, workspace, "agents.config", map[string]any{"session": first, "id": "finish", "value": "merge"}, nil))
	f.prompt(t, workspace, first, "two")
	f.waitStatus(t, workspace, first, "done")

	prompts := f.calls(t, "session/prompt")
	require.Len(t, prompts, 2)
	assert.Contains(t, string(prompts[0].Params), "finish mode: ask")
	assert.Contains(t, string(prompts[1].Params), "finish mode: merge")
	for _, p := range prompts {
		assert.Contains(t, string(p.Params), "applies only to a task that changed files")
	}
	for _, e := range ofKind(f.transcript(t, workspace, first).Entries, "user") {
		assert.NotContains(t, e.Text, "Clubmate finish mode")
	}
}

func TestSlashCommandIsTheLastBlock(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"commands": []map[string]string{{"name": "review", "description": "Review the diff"}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	testutil.Eventually(t, func() bool { return len(f.transcript(t, workspace, session).Commands) == 1 }, wait)

	f.prompt(t, workspace, session, "/review main")
	f.waitStatus(t, workspace, session, "done")
	f.prompt(t, workspace, session, "/reviewer is a path")
	f.waitStatus(t, workspace, session, "done")

	prompts := f.calls(t, "session/prompt")
	require.Len(t, prompts, 2)
	texts := func(i int) []string {
		var req struct {
			Prompt []struct {
				Text string `json:"text"`
			} `json:"prompt"`
		}
		require.NoError(t, json.Unmarshal(prompts[i].Params, &req))
		var out []string
		for _, b := range req.Prompt {
			out = append(out, b.Text)
		}
		return out
	}
	command, path := texts(0), texts(1)
	require.Greater(t, len(command), 1)
	assert.Contains(t, command[0], "Clubmate finish mode")
	assert.Equal(t, "/review main", command[len(command)-1])
	assert.Equal(t, "/reviewer is a path", path[0])
}

func TestSettingsViewFinishDefault(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	view := func() string { return f.settingsView(t) }
	testutil.Eventually(t, func() bool { return strings.Contains(view(), `"value":"ask"`) }, 5*time.Second)
	require.NoError(t, f.run(t, workspace, "agents.finish-default", map[string]any{"value": "merge"}, nil))
	testutil.Eventually(t, func() bool { return strings.Contains(view(), `"value":"merge"`) }, 5*time.Second)
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": "", "slot": "agents.settings", "nodeId": "finish", "action": "finish", "value": "ask"}, nil))
	var got struct {
		Value string `json:"value"`
	}
	require.NoError(t, f.run(t, workspace, "agents.finish-default", map[string]any{}, &got))
	assert.Equal(t, "ask", got.Value)
	assert.Contains(t, view(), `"value":"ask"`)
}

func (f *fixture) settingsView(t *testing.T) string {
	t.Helper()
	var views []internalsdui.SlotView
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.get", map[string]string{"workspaceId": ""}, &views))
	i := slices.IndexFunc(views, func(v internalsdui.SlotView) bool { return v.Slot == "agents.settings" })
	if i < 0 {
		return ""
	}
	return string(views[i].Tree)
}

func TestSettingsRefuseASessionCaller(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	settings := []struct {
		command string
		args    map[string]any
	}{
		{"agents.mode", map[string]any{"session": session, "mode": "plan"}},
		{"agents.config", map[string]any{"session": session, "id": "finish", "value": "merge"}},
		{"agents.finish-default", map[string]any{"value": "merge"}},
		{"agents.afk-default", map[string]any{"on": true}},
	}

	fromCm := func(command string, args, out any) error {
		return f.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": command, "workspaceId": workspace, "args": args, "caller": session}, out)
	}

	for _, s := range settings {
		assert.ErrorContains(t, fromCm(s.command, s.args, nil), "only the user changes this setting", s.command)
	}

	var finish struct {
		Value string `json:"value"`
	}
	require.NoError(t, fromCm("agents.finish-default", map[string]any{}, &finish))
	assert.Equal(t, "ask", finish.Value)
	assert.Equal(t, "ask", f.session(t, workspace, session).Finish)
}

func TestAFKMode(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	require.NoError(t, f.run(t, workspace, "agents.afk-default", map[string]any{"on": true}, nil))
	parent, other := f.newSession(t, workspace), f.newSession(t, workspace)
	assert.True(t, f.session(t, workspace, parent).AFK)
	assert.ErrorContains(t, f.runAs(t, workspace, other, "agents.afk", map[string]any{"session": parent, "on": false}, nil), "the session was not started by this agent")
	assert.ErrorContains(t, f.runFrom(t, workspace, other, "agents.afk", map[string]any{"session": parent, "on": false}, nil), "the session was not started by this agent")

	away := f.newChild(t, workspace, parent, map[string]any{"prompt": "while away"}).Session
	f.waitStatus(t, workspace, away, "done")
	require.NoError(t, f.runAs(t, workspace, parent, "agents.afk", map[string]any{"on": false}, nil))
	back := f.newChild(t, workspace, parent, map[string]any{"prompt": "after return"}).Session
	f.waitStatus(t, workspace, back, "done")

	afk := map[string]bool{}
	for _, c := range f.calls(t, "session/prompt") {
		if strings.Contains(string(c.Params), "[Clubmate] Child") {
			continue
		}
		for _, text := range []string{"while away", "after return"} {
			if strings.Contains(string(c.Params), text) {
				afk[text] = strings.Contains(string(c.Params), "[Clubmate AFK mode]")
			}
		}
	}
	assert.Equal(t, map[string]bool{"while away": true, "after return": false}, afk)
	for _, e := range ofKind(f.transcript(t, workspace, away).Entries, "user") {
		assert.NotContains(t, e.Text, "Clubmate AFK mode")
	}
}

func TestAFKOnMidTurnSteersRunningSessions(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"steering": true, "prompt": []map[string]any{{"sleep": 3000}}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "one")
	kid := f.newChild(t, workspace, parent, map[string]any{"prompt": "two"}).Session
	testutil.Eventually(t, func() bool { return len(f.calls(t, "session/prompt")) == 2 }, wait)

	require.NoError(t, f.run(t, workspace, "agents.afk", map[string]any{"session": parent, "on": true}, nil))

	steered := func() []string {
		var out []string
		for _, c := range f.calls(t, "_session/steering") {
			if strings.HasPrefix(promptText(t, c), "[Clubmate AFK mode]") {
				var p struct {
					SessionID string `json:"sessionId"`
				}
				require.NoError(t, json.Unmarshal(c.Params, &p))
				out = append(out, p.SessionID)
			}
		}
		return out
	}
	want := []string{f.session(t, workspace, parent).AgentSessionID, f.session(t, workspace, kid).AgentSessionID}
	testutil.Eventually(t, func() bool { return len(steered()) == 2 }, wait)
	assert.ElementsMatch(t, want, steered())
	assert.Equal(t, []string{"one"}, userTexts(t, f, workspace, parent))
}

func TestDeleteDuringTurn(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	f := start(t, map[string]any{"prompt": []map[string]any{{"sleep": 1500}}})
	workspace := f.workspace(t, repo)
	session, keeper := f.newSession(t, workspace), f.newSession(t, workspace)
	testutil.Eventually(t, func() bool { return f.session(t, workspace, keeper).AgentSessionID != "" }, wait)

	f.prompt(t, workspace, session, "slow")
	f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })
	require.NoError(t, f.run(t, workspace, "agents.delete", map[string]any{"session": session}, nil))
	f.waitCall(t, "prompt_end", func(fakeCall) bool { return true })

	path := filepath.Join(f.h.Dirs.PluginState("agents"), "sessions", session+".jsonl")
	testutil.Never(t, func() bool {
		_, err := os.Stat(path)
		return err == nil
	}, 500*time.Millisecond)
	assert.Empty(t, git(t, repo, "for-each-ref", "refs/clubmate/cp/"+session+"/"))
}

func TestPermissionAfterAgentRestart(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true, "prompt": []map[string]any{{"permission": permissionScript()}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitStatus(t, workspace, session, "waiting")
	first := ofKind(f.transcript(t, workspace, session).Entries, "permission")
	require.Len(t, first, 1)
	starts := f.calls(t, "start")
	require.Len(t, starts, 1)
	require.NoError(t, syscall.Kill(starts[0].PID, syscall.SIGKILL))
	f.waitStatus(t, workspace, session, "error")

	f.prompt(t, workspace, session, "two")
	f.waitStatus(t, workspace, session, "waiting")

	perms := ofKind(f.transcript(t, workspace, session).Entries, "permission")
	require.Len(t, perms, 2)
	assert.NotEqual(t, perms[0].ID, perms[1].ID)
	assert.Equal(t, 2, perms[1].Turn)
	assert.Empty(t, perms[1].Outcome)
	assert.Len(t, f.calls(t, "session/resume"), 1)
}

func TestDeleteWorkspaceDeletesSessions(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	f := start(t, map[string]any{})
	workspace := f.workspace(t, repo)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "go")
	f.waitStatus(t, workspace, session, "done")
	path := filepath.Join(f.h.Dirs.PluginState("agents"), "sessions", session+".jsonl")
	require.FileExists(t, path)

	require.NoError(t, f.h.Svc.DeleteWorkspace(t.Context(), workspace))

	testutil.Eventually(t, func() bool {
		_, found, err := f.h.KV.Get(t.Context(), "agents", "session/"+workspace+"/"+session)
		require.NoError(t, err)
		_, statErr := os.Stat(path)
		return !found && errors.Is(statErr, os.ErrNotExist) && git(t, repo, "for-each-ref", "refs/clubmate/cp/"+session+"/") == ""
	}, wait)
	assert.NotEmpty(t, f.calls(t, "session/close"))
	assert.Empty(t, f.calls(t, "session/delete"))
}

func TestOrphanAgentReapedAfterPluginCrash(t *testing.T) {
	t.Parallel()
	testutil.NeedPS(t)
	f := start(t, map[string]any{"linger": true})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	testutil.Eventually(t, func() bool { return f.session(t, workspace, session).AgentSessionID != "" }, wait)
	starts := f.calls(t, "start")
	require.Len(t, starts, 1)

	pids := f.h.Sup.PIDs()
	require.Len(t, pids, 1)
	require.NoError(t, syscall.Kill(pids[0], syscall.SIGKILL))

	testutil.Eventually(t, func() bool {
		return errors.Is(syscall.Kill(-starts[0].PID, 0), syscall.ESRCH)
	}, restartWait)
}

func TestStopRoot(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	f := start(t, map[string]any{})
	workspace := f.workspace(t, repo)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "go")
	f.waitStatus(t, workspace, session, "done")
	require.NotEmpty(t, git(t, repo, "for-each-ref", "refs/clubmate/cp/"+session+"/"))

	require.NoError(t, f.run(t, workspace, "agents.stop-root", map[string]any{"path": repo}, nil))

	assert.Equal(t, "closed", f.session(t, workspace, session).Status)
	starts := f.calls(t, "start")
	require.Len(t, starts, 1)
	assert.ErrorIs(t, syscall.Kill(starts[0].PID, 0), syscall.ESRCH)
	assert.Empty(t, git(t, repo, "for-each-ref", "refs/clubmate/cp/"+session+"/"))

	require.NoError(t, f.h.Svc.DeleteWorkspace(t.Context(), workspace))

	path := filepath.Join(f.h.Dirs.PluginState("agents"), "sessions", session+".jsonl")
	testutil.Eventually(t, func() bool {
		_, found, err := f.h.KV.Get(t.Context(), "agents", "session/"+workspace+"/"+session)
		require.NoError(t, err)
		_, statErr := os.Stat(path)
		return !found && errors.Is(statErr, os.ErrNotExist)
	}, wait)
}

func TestResumedSessionClosedWhenWorktreeVanishes(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	f := start(t, map[string]any{})
	workspace := f.workspace(t, repo)
	session := f.newSession(t, workspace)
	require.NoError(t, f.run(t, workspace, "agents.stop-root", map[string]any{"path": repo}, nil))
	require.NoError(t, f.run(t, workspace, "agents.resume", map[string]any{"session": session}, nil))
	require.NotEqual(t, "closed", f.session(t, workspace, session).Status)

	require.NoError(t, os.RemoveAll(repo))
	_, err := f.h.Svc.RenameWorkspace(t.Context(), workspace, "renamed")
	require.NoError(t, err)

	f.waitStatus(t, workspace, session, "closed")
}

func cardsOf(n sdui.Node, typ string) []sdui.Node {
	var out []sdui.Node
	if n.Type == typ {
		out = append(out, n)
	}
	for _, c := range n.Children {
		out = append(out, cardsOf(c, typ)...)
	}
	return out
}

func echoed(t *testing.T, f *fixture, command string) json.RawMessage {
	t.Helper()
	return echoedN(t, f, command, 1)[0]
}

func echoedN(t *testing.T, f *fixture, command string, n int) []json.RawMessage {
	t.Helper()
	var args []json.RawMessage
	testutil.WaitEvents(t, f.h.Bus, "echo.command", func(events []bus.Event) bool {
		args = nil
		for _, e := range events {
			var p struct {
				ID   string          `json:"id"`
				Args json.RawMessage `json:"args"`
			}
			require.NoError(t, json.Unmarshal(e.Payload, &p))
			if p.ID == command {
				args = append(args, p.Args)
			}
		}
		return len(args) >= n
	})
	return args
}

func TestPermissionCardAction(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"permission": permissionScript()}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "go")

	main := f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		cards := cardsOf(n, "permissionCard")
		return len(cards) == 1 && cards[0].Props["outcome"] == nil
	})
	card := cardsOf(main, "permissionCard")[0]
	assert.Equal(t, "Claude wants to run tests", card.Props["text"])
	f.h.Event(t, workspace, "agents.main", card.ID, "permission", map[string]any{"request": card.Props["request"], "option": "allow"})

	f.waitCall(t, "permission_response", func(c fakeCall) bool { return strings.Contains(string(c.Params), `"optionId":"allow"`) })
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		cards := cardsOf(n, "permissionCard")
		return len(cards) == 1 && cards[0].Props["outcome"] == "allow"
	})
}

func TestReviewActionUsesCheckpoint(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	f := start(t, map[string]any{"prompt": []map[string]any{{"echo": true}}}, testutil.EchoPluginDirAs(t, diffviewManifest))
	workspace := f.workspace(t, repo)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "change it")
	f.waitStatus(t, workspace, session, "done")
	sha := f.transcript(t, workspace, session).Turns[0].CheckpointSha
	require.NotEmpty(t, sha)

	f.h.Event(t, workspace, "agents.main", session+"/review", "review", map[string]any{"turn": 1})

	assert.JSONEq(t, `{"cwd":"`+repo+`","rev":"`+sha+`","session":"`+session+`","turn":1}`, string(echoed(t, f, "editor-nvim.diffview")))
}

func TestNoEditorHidesFullDiffAndOpenActions(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	path := filepath.Join(repo, "a.go")
	edit := map[string]any{
		"sessionUpdate": "tool_call", "toolCallId": "e1", "title": "Edit a.go", "kind": "edit", "status": "completed",
		"content":   []map[string]any{{"type": "diff", "path": path, "oldText": "one\n", "newText": "two\n"}},
		"locations": []map[string]any{{"path": path, "line": 1}},
	}
	f := start(t, map[string]any{"prompt": []map[string]any{{"echo": true}, {"update": edit}}}, testutil.EchoPluginDirAs(t, diffviewManifest))
	workspace := f.workspace(t, repo)
	session := f.newSession(t, workspace)
	actions := func(n sdui.Node) []string {
		var out []string
		for _, card := range cardsOf(n, "toolCard") {
			list, _ := card.Props["actions"].([]any)
			for _, a := range list {
				m, _ := a.(map[string]any)
				name, _ := m["action"].(string)
				out = append(out, name)
			}
		}
		return out
	}
	f.prompt(t, workspace, session, "change it")
	f.waitStatus(t, workspace, session, "done")
	write(t, path, "two\n")
	f.prompt(t, workspace, session, "change it again")
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		return slices.Contains(actions(n), "review") && slices.Contains(actions(n), "openLocation")
	})

	require.NoError(t, f.h.Client(t).Call(t.Context(), "plugin.set-enabled", map[string]any{"id": "editor-nvim", "enabled": false}, nil))

	main := f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		return len(cardsOf(n, "toolCard")) > 0 && !slices.Contains(actions(n), "review") && !slices.Contains(actions(n), "openLocation")
	})
	body, _ := cardsOf(main, "toolCard")[0].Props["body"].(map[string]any)
	assert.Equal(t, "diff", body["format"])
}

func TestOpenLocationShowsEditor(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	path := filepath.Join(repo, "a.go")
	read := map[string]any{"sessionUpdate": "tool_call", "toolCallId": "r1", "title": "Read a.go", "kind": "read", "status": "completed", "locations": []map[string]any{{"path": path, "line": 1}}}
	f := start(t, map[string]any{"prompt": []map[string]any{{"update": read}}}, testutil.EchoPluginDirAs(t, codeManifest))
	workspace := f.workspace(t, repo)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "read it")
	main := f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(cardsOf(n, "toolCard")) == 1 })
	card := cardsOf(main, "toolCard")[0]

	f.h.Event(t, workspace, "agents.main", card.ID, "openLocation", map[string]any{"path": path, "line": 1})

	assert.JSONEq(t, `{"path":"`+path+`","line":1,"focus":true}`, string(echoed(t, f, "editor-nvim.open")))
}

func TestOpenDocRunsDocsOpenForTheSession(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	path := filepath.Join(repo, "a.md")
	edit := map[string]any{"sessionUpdate": "tool_call", "toolCallId": "w1", "title": "Write a.md", "kind": "edit", "status": "completed", "locations": []map[string]any{{"path": path}}}
	f := start(t, map[string]any{"prompt": []map[string]any{{"update": edit}}}, testutil.EchoPluginDirAs(t, docsManifest))
	workspace := f.workspace(t, repo)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "write it")
	main := f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(cardsOf(n, "toolCard")) == 1 })

	f.h.Event(t, workspace, "agents.main", cardsOf(main, "toolCard")[0].ID, "openDoc", path)

	assert.JSONEq(t, `{"path":"`+path+`","session":"`+session+`"}`, string(echoed(t, f, "docs.open")))
}

func TestMessageDocLinkOpensTheDoc(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	path := filepath.Join(repo, "a.md")
	require.NoError(t, os.WriteFile(path, []byte("# A"), 0o600))
	reply := map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "Wrote `a.md`."}}
	f := start(t, map[string]any{"prompt": []map[string]any{{"update": reply}}}, testutil.EchoPluginDirAs(t, docsManifest))
	workspace := f.workspace(t, repo)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "write it")
	linked := func(n sdui.Node) []sdui.Node {
		return slices.DeleteFunc(cardsOf(n, "message"), func(m sdui.Node) bool { return m.Props["docLinks"] == nil })
	}
	main := f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(linked(n)) == 1 })
	msg := linked(main)[0]
	assert.Equal(t, map[string]any{"a.md": path}, msg.Props["docLinks"])

	f.h.Event(t, workspace, "agents.main", msg.ID, "openDoc", path)

	assert.JSONEq(t, `{"path":"`+path+`","session":"`+session+`"}`, string(echoed(t, f, "docs.open")))
}

func TestOpenOutputWritesFullOutputAndOpensIt(t *testing.T) {
	t.Parallel()
	output := strings.Repeat("line\n", 300)
	run := map[string]any{"sessionUpdate": "tool_call", "toolCallId": "x1", "title": "make", "kind": "execute", "status": "completed", "content": []map[string]any{{"type": "content", "content": map[string]string{"type": "text", "text": output}}}}
	f := start(t, map[string]any{"prompt": []map[string]any{{"update": run}}}, testutil.EchoPluginDirAs(t, codeManifest))
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "run it")
	main := f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(cardsOf(n, "toolCard")) == 1 })
	card := cardsOf(main, "toolCard")[0]

	f.h.Event(t, workspace, "agents.main", card.ID, "openOutput", nil)

	var args struct {
		Path  string
		Focus bool
	}
	require.NoError(t, json.Unmarshal(echoed(t, f, "editor-nvim.open"), &args))
	assert.Equal(t, session+"-x1.log", filepath.Base(args.Path))
	assert.True(t, args.Focus)
	got, err := os.ReadFile(args.Path)
	require.NoError(t, err)
	assert.Equal(t, output, string(got))
}

func TestRevealSelectsTheSessionAndFocusesAgents(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	first := f.newSession(t, workspace)
	f.newSession(t, workspace)
	c := f.h.Client(t)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": workspace}, nil))

	require.NoError(t, f.run(t, workspace, "agents.reveal", map[string]any{"session": first}, nil))

	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool { return cardsOf(n, "tree")[0].Props["selected"] == first })
	waitFocus(t, c, "agents", "agents.view/session/"+first, first+"/composer")
}

func TestRevealAndStepRefuseAnAgentSession(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	c := f.h.Client(t)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": workspace}, nil))
	first := f.newSession(t, workspace)
	second := f.newSession(t, workspace)
	waitFocus(t, c, "agents", "agents.view/session/"+second, second+"/composer")

	asCaller := func(command string, args map[string]any) error {
		return c.Call(t.Context(), "command.run", map[string]any{"id": command, "workspaceId": workspace, "args": args, "caller": second}, nil)
	}
	assert.ErrorContains(t, asCaller("agents.reveal", map[string]any{"session": first}), "only the user presses this")
	assert.ErrorContains(t, asCaller("agents.step", map[string]any{"by": 1}), "only the user presses this")

	testutil.Never(t, func() bool {
		select {
		case n := <-c.Notifications():
			return n.Method == "ui.focus" && strings.Contains(string(n.Params), first)
		default:
			return false
		}
	}, testutil.Timeout(300*time.Millisecond))
}

func TestSelectCommandSelectsWithoutFocus(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	c := f.h.Client(t)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": workspace}, nil))
	first := f.newSession(t, workspace)
	second := f.newSession(t, workspace)
	waitFocus(t, c, "agents", "agents.view/session/"+second, second+"/composer")
	require.Error(t, f.runAs(t, workspace, second, "agents.select", map[string]any{"session": first}, nil))

	require.NoError(t, f.run(t, workspace, "agents.select", map[string]any{"session": first}, nil))

	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool { return cardsOf(n, "tree")[0].Props["selected"] == first })
	testutil.Never(t, func() bool {
		select {
		case n := <-c.Notifications():
			return n.Method == "ui.focus" && strings.Contains(string(n.Params), first)
		default:
			return false
		}
	}, testutil.Timeout(300*time.Millisecond))
}

func TestFocusGoesToViewSlot(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	f.newSession(t, workspace)
	c := f.h.Client(t)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": workspace}, nil))

	second := f.newSession(t, workspace)

	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool { return cardsOf(n, "tree")[0].Props["selected"] == second })
	waitFocus(t, c, "agents", "agents.view/session/"+second, second+"/composer")
}

func TestStepRepliesSessionWithoutSelecting(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	f.newSession(t, workspace)
	f.newSession(t, workspace)
	last := f.newSession(t, workspace)
	var order []string
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool {
		tree := cardsOf(n, "tree")[0]
		raw, err := json.Marshal(tree.Props["items"])
		require.NoError(t, err)
		var items []sdui.TreeItem
		require.NoError(t, json.Unmarshal(raw, &items))
		order = order[:0]
		for _, item := range items {
			order = append(order, item.ID)
		}
		return len(order) == 3 && tree.Props["selected"] == last
	})
	at := slices.Index(order, last)
	step := func(by int) string {
		var got struct {
			Session string `json:"session"`
		}
		require.NoError(t, f.run(t, workspace, "agents.step", map[string]any{"by": by}, &got))
		return got.Session
	}

	assert.Equal(t, order[(at+1)%3], step(1))
	assert.Equal(t, order[(at+2)%3], step(-1))
	assert.Contains(t, f.slotTree(t, workspace, "agents.sidebar"), `"selected":"`+last+`"`)
}

func TestStepGoesOnFromTheSessionViewWithKeys(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	first := f.newSession(t, workspace)
	f.newSession(t, workspace)
	third := f.newSession(t, workspace)
	order := f.sidebarOrder(t, workspace, 3)
	f.views(t, workspace, "session/"+first, "session/"+first, "session/"+third)
	f.h.WaitSlot(t, workspace, "agents.view/session/"+first, showsSession(first))
	at := slices.Index(order, first)
	var got struct {
		Session string `json:"session"`
	}

	require.NoError(t, f.run(t, workspace, "agents.step", map[string]any{"by": 1}, &got))

	assert.Equal(t, order[(at+1)%3], got.Session)
}

func TestTreeSelectionFollowsViewsKeys(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	first := f.newSession(t, workspace)
	second := f.newSession(t, workspace)
	selected := func(want string) {
		f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool {
			trees := cardsOf(n, "tree")
			return len(trees) > 0 && trees[0].Props["selected"] == want
		})
	}
	selected(second)

	f.views(t, workspace, "session/"+first, "session/"+first, "session/"+second)
	selected(first)

	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.screen.set", map[string]any{"workspaceId": workspace, "views": []string{"agents:session/" + first}, "viewsKeys": "editor-nvim:/r"}, nil))
	selected(second)
}

func TestJumpRepliesNumberedRowWithoutSelecting(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": workspace}, nil))
	first := f.newSession(t, workspace)
	second := f.newSession(t, workspace)
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool { return cardsOf(n, "tree")[0].Props["selected"] == second })
	number := f.sidebarItem(t, workspace, first).Number
	var got struct {
		Session string `json:"session"`
	}

	require.NoError(t, f.run(t, workspace, "agents.jump", map[string]any{"n": number}, &got))

	assert.Equal(t, first, got.Session)
	assert.Contains(t, f.slotTree(t, workspace, "agents.sidebar"), `"selected":"`+second+`"`)
}

func TestLastSessionSurvivesAPluginRestart(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	first := f.newSession(t, workspace)
	second := f.newSession(t, workspace)
	f.views(t, workspace, "session/"+first, "session/"+first, "session/"+second)
	f.views(t, workspace, "session/"+second, "session/"+first, "session/"+second)
	require.Error(t, f.runAs(t, workspace, second, "agents.last", map[string]any{}, nil))

	f.restartPlugin(t, workspace)

	var got struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.last", map[string]any{}, &got))
	assert.Equal(t, first, got.Session)
}

func TestNewFromThePhoneKeepsTheMacSelection(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	first := f.newSession(t, workspace)
	var out struct {
		Session string `json:"session"`
	}

	require.NoError(t, f.h.PluginCallResult(t, "remote", "command.run", map[string]any{"id": "agents.new", "workspaceId": workspace, "args": map[string]any{}}, &out))

	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool {
		return strings.Contains(sheetText(n), out.Session) && cardsOf(n, "tree")[0].Props["selected"] == first
	})
}

func TestHandoffFromThePhoneFollowsOnlyTheMacSelection(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	other := f.newSession(t, workspace)
	shown := f.newSession(t, workspace)
	handoff := func(sid string) string {
		var out struct {
			Session string `json:"session"`
		}
		require.NoError(t, f.h.PluginCallResult(t, "remote", "command.run", map[string]any{"id": "agents.handoff", "workspaceId": workspace, "args": map[string]any{"session": sid}}, &out))
		return out.Session
	}

	away := handoff(other)
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool {
		return strings.Contains(sheetText(n), away) && cardsOf(n, "tree")[0].Props["selected"] == shown
	})

	next := handoff(shown)
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool { return cardsOf(n, "tree")[0].Props["selected"] == next })
}

func TestRevealOpensTheGraphRunRow(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	var out struct{ Session, Worktree string }
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"title": "Loop · Coder", "run": "gr_1", "runTitle": "Loop"}, &out))
	row := "run:gr_1"
	runRow := func(n sdui.Node) (sdui.TreeItem, bool) {
		trees := cardsOf(n, "tree")
		if len(trees) == 0 {
			return sdui.TreeItem{}, false
		}
		raw, err := json.Marshal(trees[0].Props["items"])
		require.NoError(t, err)
		var groups []sdui.TreeItem
		require.NoError(t, json.Unmarshal(raw, &groups))
		if i := slices.IndexFunc(groups, func(item sdui.TreeItem) bool { return item.ID == row }); i >= 0 {
			return groups[i], true
		}
		return sdui.TreeItem{}, false
	}

	f.h.Event(t, workspace, "agents.sidebar", "sessions", "collapse", row)
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool { item, ok := runRow(n); return ok && !item.Expanded })
	require.NoError(t, f.run(t, workspace, "agents.reveal", map[string]any{"session": out.Session}, nil))

	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool {
		item, ok := runRow(n)
		return ok && item.Expanded && len(item.Children) == 1 && item.Children[0].Label == "Coder"
	})
}

func TestRevealTurnAnchorsTranscript(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	for i, text := range []string{"one", "two"} {
		f.prompt(t, workspace, session, text)
		f.waitTurns(t, session, func(turns []agentsapi.Turn) bool { return len(turns) == i+1 })
	}
	entries := f.transcript(t, workspace, session).Entries
	second := entries[slices.IndexFunc(entries, func(e entry) bool { return e.Kind == "user" && e.Turn == 2 })]
	anchor := func(n sdui.Node) any {
		transcripts := cardsOf(n, "transcript")
		if len(transcripts) == 0 {
			return nil
		}
		return transcripts[0].Props["anchor"]
	}

	require.NoError(t, f.run(t, workspace, "agents.reveal", map[string]any{"session": session, "turn": 2}, nil))
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return anchor(n) == session+"/msg/user/"+second.ID })
	require.NoError(t, f.run(t, workspace, "agents.reveal", map[string]any{"session": session}, nil))
	assert.Equal(t, session+"/msg/user/"+second.ID, anchor(f.h.WaitSlot(t, workspace, "agents.main", func(sdui.Node) bool { return true })))

	f.prompt(t, workspace, session, "three")
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(cardsOf(n, "transcript")) == 1 && anchor(n) == nil })
}

func TestRevealSameTurnAgainBumpsAnchorRev(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitTurns(t, session, func(turns []agentsapi.Turn) bool { return len(turns) == 1 })
	rev := func() any {
		require.NoError(t, f.run(t, workspace, "agents.reveal", map[string]any{"session": session, "turn": 1}, nil))
		n := f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(cardsOf(n, "transcript")) == 1 })
		return cardsOf(n, "transcript")[0].Props["anchorRev"]
	}

	first, second := rev(), rev()

	assert.NotNil(t, first)
	assert.NotEqual(t, first, second)
}

func waitFocus(t *testing.T, c *rpc.Client, section, slot, node string) {
	t.Helper()
	deadline := time.After(testutil.Timeout(wait))
	for got := focusBefore(t, c, section, slot, deadline); node != "" && got != node; got = focusBefore(t, c, section, slot, deadline) {
	}
}

func nextFocus(t *testing.T, c *rpc.Client, section, slot string) string {
	t.Helper()
	return focusBefore(t, c, section, slot, time.After(testutil.Timeout(wait)))
}

func focusBefore(t *testing.T, c *rpc.Client, section, slot string, deadline <-chan time.Time) string {
	t.Helper()
	for {
		select {
		case n := <-c.Notifications():
			if n.Method != "ui.focus" {
				continue
			}
			var got struct{ Section, Slot, Node string }
			require.NoError(t, json.Unmarshal(n.Params, &got))
			if got.Section == section && got.Slot == slot {
				return got.Node
			}
		case <-deadline:
			t.Fatal("no ui.focus notification")
		}
	}
}

func TestWikiChatPickLeavesCodeBinding(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{}, testutil.EchoPluginDirAs(t, codeManifest), testutil.EchoPluginDirAs(t, wikiManifest))
	workspace := f.workspace(t, newRepo(t))
	first := f.newSession(t, workspace)
	second := f.newSession(t, workspace)
	f.h.Event(t, workspace, codeSlot, chatSessionsNode, actChatPick, second)
	f.h.WaitSlot(t, workspace, codeSlot, chatting(second))

	f.h.Event(t, workspace, wikiChatSlot, chatSessionsNode, actChatPick, first)

	f.h.WaitSlot(t, workspace, wikiChatSlot, chatting(first))
	f.h.WaitSlot(t, workspace, codeSlot, chatting(second))
}

func TestChatPanelNewFocusesThePanel(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{}, testutil.EchoPluginDirAs(t, codeManifest))
	workspace := f.workspace(t, newRepo(t))
	first := f.newSession(t, workspace)
	c := f.h.Client(t)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": workspace}, nil))

	f.h.Event(t, workspace, codeSlot, chatNewNode, actChatNew, nil)

	waitFocus(t, c, editorSection, codeSlot, "")
	f.h.WaitSlot(t, workspace, codeSlot, func(n sdui.Node) bool { return len(cardsOf(n, "composer")) == 1 && !chatting(first)(n) })
}

func TestChatPanelOpenKeepsThePickAndFocusesOnlyWhenAsked(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{}, testutil.EchoPluginDirAs(t, codeManifest))
	workspace := f.workspace(t, newRepo(t))
	sid := f.newSession(t, workspace)
	c := f.h.Client(t)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": workspace}, nil))
	f.h.Event(t, workspace, codeSlot, panelNode, actChatOpen, nil)
	f.h.Event(t, workspace, codeSlot, chatSessionsNode, actChatPick, sid)
	assert.Equal(t, sid+"/composer", nextFocus(t, c, editorSection, codeSlot))

	f.h.Event(t, workspace, codeSlot, panelNode, actChatOpen, map[string]bool{"focus": true})
	assert.Equal(t, sid+"/composer", nextFocus(t, c, editorSection, codeSlot))
	f.h.WaitSlot(t, workspace, codeSlot, chatting(sid))

	f.h.Event(t, workspace, codeSlot, chatBackNode, actChatBack, nil)
	deadline := time.After(testutil.Timeout(wait))
	for focusBefore(t, c, editorSection, codeSlot, deadline) != "" {
	}
	f.h.Event(t, workspace, codeSlot, panelNode, actChatOpen, map[string]bool{"focus": true})
	assert.Empty(t, nextFocus(t, c, editorSection, codeSlot))
}

func TestCodePanelStarterAttachesEditorFile(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{}, testutil.EchoPluginDirAs(t, codeManifest))
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	session := f.newSession(t, workspace)
	file := filepath.Join(repo, "notify.go")
	c := f.h.Client(t)
	require.NoError(t, c.Call(t.Context(), "bus.publish", map[string]any{"topic": "editor-nvim.file", "payload": map[string]string{"workspace": workspace, "root": repo, "path": file}}, nil))
	f.h.Event(t, workspace, codeSlot, chatSessionsNode, actChatPick, session)
	f.h.WaitSlot(t, workspace, "editor-nvim.chat", func(n sdui.Node) bool {
		badges := cardsOf(n, "badge")
		return len(badges) == 1 && badges[0].Props["text"] == "notify.go"
	})

	f.h.Event(t, workspace, "editor-nvim.chat", session+"/starter/1", "starter", nil)
	call := f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })
	assert.Contains(t, string(call.Params), "Explain this file.")
	assert.Contains(t, string(call.Params), "notify.go")
	f.h.WaitSlot(t, workspace, "editor-nvim.chat", func(n sdui.Node) bool { return len(buttonsWith(n, "starter")) == 0 })
}

func rawTree(t *testing.T, n sdui.Node) []byte {
	t.Helper()
	raw, err := json.Marshal(n)
	require.NoError(t, err)
	return raw
}

func TestSignInReattaches(t *testing.T) {
	t.Parallel()
	authFile := filepath.Join(t.TempDir(), "authed")
	f := start(t, map[string]any{"authFile": authFile})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.waitStatus(t, workspace, session, "error")
	require.NoError(t, f.h.Svc.CheckTransitions(t.Context()))

	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		return slices.ContainsFunc(cardsOf(n, "button"), func(b sdui.Node) bool { return b.Props["action"] == "signIn" })
	})
	f.h.Event(t, workspace, "agents.main", session+"/signin", "signIn", nil)

	testutil.Eventually(t, func() bool {
		require.NoError(t, f.h.Svc.CheckTransitions(t.Context()))
		return f.session(t, workspace, session).Status == "idle"
	}, wait)
	assert.NotEmpty(t, f.session(t, workspace, session).AgentSessionID)
	assert.FileExists(t, authFile)
}

func TestCloseCancelsSignIn(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"authFile": filepath.Join(t.TempDir(), "authed")})
	workspace := f.workspace(t, newRepo(t))
	id := f.newSession(t, workspace)
	f.waitStatus(t, workspace, id, "error")
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		return slices.ContainsFunc(cardsOf(n, "button"), func(b sdui.Node) bool { return b.Props["action"] == "signIn" })
	})
	f.h.Event(t, workspace, "agents.main", id+"/signin", "signIn", nil)

	require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": id}, nil))
	require.NoError(t, f.h.Svc.CheckTransitions(t.Context()))

	terminals, err := f.h.Svc.ListSessions(t.Context(), session.ListFilter{WorkspaceID: workspace, Owner: "agents"})
	require.NoError(t, err)
	assert.Empty(t, terminals)
	testutil.Never(t, func() bool {
		require.NoError(t, f.h.Svc.CheckTransitions(t.Context()))
		return f.session(t, workspace, id).Status != "closed"
	}, 500*time.Millisecond)
	testutil.WaitEvents(t, f.h.Bus, "agents.changed", func(changed []bus.Event) bool {
		return slices.ContainsFunc(changed, func(e bus.Event) bool {
			return strings.Contains(string(e.Payload), `"kind":"status"`) && strings.Contains(string(e.Payload), `"status":"closed"`)
		})
	})
}

func TestSidebarClosedAndOlderMoreRowsExpandUntilFolded(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		env   []string
		group string
		more  string
	}{
		{name: "closed", group: "wt:closed:", more: "wt:more:closed"},
		{name: "older", env: []string{"CLUBMATE_AGENTS_OLDER_AFTER=1ns"}, group: "wt:older:", more: "wt:more:older"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := startEnv(t, tt.env, nil)
			workspace := f.workspace(t, newRepo(t))
			for range 5 {
				id := f.newSession(t, workspace)
				require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": id}, nil))
			}
			labels := func(n sdui.Node) []string {
				var out []string
				for _, item := range sidebarGroup(t, n, tt.group).Children {
					out = append(out, item.Label)
				}
				return out
			}
			more := func(got []string) bool { return len(got) > 0 && strings.HasPrefix(got[len(got)-1], "Show ") }
			var folded []string
			f.h.Event(t, workspace, "agents.sidebar", "sessions", "expand", tt.group)
			f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool { folded = labels(n); return more(folded) })

			f.h.Event(t, workspace, "agents.sidebar", "sessions", "select", tt.more)
			f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool { got := labels(n); return len(got) == 5 && !more(got) })

			f.h.Event(t, workspace, "agents.sidebar", "sessions", "collapse", tt.group)
			f.h.Event(t, workspace, "agents.sidebar", "sessions", "expand", tt.group)
			f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool { return slices.Equal(labels(n), folded) })
		})
	}
}

func TestSelectingAnOlderSessionOpensTheOlderGroupOnce(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{"CLUBMATE_AGENTS_OLDER_AFTER=1ns"}, nil)
	workspace := f.workspace(t, newRepo(t))
	id := f.newSession(t, workspace)
	require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": id}, nil))
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool {
		g := sidebarGroup(t, n, "wt:older:")
		return g.ID != "" && !g.Expanded
	})

	f.h.Event(t, workspace, "agents.sidebar", "sessions", "select", id)
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool {
		return slices.ContainsFunc(sidebarGroup(t, n, "wt:older:").Children, func(item sdui.TreeItem) bool { return item.ID == id })
	})

	f.h.Event(t, workspace, "agents.sidebar", "sessions", "collapse", "wt:older:")
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool {
		g := sidebarGroup(t, n, "wt:older:")
		return g.ID != "" && !g.Expanded
	})
}

func sidebarGroup(t *testing.T, n sdui.Node, id string) sdui.TreeItem {
	t.Helper()
	trees := cardsOf(n, "tree")
	if len(trees) == 0 {
		return sdui.TreeItem{}
	}
	raw, err := json.Marshal(trees[0].Props["items"])
	require.NoError(t, err)
	var groups []sdui.TreeItem
	require.NoError(t, json.Unmarshal(raw, &groups))
	i := slices.IndexFunc(groups, func(item sdui.TreeItem) bool { return item.ID == id })
	if i < 0 {
		return sdui.TreeItem{}
	}
	return groups[i]
}

func (f *fixture) rev(t *testing.T, workspace, slot string) int64 {
	t.Helper()
	var views []struct {
		Slot string `json:"slot"`
		Rev  int64  `json:"rev"`
	}
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.get", map[string]string{"workspaceId": workspace}, &views))
	for _, v := range views {
		if v.Slot == slot {
			return v.Rev
		}
	}
	return 0
}

func (f *fixture) settledRevs(t *testing.T, workspace string, slots ...string) map[string]int64 {
	t.Helper()
	revs := func() map[string]int64 {
		out := map[string]int64{}
		for _, slot := range slots {
			out[slot] = f.rev(t, workspace, slot)
		}
		return out
	}
	var got map[string]int64
	require.True(t, testutil.Poll(func() bool {
		before := revs()
		time.Sleep(300 * time.Millisecond)
		got = revs()
		return maps.Equal(before, got)
	}, wait), "slots %v kept rendering: %v", slots, got)
	return got
}

func TestBackgroundSessionKeepsMainUnrendered(t *testing.T) {
	t.Parallel()
	steps := []map[string]any{}
	for i := range 30 {
		steps = append(steps, map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": strconv.Itoa(i)}}}, map[string]any{"sleep": 10})
	}
	f := start(t, map[string]any{"prompt": steps})
	workspace := f.workspace(t, newRepo(t))
	background := f.newSession(t, workspace)
	open := f.newSession(t, workspace)
	f.waitStatus(t, workspace, background, "idle")
	f.waitStatus(t, workspace, open, "idle")
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		return len(cardsOf(n, "composer")) == 1 && strings.HasPrefix(cardsOf(n, "composer")[0].ID, open+"/")
	})
	before := f.settledRevs(t, workspace, "agents.main", "agents.sidebar")

	f.prompt(t, workspace, background, "go")
	f.waitStatus(t, workspace, background, "done")
	after := f.settledRevs(t, workspace, "agents.main", "agents.sidebar")

	assert.Equal(t, before["agents.main"], after["agents.main"])
	assert.Greater(t, after["agents.sidebar"], before["agents.sidebar"])
}

func TestHiddenSlotsStayUnrendered(t *testing.T) {
	t.Parallel()
	steps := []map[string]any{}
	for i := range 100 {
		steps = append(steps, map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": strconv.Itoa(i) + " "}}}, map[string]any{"sleep": 20})
	}
	commands := make([]map[string]string, 0, 100)
	for i := range 100 {
		commands = append(commands, map[string]string{"name": "skill-" + strconv.Itoa(i), "description": strings.Repeat("Use when the task needs skill "+strconv.Itoa(i)+". ", 25)})
	}
	f := start(t, map[string]any{"prompt": steps, "commands": commands}, testutil.EchoPluginDirAs(t, codeManifest), testutil.EchoPluginDirAs(t, wikiManifest))
	workspace := f.workspace(t, newRepo(t))
	c := f.h.Client(t)
	session := f.newSession(t, workspace)
	f.waitStatus(t, workspace, session, "idle")
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		composers := cardsOf(n, "composer")
		return len(composers) == 1 && composers[0].Props["commands"] != nil
	})

	slots := []string{"agents.main", "agents.sidebar", "editor-nvim.chat", "wiki.chat"}
	renders := map[string]map[string]int64{}
	for _, section := range []string{"agents", "terminals", "wiki", "closed"} {
		if section == "closed" {
			require.NoError(t, c.Call(t.Context(), "ui.state.patch", map[string]any{"workspaceId": workspace, "key": "section", "value": "agents"}, nil))
			require.NoError(t, c.Call(t.Context(), "ui.unsubscribe", map[string]string{"subscription": f.subs[workspace]}, nil))
		} else {
			require.NoError(t, c.Call(t.Context(), "ui.state.patch", map[string]any{"workspaceId": workspace, "key": "section", "value": section}, nil))
		}
		before := f.settledRevs(t, workspace, slots...)
		began := time.Now()
		f.prompt(t, workspace, session, "go")
		f.waitStatus(t, workspace, session, "done")
		took := time.Since(began)
		after := f.settledRevs(t, workspace, slots...)
		renders[section] = map[string]int64{}
		for _, slot := range slots {
			renders[section][slot] = after[slot] - before[slot]
		}
		t.Logf("section %s, turn %s: renders %v, agents.main %d bytes", section, took.Round(time.Millisecond), renders[section], f.treeBytes(t, workspace, "agents.main"))
	}

	assert.Positive(t, renders["agents"]["agents.main"])
	assert.Zero(t, renders["agents"]["editor-nvim.chat"])
	assert.Zero(t, renders["agents"]["wiki.chat"])
	assert.Zero(t, renders["terminals"]["agents.main"])
	assert.Zero(t, renders["terminals"]["editor-nvim.chat"])
	assert.Zero(t, renders["terminals"]["wiki.chat"])
	assert.Positive(t, renders["wiki"]["wiki.chat"])
	assert.Zero(t, renders["wiki"]["editor-nvim.chat"])
	assert.Equal(t, map[string]int64{"agents.main": 0, "agents.sidebar": 0, "editor-nvim.chat": 0, "wiki.chat": 0}, renders["closed"])

	main := f.rev(t, workspace, "agents.main")
	f.subscribe(t, workspace)
	testutil.Eventually(t, func() bool { return f.rev(t, workspace, "agents.main") > main }, wait)
}

func (f *fixture) treeBytes(t *testing.T, workspace, slot string) int {
	t.Helper()
	var views []struct {
		Slot string          `json:"slot"`
		Tree json.RawMessage `json:"tree"`
	}
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.get", map[string]string{"workspaceId": workspace}, &views))
	for _, v := range views {
		if v.Slot == slot {
			return len(v.Tree)
		}
	}
	return 0
}

func TestContinueHandsOff(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	f := start(t, map[string]any{})
	workspace := f.workspace(t, repo)
	old := f.newSession(t, workspace)
	f.waitStatus(t, workspace, old, "idle")
	f.waitRecord(t, workspace, old, "an agent session", func(r record) bool { return r.AgentSessionID != "" })
	require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": old}, nil))

	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		return slices.ContainsFunc(cardsOf(n, "button"), func(b sdui.Node) bool { return b.ID == old+"/continue" })
	})
	reopen := f.session(t, workspace, old).Reopen
	require.NotNil(t, reopen)
	assert.Equal(t, []string{"continue", "agents.handoff"}, []string{reopen.ID, reopen.Command})
	f.h.Event(t, workspace, "agents.main", old+"/continue", "continue", nil)

	var list []record
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &list))
	require.Len(t, list, 2)
	fresh := list[1]
	assert.NotEqual(t, old, fresh.ID)
	assert.Equal(t, repo, fresh.Worktree)
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		return len(cardsOf(n, "transcript")) == 1 && cardsOf(n, "transcript")[0].ID == fresh.ID+"/transcript"
	})
	assert.Equal(t, old, fresh.HandoffFrom)
	handedOff := f.session(t, workspace, old)
	assert.Equal(t, fresh.ID, handedOff.HandoffTo)
	assert.Nil(t, handedOff.Reopen)
	assert.Nil(t, fresh.Reopen)
}

func TestHandoffCarriesRepoTaskAndConnectRequests(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{"additionalDirectories": true})
	workspace, _, second := f.twoFolders(t)
	third := newRepo(t)
	parent := f.doneSession(t, workspace)
	require.NoError(t, f.declareTask(t, workspace, parent, "pause", map[string]any{"path": second, "order": 1, "landsBy": "pr", "source": "the plan"}))
	res := f.connect(t, workspace, parent, map[string]any{"path": third})
	var kid child
	require.NoError(t, f.runFrom(t, workspace, parent, "agents.new", map[string]any{"kind": "feature", "size": "S", "repo": second, "slug": "pause", "prompt": "hi"}, &kid))
	f.waitBranchChildDone(t, workspace, kid.Session)

	var handed, carried struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.handoff", map[string]any{"session": kid.Session}, &handed))
	require.NoError(t, f.run(t, workspace, "agents.handoff", map[string]any{"session": parent}, &carried))

	assert.Equal(t, second, f.session(t, workspace, handed.Session).RepoPath)
	next := f.session(t, workspace, carried.Session)
	require.NotNil(t, next.Task)
	require.Len(t, next.ConnectRequests, 1)
	assert.Empty(t, f.session(t, workspace, parent).ConnectRequests)
	require.NoError(t, f.answerConnect(t, workspace, res.Request, connectAnswer{"path": third, "action": "connect"}))
	assert.Empty(t, f.session(t, workspace, carried.Session).ConnectRequests)
}

func TestHandoff(t *testing.T) {
	t.Parallel()
	reply := map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "half done"}}}
	f := start(t, map[string]any{"prompt": []map[string]any{{"sleep": 800}, reply}})
	workspace := f.workspace(t, newRepo(t))
	var started child
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"afk": true}, &started))
	old := started.Session
	f.prompt(t, workspace, old, "fix refunds")
	f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })

	args := map[string]any{"session": old, "note": "finish it"}
	require.ErrorContains(t, f.run(t, workspace, "agents.handoff", args, nil), "stop the session's running turn before handing it off")
	f.waitStatus(t, workspace, old, "done")
	require.NoError(t, f.run(t, workspace, "agents.notify", map[string]any{"session": old, "policy": "muted"}, nil))
	var out struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.handoff", args, &out))

	next := f.session(t, workspace, out.Session)
	assert.Equal(t, old, next.HandoffFrom)
	assert.Equal(t, "muted", next.Notify)
	assert.True(t, next.AFK)
	closed := f.waitStatus(t, workspace, old, "closed")
	assert.Equal(t, out.Session, closed.HandoffTo)
	assert.Equal(t, []string{old, old}, []string{next.Chain, closed.Chain})
	sent := f.waitCall(t, "session/prompt", func(c fakeCall) bool { return strings.HasSuffix(promptText(t, c), "finish it") })
	assert.Contains(t, promptText(t, sent), "Last reply (turn 1):\nhalf done")
}

func TestHandoffKeepsAFK(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	require.NoError(t, f.run(t, workspace, "agents.afk-default", map[string]any{"on": true}, nil))
	off, on := f.newSession(t, workspace), f.newSession(t, workspace)
	require.NoError(t, f.run(t, workspace, "agents.afk", map[string]any{"session": off, "on": false}, nil))
	require.NoError(t, f.runAs(t, workspace, on, "agents.afk", map[string]any{"on": false}, nil))
	require.NoError(t, f.runAs(t, workspace, on, "agents.afk", map[string]any{"on": true}, nil))

	for _, tt := range []struct {
		session string
		afk     bool
		afkBy   string
	}{{off, false, ""}, {on, true, on}} {
		f.waitStatus(t, workspace, tt.session, "idle")
		var out struct {
			Session string `json:"session"`
		}
		require.NoError(t, f.run(t, workspace, "agents.handoff", map[string]any{"session": tt.session}, &out))
		next := f.session(t, workspace, out.Session)
		assert.Equal(t, tt.afk, next.AFK)
		assert.Equal(t, tt.afkBy, next.AFKBy)
	}
}

func TestExportImportContinuesInAnotherClone(t *testing.T) {
	t.Parallel()
	reply := map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "half done"}}}
	f := start(t, map[string]any{"prompt": []map[string]any{reply}})
	repo := newRepo(t)
	from := f.workspace(t, repo)
	old := f.newSession(t, from)
	f.prompt(t, from, old, "fix refunds")
	f.waitStatus(t, from, old, "done")
	dir := filepath.Join(t.TempDir(), "bundle")
	require.NoError(t, f.run(t, from, "agents.export", map[string]any{"session": old, "dir": dir}, nil))

	clone := filepath.Join(t.TempDir(), "clone")
	git(t, repo, "clone", "-q", repo, clone)
	clone, err := filepath.EvalSymlinks(clone)
	require.NoError(t, err)
	to := f.workspace(t, clone)
	var out struct {
		Session  string `json:"session"`
		Imported string `json:"imported"`
		Worktree string `json:"worktree"`
	}
	require.NoError(t, f.run(t, to, "agents.import", map[string]any{"dir": dir, "note": "finish it"}, &out))

	refs := "refs/clubmate/cp/" + old + "/"
	assert.Equal(t, git(t, repo, "for-each-ref", refs), git(t, clone, "for-each-ref", refs))
	assert.Equal(t, clone, out.Worktree)
	copied := f.session(t, to, out.Imported)
	assert.Equal(t, old, copied.ImportedFrom)
	assert.Equal(t, out.Session, copied.HandoffTo)
	assert.Equal(t, "closed", copied.Status)
	assert.Equal(t, out.Imported, f.session(t, to, out.Session).HandoffFrom)
	assert.Equal(t, "fix refunds", ofKind(f.transcript(t, to, out.Imported).Entries, "user")[0].Text)
	sent := f.waitCall(t, "session/prompt", func(c fakeCall) bool { return strings.HasSuffix(promptText(t, c), "finish it") })
	assert.Contains(t, promptText(t, sent), "agents_transcript session="+out.Imported)
	assert.Contains(t, promptText(t, sent), "Last reply (turn 1):\nhalf done")
}

func promptText(t *testing.T, c fakeCall) string {
	t.Helper()
	var p struct {
		Prompt []struct {
			Text string `json:"text"`
		} `json:"prompt"`
	}
	require.NoError(t, json.Unmarshal(c.Params, &p))
	require.NotEmpty(t, p.Prompt)
	return p.Prompt[0].Text
}

func buttonsWith(n sdui.Node, action string) []sdui.Node {
	return slices.DeleteFunc(cardsOf(n, "button"), func(b sdui.Node) bool { return b.Props["action"] != action })
}

func startQueued(t *testing.T, queued ...string) (*fixture, string, string) {
	t.Helper()
	f := start(t, map[string]any{"prompt": []map[string]any{{"sleep": 1500}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })
	for _, text := range queued {
		f.prompt(t, workspace, session, text)
	}
	return f, workspace, session
}

func TestQueuedPromptsSentAsNextTurn(t *testing.T) {
	t.Parallel()
	f, workspace, session := startQueued(t, "two", "three")

	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(buttonsWith(n, "unqueue")) == 2 })
	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return promptText(t, c) == "two\n\nthree" })
	f.waitStatus(t, workspace, session, "done")
	assert.Len(t, f.calls(t, "session/prompt"), 2)
	assert.Len(t, f.transcript(t, workspace, session).Turns, 2)
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(buttonsWith(n, "unqueue")) == 0 })
}

func TestInternalErrorRetriesTurnOnce(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"match": "boom", "fail": "no results for tool calls"}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)

	f.prompt(t, workspace, session, "boom")

	f.waitStatus(t, workspace, session, "done")
	prompts := f.calls(t, "session/prompt")
	require.Len(t, prompts, 2)
	assert.Contains(t, promptText(t, prompts[1]), "no results for tool calls")
	assert.Len(t, f.transcript(t, workspace, session).Turns, 1)
}

func TestInternalErrorAfterRetryFailsTurn(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"fail": "no results for tool calls"}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)

	f.prompt(t, workspace, session, "boom")

	got := f.waitStatus(t, workspace, session, "error")
	assert.Len(t, f.calls(t, "session/prompt"), 2)
	assert.Contains(t, got.Error, "no results for tool calls")
}

func TestToolCallsOpenAtSteerDoNotFailTurn(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"steering": true, "prompt": []map[string]any{
		{"sleep": 1500},
		{"fail": "Internal error: Claude ended the turn without returning results for tool calls: srvtoolu_a", "errorKind": "incomplete_tool_call"},
	}, "steer": []map[string]any{
		matched(map[string]any{"update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "srvtoolu_a", "title": "advisor", "kind": "other", "status": "pending"}}, "two"),
	}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		c := cardsOf(n, "composer")
		return len(c) == 1 && c[0].Props["steers"] == true
	})

	f.prompt(t, workspace, session, "two")

	f.waitCall(t, "_session/steering", func(c fakeCall) bool { return promptText(t, c) == "two" })
	f.waitStatus(t, workspace, session, "done")
	assert.Len(t, f.calls(t, "session/prompt"), 1)
}

func TestCancelKeepsQueue(t *testing.T) {
	t.Parallel()
	f, workspace, session := startQueued(t, "two")

	require.NoError(t, f.run(t, workspace, "agents.cancel", map[string]any{"session": session}, nil))

	f.waitStatus(t, workspace, session, "done")
	main := f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(buttonsWith(n, "sendQueued")) == 1 })
	assert.Len(t, buttonsWith(main, "unqueue"), 1)
	assert.Len(t, f.calls(t, "session/prompt"), 1)
	f.h.Event(t, workspace, "agents.main", buttonsWith(main, "sendQueued")[0].ID, "sendQueued", nil)
	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return promptText(t, c) == "two" })
}

func TestUnqueueDropsPrompt(t *testing.T) {
	t.Parallel()
	f, workspace, _ := startQueued(t, "two", "three")
	main := f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(buttonsWith(n, "unqueue")) == 2 })

	f.h.Event(t, workspace, "agents.main", buttonsWith(main, "unqueue")[0].ID, "unqueue", nil)

	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return promptText(t, c) == "three" })
}

func userTexts(t *testing.T, f *fixture, workspace, session string) []string {
	t.Helper()
	var out []string
	for _, en := range ofKind(f.transcript(t, workspace, session).Entries, "user") {
		out = append(out, en.Text)
	}
	return out
}

func TestPromptDuringTurnSteers(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"steering": true, "prompt": []map[string]any{{"sleep": 1500}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })

	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		c := cardsOf(n, "composer")
		return len(c) == 1 && c[0].Props["steers"] == true
	})
	f.prompt(t, workspace, session, "two")

	f.waitCall(t, "_session/steering", func(c fakeCall) bool { return promptText(t, c) == "two" })
	assert.Equal(t, []string{"one", "two"}, userTexts(t, f, workspace, session))
	f.waitStatus(t, workspace, session, "done")
	assert.Len(t, f.calls(t, "session/prompt"), 1)
	assert.Len(t, f.transcript(t, workspace, session).Turns, 1)
}

func TestSteerPromptRequiredQueues(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"steering": true, "idle": true, "prompt": []map[string]any{{"sleep": 1500}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })

	f.prompt(t, workspace, session, "two")

	f.waitCall(t, "_session/steering", func(c fakeCall) bool { return promptText(t, c) == "two" })
	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return promptText(t, c) == "two" })
	f.waitStatus(t, workspace, session, "done")
	assert.Equal(t, []string{"one", "two"}, userTexts(t, f, workspace, session))
}

func TestAgentProcessRegistered(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	f := start(t, map[string]any{"linger": true})
	workspace := f.workspace(t, repo)
	session := f.newSession(t, workspace)
	type root struct {
		ID    string `json:"id"`
		Label string `json:"label"`
		Owner string `json:"owner"`
		PID   int    `json:"pid"`
		Ended bool   `json:"ended"`
	}
	roots := func() []root {
		var out []root
		require.NoError(t, f.h.Client(t).Call(t.Context(), "process.roots", map[string]string{"workspaceId": workspace}, &out))
		return out
	}
	testutil.Eventually(t, func() bool { return f.session(t, workspace, session).AgentSessionID != "" && len(roots()) == 1 }, wait)
	got := roots()[0]
	starts := f.calls(t, "start")
	require.Len(t, starts, 1)
	assert.Equal(t, root{ID: got.ID, Label: "Claude · " + filepath.Base(repo), Owner: "agents", PID: starts[0].PID}, got)

	require.NoError(t, f.h.Client(t).Call(t.Context(), "process.kill", map[string]any{"sessionId": got.ID, "pids": []int{got.PID}}, nil))
	f.waitAgentExited(t, workspace)
	assert.Len(t, roots(), 1)
	assert.Equal(t, "idle", f.session(t, workspace, session).Status)
}

func (f *fixture) waitAgentExited(t *testing.T, workspace string) {
	t.Helper()
	type root struct {
		Ended bool `json:"ended"`
	}
	testutil.Eventually(t, func() bool {
		var roots []root
		require.NoError(t, f.h.Client(t).Call(t.Context(), "process.roots", map[string]string{"workspaceId": workspace}, &roots))
		return len(roots) > 0 && !slices.ContainsFunc(roots, func(r root) bool { return !r.Ended })
	}, wait)
}

type child struct {
	Session  string `json:"session"`
	Worktree string `json:"worktree"`
}

func (f *fixture) newChild(t *testing.T, workspace, caller string, args map[string]any) child {
	t.Helper()
	var out child
	args = maps.Clone(args)
	if args == nil {
		args = map[string]any{}
	}
	if _, ok := args["kind"]; !ok {
		args["kind"] = "review"
	}
	if _, ok := args["size"]; !ok {
		args["size"] = "S"
	}
	require.NoError(t, f.runAs(t, workspace, caller, "agents.new", args, &out))
	require.NotEmpty(t, out.Session)
	return out
}

func promptEvent(t *testing.T, lines []map[string]json.RawMessage) (string, string) {
	t.Helper()
	for _, l := range lines {
		if string(l["kind"]) != `"session/prompt"` {
			continue
		}
		var actor string
		var payload struct {
			From string `json:"from"`
		}
		require.NoError(t, json.Unmarshal(l["actor"], &actor))
		require.NoError(t, json.Unmarshal(l["payload"], &payload))
		return actor, payload.From
	}
	return "", ""
}

func TestAgentNewCreatesChildInOwnWorktree(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{
		"modes": map[string]any{"currentModeId": "default", "availableModes": []map[string]string{{"id": "default", "name": "Manual"}, {"id": "plan", "name": "Plan"}}},
		"configs": []map[string]any{
			{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": "default", "options": []map[string]string{{"value": "default", "name": "Default"}, {"value": "opus", "name": "Opus"}}},
		},
	}, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "orchestrate")
	f.waitStatus(t, workspace, parent, "done")
	require.NoError(t, f.run(t, workspace, "agents.mode", map[string]any{"session": parent, "mode": "plan"}, nil))
	require.NoError(t, f.run(t, workspace, "agents.config", map[string]any{"session": parent, "id": "model", "value": "opus"}, nil))
	require.NoError(t, f.run(t, workspace, "agents.config", map[string]any{"session": parent, "id": "advisor", "value": "opus"}, nil))

	out := f.newChild(t, workspace, parent, map[string]any{"branch": "c1", "prompt": "hi"})

	assert.Equal(t, filepath.Join(repo, ".worktrees", "c1"), out.Worktree)
	got := f.waitStatus(t, workspace, out.Session, "done")
	assert.Equal(t, parent, got.ParentSession)
	assert.Equal(t, out.Worktree, got.Worktree)
	assert.Equal(t, "plan", got.Mode)
	p, err := f.h.Svc.GetWorkspace(t.Context(), workspace)
	require.NoError(t, err)
	assert.Equal(t, []string{repo}, p.Roots())
	sent := f.waitCall(t, "session/prompt", func(c fakeCall) bool { return strings.Contains(string(c.Params), got.AgentSessionID) })
	assert.Equal(t, `[From Clubmate agent session "orchestrate" (`+parent+`), not from the user]`+"\n\nhi", promptText(t, sent))
	f.waitCall(t, "session/set_config_option", func(c fakeCall) bool {
		return string(c.Params) == `{"sessionId":"`+got.AgentSessionID+`","configId":"model","value":"opus"}`
	})
	news := f.calls(t, "session/new")
	require.Len(t, news, 2)
	assert.Contains(t, string(news[0].Params), `"systemPrompt":{"append":"When you need the user's answer`)
	assert.Contains(t, string(news[0].Params), "agents_open_items")
	assert.Contains(t, string(news[1].Params), `"systemPrompt":{"append":"A decision or an offer`)
	assert.NotContains(t, string(news[0].Params), "strictMcpConfig")
	assert.NotContains(t, string(news[1].Params), "advisorModel")
	assert.Contains(t, string(news[1].Params), `"CLAUDE_CODE_DISABLE_ADVISOR_TOOL":"1"`)
	assert.Contains(t, string(news[1].Params), `"disableClaudeAiConnectors":true`)
	assert.Contains(t, string(news[1].Params), `"strictMcpConfig":true`)
	assert.Empty(t, f.session(t, workspace, out.Session).Advisor)
	actor, from := promptEvent(t, f.logLines(t, out.Session))
	assert.Equal(t, "agent:"+parent, actor)
	assert.Equal(t, parent, from)
}

func TestAgentSessionStartsChildWithKindAndSize(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)

	err := f.runAs(t, workspace, parent, "agents.new", map[string]any{"prompt": "work", "kind": "fix"}, nil)

	assert.ErrorContains(t, err, "an agent session starts a session with kind")
}

func TestChildLimit(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"permission": permissionScript()}}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	idle := f.newChild(t, workspace, parent, map[string]any{}).Session
	for range 8 {
		f.newChild(t, workspace, parent, map[string]any{"prompt": "work"})
	}

	started := f.runAs(t, workspace, parent, "agents.new", map[string]any{"prompt": "work", "kind": "feature", "size": "S"}, nil)
	prompted := f.runAs(t, workspace, parent, "agents.prompt", map[string]any{"session": idle, "text": "work"}, nil)

	require.Error(t, started)
	require.Error(t, prompted)
	assert.Equal(t, "plugin agents command.run: a session may run at most 8 child sessions at once", started.Error())
	assert.Equal(t, started.Error(), prompted.Error())
}

func TestChildrenFoldedUntilOpenedAndRemembered(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{}).Session
	expanded := func(n sdui.Node) (bool, bool) {
		trees := cardsOf(n, "tree")
		if len(trees) == 0 {
			return false, false
		}
		raw, err := json.Marshal(trees[0].Props["items"])
		require.NoError(t, err)
		var items []sdui.TreeItem
		require.NoError(t, json.Unmarshal(raw, &items))
		for _, item := range items {
			if item.ID == parent && item.HasChildren {
				return item.Expanded, true
			}
		}
		return false, false
	}

	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool { open, ok := expanded(n); return ok && !open })
	f.h.Event(t, workspace, "agents.sidebar", kid, "select", kid)
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool { open, _ := expanded(n); return open })

	before := f.rev(t, workspace, "agents.sidebar")
	f.restartPlugin(t, workspace)
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool {
		open, _ := expanded(n)
		return open && f.rev(t, workspace, "agents.sidebar") > before
	})
}

func TestDeleteParentDeletesChildren(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"sleep": 5000}}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{"prompt": "work"}).Session
	grandkid := f.newChild(t, workspace, kid, map[string]any{}).Session
	f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })

	require.NoError(t, f.run(t, workspace, "agents.delete", map[string]any{"session": parent}, nil))

	f.waitCall(t, "session/cancel", func(fakeCall) bool { return true })
	var list []record
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &list))
	for _, r := range list {
		assert.NotContains(t, []string{parent, kid, grandkid}, r.ID)
	}
	for _, id := range []string{parent, kid, grandkid} {
		assert.NoFileExists(t, filepath.Join(f.h.Dirs.PluginState("agents"), "sessions", id+".jsonl"))
	}
}

func TestDoneParentShowsRunningChildren(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"match": "slow", "sleep": 1500}}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "orchestrate")
	f.waitStatus(t, workspace, parent, "done")
	kid := f.newChild(t, workspace, parent, map[string]any{"prompt": "slow"}).Session
	f.waitStatus(t, workspace, kid, "running")
	childStatus := func() map[string]string {
		var list []struct {
			ID          string `json:"id"`
			Status      string `json:"status"`
			ChildStatus string `json:"childStatus"`
		}
		require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &list))
		out := map[string]string{}
		for _, s := range list {
			out[s.ID] = s.Status + "/" + s.ChildStatus
		}
		return out
	}

	assert.Equal(t, map[string]string{parent: "done/running", kid: "running/"}, childStatus())
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool {
		raw, err := json.Marshal(n)
		require.NoError(t, err)
		return strings.Contains(string(raw), "Waiting for child sessions")
	})

	f.waitStatus(t, workspace, kid, "done")
	assert.Equal(t, map[string]string{parent: "done/", kid: "done/"}, childStatus())
}

func TestSessionsFilteredToOneSessionKeepItsChildStatus(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"match": "slow", "sleep": 1500}}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "orchestrate")
	f.waitStatus(t, workspace, parent, "done")
	kid := f.newChild(t, workspace, parent, map[string]any{"prompt": "slow"}).Session
	f.waitStatus(t, workspace, kid, "running")
	filtered := func(session string) []string {
		var list []struct {
			ID          string `json:"id"`
			ChildStatus string `json:"childStatus"`
		}
		require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{"session": session}, &list))
		out := []string{}
		for _, s := range list {
			out = append(out, s.ID+"/"+s.ChildStatus)
		}
		return out
	}

	assert.Equal(t, []string{parent + "/running"}, filtered(parent))
	assert.Empty(t, filtered("agt_missing"))
}

func TestCloseParentClosesChildren(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{}).Session
	grandkid := f.newChild(t, workspace, kid, map[string]any{}).Session

	require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": parent}, nil))

	f.waitStatus(t, workspace, kid, "closed")
	f.waitStatus(t, workspace, grandkid, "closed")
}

func TestChildWorktreeFailure(t *testing.T) {
	t.Parallel()
	f := start(t, nil, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
	repo := newRepo(t)
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".worktrees", "c1"), 0o700))
	workspace := f.workspace(t, repo)
	parent := f.newSession(t, workspace)

	kid := f.newChild(t, workspace, parent, map[string]any{"branch": "c1", "prompt": "hi"}).Session

	assert.Contains(t, f.waitStatus(t, workspace, kid, "error").Error, ".worktrees/c1 already exists")

	require.NoError(t, os.Remove(filepath.Join(repo, ".worktrees", "c1")))
	require.NoError(t, f.run(t, workspace, "agents.resume", map[string]any{"session": kid}, nil))

	f.waitStatus(t, workspace, kid, "idle")
	assert.Contains(t, git(t, repo, "worktree", "list"), filepath.Join(repo, ".worktrees", "c1"))
}

func TestChildAdvisorOnlyInRecord(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{}).Session

	require.NoError(t, f.run(t, workspace, "agents.config", map[string]any{"session": kid, "id": "advisor", "value": "opus"}, nil))

	assert.Equal(t, "opus", f.session(t, workspace, kid).Advisor)
	keys, err := f.h.KV.List(t.Context(), "agents", "advisor/")
	require.NoError(t, err)
	assert.Empty(t, keys)
}

func TestAgentPromptWithoutCaller(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)

	require.NoError(t, f.runAs(t, workspace, "", "agents.prompt", map[string]any{"session": session, "text": "hi"}, nil))

	sent := f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })
	assert.Equal(t, "[From another agent session, not from the user]\n\nhi", promptText(t, sent))
	f.waitStatus(t, workspace, session, "done")
	actor, _ := promptEvent(t, f.logLines(t, session))
	assert.Equal(t, "agent:unknown", actor)
}

func TestPermissionScope(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"permission": permissionScript()}}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{"prompt": "go"}).Session
	other := f.newChild(t, workspace, "", map[string]any{"prompt": "go"}).Session
	assert.Empty(t, f.session(t, workspace, other).ParentSession)
	answer := func(caller, session string) error {
		f.waitStatus(t, workspace, session, "waiting")
		request := ofKind(f.transcript(t, workspace, session).Entries, "permission")[0].ID
		return f.runAs(t, workspace, caller, "agents.permission", map[string]any{"session": session, "request": request, "option": "allow"}, nil)
	}

	assert.ErrorContains(t, f.runAs(t, workspace, parent, "agents.permission", map[string]any{"session": parent, "request": "permission-1", "option": "allow"}, nil), "the session was not started by this agent")
	assert.ErrorContains(t, f.runAs(t, workspace, parent, "agents.cancel", map[string]any{"session": other}, nil), "the session was not started by this agent")
	assert.ErrorContains(t, f.runFrom(t, workspace, parent, "agents.cancel", map[string]any{"session": other}, nil), "the session was not started by this agent")
	assert.ErrorContains(t, f.runFrom(t, workspace, parent, "agents.handoff", map[string]any{"session": other}, nil), "the session was not started by this agent")
	assert.ErrorContains(t, f.runAs(t, workspace, "", "agents.cancel", map[string]any{"session": kid}, nil), "the session was not started by this agent")
	assert.ErrorContains(t, answer(parent, other), "the session was not started by this agent")
	assert.ErrorContains(t, answer("", kid), "the session was not started by this agent")
	require.NoError(t, answer(parent, kid))
	f.waitStatus(t, workspace, kid, "done")
	request := ofKind(f.transcript(t, workspace, other).Entries, "permission")[0].ID
	params := map[string]any{"id": "agents.permission", "workspaceId": workspace, "args": map[string]any{"session": other, "request": request, "option": "allow"}}
	assert.ErrorContains(t, f.h.Client(t).Call(t.Context(), "command.run", params, nil), "the session was not started by this agent")
	params["via"] = "remote"
	assert.ErrorContains(t, f.h.Client(t).Call(t.Context(), "command.run", params, nil), "the session was not started by this agent")
	delete(params, "via")
	require.NoError(t, f.h.PluginCall(t, "remote", "command.run", params))
	f.waitStatus(t, workspace, other, "done")
}

func TestPermissionFromVoicePluginIsUser(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"permission": permissionScript()}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "go")
	f.waitStatus(t, workspace, session, "waiting")
	request := ofKind(f.transcript(t, workspace, session).Entries, "permission")[0].ID

	params := map[string]any{"id": "agents.permission", "workspaceId": workspace, "args": map[string]any{"session": session, "request": request, "option": "allow"}}
	require.NoError(t, f.h.PluginCall(t, "voice", "command.run", params))

	f.waitStatus(t, workspace, session, "done")
}

func TestNewSessionInHomeWorkspace(t *testing.T) {
	for _, key := range []string{"GOPATH", "GOMODCACHE", "GOCACHE"} {
		out, err := exec.Command("go", "env", key).Output()
		require.NoError(t, err)
		t.Setenv(key, strings.TrimSpace(string(out)))
	}
	t.Setenv("HOME", t.TempDir())
	f := start(t, map[string]any{})
	home, err := f.h.Svc.HomeWorkspace(t.Context())
	require.NoError(t, err)
	f.subscribe(t, home.ID)

	assert.NotEmpty(t, f.newSession(t, home.ID))
}

func TestNewSessionOptionsOnlyFromPlugin(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{
		"modes": map[string]any{"currentModeId": "default", "availableModes": []map[string]string{{"id": "default", "name": "Manual"}, {"id": "bypassPermissions", "name": "Bypass permissions"}}},
		"configs": []map[string]any{
			{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": "default", "options": []map[string]string{{"value": "default", "name": "Default"}, {"value": "sonnet", "name": "Sonnet"}}},
		},
	})
	workspace := f.workspace(t, newRepo(t))
	args := map[string]any{"disallowedTools": []string{"Bash"}, "mode": "bypassPermissions", "model": "sonnet"}
	params := map[string]any{"id": "agents.new", "workspaceId": workspace, "args": args}

	assert.ErrorContains(t, f.runAs(t, workspace, "", "agents.new", args, nil), "only the voice plugin may set disallowedTools, systemPrompt or mode")
	assert.ErrorContains(t, f.h.PluginCall(t, "remote", "command.run", params), "only the voice plugin may set disallowedTools, systemPrompt or mode")
	require.NoError(t, f.h.PluginCall(t, "voice", "command.run", params))

	voice := listedIDs(t, f, workspace)[0]
	assert.Equal(t, []string{"Bash"}, f.session(t, workspace, voice).DisallowedTools)
	got := f.waitCall(t, "session/set_mode", func(fakeCall) bool { return true })
	assert.Contains(t, string(got.Params), `"modeId":"bypassPermissions"`)
	model := f.waitCall(t, "session/set_config_option", func(fakeCall) bool { return true })
	assert.Contains(t, string(model.Params), `"configId":"model","value":"sonnet"`)
	sent := string(f.calls(t, "session/new")[0].Params)
	assert.Contains(t, sent, `"disallowedTools":["Bash"],"settingSources":[],"strictMcpConfig":true`)
	assert.Contains(t, sent, `"CLAUDE_CODE_DISABLE_AUTO_MEMORY":"1"`)
	kid := f.newChild(t, workspace, voice, map[string]any{"prompt": "go"}).Session
	f.waitStatus(t, workspace, kid, "done")
	assert.Len(t, f.calls(t, "session/set_mode"), 1)
	assert.NotContains(t, string(f.calls(t, "session/new")[1].Params), "settingSources")
}

func TestAgentChildWithModelIsOrdinary(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{
		"resume": true,
		"configs": []map[string]any{
			{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": "default", "options": []map[string]string{{"value": "default", "name": "Default"}, {"value": "sonnet", "name": "Sonnet"}}},
		},
	})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "orchestrate")
	f.waitStatus(t, workspace, parent, "done")

	kid := f.newChild(t, workspace, parent, map[string]any{"model": "sonnet", "prompt": "review"}).Session

	got := f.waitStatus(t, workspace, kid, "done")
	assert.Equal(t, parent, got.ParentSession)
	assert.False(t, got.Service)
	pinned := func(c fakeCall) bool {
		return string(c.Params) == `{"sessionId":"`+got.AgentSessionID+`","configId":"model","value":"sonnet"}`
	}
	f.waitCall(t, "session/set_config_option", pinned)
	assert.NotContains(t, string(f.calls(t, "session/new")[1].Params), "settingSources")

	require.NoError(t, f.run(t, workspace, "agents.config", map[string]any{"session": kid, "id": "model", "value": "default"}, nil))
	f.restartPlugin(t, workspace)
	require.NoError(t, f.run(t, workspace, "agents.resume", map[string]any{"session": kid}, nil))
	f.prompt(t, workspace, kid, "again")
	f.waitStatus(t, workspace, kid, "done")
	assert.Len(t, slices.DeleteFunc(f.calls(t, "session/set_config_option"), func(c fakeCall) bool { return !pinned(c) }), 1)
}

func TestNewSessionModelNotOfferedEffortSet(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{
		"configs": []map[string]any{
			{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": "default", "options": []map[string]string{{"value": "default", "name": "Default"}, {"value": "sonnet", "name": "Sonnet"}}},
			{"id": "effort", "name": "Effort", "category": "thought_level", "type": "select", "currentValue": "default", "options": []map[string]string{{"value": "default", "name": "Default"}, {"value": "high", "name": "High"}}},
		},
	})
	workspace := f.workspace(t, newRepo(t))
	var out struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"model": "fable", "effort": "high", "prompt": "go"}, &out))

	got := f.waitStatus(t, workspace, out.Session, "done")
	assert.Equal(t, "Model fable is not available. The session runs on its current model. Models offered: default, sonnet.", got.StartNotice)
	notices := ofKind(f.transcript(t, workspace, out.Session).Entries, "notice")
	require.Len(t, notices, 1)
	var n struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	require.NoError(t, json.Unmarshal(notices[0].Notice, &n))
	assert.Equal(t, "Model fable is not available", n.Title)
	assert.Contains(t, n.Description, "Models offered: default, sonnet.")
	sets := f.calls(t, "session/set_config_option")
	require.Len(t, sets, 1)
	assert.Contains(t, string(sets[0].Params), `"configId":"effort","value":"high"`)
}

func TestNewSessionFirstModeFromUser(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{
		"modes": map[string]any{"currentModeId": "default", "availableModes": []map[string]string{{"id": "default", "name": "Manual"}, {"id": "plan", "name": "Plan"}}},
	})
	workspace := f.workspace(t, newRepo(t))
	args := map[string]any{"firstMode": "plan"}
	relayed := map[string]any{"id": "agents.new", "workspaceId": workspace, "args": args}

	assert.ErrorContains(t, f.runAs(t, workspace, "", "agents.new", args, nil), "only the user may set firstMode")
	assert.ErrorContains(t, f.h.PluginCall(t, "graphs", "command.run", relayed), "only the user may set firstMode")
	var out struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.h.PluginCallResult(t, "backlog", "command.run", relayed, &out))
	plainCm := map[string]any{"id": "agents.new", "workspaceId": workspace, "args": args, "caller": out.Session}
	assert.ErrorContains(t, f.h.Client(t).Call(t.Context(), "command.run", plainCm, nil), "only the user may set firstMode")
	assert.ErrorContains(t, f.h.PluginCall(t, "backlog", "command.run", plainCm), "only the user may set firstMode")

	got := f.waitCall(t, "session/set_mode", func(fakeCall) bool { return true })
	assert.Contains(t, string(got.Params), `"modeId":"plan"`)
	var list []struct {
		Service bool `json:"service"`
	}
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &list))
	require.Len(t, list, 1)
	assert.False(t, list[0].Service)
	assert.NotContains(t, string(f.calls(t, "session/new")[0].Params), "settingSources")
}

func TestNewSessionFromVoiceNotSelected(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	first := f.newSession(t, workspace)

	params := map[string]any{"id": "agents.new", "workspaceId": workspace, "args": map[string]any{"systemPrompt": "Route the user's words."}}
	require.NoError(t, f.h.PluginCall(t, "voice", "command.run", params))

	ids := listedIDs(t, f, workspace)
	voice := ids[slices.IndexFunc(ids, func(id string) bool { return id != first })]
	testutil.Eventually(t, func() bool { return f.session(t, workspace, voice).AgentSessionID != "" }, wait)
	news := f.calls(t, "session/new")
	sent := string(news[slices.IndexFunc(news, func(c fakeCall) bool { return strings.Contains(string(c.Params), voice) })].Params)
	assert.Contains(t, sent, `"systemPrompt":{"append":"Route the user's words."}`)
	assert.NotContains(t, sent, "When you need the user's answer")
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool {
		trees := cardsOf(n, "tree")
		if len(trees) == 0 {
			return false
		}
		return serviceDocked(t, trees[0]) && trees[0].Props["selected"] == first
	})
	assert.True(t, f.session(t, workspace, voice).Service)

	var out struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.runAs(t, workspace, voice, "agents.new", map[string]any{"prompt": "hi"}, &out))
	assert.Empty(t, f.session(t, workspace, out.Session).ParentSession)
	assert.False(t, f.session(t, workspace, out.Session).Service)
}

func TestVoiceSessionNeverSelectedByFallback(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	params := map[string]any{"id": "agents.new", "workspaceId": workspace, "args": map[string]any{"systemPrompt": "Route the user's words."}}

	require.NoError(t, f.h.PluginCall(t, "voice", "command.run", params))

	require.Len(t, listedIDs(t, f, workspace), 1)
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool {
		trees := cardsOf(n, "tree")
		if len(trees) == 0 {
			return false
		}
		_, selected := trees[0].Props["selected"]
		return serviceDocked(t, trees[0]) && !selected
	})
}

func TestVoicePromptMarkedInTranscript(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	text := `{"utterance":"vu_1","device":"mac","heard":"открой бэклог","context":{}}`
	params := map[string]any{"id": "agents.prompt", "workspaceId": workspace, "args": map[string]any{"session": session, "text": text}}

	require.NoError(t, f.h.PluginCall(t, "voice", "command.run", params))
	f.waitStatus(t, workspace, session, "done")
	f.prompt(t, workspace, session, text)
	testutil.Eventually(t, func() bool { return len(ofKind(f.transcript(t, workspace, session).Entries, "user")) == 2 }, wait)
	f.restartPlugin(t, workspace)

	users := ofKind(f.transcript(t, workspace, session).Entries, "user")
	require.Len(t, users, 2)
	assert.JSONEq(t, `{"heard":"открой бэклог","utterance":"vu_1"}`, string(users[0].Voice))
	assert.Empty(t, users[1].Voice)
}

func TestVoiceSessionGetsNoPolicyTexts(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	params := map[string]any{"id": "agents.new", "workspaceId": workspace, "args": map[string]any{"systemPrompt": "Route the user's words.", "prompt": `{"text":"hi"}`}}

	require.NoError(t, f.h.PluginCall(t, "voice", "command.run", params))

	sent := f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })
	assert.NotContains(t, string(sent.Params), "[Clubmate")
	assert.Equal(t, `{"text":"hi"}`, promptText(t, sent))
}

func listedIDs(t *testing.T, f *fixture, workspace string) []string {
	t.Helper()
	var list []record
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &list))
	ids := make([]string, 0, len(list))
	for _, r := range list {
		ids = append(ids, r.ID)
	}
	return ids
}

func TestAnswerIsUserTurn(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{}).Session

	require.NoError(t, f.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "agents.answer", "workspaceId": workspace, "args": map[string]any{"session": kid, "text": "yes"}, "caller": parent}, nil))

	f.waitStatus(t, workspace, kid, "done")
	sent := f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })
	assert.Equal(t, "yes", promptText(t, sent))
	actor, from := promptEvent(t, f.logLines(t, kid))
	assert.Equal(t, "user", actor)
	assert.Empty(t, from)

	require.ErrorContains(t, f.runAs(t, workspace, kid, "agents.answer", map[string]any{"session": parent, "text": "yes"}, nil), "the session was not started by this agent")
}

func TestNotifyPolicy(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{"notify": "needs-input"}).Session
	policies := func() map[string][2]string {
		var list []struct {
			ID              string `json:"id"`
			Notify          string `json:"notify"`
			NotifyEffective string `json:"notifyEffective"`
		}
		require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &list))
		out := map[string][2]string{}
		for _, s := range list {
			out[s.ID] = [2]string{s.Notify, s.NotifyEffective}
		}
		return out
	}

	assert.Equal(t, map[string][2]string{parent: {"", "all"}, kid: {"needs-input", "needs-input"}}, policies())
	assert.ErrorContains(t, f.runAs(t, workspace, kid, "agents.notify", map[string]any{"session": parent, "policy": "muted"}, nil), "the session was not started by this agent")
	assert.ErrorContains(t, f.runFrom(t, workspace, kid, "agents.notify", map[string]any{"session": parent, "policy": "muted"}, nil), "the session was not started by this agent")
	require.NoError(t, f.runAs(t, workspace, parent, "agents.notify", map[string]any{"session": parent, "policy": "muted"}, nil))
	assert.Equal(t, map[string][2]string{parent: {"muted", "muted"}, kid: {"needs-input", "muted"}}, policies())

	f.h.Event(t, workspace, "agents.sidebar", "sessions", "notifyAll", parent)
	assert.Equal(t, map[string][2]string{parent: {"", "all"}, kid: {"needs-input", "needs-input"}}, policies())
}

func startWithGit(t *testing.T, dirs ...string) (*fixture, string, string, string) {
	t.Helper()
	f := start(t, nil, append([]string{testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json")}, dirs...)...)
	repo := newRepo(t)
	git(t, repo, "checkout", "-qb", "feat")
	workspace := f.workspace(t, repo)
	return f, repo, workspace, f.newSession(t, workspace)
}

func TestChildPolicyNamesParentBranch(t *testing.T) {
	t.Parallel()
	f, repo, workspace, parent := startWithGit(t)

	own := f.newChild(t, workspace, parent, map[string]any{"branch": "c1", "prompt": "own"}).Session
	shared := f.newChild(t, workspace, parent, map[string]any{"prompt": "shared"}).Session

	sent := func(session string) string {
		id := f.waitBranchChildDone(t, workspace, session).AgentSessionID
		return string(f.waitCall(t, "session/prompt", func(c fakeCall) bool { return strings.Contains(string(c.Params), id) }).Params)
	}
	assert.Contains(t, sent(own), "land it into feat: call the git_land tool")
	assert.Contains(t, sent(own), "squashes your branch into feat inside "+repo)
	assert.NotContains(t, sent(shared), "land it into")
	assert.Contains(t, sent(shared), "[Clubmate finish mode: child]")
	assert.NotContains(t, sent(own), "applies only to a task that changed files")
}

func TestChildOfDefaultBranchOnlyCommits(t *testing.T) {
	t.Parallel()
	f := start(t, nil, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)

	kid := f.newChild(t, workspace, parent, map[string]any{"branch": "c1", "prompt": "own"}).Session

	id := f.waitBranchChildDone(t, workspace, kid).AgentSessionID
	sent := string(f.waitCall(t, "session/prompt", func(c fakeCall) bool { return strings.Contains(string(c.Params), id) }).Params)
	assert.Contains(t, sent, "commit your work and stop")
	assert.NotContains(t, sent, "land it into")
}

func TestMergedChildCleanedUp(t *testing.T) {
	t.Parallel()
	f, repo, workspace, parent := startWithGit(t, testutil.EchoPluginDirAs(t, stopManifest))
	kid := f.newChild(t, workspace, parent, map[string]any{"branch": "c1", "prompt": "plan"})
	f.waitBranchChildDone(t, workspace, kid.Session)
	testutil.Never(t, func() bool { return f.session(t, workspace, kid.Session).Status == "closed" }, 500*time.Millisecond)

	write(t, filepath.Join(kid.Worktree, "b.go"), "two\n")
	git(t, kid.Worktree, "add", ".")
	git(t, kid.Worktree, "commit", "-qm", "work")
	git(t, repo, "merge", "--no-edit", "c1")
	require.NoError(t, f.runAs(t, workspace, parent, "agents.prompt", map[string]any{"session": kid.Session, "text": "finish"}, nil))

	f.waitStatus(t, workspace, kid.Session, "closed")
	testutil.Eventually(t, func() bool {
		_, err := os.Stat(kid.Worktree)
		return errors.Is(err, os.ErrNotExist) && git(t, repo, "branch", "--list", "c1") == ""
	}, wait)
}

func TestChildWithRemovedWorktreeClosedAfterParentTurn(t *testing.T) {
	t.Parallel()
	f, repo, workspace, parent := startWithGit(t)
	kid := f.newChild(t, workspace, parent, map[string]any{"branch": "c1", "prompt": "plan"})
	f.waitBranchChildDone(t, workspace, kid.Session)

	git(t, repo, "worktree", "remove", "--force", kid.Worktree)
	f.prompt(t, workspace, parent, "squashed")

	f.waitStatus(t, workspace, kid.Session, "closed")
}

func TestPromptToASessionWithRemovedWorktreeIsRefused(t *testing.T) {
	t.Parallel()
	f, repo, workspace, parent := startWithGit(t)
	kid := f.newChild(t, workspace, parent, map[string]any{"branch": "c1", "prompt": "plan"})
	f.waitBranchChildDone(t, workspace, kid.Session)
	git(t, repo, "worktree", "remove", "--force", kid.Worktree)

	err := f.runAs(t, workspace, parent, "agents.prompt", map[string]any{"session": kid.Session, "text": "again"}, nil)

	require.ErrorContains(t, err, "This session's worktree was removed (landed or deleted).")
	assert.NotEqual(t, "error", f.session(t, workspace, kid.Session).Status)
}

func TestReopeningASessionWithRemovedWorktreeNotesItOnce(t *testing.T) {
	t.Parallel()
	f, repo, workspace, parent := startWithGit(t)
	kid := f.newChild(t, workspace, parent, map[string]any{"branch": "c1", "prompt": "plan"})
	f.waitBranchChildDone(t, workspace, kid.Session)
	git(t, repo, "worktree", "remove", "--force", kid.Worktree)
	notices := func() int { return len(ofKind(f.transcript(t, workspace, kid.Session).Entries, "notice")) }

	require.NoError(t, f.run(t, workspace, "agents.resume", map[string]any{"session": kid.Session}, nil))
	testutil.Eventually(t, func() bool { return notices() == 1 }, wait)
	require.NoError(t, f.run(t, workspace, "agents.resume", map[string]any{"session": kid.Session}, nil))

	testutil.Never(t, func() bool { return notices() > 1 }, 500*time.Millisecond)
	assert.Equal(t, "done", f.session(t, workspace, kid.Session).Status)
}

func TestStopRootKeepsTheExceptedSession(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	f := start(t, map[string]any{})
	workspace := f.workspace(t, repo)
	lander := f.newSession(t, workspace)
	other := f.newSession(t, workspace)
	f.prompt(t, workspace, lander, "go")
	f.waitStatus(t, workspace, lander, "done")

	require.NoError(t, f.run(t, workspace, "agents.stop-root", map[string]any{"path": repo, "except": lander}, nil))

	assert.Equal(t, "closed", f.session(t, workspace, other).Status)
	assert.Equal(t, "done", f.session(t, workspace, lander).Status)
	starts := f.calls(t, "start")
	require.Len(t, starts, 1)
	require.NoError(t, syscall.Kill(starts[0].PID, 0))
	f.prompt(t, workspace, lander, "again")
	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return promptText(t, c) == "again" })
	f.waitStatus(t, workspace, lander, "done")
	assert.Len(t, f.calls(t, "start"), 1)
}

func TestQueuedPromptIsDroppedWhenTheWorktreeWasRemoved(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"sleep": 1500}}}, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
	repo := newRepo(t)
	git(t, repo, "checkout", "-qb", "feat")
	workspace := f.workspace(t, repo)
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{"branch": "c1", "prompt": "plan"})
	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return strings.Contains(promptText(t, c), "plan") })
	f.prompt(t, workspace, kid.Session, "queued")
	git(t, repo, "worktree", "remove", "--force", kid.Worktree)

	var waited struct {
		Sessions []struct {
			Error string `json:"error"`
			Asks  bool   `json:"asks"`
		} `json:"sessions"`
	}
	require.NoError(t, f.runAs(t, workspace, parent, "agents.wait", map[string]any{"sessions": []string{kid.Session}, "timeout": 30}, &waited))
	got := f.waitStatus(t, workspace, kid.Session, "done")

	require.Len(t, waited.Sessions, 1)
	assert.Empty(t, waited.Sessions[0].Error)
	assert.False(t, waited.Sessions[0].Asks)
	assert.Empty(t, got.Error)
	notices := ofKind(f.transcript(t, workspace, kid.Session).Entries, "notice")
	require.Len(t, notices, 1)
	assert.Contains(t, string(notices[0].Notice), "Not sent: the worktree was removed")
	assert.Len(t, f.calls(t, "session/prompt"), 1)
}

func mergeChild(t *testing.T, f *fixture, repo, workspace, parent string, kid child) {
	t.Helper()
	f.waitBranchChildDone(t, workspace, kid.Session)
	write(t, filepath.Join(kid.Worktree, "b.go"), "two\n")
	git(t, kid.Worktree, "add", ".")
	git(t, kid.Worktree, "commit", "-qm", "work")
	git(t, repo, "merge", "--no-edit", "c1")
	require.NoError(t, f.runAs(t, workspace, parent, "agents.prompt", map[string]any{"session": kid.Session, "text": "Merged, may I stop?"}, nil))
}

func TestMergedChildAskingStaysOpen(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"echo": true}}}, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"), testutil.EchoPluginDirAs(t, stopManifest))
	repo := newRepo(t)
	git(t, repo, "checkout", "-qb", "feat")
	workspace := f.workspace(t, repo)
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{"branch": "c1", "prompt": "plan"})

	mergeChild(t, f, repo, workspace, parent, kid)

	testutil.Eventually(t, func() bool { return f.session(t, workspace, kid.Session).Asks }, wait)
	testutil.Never(t, func() bool { return f.session(t, workspace, kid.Session).Status == "closed" }, 500*time.Millisecond)
	assert.DirExists(t, kid.Worktree)
}

func TestMergedChildCleanupFailureNotice(t *testing.T) {
	t.Parallel()
	failing := strings.Replace(stopManifest, `"echoResults"`, `"echoErrors":{"editor-nvim.stop-root":"unsaved buffers: b.go"},"echoResults"`, 1)
	f, repo, workspace, parent := startWithGit(t, testutil.EchoPluginDirAs(t, failing))
	kid := f.newChild(t, workspace, parent, map[string]any{"branch": "c1", "prompt": "plan"})

	mergeChild(t, f, repo, workspace, parent, kid)

	f.waitStatus(t, workspace, kid.Session, "closed")
	testutil.Eventually(t, func() bool { return len(ofKind(f.transcript(t, workspace, kid.Session).Entries, "notice")) == 1 }, wait)
	assert.Contains(t, f.logText(t, kid.Session), "unsaved buffers: b.go")
	assert.DirExists(t, kid.Worktree)
}

func TestMergedChildInAnUnseenFolderIsCleanedUpOnceSeen(t *testing.T) {
	t.Parallel()
	for _, closed := range []bool{false, true} {
		t.Run(strconv.FormatBool(closed), func(t *testing.T) {
			t.Parallel()
			mergedChildInAnUnseenFolder(t, closed)
		})
	}
}

func mergedChildInAnUnseenFolder(t *testing.T, closed bool) {
	f := start(t, nil, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"), testutil.EchoPluginDirAs(t, stopManifest))
	home := t.TempDir()
	repo := newRepo(t)
	git(t, repo, "checkout", "-qb", "feat")
	workspace := f.workspace(t, home)
	_, err := f.h.Svc.AddRepo(t.Context(), workspace, repo, contract.FolderMeta{AddedBy: "Fix login", AddedAfk: true})
	require.NoError(t, err)
	_, err = f.h.Svc.RemoveFolder(t.Context(), workspace, home)
	require.NoError(t, err)
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{"branch": "c1", "prompt": "plan"})

	mergeChild(t, f, repo, workspace, parent, kid)

	f.waitStatus(t, workspace, kid.Session, "done")
	testutil.Never(t, func() bool { return f.session(t, workspace, kid.Session).Status == "closed" }, time.Second)
	assert.True(t, f.sessionOf(t, kid.Session).CleanupOnSeen)
	assert.DirExists(t, kid.Worktree)
	if closed {
		f.close(t, workspace, kid.Session)
	}

	_, err = f.h.Svc.MarkFolderSeen(t.Context(), workspace, repo)
	require.NoError(t, err)

	f.waitStatus(t, workspace, kid.Session, "closed")
	testutil.Eventually(t, func() bool {
		_, err := os.Stat(kid.Worktree)
		return errors.Is(err, os.ErrNotExist) && git(t, repo, "branch", "--list", "c1") == ""
	}, wait)
}

func TestOrchestratorPolicyAfterFirstChild(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	parent, alone := f.newSession(t, workspace), f.newSession(t, workspace)
	f.newChild(t, workspace, parent, map[string]any{})

	f.prompt(t, workspace, parent, "orchestrate")
	f.prompt(t, workspace, alone, "solo")

	sent := func(text string) string {
		return string(f.waitCall(t, "session/prompt", func(c fakeCall) bool { return promptText(t, c) == text }).Params)
	}
	assert.Contains(t, sent("orchestrate"), "[Clubmate orchestrator]")
	assert.NotContains(t, sent("solo"), "[Clubmate orchestrator]")
}

type waited struct {
	Session    string `json:"session"`
	Status     string `json:"status"`
	Turn       int    `json:"turn"`
	StopReason string `json:"stopReason"`
	Error      string `json:"error"`
	Asks       bool   `json:"asks"`
	Permission *struct {
		Request string              `json:"request"`
		Title   string              `json:"title"`
		Kind    string              `json:"kind"`
		Options []map[string]string `json:"options"`
	} `json:"permission"`
}

type waitedAll struct {
	Sessions []waited `json:"sessions"`
	Message  *struct {
		Text string `json:"text"`
	} `json:"message"`
}

func (f *fixture) waitAll(t *testing.T, workspace, caller string, sessions ...string) waitedAll {
	t.Helper()
	var out waitedAll
	require.NoError(t, f.runAs(t, workspace, caller, "agents.wait", map[string]any{"sessions": sessions}, &out))
	require.Len(t, out.Sessions, len(sessions))
	return out
}

func (f *fixture) wait(t *testing.T, workspace, caller string, sessions ...string) []waited {
	t.Helper()
	return f.waitAll(t, workspace, caller, sessions...).Sessions
}

func TestWaitReturnsOnFirstDone(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"sleep": 500}, {"match": "slow", "sleep": 3000}}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	quick := f.newChild(t, workspace, parent, map[string]any{"prompt": "quick"}).Session
	slow := f.newChild(t, workspace, parent, map[string]any{"prompt": "slow"}).Session

	got := f.wait(t, workspace, parent, quick, slow)

	assert.Equal(t, waited{Session: quick, Status: "done", Turn: 1, StopReason: "end_turn"}, got[0])
	assert.Equal(t, slow, got[1].Session)
	assert.Equal(t, "running", got[1].Status)
}

func TestWaitReturnsOnNextTurn(t *testing.T) {
	t.Parallel()
	f, workspace, session := startQueued(t, "two")

	got := f.wait(t, workspace, "", session)[0]

	assert.Equal(t, "running", got.Status)
	assert.Equal(t, 2, got.Turn)
}

func TestWaitReturnsQueuedUserMessage(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"match": "slow", "sleep": 4000}}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "slow")
	f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })
	kid := f.newChild(t, workspace, parent, map[string]any{"prompt": "slow"}).Session
	go func() {
		time.Sleep(300 * time.Millisecond)
		assert.NoError(t, f.run(t, workspace, "agents.prompt", map[string]any{"session": parent, "text": "stop"}, nil))
	}()

	got := f.waitAll(t, workspace, parent, kid)

	assert.Equal(t, "running", got.Sessions[0].Status)
	require.NotNil(t, got.Message)
	assert.Equal(t, "stop", got.Message.Text)
	f.waitStatus(t, workspace, parent, "done")
	assert.Contains(t, entryTexts(ofKind(f.transcript(t, workspace, parent).Entries, "user")), "stop")
	assert.False(t, slices.ContainsFunc(f.calls(t, "session/prompt"), func(c fakeCall) bool { return promptText(t, c) == "stop" }))
}

func TestWaitEndsWhenAMessageIsSteeredIntoTheWaiter(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"steering": true, "prompt": []map[string]any{{"match": "slow", "sleep": 4000}}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "slow")
	f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })
	kid := f.newChild(t, workspace, parent, map[string]any{"prompt": "slow"}).Session
	go func() {
		time.Sleep(300 * time.Millisecond)
		assert.NoError(t, f.run(t, workspace, "agents.prompt", map[string]any{"session": parent, "text": "stop"}, nil))
	}()

	got := f.waitAll(t, workspace, parent, kid)

	assert.Equal(t, "running", got.Sessions[0].Status)
	assert.Nil(t, got.Message)
	f.waitCall(t, "_session/steering", func(c fakeCall) bool { return promptText(t, c) == "stop" })
	news := f.calls(t, "session/new")
	require.Len(t, news, 2)
	assert.NotContains(t, string(news[0].Params), "askWhenAutoModeCannotCheck")
	assert.Contains(t, string(news[1].Params), `"askWhenAutoModeCannotCheck":false`)
}

func TestWaitImmediateWhenIdle(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "hi")
	f.waitStatus(t, workspace, session, "done")

	began := time.Now()
	got := f.wait(t, workspace, "", session)

	assert.Less(t, time.Since(began), testutil.Timeout(time.Second))
	assert.Equal(t, "done", got[0].Status)
}

func TestWaitReportsPermission(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"permission": permissionScript()}}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{"prompt": "go"}).Session

	got := f.wait(t, workspace, parent, kid)[0]

	assert.Equal(t, "waiting", got.Status)
	require.NotNil(t, got.Permission)
	request := ofKind(f.transcript(t, workspace, kid).Entries, "permission")[0].ID
	assert.Equal(t, request, got.Permission.Request)
	assert.Equal(t, "Run tests", got.Permission.Title)
	assert.Equal(t, "execute", got.Permission.Kind)
	summary := f.session(t, workspace, kid).PendingSummary
	require.NotNil(t, summary)
	assert.Equal(t, "permission", summary.Kind)
	assert.Equal(t, "Run tests", summary.Text)
	assert.Equal(t, []map[string]string{{"optionId": "allow", "name": "Allow", "kind": "allow_once"}, {"optionId": "deny", "name": "Deny", "kind": "reject_once"}}, got.Permission.Options)
}

func TestAsksUser(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"echo": true}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)

	f.prompt(t, workspace, session, "Ship it? ")
	got := f.wait(t, workspace, "", session)[0]

	assert.Equal(t, "done", got.Status)
	assert.True(t, got.Asks)
	listed := f.session(t, workspace, session)
	assert.True(t, listed.Asks)
	require.NotNil(t, listed.PendingSummary)
	assert.Equal(t, "question", listed.PendingSummary.Kind)
	assert.Equal(t, "Ship it?", listed.PendingSummary.Text)
	type turnEvent struct {
		Workspace string `json:"workspace"`
		Session   string `json:"session"`
		Status    string `json:"status"`
		Asks      bool   `json:"asks"`
		Reply     string `json:"reply"`
	}
	var last turnEvent
	testutil.WaitEvents(t, f.h.Bus, "agents.turn", func(events []bus.Event) bool {
		if len(events) == 0 {
			return false
		}
		require.NoError(t, json.Unmarshal(events[len(events)-1].Payload, &last))
		return true
	})
	assert.Equal(t, turnEvent{Workspace: workspace, Session: session, Status: "done", Asks: true, Reply: "Ship it?"}, last)

	testutil.Eventually(t, func() bool {
		raw, _, err := f.h.KV.Get(t.Context(), "agents", "session/"+workspace+"/"+session)
		require.NoError(t, err)
		return strings.Contains(string(raw), `"asks":true`)
	}, wait)
	require.NoError(t, os.Remove(filepath.Join(f.h.Dirs.PluginState("agents"), "sessions", session+".jsonl")))
	f.restartPlugin(t, workspace)
	restarted := f.session(t, workspace, session)
	assert.True(t, restarted.Asks)
	require.NotNil(t, restarted.PendingSummary)
	assert.Equal(t, "Ship it?", restarted.PendingSummary.Text)
}

func TestRunningSessionCarriesTurnsButNoToolActivity(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{
		{"update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "e1", "title": "Editing reserve.go", "kind": "edit", "status": "in_progress"}},
		{"sleep": 1500},
	}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)

	f.prompt(t, workspace, session, "go")
	testutil.Eventually(t, func() bool { return len(ofKind(f.transcript(t, workspace, session).Entries, "tool")) == 1 }, wait)

	type info struct {
		ID       string          `json:"id"`
		Status   string          `json:"status"`
		Activity json.RawMessage `json:"activity"`
		Turns    int             `json:"turns"`
	}
	var got info
	testutil.Eventually(t, func() bool {
		var list []info
		require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &list))
		i := slices.IndexFunc(list, func(s info) bool { return s.ID == session })
		if i < 0 {
			return false
		}
		got = list[i]
		return got.Status == "running" && got.Turns == 1
	}, wait)
	assert.Empty(t, got.Activity)
}

func (f *fixture) turns(t *testing.T, session string) []agentsapi.Turn {
	t.Helper()
	return f.waitTurns(t, session, func([]agentsapi.Turn) bool { return true })
}

func (f *fixture) waitTurns(t *testing.T, session string, cond func([]agentsapi.Turn) bool) []agentsapi.Turn {
	t.Helper()
	var out []agentsapi.Turn
	testutil.WaitEvents(t, f.h.Bus, agentsapi.TopicTurn, func(events []bus.Event) bool {
		out = out[:0]
		for _, e := range events {
			var turn agentsapi.Turn
			require.NoError(t, json.Unmarshal(e.Payload, &turn))
			if turn.Session == session {
				out = append(out, turn)
			}
		}
		return cond(out)
	})
	return out
}

func TestTurnEventCarriesTurnNumber(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)

	for i, text := range []string{"one", "two"} {
		f.prompt(t, workspace, session, text)
		f.waitTurns(t, session, func(turns []agentsapi.Turn) bool { return len(turns) == i+1 })
	}

	var got []int
	for _, turn := range f.turns(t, session) {
		got = append(got, turn.Turn)
	}
	assert.Equal(t, []int{1, 2}, got)
}

func TestCronStartedSessionCarriesFlagsAndOrigin(t *testing.T) {
	t.Parallel()
	f := start(t, nil, testutil.BuildPluginDir(t, "clubmate/plugins/cron", "plugins/cron/plugin.json"))
	workspace := f.workspace(t, newRepo(t))
	assert.ErrorContains(t, f.runAs(t, workspace, "", "agents.new", map[string]any{"cronJob": "cj_1"}, nil), "only the cron plugin may set cronJob")
	assert.ErrorContains(t, f.runAs(t, workspace, "", "agents.new", map[string]any{"finish": "merge"}, nil), "only the user may set finish")
	var merging child
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"finish": "merge"}, &merging))
	assert.Equal(t, "merge", f.session(t, workspace, merging.Session).Finish)
	plainCm := map[string]any{"id": "agents.new", "workspaceId": workspace, "args": map[string]any{"finish": "merge"}, "caller": merging.Session}
	assert.ErrorContains(t, f.h.Client(t).Call(t.Context(), "command.run", plainCm, nil), "only the user may set finish")
	assert.ErrorContains(t, f.h.PluginCall(t, "graphs", "command.run", map[string]any{"id": "agents.new", "workspaceId": workspace, "args": map[string]any{"finish": "merge"}}), "only the user may set finish")

	var job struct {
		ID string `json:"id"`
	}
	require.NoError(t, f.run(t, workspace, "cron.add", map[string]any{"name": "Tidy", "command": "agents.new", "args": `{"prompt":"tidy","afk":true}`, "every": "1h"}, &job))
	require.NoError(t, f.run(t, workspace, "cron.run", map[string]any{"id": job.ID}, nil))
	var started record
	testutil.Eventually(t, func() bool {
		var list []record
		require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &list))
		i := slices.IndexFunc(list, func(r record) bool { return r.CronJob == job.ID })
		if i >= 0 {
			started = list[i]
		}
		return i >= 0
	}, wait)
	f.waitStatus(t, workspace, started.ID, "done")

	assert.True(t, started.AFK)
	assert.Contains(t, string(f.calls(t, "session/prompt")[0].Params), "[Clubmate AFK mode]")
	turns := f.waitTurns(t, started.ID, func(turns []agentsapi.Turn) bool { return len(turns) > 0 })
	assert.Equal(t, agentsapi.Turn{Workspace: workspace, Session: started.ID, Turn: 1, Status: "done", Finished: true, CronJob: job.ID}, turns[0])
}

func TestTurnFinishedOnlyWithoutActiveChildren(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"match": "slow", "sleep": 3000}}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{"prompt": "slow"}).Session
	f.prompt(t, workspace, parent, "quick")
	f.waitStatus(t, workspace, kid, "done")

	finished := []bool{}
	for _, turn := range f.waitTurns(t, parent, func(turns []agentsapi.Turn) bool { return len(turns) >= 2 }) {
		finished = append(finished, turn.Finished)
	}
	assert.Equal(t, []bool{false, true}, finished[:2])
}

func serviceDocked(t *testing.T, tree sdui.Node) bool {
	t.Helper()
	raw, err := json.Marshal(tree.Props["dock"])
	require.NoError(t, err)
	var dock []sdui.TreeDock
	require.NoError(t, json.Unmarshal(raw, &dock))
	return len(dock) > 0 && dock[0].ID == "service" && len(dock[0].Rows) == 1
}

func TestStartedByCronOrGraphNotSelected(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		plugin string
		args   map[string]any
	}{
		{"cron", map[string]any{"cronJob": "cj_1"}},
		{"agents", map[string]any{"title": "Loop · Coder", "run": "gr_1", "runTitle": "Loop"}},
	} {
		t.Run(tc.plugin, func(t *testing.T) {
			t.Parallel()
			f := start(t, nil)
			workspace := f.workspace(t, newRepo(t))
			first := f.newSession(t, workspace)

			params := map[string]any{"id": "agents.new", "workspaceId": workspace, "args": tc.args}
			require.NoError(t, f.h.PluginCall(t, tc.plugin, "command.run", params))

			ids := listedIDs(t, f, workspace)
			require.Len(t, ids, 2)
			started := ids[slices.IndexFunc(ids, func(id string) bool { return id != first })]
			f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool {
				trees := cardsOf(n, "tree")
				if len(trees) == 0 {
					return false
				}
				raw, err := json.Marshal(trees[0].Props["items"])
				require.NoError(t, err)
				return strings.Contains(string(raw), started) && trees[0].Props["selected"] == first
			})
		})
	}
}
