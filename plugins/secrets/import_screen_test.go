package main

import (
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

type rig struct {
	t   *testing.T
	h   *testutil.PluginHarness
	ws  string
	dir string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	top, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	t.Setenv(testModeEnv, "1")
	r := &rig{t: t, dir: filepath.Join(top, "app")}
	require.NoError(t, os.MkdirAll(r.dir, 0o700))
	r.h = testutil.NewHarness(t)
	r.h.Start(t, testutil.BuildPluginDir(t, "clubmate/plugins/secrets", "plugins/secrets/plugin.json"))
	ws, err := r.h.Svc.CreateWorkspace(t.Context(), "demo", []string{r.dir})
	require.NoError(t, err)
	r.ws = ws.ID
	return r
}

func (r *rig) open(c *testutil.ScreenClient, route string, params sdui.Params) *testutil.OpenScreen {
	r.t.Helper()
	s, err := c.Open(r.t.Context(), "", route, params)
	require.NoError(r.t, err)
	return s
}

func node(t *testing.T, s *testutil.OpenScreen, id string) sdui.Node {
	t.Helper()
	type wire struct {
		ID       string                 `json:"id"`
		Props    map[string]any         `json:"props"`
		On       map[string]sdui.Action `json:"on"`
		Children []wire                 `json:"children"`
	}
	var found sdui.Node
	var walk func(n wire)
	walk = func(n wire) {
		if n.ID == id {
			found = sdui.Node{ID: n.ID, Props: n.Props, On: n.On}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	var root wire
	require.NoError(t, json.Unmarshal(s.Tree(), &root))
	walk(root)
	require.Equal(t, id, found.ID, string(s.Tree()))
	return found
}

func tap(t *testing.T, s *testutil.OpenScreen, id, on string, more map[string]any) contract.ScreenActed {
	t.Helper()
	a := node(t, s, id).On[on]
	value, _ := a.Value.(map[string]any)
	sent := map[string]any{}
	for k, v := range value {
		if m, ok := v.(map[string]any); !ok || m["$x"] == nil {
			sent[k] = v
		}
	}
	for k, v := range more {
		sent[k] = v
	}
	got, err := s.Act(t.Context(), id, a.Action, sent)
	require.NoError(t, err)
	return got
}

func ids(t *testing.T, s *testutil.OpenScreen, list string) []string {
	raw, _ := json.Marshal(node(t, s, list).Props["items"])
	var items []sdui.Item
	require.NoError(t, json.Unmarshal(raw, &items))
	var out []string
	for _, i := range items {
		if !i.Section {
			out = append(out, i.ID)
		}
	}
	return out
}

func (r *rig) leaks(values ...string) {
	r.t.Helper()
	var marks []string
	for _, v := range values {
		s256, s1, m5 := sha256.Sum256([]byte(v)), sha1.Sum([]byte(v)), md5.Sum([]byte(v))
		for _, sum := range [][]byte{s256[:], s1[:], m5[:]} {
			marks = append(marks, hex.EncodeToString(sum)[:16], base64.StdEncoding.EncodeToString(sum)[:12], string(sum))
		}
		marks = append(marks, v, base64.StdEncoding.EncodeToString([]byte(v)))
	}
	seen := 0
	for _, root := range []string{r.h.Dirs.State, filepath.Dir(r.h.KVPath)} {
		require.NoError(r.t, filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() || strings.Contains(path, "/values/") {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			seen++
			for _, m := range marks {
				assert.NotContains(r.t, string(raw), m, path)
			}
			return nil
		}))
	}
	assert.Greater(r.t, seen, 1)
}

// Two windows import the same file: each keeps its own choices, the late one is refused, and no value is in a tree or in a file of Clubmate.
func TestImportOfTwoWindows(t *testing.T) {
	r := newRig(t)
	file := filepath.Join(r.dir, ".env")
	const one, two, three = "zq9-first-line-value", "zq9-second-line-value", "zq9-third-line"
	require.NoError(t, os.WriteFile(file, []byte("ONE_KEY="+one+"\nTWO_KEY="+two+"\nPORT=8080\nV=$X\n"), 0o600))
	a, b := r.h.ScreenClient(t), r.h.ScreenClient(t)
	pick := r.open(a, routeImport, nil)
	pick.Wait(t, func(w *testutil.ScreenWindow) bool { return strings.Contains(string(w.Tree()), "app/.env") })
	got := tap(t, pick, "import/file", sdui.OnSubmit, map[string]any{"envFile": file})
	require.True(t, got.OK, got.Message)
	pa := got.Nav.Replace.Params
	formA, formB := r.open(a, routeImport, pa), r.open(b, routeImport, pa)
	assert.NotContains(t, string(formA.Tree()), "zq9-")
	assert.Contains(t, string(formA.Tree()), "plain setting")
	assert.Contains(t, string(formA.Tree()), "has a variable")
	oldB := node(t, formB, "import/lines").On[sdui.OnSubmit].Value.(map[string]any)
	got = tap(t, formA, "import/lines", sdui.OnSubmit, map[string]any{"line/ONE_KEY": true, "mask/ONE_KEY": true, "line/TWO_KEY": false, "mask/TWO_KEY": true, "line/PORT": false, "profile": "a", "served": ".env", "policy": "each", "takeOut": true, "ignore": false})
	require.True(t, got.OK, got.Message)
	done := r.open(a, routeImport, got.Nav.Replace.Params)
	assert.Contains(t, string(done.Tree()), "is ready with 1 value")
	left, _ := os.ReadFile(file)
	assert.NotContains(t, string(left), one)
	assert.Contains(t, string(left), two)
	oldB["line/ONE_KEY"], oldB["line/TWO_KEY"], oldB["profile"], oldB["served"], oldB["policy"], oldB["takeOut"] = true, true, "b", ".env", "session", true
	acted, err := formB.Act(t.Context(), "import/lines", actSaveEnv, oldB)
	require.NoError(t, err)
	assert.Equal(t, contract.ReasonStale, acted.Code, acted.Message)
	require.NoError(t, os.WriteFile(file, []byte("THREE_KEY="+three+"\nTWO_KEY="+two+"\n"), 0o600))
	again := tap(t, pick, "import/file", sdui.OnSubmit, map[string]any{"envFile": "other", "envPath": file})
	require.True(t, again.OK, again.Message)
	formB2 := r.open(b, routeImport, pa)
	formB2.Wait(t, func(w *testutil.ScreenWindow) bool { return strings.Contains(string(w.Tree()), "THREE_KEY") })
	got = tap(t, formB2, "import/lines", sdui.OnSubmit, map[string]any{"line/THREE_KEY": true, "line/TWO_KEY": true, "mask/TWO_KEY": true, "mask/THREE_KEY": true, "profile": "a", "served": ".env", "policy": "session", "takeOut": false})
	assert.False(t, got.OK)
	assert.Contains(t, got.Message, "Pick another name")
	got = tap(t, formB2, "import/lines", sdui.OnSubmit, map[string]any{"line/THREE_KEY": true, "line/TWO_KEY": true, "mask/TWO_KEY": true, "mask/THREE_KEY": true, "profile": "b", "served": ".env", "policy": "session", "takeOut": false})
	require.True(t, got.OK, got.Message)
	list := r.open(a, routeSettings, nil)
	assert.Contains(t, string(list.Tree()), "app · a")
	key := ids(t, list, "profiles")[0]
	pf := r.open(a, routeProfile, sdui.Params{"profile": key})
	assert.Contains(t, string(pf.Tree()), "ONE_KEY")
	got = tap(t, pf, "delete", sdui.OnTap, nil)
	require.True(t, got.OK, got.Message)
	r.leaks(one, two, three)
}
