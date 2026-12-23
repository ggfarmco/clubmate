package distro_test

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/neovim/go-client/nvim"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

type opts struct {
	UserLayer      map[string]string
	ThemeFile      string
	ReadOnlyDistro bool
	LongPath       bool
	StateDir       string
}

var errLine = regexp.MustCompile(`E\d+:|Error|stack traceback`)

const notifierErrors = `
local notifier = package.loaded["snacks.notifier"]
local out = {}
if not notifier then return out end
for _, n in ipairs(notifier.get_history()) do
  if n.level == "error" or n.level == vim.log.levels.ERROR then
    out[#out + 1] = tostring(n.msg)
  end
end
return out`

const netShim = `#!/bin/sh
printf '%s\n' "@NAME@ $*" >> '@HOME@/net.log'
exit 1
`

const gitShim = `#!/bin/sh
for arg in "$@"; do
  case "$skip$arg" in
    1*) skip= ;;
    -C|-c|--git-dir|--work-tree|--namespace|--exec-path|--super-prefix) skip=1 ;;
    -*) ;;
    clone|fetch|ls-remote|pull|push) printf '%s\n' "git $*" >> '@HOME@/net.log'; exit 1 ;;
    *) exec /usr/bin/git "$@" ;;
  esac
done
exec /usr/bin/git "$@"
`

func resources(t *testing.T) string {
	t.Helper()
	res := os.Getenv("CLUBMATE_TEST_RESOURCES")
	if res == "" {
		t.Skip("CLUBMATE_TEST_RESOURCES is not set; run make nvim-test")
	}
	return res
}

func distroEnv(t *testing.T, o opts) (res, distro, home string, env []string) {
	t.Helper()
	res = resources(t)
	home = t.TempDir()
	distro = filepath.Join(res, "nvim-distro")
	if o.LongPath {
		distro = copyDistro(t, distro, longDir(t))
	}
	if o.ReadOnlyDistro {
		distro = readOnlyCopy(t, distro)
	}
	shims := filepath.Join(home, "shims")
	require.NoError(t, os.Mkdir(shims, 0o755))
	for name, script := range map[string]string{"git": gitShim, "curl": netShim, "wget": netShim} {
		script = strings.NewReplacer("@NAME@", name, "@HOME@", home).Replace(script)
		require.NoError(t, os.WriteFile(filepath.Join(shims, name), []byte(script), 0o755))
	}
	env = []string{
		"HOME=" + home,
		"NVIM_APPNAME=clubmate-test",
		"PATH=" + strings.Join([]string{shims, filepath.Join(res, "tools"), "/usr/bin", "/bin"}, ":"),
		"TMPDIR=" + os.TempDir(),
	}
	for k, rel := range map[string]string{"XDG_CONFIG_HOME": ".config", "XDG_DATA_HOME": ".local/share", "XDG_STATE_HOME": ".local/state", "XDG_CACHE_HOME": ".cache"} {
		dir := filepath.Join(home, rel)
		if k == "XDG_STATE_HOME" && o.StateDir != "" {
			dir = o.StateDir
		}
		require.NoError(t, os.MkdirAll(dir, 0o755))
		env = append(env, k+"="+dir)
	}
	if o.ThemeFile != "" {
		env = append(env, "CLUBMATE_THEME_FILE="+o.ThemeFile)
	}
	for rel, content := range o.UserLayer {
		p := filepath.Join(home, ".config", "clubmate-test", rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}
	return res, distro, home, env
}

func waitReady(t *testing.T, v *nvim.Nvim) {
	t.Helper()
	testutil.Eventually(t, func() bool {
		var ready int
		require.NoError(t, v.Eval("v:vim_did_enter && get(g:, 'clubmate_ready', v:false)", &ready))
		return ready == 1
	}, 15*time.Second)
}

func startDistro(t *testing.T, o opts) *nvim.Nvim {
	t.Helper()
	res, distro, home, env := distroEnv(t, o)
	v, err := nvim.NewChildProcess(
		nvim.ChildProcessCommand(filepath.Join(res, "nvim", "bin", "nvim")),
		nvim.ChildProcessArgs("--embed", "-u", filepath.Join(distro, "init.lua")),
		nvim.ChildProcessEnv(env),
		nvim.ChildProcessDir(home),
		nvim.ChildProcessLogf(func(string, ...any) {}),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = v.Close() })
	require.NoError(t, v.RegisterHandler("redraw", func(...[]any) {}))
	require.NoError(t, v.AttachUI(120, 40, map[string]any{"ext_linegrid": true}))
	waitReady(t, v)
	return v
}

func copyDistro(t *testing.T, src, parent string) string {
	t.Helper()
	dst := filepath.Join(parent, "nvim-distro")
	out, err := exec.Command("cp", "-Rc", src, dst).CombinedOutput()
	require.NoError(t, err, string(out))
	return dst
}

func longDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for i := 0; len(dir) < 200; i++ {
		dir = filepath.Join(dir, fmt.Sprintf("Build-Products-Debug-%02d-abcdefghijklmnop", i))
	}
	require.NoError(t, os.MkdirAll(dir, 0o755))
	return dir
}

func readOnlyCopy(t *testing.T, src string) string {
	t.Helper()
	dst := copyDistro(t, src, t.TempDir())
	t.Cleanup(func() { _ = exec.Command("chmod", "-R", "u+w", dst).Run() })
	out, err := exec.Command("chmod", "-R", "a-w", dst).CombinedOutput()
	require.NoError(t, err, string(out))
	return dst
}

func errorsOf(t *testing.T, v *nvim.Nvim) []string {
	t.Helper()
	var errs []string
	var errmsg string
	require.NoError(t, v.Eval("v:errmsg", &errmsg))
	if errmsg != "" {
		errs = append(errs, errmsg)
	}
	msgs, err := v.Exec("messages", true)
	require.NoError(t, err)
	for line := range strings.SplitSeq(msgs, "\n") {
		if errLine.MatchString(line) {
			errs = append(errs, line)
		}
	}
	var notes []string
	require.NoError(t, v.ExecLua(notifierErrors, &notes))
	return append(errs, notes...)
}

func lockedPlugins(t *testing.T) map[string]map[string]string {
	t.Helper()
	f, err := os.Open(filepath.Join("..", "scripts", "nvim-distro.lock"))
	require.NoError(t, err)
	defer f.Close()
	plugins := map[string]map[string]string{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		fields := strings.Fields(s.Text())
		if len(fields) == 0 || fields[0] != "plugin" {
			continue
		}
		require.Len(t, fields, 5, s.Text())
		plugins[fields[1]] = map[string]string{"url": fields[4], "commit": fields[2]}
	}
	require.NoError(t, s.Err())
	return plugins
}

func TestVendoredPluginsComplete(t *testing.T) {
	v := startDistro(t, opts{ReadOnlyDistro: true})
	var manifest map[string]map[string]string
	require.NoError(t, v.ExecLua(`
local init = vim.v.argv[vim.fn.index(vim.v.argv, "-u") + 2]
return dofile(vim.fs.joinpath(vim.fs.dirname(init), "lua/clubmate/manifest.lua")).plugins`, &manifest))
	want := lockedPlugins(t)
	require.NotEmpty(t, want)
	assert.Equal(t, want, manifest)
	for name := range want {
		dir := filepath.Join(resources(t), "nvim-distro", "plugins", name)
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		assert.NotEmpty(t, entries, name)
		txt, err := filepath.Glob(filepath.Join(dir, "doc", "*.txt"))
		require.NoError(t, err)
		if len(txt) > 0 {
			assert.FileExists(t, filepath.Join(dir, "doc", "tags"))
		}
	}
	assert.Empty(t, errorsOf(t, v))
}

const settledBlink = `
local fuzzy = package.loaded["blink.cmp.fuzzy"]
return fuzzy ~= nil and package.loaded["blink.cmp.completion"] ~= nil`

func settle(t *testing.T, v *nvim.Nvim) {
	t.Helper()
	testutil.Eventually(t, func() bool {
		var done bool
		require.NoError(t, v.ExecLua(settledBlink, &done))
		return done
	}, 10*time.Second)
}

func distroRoot(t *testing.T, v *nvim.Nvim) string {
	t.Helper()
	var root string
	require.NoError(t, v.ExecLua(`return vim.fs.dirname(vim.v.argv[vim.fn.index(vim.v.argv, "-u") + 2])`, &root))
	return root
}

func netLog(t *testing.T, v *nvim.Nvim) string {
	t.Helper()
	var home string
	require.NoError(t, v.Eval("$HOME", &home))
	b, err := os.ReadFile(filepath.Join(home, "net.log"))
	if os.IsNotExist(err) {
		return ""
	}
	require.NoError(t, err)
	return string(b)
}

func treeHash(t *testing.T, root string) string {
	t.Helper()
	h := sha256.New()
	require.NoError(t, filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		fmt.Fprintf(h, "%s\x00", rel)
		if d.Type().IsRegular() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			h.Write(b)
		}
		return nil
	}))
	return hex.EncodeToString(h.Sum(nil))
}

func TestOfflineReadOnly(t *testing.T) {
	v := startDistro(t, opts{ReadOnlyDistro: true})
	settle(t, v)
	require.NoError(t, v.Command("enew | startinsert"))
	waitMode(t, v, "i")
	_, err := v.Input("<Esc>")
	require.NoError(t, err)
	assert.Equal(t, treeHash(t, filepath.Join(resources(t), "nvim-distro")), treeHash(t, distroRoot(t, v)))
	assert.Empty(t, netLog(t, v))
	assert.Empty(t, errorsOf(t, v))
}

func TestLongInstallPath(t *testing.T) {
	v := startDistro(t, opts{LongPath: true})
	settle(t, v)
	root := distroRoot(t, v)
	require.GreaterOrEqual(t, len(root), 200)
	assert.Empty(t, errorsOf(t, v))
}

