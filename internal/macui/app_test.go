package macui_test

import (
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

type instance struct {
	t         *testing.T
	name      string
	dir       string
	cli       string
	repo      string
	workspace string
}

type element struct {
	ID      string     `json:"id"`
	Role    string     `json:"role"`
	Label   string     `json:"label"`
	Parent  string     `json:"parent"`
	Frame   rect       `json:"frame"`
	Visible *rect      `json:"visible"`
	Menu    []menuItem `json:"menu"`
	Flags   []string   `json:"flags"`
}

type rect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type menuItem struct {
	Title    string     `json:"title"`
	Enabled  bool       `json:"enabled"`
	Checked  bool       `json:"checked"`
	Children []menuItem `json:"children"`
	Key      string     `json:"key"`
}

type window struct {
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Layout    string `json:"layout"`
	Key       bool   `json:"key"`
	Focus     string `json:"focus"`
	Responder string `json:"responder"`
	elements  []element
}

type snapshot struct {
	Windows []window `json:"windows"`
}

var root = func() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}()

func appPath(t *testing.T) string {
	t.Helper()
	app := os.Getenv("CLUBMATE_TEST_APP")
	if app == "" {
		t.Skip("CLUBMATE_TEST_APP is not set; make mac-ui-test runs these against the built app")
	}
	return app
}

func start(t *testing.T, name, script string, args ...string) *instance {
	t.Helper()
	return startWith(t, name, script, nil, args...)
}

func startWith(t *testing.T, name, script string, extra []string, args ...string) *instance {
	t.Helper()
	app := appPath(t)
	work := filepath.Join(root, "build", "mac-ui", name)
	require.NoError(t, os.RemoveAll(work))
	repo := filepath.Join(work, "repo")
	require.NoError(t, os.MkdirAll(repo, 0o755))
	for _, cmd := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init"}} {
		require.NoError(t, exec.Command("git", append([]string{"-C", repo}, cmd...)...).Run())
	}
	env := append([]string{"CLUBMATE_AGENTS_COMMAND=" + filepath.Join(root, "build", "mac-ui", "fakeagent")}, extra...)
	if script != "" {
		path := filepath.Join(work, "script.json")
		require.NoError(t, os.WriteFile(path, []byte(script), 0o600))
		env = append(env, "FAKEAGENT_SCRIPT="+path)
	}
	in := &instance{t: t, name: name, dir: "/tmp/clubmate-test-" + name, cli: filepath.Join(app, "Contents", "Resources", "bin", "clubmate"), repo: repo}
	in.script(env, append([]string{"stop", name}, nil...)...)
	if os.Getenv("MACUI_DARK") != "" {
		args = append(args, "-AppleInterfaceStyle", "Dark")
	}
	t.Cleanup(func() {
		if t.Failed() {
			in.keepLogs()
		}
		if out, err := in.script(nil, "stop", name); err != nil {
			t.Logf("stop %s: %v %s", name, err, out)
		}
	})
	out, err := in.script(env, append([]string{"start", name, app, "--"}, args...)...)
	require.NoError(t, err, string(out))
	var opened struct {
		ID string `json:"id"`
	}
	in.json(&opened, "workspace", "open", repo)
	in.workspace = opened.ID
	require.NoError(t, os.WriteFile(filepath.Join(in.dir, "workspace"), []byte(opened.ID+"\n"), 0o600))
	in.eventually("the scratch workspace is shown", func() bool {
		w := in.snapshot().main()
		return w != nil && strings.HasPrefix(w.Title, "repo ")
	})
	return in
}

func (in *instance) keepLogs() {
	kept := filepath.Join(root, "build", "mac-ui", "failed", strings.ReplaceAll(in.t.Name(), "/", "_"), in.name)
	if err := os.RemoveAll(kept); err != nil {
		in.t.Logf("keep logs: %v", err)
		return
	}
	for _, pattern := range []string{"app.log", "state/core.log*", "state/plugins/*.log*", "state/sessions/*.log*"} {
		logs, _ := filepath.Glob(filepath.Join(in.dir, pattern))
		for _, log := range logs {
			rel, err := filepath.Rel(in.dir, log)
			if err != nil {
				continue
			}
			data, err := os.ReadFile(log)
			if err == nil {
				err = os.MkdirAll(filepath.Join(kept, filepath.Dir(rel)), 0o700)
			}
			if err == nil {
				err = os.WriteFile(filepath.Join(kept, rel), data, 0o600)
			}
			if err != nil {
				in.t.Logf("keep logs: %v", err)
			}
		}
	}
	if out, err := in.run("ui", "snapshot", "--out", kept); err != nil {
		in.t.Logf("keep a snapshot: %v %s", err, out)
	}
	in.t.Logf("instance logs kept in %s", kept)
}

