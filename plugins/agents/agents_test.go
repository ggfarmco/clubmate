package main_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/plugin"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	wait             = 10 * time.Second
	restartWait      = 15 * time.Second
	diffviewManifest = `{"id":"editors","name":"Code","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"editors.diffview","title":"Diffview","hidden":true}]},"echoResults":{"editors.diffview":{}}}`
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
	Handing        string        `json:"handing"`
	Chain          string        `json:"chainId"`
	ImportedFrom   string        `json:"importedFrom"`
	Notify         string        `json:"notify"`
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
	NoReply         string           `json:"noReply"`
	RowLine         string           `json:"rowLine"`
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
		Mode        string `json:"mode"`
		NeedsAnswer bool   `json:"needsAnswer"`
	} `json:"elicitation"`
	Turn      int                        `json:"turn"`
	Text      string                     `json:"text"`
	Tool      map[string]json.RawMessage `json:"tool"`
	Outcome   json.RawMessage            `json:"outcome"`
	Notice    json.RawMessage            `json:"notice"`
	Subagent  string                     `json:"subagent"`
	Stoppable bool                       `json:"stoppable"`
	Voice     json.RawMessage            `json:"voice"`
	Spoken    bool                       `json:"spoken"`
	Review    json.RawMessage            `json:"review"`
	DocCards  []sdui.DocCard             `json:"docCards"`
	AskDocs   []sdui.DocCard             `json:"questionDocs"`
	Items     []openItem                 `json:"items"`
	Line      string                     `json:"line"`
	Overflow  []int                      `json:"overflow"`
	Later     bool                       `json:"later"`
	Gate      json.RawMessage            `json:"gateMessage"`
	Rewind    bool                       `json:"rewind"`
}

type transcript struct {
	Session record `json:"session"`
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

var harnesses = make(chan struct{}, min(12, max(6, runtime.GOMAXPROCS(0)*2/3)))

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
	out, err := testutil.Spawn("git", append([]string{"-C", repo}, args...)...)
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
	if slices.Contains(env, fakeCodex(t)) {
		// The fake speaks ACP.
		require.NoError(t, f.h.KV.Set(t.Context(), "agents", "codexRoute", json.RawMessage(`"acp"`)))
	}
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
	_, err := f.h.ScreenClient(t).Open(t.Context(), workspace, "agents.list", nil)
	require.NoError(t, err)
	f.subs[workspace] = workspace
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
	f.pickPermission(t, workspace, session, request, "allow")
}
func (f *fixture) pickPermission(t *testing.T, workspace, session, request, option string) {
	t.Helper()
	chat := f.openChat(t, workspace, session)
	node := session + "/permission/" + request
	chat.Wait(t, showsID(node))
	got := act(t, chat, node, "permission", map[string]string{"session": session, "request": request, "option": option})
	require.True(t, got.OK, got.Message)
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

type storedState struct {
	AgentSessionID string          `json:"agentSessionId"`
	Status         string          `json:"status"`
	Turns          int             `json:"turns"`
	Held           json.RawMessage `json:"held"`
	Exp            *expView        `json:"exp"`
}

func (s storedState) String() string {
	exp := "nil"
	if s.Exp != nil {
		exp = s.Exp.Kind + "/" + s.Exp.KindBy
	}
	return fmt.Sprintf("agent session %q, status %q, turns %d, held %t, exp %s", s.AgentSessionID, s.Status, s.Turns, len(s.Held) > 0 && string(s.Held) != "null", exp)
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

func holdFile(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "hold")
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