const parserCheck = `
local init = vim.v.argv[vim.fn.index(vim.v.argv, "-u") + 2]
local root = vim.fs.dirname(init)
local site = vim.fs.joinpath(root, "site")
if not vim.tbl_contains(vim.opt.rtp:get(), site) then
  vim.opt.rtp:prepend(site)
end
local out = { failed = {} }
for _, lang in ipairs(dofile(vim.fs.joinpath(root, "lua/clubmate/manifest.lua")).parsers) do
  local ok, added = pcall(vim.treesitter.language.add, lang)
  local qok, query = pcall(vim.treesitter.query.get, lang, "highlights")
  local pok = ok and added and pcall(function() vim.treesitter.get_string_parser("", lang):parse() end)
  if not (ok and added and qok and query and pok) then
    out.failed[#out.failed + 1] = lang
  end
end
out.lua = vim.api.nvim_get_runtime_file("parser/lua.so", false)[1] or ""
out.go = vim.api.nvim_get_runtime_file("parser/go.so", false)[1] or ""
out.site = site
local buf = vim.api.nvim_create_buf(false, true)
vim.api.nvim_buf_set_lines(buf, 0, -1, false, { "package x", "// TODO: x" })
vim.bo[buf].filetype = "go"
vim.treesitter.get_parser(buf):parse(true)
out.todo = vim.tbl_map(function(c) return c.capture end, vim.treesitter.get_captures_at_pos(buf, 1, 3))
return out`

func TestParsersLoadAndHighlight(t *testing.T) {
	v := startDistro(t, opts{ReadOnlyDistro: true})
	var got struct {
		Failed []string `msgpack:"failed"`
		Lua    string   `msgpack:"lua"`
		Go     string   `msgpack:"go"`
		Site   string   `msgpack:"site"`
		Todo   []string `msgpack:"todo"`
	}
	require.NoError(t, v.ExecLua(parserCheck, &got))
	assert.Empty(t, got.Failed)
	assert.True(t, strings.HasPrefix(got.Lua, got.Site+"/"), got.Lua)
	assert.True(t, strings.HasPrefix(got.Go, got.Site+"/"), got.Go)
	assert.Contains(t, got.Todo, "comment.todo")
	assert.Empty(t, errorsOf(t, v))
}

const blinkSetup = `
local init = vim.v.argv[vim.fn.index(vim.v.argv, "-u") + 2]
local blink = vim.fs.joinpath(vim.fs.dirname(init), "plugins", "blink.cmp")
if not package.loaded["blink.cmp"] then
  vim.opt.rtp:prepend(blink)
  require("blink.cmp").setup({})
end
vim.cmd.enew()
vim.cmd.startinsert()`

func TestBlinkUsesRust(t *testing.T) {
	v := startDistro(t, opts{ReadOnlyDistro: true})
	require.NoError(t, v.ExecLua(blinkSetup, nil))
	var impl string
	blocked := func() bool {
		m, err := v.Mode()
		require.NoError(t, err)
		return m.Blocking
	}
	testutil.Eventually(t, func() bool {
		if blocked() {
			return true
		}
		require.NoError(t, v.ExecLua(`return require("blink.cmp.fuzzy").implementation_type`, &impl))
		return impl == "rust"
	}, 10*time.Second)
	if blocked() {
		testutil.Poll(func() bool {
			if !blocked() {
				return true
			}
			_, err := v.Input("<CR>")
			require.NoError(t, err)
			return false
		}, time.Second)
		require.Fail(t, "nvim blocked on a prompt", "%q", errorsOf(t, v))
	}
	var loaded bool
	require.NoError(t, v.ExecLua(`return package.loaded["blink_cmp_fuzzy"] ~= nil`, &loaded))
	assert.True(t, loaded)
	assert.Empty(t, errorsOf(t, v))
}

var ()

func waitMode(t *testing.T, v *nvim.Nvim, want string) {
	t.Helper()
	testutil.Eventually(t, func() bool {
		m, err := v.Mode()
		require.NoError(t, err)
		return m.Mode == want
	}, 5*time.Second)
}

func TestBundledAppSmoke(t *testing.T) {
	if os.Getenv("CLUBMATE_TEST_BUNDLE") == "" {
		t.Skip("CLUBMATE_TEST_BUNDLE is not set; scripts/bundle-app.sh runs this against the built app")
	}
	for _, c := range []struct {
		name string
		test func(*testing.T)
	}{
		{"VendoredPluginsComplete", TestVendoredPluginsComplete},
		{"OfflineReadOnly", TestOfflineReadOnly},
		{"LongInstallPath", TestLongInstallPath},
		{"ParsersLoadAndHighlight", TestParsersLoadAndHighlight},
		{"BlinkUsesRust", TestBlinkUsesRust},
	} {
		t.Run(c.name, c.test)
	}
}