func (in *instance) at(t *testing.T) *instance {
	c := *in
	c.t = t
	return &c
}

func (in *instance) terminals() int {
	in.t.Helper()
	var list []struct {
		Owner       string `json:"owner"`
		WorkspaceID string `json:"workspaceId"`
	}
	in.json(&list, "session", "list")
	n := 0
	for _, s := range list {
		if s.Owner == "terminals" && s.WorkspaceID == in.workspace {
			n++
		}
	}
	return n
}

func (in *instance) script(env []string, args ...string) ([]byte, error) {
	cmd := exec.Command(filepath.Join(root, "scripts", "test-app.sh"), args...)
	cmd.Env = append(cleanEnv(), env...)
	return cmd.CombinedOutput()
}

func cleanEnv() []string {
	return slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "CLUBMATE_") || strings.HasPrefix(kv, "FAKEAGENT_")
	})
}

func (in *instance) command(args ...string) *exec.Cmd {
	cmd := exec.Command(in.cli, args...)
	cmd.Env = append(cleanEnv(), "CLUBMATE_STATE_DIR="+in.dir+"/state", "CLUBMATE_RUNTIME_DIR="+in.dir+"/run", "CLUBMATE_WORKSPACE_ID="+in.workspace, "CLUBMATE_TEST_MODE=1")
	return cmd
}

func (in *instance) run(args ...string) ([]byte, error) {
	return in.command(args...).CombinedOutput()
}

func (in *instance) cm(args ...string) string {
	in.t.Helper()
	out, err := in.run(args...)
	require.NoError(in.t, err, "cm %s: %s", strings.Join(args, " "), out)
	return string(out)
}

func (in *instance) json(v any, args ...string) {
	in.t.Helper()
	require.NoError(in.t, json.Unmarshal([]byte(in.cm(append([]string{"--json"}, args...)...)), v))
}

func (in *instance) key(keys ...string) []string {
	in.t.Helper()
	var res struct {
		Routes []string `json:"routes"`
	}
	in.json(&res, append([]string{"ui", "key"}, keys...)...)
	return res.Routes
}

func (in *instance) pointer(args ...string) pointerResult {
	in.t.Helper()
	var res pointerResult
	in.json(&res, append([]string{"ui"}, args...)...)
	return res
}

type pointerResult struct {
	View string     `json:"view"`
	Menu []menuItem `json:"menu"`
}

func (in *instance) focusPlugin(plugin, slot string) {
	in.t.Helper()
	in.cm("command", "run", "ui.focus", "section="+plugin, "slot="+slot)
	in.eventually("plugin "+plugin+" is shown", func() bool { return in.snapshot().main().has(slot) || in.snapshot().main().hasPrefix(plugin) })
}

func (in *instance) snapshot() snapshot {
	in.t.Helper()
	return in.snapshotAt("")
}

func (in *instance) snapshotAt(size string) snapshot {
	in.t.Helper()
	args := []string{"ui", "snapshot", "--no-png", "--out", filepath.Join(in.dir, "snapshots")}
	if size != "" {
		args = append(args, "--size", size)
	}
	var snap snapshot
	in.json(&snap, args...)
	for i := range snap.Windows {
		data, err := os.ReadFile(snap.Windows[i].Layout)
		require.NoError(in.t, err)
		require.NoError(in.t, json.Unmarshal(data, &snap.Windows[i].elements))
	}
	return snap
}

func (s snapshot) main() *window {
	for i := range s.Windows {
		if s.Windows[i].Kind == "window" {
			return &s.Windows[i]
		}
	}
	return nil
}

func (s snapshot) key() *window {
	for i := range s.Windows {
		if s.Windows[i].Key {
			return &s.Windows[i]
		}
	}
	return nil
}

func (s snapshot) kind(kind string) *window {
	for i := range s.Windows {
		if s.Windows[i].Kind == kind {
			return &s.Windows[i]
		}
	}
	return nil
}

func (w *window) find(match func(element) bool) *element {
	if w == nil {
		return nil
	}
	for i := range w.elements {
		if match(w.elements[i]) {
			return &w.elements[i]
		}
	}
	return nil
}

func (w *window) node(id string) *element {
	return w.find(func(e element) bool { return e.ID == id })
}

func (w *window) has(id string) bool { return w.node(id) != nil }

func (w *window) hasPrefix(prefix string) bool {
	return w.find(func(e element) bool { return strings.HasPrefix(e.ID, prefix) }) != nil
}

func (w *window) label(role, label string) *element {
	return w.find(func(e element) bool { return e.Role == role && e.Label == label })
}

type sduiNode struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Props    map[string]any `json:"props"`
	Children []sduiNode     `json:"children"`
}

func (in *instance) sdui(id string) *sduiNode {
	in.t.Helper()
	var slots []struct {
		Tree sduiNode `json:"tree"`
	}
	in.json(&slots, "ui", "dump", "--workspace", in.workspace)
	for _, s := range slots {
		if n := s.Tree.find(id); n != nil {
			return n
		}
	}
	return nil
}

func (n *sduiNode) find(id string) *sduiNode {
	if n.ID == id {
		return n
	}
	for i := range n.Children {
		if f := n.Children[i].find(id); f != nil {
			return f
		}
	}
	return nil
}

func (in *instance) settled(id string) {
	in.t.Helper()
	var last *rect
	in.eventually(id+" stops moving", func() bool {
		e := in.snapshot().main().node(id)
		if e == nil {
			last = nil
			return false
		}
		still := last != nil && *last == e.Frame
		last = &e.Frame
		return still
	})
}

func (in *instance) selected(id string) bool {
	in.t.Helper()
	e := in.snapshot().main().node(id)
	return e != nil && slices.Contains(strings.Fields(e.Role), "selected")
}

func (in *instance) reveal(kind, id string) {
	in.t.Helper()
	var scrolled *element
	in.eventually(id+" scrolls into its window", func() bool {
		w := in.snapshot().kind(kind)
		e := w.node(id)
		require.NotNil(in.t, e, "no node %s in the %s window", id, kind)
		if e.Visible == nil {
			return true
		}
		if scrolled != nil && e.Frame.Y == scrolled.Frame.Y {
			in.t.Fatalf("%s did not move after a wheel over %s; that node is outside %s's scroll view", id, scrolled.ID, id)
		}
		var over *element
		for i, o := range w.elements {
			if o.Visible == nil && o.Frame.Height > 0 && (over == nil || math.Abs(o.Frame.Y-e.Frame.Y) < math.Abs(over.Frame.Y-e.Frame.Y)) {
				over = &w.elements[i]
			}
		}
		require.NotNil(in.t, over, "nothing in the %s window is in view to scroll over", kind)
		dy := "--dy=5"
		if e.Frame.Y < over.Frame.Y {
			dy = "--dy=-5"
		}
		in.pointer("scroll", over.ID, dy)
		scrolled = &element{ID: over.ID, Frame: e.Frame}
		return false
	})
}

func (in *instance) eventually(what string, ok func() bool) {
	in.t.Helper()
	deadline := time.Now().Add(testutil.Timeout(15 * time.Second))
	for !ok() {
		if time.Now().After(deadline) {
			in.t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

type session struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Worktree string `json:"worktree"`
	Status   string `json:"status"`
	Finish   string `json:"finish"`
	ListKey  string `json:"listKey"`
	Numbered bool   `json:"numbered"`
}

func (in *instance) sessions() []session {
	in.t.Helper()
	var list []session
	in.json(&list, "command", "run", "agents.sessions")
	return list
}

func (in *instance) added(before []session) session {
	in.t.Helper()
	var added session
	in.eventually("a new session appears", func() bool {
		for _, s := range in.sessions() {
			if !slices.ContainsFunc(before, func(b session) bool { return b.ID == s.ID }) {
				added = s
				return true
			}
		}
		return false
	})
	return added
}

func (in *instance) show(id string) bool {
	in.t.Helper()
	shown := func() bool {
		w := in.snapshot().main()
		return w.screen() == "agents:session/"+id || w.has(id+"/composer/0")
	}
	in.eventually("the session has a row", func() bool { return shown() || in.snapshot().main().has("sessions#"+id) })
	if shown() {
		return false
	}
	in.pointer("click", "sessions#"+id)
	in.eventually("the session shows", shown)
	return true
}

func (in *instance) focusIn(id string) {
	in.t.Helper()
	if in.show(id) {
		in.eventually("the prompt is drawn", func() bool { return in.snapshot().main().has(id + "/composer/0") })
		in.pointer("click", id+"/composer/0")
	}
	var last *window
	in.eventually("the caret is in "+id+"'s prompt", func() bool {
		last = in.snapshot().key()
		return focusedSession(last) == id
	})
}

var composerID = regexp.MustCompile(`^(agt_[0-9a-f]+)/composer/\d+$`)

func focusedSession(w *window) string {
	if w == nil {
		return ""
	}
	if m := composerID.FindStringSubmatch(w.Focus); m != nil {
		return m[1]
	}
	return ""
}
