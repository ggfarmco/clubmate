package distro_test

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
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

func TestStartsClean(t *testing.T) {
	v := startDistro(t, opts{})
	settle(t, v)
	var bad []string
	require.NoError(t, v.ExecLua(`
local root = ...
local plugins = require("lazy.core.config").plugins
local bad = {}
for name in pairs(dofile(root .. "/lua/clubmate/manifest.lua").plugins) do
  local p = plugins[name]
  if not p or not p._.installed or p.dir ~= root .. "/plugins/" .. name then
    bad[#bad + 1] = name
  end
end
return bad`, &bad, distroRoot(t, v)))
	assert.Empty(t, bad)
	var leader string
	require.NoError(t, v.Eval("g:mapleader", &leader))
	assert.Equal(t, ",", leader)
	msgs, err := v.Exec("messages", true)
	require.NoError(t, err)
	assert.Empty(t, strings.TrimSpace(msgs))
	assert.Empty(t, errorsOf(t, v))
}

func TestUserLayerOverrides(t *testing.T) {
	v := startDistro(t, opts{UserLayer: map[string]string{
		"lua/user/plugins/x.lua": `return { "folke/which-key.nvim", opts = { delay = 42 } }`,
		"lua/user/options.lua":   `vim.o.tabstop = 2`,
	}})
	var delay, tabstop int
	require.NoError(t, v.ExecLua(`return require("which-key.config").options.delay`, &delay))
	require.NoError(t, v.Eval("&tabstop", &tabstop))
	assert.Equal(t, 42, delay)
	assert.Equal(t, 2, tabstop)
	assert.Empty(t, errorsOf(t, v))
}

func TestUserLayerErrorIsolated(t *testing.T) {
	v := startDistro(t, opts{UserLayer: map[string]string{"lua/user/keymaps.lua": `error("boom")`}})
	errs := errorsOf(t, v)
	require.Len(t, errs, 1)
	assert.Contains(t, errs[0], "boom")
	var rhs map[string]any
	require.NoError(t, v.Call("maparg", &rhs, ",ff", "n", false, true))
	assert.NotEmpty(t, rhs)
}

func TestLegacyConfigCopyIgnored(t *testing.T) {
	v := startDistro(t, opts{UserLayer: map[string]string{
		"init.lua":            `error("legacy")`,
		"lua/plugins/fzf.lua": `return { "ibhagwan/fzf-lua" }`,
	}})
	settle(t, v)
	var fzf bool
	require.NoError(t, v.ExecLua(`return require("lazy.core.config").plugins["fzf-lua"] ~= nil`, &fzf))
	assert.False(t, fzf)
	assert.Empty(t, netLog(t, v))
	assert.Empty(t, errorsOf(t, v))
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

const lazyTaskErrors = `
local out = {}
for name, p in pairs(require("lazy.core.config").plugins) do
  for _, task in ipairs(p._.tasks or {}) do
    if task:has_errors() then
      out[#out + 1] = name .. ": " .. task:output(vim.log.levels.ERROR)
    end
  end
end
return out`

func TestLazyUpdateLeavesDistroAlone(t *testing.T) {
	v := startDistro(t, opts{ReadOnlyDistro: true})
	settle(t, v)
	var errs []string
	require.NoError(t, v.ExecLua(`require("lazy").update({ wait = true, show = false })`+lazyTaskErrors, &errs))
	assert.Empty(t, errs)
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

func TestParserLockMatchesTreesitter(t *testing.T) {
	res := resources(t)
	cmd := exec.Command(filepath.Join(res, "nvim", "bin", "nvim"), "--clean", "--headless", "-i", "NONE", "-l",
		filepath.Join("..", "scripts", "nvim-distro", "parsers.lua"), "check",
		filepath.Join(res, "nvim-distro", "plugins", "nvim-treesitter"), filepath.Join("..", "scripts", "nvim-distro.lock"))
	cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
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

func TestNrevOnPath(t *testing.T) {
	v := startDistro(t, opts{})
	var path string
	require.NoError(t, v.Eval(`exepath("nrev")`, &path))
	assert.Equal(t, filepath.Join(resources(t), "tools", "nrev"), path)
	out, err := exec.Command(path, "list", "--json", "--db", filepath.Join(t.TempDir(), "review.db")).CombinedOutput()
	require.NoError(t, err, string(out))
}

func TestDiffviewDependencyDirsGenerated(t *testing.T) {
	v := startDistro(t, opts{})
	var kinds []string
	require.NoError(t, v.ExecLua(`
require("lazy").load({ plugins = { "diffview.nvim" } })
local filters = require("diffview.config").get_config().file_panel.filters
local classify = require("diffview.review.classify")
return {
  classify.kind("vendor/github.com/x/y.go", {}, filters),
  classify.kind("web/node_modules/a/index.js", {}, filters),
  classify.kind("cmd/vendor.go", {}, filters),
}`, &kinds))
	assert.Equal(t, []string{"generated", "generated", "code"}, kinds)
}

func TestDiffviewWinbarNamesBothSides(t *testing.T) {
	v := startDistro(t, opts{})
	repo := t.TempDir()
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644))
	git("add", ".")
	git("commit", "-qm", "init")
	cp := git("commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "clubmate checkpoint 0b1c turn 2")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "a.txt"), []byte("two\n"), 0o644))

	git("branch", "a-side")
	open := func(rev string) []string {
		require.NoError(t, v.Command("DiffviewClose"))
		require.NoError(t, v.Command("DiffviewOpen -C"+repo+" "+rev))
		var bars []string
		testutil.Eventually(t, func() bool {
			require.NoError(t, v.ExecLua(`
local out = {}
for _, w in ipairs(vim.api.nvim_tabpage_list_wins(0)) do
  local bar = vim.wo[w].winbar
  if bar:find("a.txt", 1, true) then out[#out + 1] = bar end
end
return out`, &bars))
			return len(bars) == 2
		}, 10*time.Second)
		return bars
	}

	bars := open(cp)
	assert.Contains(t, bars[0], cp[:7]+" · ")
	assert.Contains(t, bars[0], " · before agent turn 2 ")
	assert.Contains(t, bars[1], " Working tree ")
	assert.Contains(t, open("HEAD")[0], " main "+git("rev-parse", "--short", "HEAD")+" · ")
}

func TestDiffBasePickerListsRecentBranchesFirst(t *testing.T) {
	v := startDistro(t, opts{})
	repo := t.TempDir()
	commit := func(date string, args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_COMMITTER_DATE="+date, "GIT_AUTHOR_DATE="+date)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	commit("2026-01-01T00:00:00", "init", "-q", "-b", "main")
	commit("2026-01-01T00:00:00", "commit", "-q", "--allow-empty", "-m", "old")
	commit("2026-01-01T00:00:00", "branch", "a-old")
	commit("2026-02-01T00:00:00", "commit", "-q", "--allow-empty", "-m", "mid")
	commit("2026-02-01T00:00:00", "branch", "z-mid")
	commit("2026-03-01T00:00:00", "commit", "-q", "--allow-empty", "-m", "new")

	require.NoError(t, v.Command("cd "+repo))
	_, err := v.Input(",dM")
	require.NoError(t, err)

	var got struct {
		Branches []string
		Cursor   string
	}
	testutil.Eventually(t, func() bool {
		require.NoError(t, v.ExecLua(`
local picker = Snacks.picker.get({ source = "git_branches" })[1]
if not picker then return { Branches = {}, Cursor = "" } end
local cur = picker:current()
return {
  Branches = vim.tbl_map(function(item) return item.branch end, picker:items()),
  Cursor = cur and cur.branch or "",
}`, &got))
		return len(got.Branches) == 3 && got.Cursor != ""
	}, 10*time.Second)
	assert.Equal(t, []string{"main", "z-mid", "a-old"}, got.Branches)
	assert.Equal(t, "z-mid", got.Cursor)
}

func TestDiffviewHostAPIVersion(t *testing.T) {
	v := startDistro(t, opts{})
	repo := t.TempDir()
	git := func(args ...string) {
		out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	git("init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644))
	git("add", ".")
	git("commit", "-qm", "init")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "new.txt"), []byte("one\ntwo\n"), 0o644))

	var version int
	require.NoError(t, v.ExecLua(`
require("lazy").load({ plugins = { "diffview.nvim" } })
local cm = require("diffview.clubmate")
_G.review_tab = cm.open({ cwd = ..., base = "HEAD", labels = { left = "Before turn 3" } })
cm.select("new.txt", _G.review_tab)
return cm.version`, &version, repo))
	assert.Equal(t, 4, version)

	var bars []string
	testutil.Eventually(t, func() bool {
		require.NoError(t, v.ExecLua(`
local view = require("diffview.lib").tabpage_to_view(_G.review_tab)
local cur = view and view.cur_entry
if not (cur and cur.path == "new.txt" and cur.opened) then return {} end
return vim.tbl_map(function(win)
  return (vim.wo[win.id].winbar:gsub("%%#[^#]*#", ""))
end, view.cur_layout.windows)`, &bars))
		return len(bars) == 1
	}, 10*time.Second)
	assert.Equal(t, "Working tree  new file · 2 lines  %<new.txt", strings.TrimSpace(bars[0]))
}

const notifierWarnings = `
local notifier = package.loaded["snacks.notifier"]
local out = {}
if not notifier then return out end
for _, n in ipairs(notifier.get_history()) do
  if n.level == "warn" or n.level == vim.log.levels.WARN then
    out[#out + 1] = tostring(n.msg)
  end
end
return out`

func serverNotices(t *testing.T, v *nvim.Nvim, cmd string) []string {
	t.Helper()
	require.NoError(t, v.Command(cmd))
	require.NoError(t, v.ExecLua(`vim.notify("barrier", vim.log.levels.WARN)`, nil))
	var warns []string
	testutil.Eventually(t, func() bool {
		require.NoError(t, v.ExecLua(notifierWarnings, &warns))
		return len(warns) > 0 && warns[len(warns)-1] == "barrier"
	}, 5*time.Second)
	var notices []string
	for _, w := range warns {
		if strings.Contains(w, "MasonInstall") {
			notices = append(notices, w)
		}
	}
	return notices
}

func TestMissingServerNoticeOnce(t *testing.T) {
	v := startDistro(t, opts{})
	settle(t, v)
	warns := serverNotices(t, v, "edit x.go")
	require.Len(t, warns, 1)
	assert.Contains(t, warns[0], ":MasonInstall gopls")
	assert.Empty(t, errorsOf(t, v))
	var state string
	require.NoError(t, v.Eval("$XDG_STATE_HOME", &state))
	_ = v.Close()

	v = startDistro(t, opts{StateDir: state})
	settle(t, v)
	assert.Empty(t, serverNotices(t, v, "edit y.go"))
}

func TestServerOnPathNoNotice(t *testing.T) {
	v := startDistro(t, opts{})
	settle(t, v)
	var home string
	require.NoError(t, v.Eval("$HOME", &home))
	require.NoError(t, os.WriteFile(filepath.Join(home, "shims", "gopls"), []byte("#!/bin/sh\nexit 0\n"), 0o755))
	assert.Empty(t, serverNotices(t, v, "edit x.go"))
}

func TestCheckhealthClean(t *testing.T) {
	v := startDistro(t, opts{})
	settle(t, v)
	require.NoError(t, v.Command("checkhealth clubmate"))
	var lines []string
	require.NoError(t, v.Call("getline", &lines, 1, "$"))
	report := strings.Join(lines, "\n")
	assert.NotContains(t, report, "ERROR", report)
	assert.Contains(t, report, ":MasonInstall gopls")
	assert.Contains(t, report, "OK nvim 0.12.6")
	assert.Empty(t, errorsOf(t, v))
}

type themePayload struct {
	Name       any      `json:"name" msgpack:"name"`
	Dark       bool     `json:"dark" msgpack:"dark"`
	Background string   `json:"background" msgpack:"background"`
	Foreground string   `json:"foreground" msgpack:"foreground"`
	Palette    []string `json:"palette" msgpack:"palette"`
}

var (
	waveTheme = themePayload{
		Name: "Kanagawa Wave", Dark: true, Background: "#1f1f28", Foreground: "#dcd7ba",
		Palette: []string{
			"#090618", "#c34043", "#76946a", "#c0a36e", "#7e9cd8", "#957fb8", "#6a9589", "#c8c093",
			"#727169", "#e82424", "#98bb6c", "#e6c384", "#7fb4ca", "#938aa9", "#7aa89f", "#dcd7ba",
		},
	}
	lightOwlTheme = themePayload{
		Name: "Light Owl", Dark: false, Background: "#fbfbfb", Foreground: "#403f53",
		Palette: []string{
			"#403f53", "#de3d3b", "#08916a", "#e0af02", "#288ed7", "#d6438a", "#2aa298", "#bdbdbd",
			"#989fb1", "#de3d3b", "#08916a", "#daaa01", "#288ed7", "#d6438a", "#2aa298", "#f0f0f0",
		},
	}
	clubmateTheme = themePayload{
		Name: "Clubmate", Dark: true, Background: "#151b17", Foreground: "#e3e3d3",
		Palette: []string{
			"#1e2621", "#ff6b5e", "#a6d85b", "#f2b84b", "#7aa6d6", "#c792d8", "#4fb3a0", "#c9c9b8",
			"#5e6b61", "#ff8a7e", "#bce77a", "#f7cc74", "#96bce4", "#d6a9e4", "#6ccbb8", "#f4f4e8",
		},
	}
	draculaTheme = themePayload{
		Name: "Dracula", Dark: true, Background: "#282a36", Foreground: "#f8f8f2",
		Palette: []string{
			"#21222c", "#ff5555", "#50fa7b", "#f1fa8c", "#bd93f9", "#ff79c6", "#8be9fd", "#f8f8f2",
			"#6272a4", "#ff6e6e", "#69ff94", "#ffffa5", "#d6acff", "#ff92df", "#a4ffff", "#ffffff",
		},
	}
)

var generatedGroups = []string{
	"Normal", "NormalFloat", "FloatBorder", "FloatTitle", "Pmenu", "PmenuSel", "PmenuSbar", "PmenuThumb",
	"Search", "IncSearch", "CurSearch", "Visual", "CursorLine", "CursorLineNr", "LineNr", "SignColumn",
	"WinSeparator", "StatusLine", "StatusLineNC", "Comment", "Constant", "String", "Character", "Number",
	"Boolean", "Identifier", "Function", "Statement", "Keyword", "Operator", "Type", "Special", "PreProc",
	"Title", "Directory", "Error", "Todo", "DiagnosticError", "DiagnosticWarn", "DiagnosticInfo",
	"DiagnosticHint", "DiagnosticOk", "Added", "Changed", "Removed", "DiffAdd", "DiffChange", "DiffDelete",
	"DiffText", "MatchParen", "NonText", "Whitespace",
}

const hlLua = `
local h = vim.api.nvim_get_hl(0, { name = ..., link = false })
local function hex(c) return c and string.format("#%06x", c) or "" end
return { fg = hex(h.fg), bg = hex(h.bg), defined = next(h) ~= nil }`

type hlColors struct {
	Fg      string `msgpack:"fg"`
	Bg      string `msgpack:"bg"`
	Defined bool   `msgpack:"defined"`
}

func writeTheme(t *testing.T, p themePayload) string {
	t.Helper()
	b, err := json.Marshal(p)
	require.NoError(t, err)
	f := filepath.Join(t.TempDir(), "theme.json")
	require.NoError(t, os.WriteFile(f, b, 0o644))
	return f
}

func hl(t *testing.T, v *nvim.Nvim, group string) hlColors {
	t.Helper()
	var c hlColors
	require.NoError(t, v.ExecLua(hlLua, &c, group))
	return c
}

func colorsName(t *testing.T, v *nvim.Nvim) string {
	t.Helper()
	var name string
	require.NoError(t, v.Eval("get(g:, 'colors_name', '')", &name))
	return name
}

func blendHex(t *testing.T, a, b string, alpha float64) string {
	t.Helper()
	parse := func(s string) [3]float64 {
		n, err := strconv.ParseUint(s[1:], 16, 32)
		require.NoError(t, err)
		return [3]float64{float64(n >> 16 & 0xff), float64(n >> 8 & 0xff), float64(n & 0xff)}
	}
	x, y := parse(a), parse(b)
	var out [3]int
	for i := range out {
		out[i] = int(math.Floor(x[i]*alpha + y[i]*(1-alpha) + 0.5))
	}
	return fmt.Sprintf("#%02x%02x%02x", out[0], out[1], out[2])
}

func plainKanagawa(t *testing.T, res, group string) hlColors {
	t.Helper()
	v, err := nvim.NewChildProcess(
		nvim.ChildProcessCommand(filepath.Join(res, "nvim", "bin", "nvim")),
		nvim.ChildProcessArgs("--embed", "--headless", "--clean", "-i", "NONE", "--cmd", "set rtp^="+filepath.Join(res, "nvim-distro", "plugins", "kanagawa.nvim")),
		nvim.ChildProcessEnv([]string{"HOME=" + t.TempDir(), "PATH=/usr/bin:/bin"}),
		nvim.ChildProcessLogf(func(string, ...any) {}),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = v.Close() })
	require.NoError(t, v.Command("colorscheme kanagawa-wave"))
	return hl(t, v, group)
}

func TestKnownThemeUsesKanagawaSyntax(t *testing.T) {
	v := startDistro(t, opts{ThemeFile: writeTheme(t, waveTheme)})
	assert.Equal(t, "clubmate", colorsName(t, v))
	want := plainKanagawa(t, resources(t), "Keyword")
	require.NotEmpty(t, want.Fg)
	assert.Equal(t, want.Fg, hl(t, v, "Keyword").Fg)
	assert.Equal(t, blendHex(t, waveTheme.Foreground, waveTheme.Background, 0.10), hl(t, v, "FloatBorder").Fg)
	assert.Empty(t, errorsOf(t, v))
}

func TestLightOwlIsLight(t *testing.T) {
	v := startDistro(t, opts{ThemeFile: writeTheme(t, lightOwlTheme)})
	var bg string
	require.NoError(t, v.Eval("&background", &bg))
	assert.Equal(t, "light", bg)
	assert.Equal(t, "#fbfbfb", hl(t, v, "Normal").Bg)
	assert.Equal(t, "clubmate", colorsName(t, v))
	assert.Empty(t, errorsOf(t, v))
}

func TestClubmateThemeOwnsChrome(t *testing.T) {
	v := startDistro(t, opts{ThemeFile: writeTheme(t, clubmateTheme)})
	settle(t, v)
	assert.Equal(t, "#a6d85b", hl(t, v, "Keyword").Fg)
	assert.Equal(t, "#96bce4", hl(t, v, "Type").Fg)
	assert.Equal(t, "#a6d85b", hl(t, v, "FloatTitle").Fg)
	assert.Equal(t, "#1c241f", hl(t, v, "NormalFloat").Bg)
	assert.Equal(t, "#22352f", hl(t, v, "DiffAdd").Bg)
	assert.Equal(t, "#a6d85b", hl(t, v, "lualine_a_normal").Bg)
	assert.Equal(t, "clubmate", colorsName(t, v))
	assert.Empty(t, errorsOf(t, v))
}

func TestClubmateThemeKeepsRemovedTextReadable(t *testing.T) {
	v := startDistro(t, opts{ThemeFile: writeTheme(t, clubmateTheme)})
	settle(t, v)
	require.NoError(t, v.ExecLua(`require("diffview")`, nil))
	for range 2 {
		deleted := hl(t, v, "DiffviewInlineDeleted")
		assert.Empty(t, deleted.Fg)
		assert.Equal(t, "#382722", deleted.Bg)
		assert.Equal(t, hl(t, v, "Removed").Fg, hl(t, v, "DiffviewInlineGutter").Fg)
		assert.Equal(t, hl(t, v, "Added").Fg, hl(t, v, "DiffviewInlineAdded").Fg)
		require.NoError(t, v.Command("colorscheme clubmate"))
	}
}

func TestUnknownThemeGenerated(t *testing.T) {
	v := startDistro(t, opts{ThemeFile: writeTheme(t, draculaTheme)})
	assert.Equal(t, draculaTheme.Palette[2], hl(t, v, "String").Fg)
	assert.Equal(t, draculaTheme.Palette[4], hl(t, v, "Function").Fg)
	for _, g := range generatedGroups {
		assert.True(t, hl(t, v, g).Defined, g)
	}
	assert.Equal(t, "clubmate", colorsName(t, v))
	assert.Empty(t, errorsOf(t, v))
}

func TestApplyLive(t *testing.T) {
	v := startDistro(t, opts{ThemeFile: writeTheme(t, waveTheme)})
	settle(t, v)
	assert.Equal(t, "#1f1f28", hl(t, v, "Normal").Bg)
	require.NoError(t, v.ExecLua(`require("clubmate.theme").apply(...)`, nil, lightOwlTheme))
	assert.Equal(t, "#fbfbfb", hl(t, v, "Normal").Bg)
	assert.Equal(t, lightOwlTheme.Palette[4], hl(t, v, "lualine_a_normal").Bg)
	assert.Equal(t, "clubmate", colorsName(t, v))
	assert.Empty(t, errorsOf(t, v))
}

func TestApplyRespectsOtherColorscheme(t *testing.T) {
	v := startDistro(t, opts{
		ThemeFile: writeTheme(t, waveTheme),
		UserLayer: map[string]string{"lua/user/plugins/x.lua": `return { "folke/snacks.nvim", init = function()
  vim.api.nvim_create_autocmd("User", { pattern = "VeryLazy", once = true, callback = function() vim.cmd.colorscheme("habamax") end })
end }`},
	})
	require.Equal(t, "habamax", colorsName(t, v))
	normal := hl(t, v, "Normal")
	require.NoError(t, v.ExecLua(`require("clubmate.theme").apply(...)`, nil, lightOwlTheme))
	assert.Equal(t, "habamax", colorsName(t, v))
	assert.Equal(t, normal, hl(t, v, "Normal"))
	assert.Empty(t, errorsOf(t, v))
}

func TestNoThemeFileFallsBack(t *testing.T) {
	v := startDistro(t, opts{})
	assert.Equal(t, "clubmate", colorsName(t, v))
	assert.Equal(t, "#1f1f28", hl(t, v, "Normal").Bg)
	assert.Empty(t, errorsOf(t, v))
}

func startDistroTTY(t *testing.T, o opts) (*nvim.Nvim, *os.File) {
	t.Helper()
	res, distro, home, env := distroEnv(t, o)
	dir, err := os.MkdirTemp("", "nv")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s")
	cmd := exec.Command(filepath.Join(res, "nvim", "bin", "nvim"), "-u", filepath.Join(distro, "init.lua"), "--listen", sock)
	cmd.Env = append(env, "TERM=xterm-256color")
	cmd.Dir = home
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 40, Cols: 120})
	require.NoError(t, err)
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	t.Cleanup(func() {
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-exited
		}
		_ = tty.Close()
	})
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := tty.Read(buf)
			if err != nil {
				return
			}
			if bytes.Contains(buf[:n], []byte("\x1b[5n")) {
				_, _ = tty.Write([]byte("\x1b[0n"))
			}
		}
	}()
	var v *nvim.Nvim
	testutil.Eventually(t, func() bool {
		v, err = nvim.Dial(sock)
		return err == nil
	}, 15*time.Second)
	t.Cleanup(func() {
		_ = v.ExecLua(`vim.schedule(function() vim.cmd("qa!") end)`, nil)
		_ = v.Close()
	})
	waitReady(t, v)
	return v, tty
}

func TestTerminalBackgroundReportKeepsTheme(t *testing.T) {
	v, tty := startDistroTTY(t, opts{ThemeFile: writeTheme(t, clubmateTheme)})
	require.NoError(t, v.ExecLua(`vim.api.nvim_create_autocmd("TermResponse", { callback = function() vim.g.seen_bg = true end })`, nil))
	_, err := tty.Write([]byte("\x1b]11;rgb:f6f6/f1f1/e6e6\x1b\\"))
	require.NoError(t, err)
	testutil.Eventually(t, func() bool {
		var seen bool
		require.NoError(t, v.Eval("get(g:, 'seen_bg', v:false)", &seen))
		return seen
	}, 5*time.Second)
	assert.Equal(t, "clubmate", colorsName(t, v))
	assert.Equal(t, clubmateTheme.Background, hl(t, v, "Normal").Bg)
}

func TestApplyAfterBackgroundOverride(t *testing.T) {
	v := startDistro(t, opts{ThemeFile: writeTheme(t, clubmateTheme)})
	require.NoError(t, v.Command("set background=light"))
	require.NoError(t, v.ExecLua(`require("clubmate.theme").apply(...)`, nil, lightOwlTheme))
	assert.Equal(t, "clubmate", colorsName(t, v))
	assert.Equal(t, lightOwlTheme.Background, hl(t, v, "Normal").Bg)
}

func waitMode(t *testing.T, v *nvim.Nvim, want string) {
	t.Helper()
	testutil.Eventually(t, func() bool {
		m, err := v.Mode()
		require.NoError(t, err)
		return m.Mode == want
	}, 5*time.Second)
}

func TestWhichKeyLeaderGroup(t *testing.T) {
	v := startDistro(t, opts{})
	var desc string
	require.NoError(t, v.ExecLua(`
local node = require("which-key.buf").get({ mode = "n", update = true }).tree:find("<leader>")
return node and node.mapping and node.mapping.desc or ""`, &desc))
	assert.Equal(t, "Leader", desc)
}

func TestWhichKeyLeaderGroupsNamed(t *testing.T) {
	v := startDistro(t, opts{})
	settle(t, v)
	var bad []string
	require.NoError(t, v.ExecLua(`
local view = require("which-key.view")
local leader = require("which-key.buf").get({ mode = "n", update = true }).tree:find("<leader>")
local bad = {}
for _, child in ipairs(leader:children()) do
  if child:is_group() then
    local icon = view.icon(child)
    if not child.desc or child.desc == "" or not icon or icon == "" then
      bad[#bad + 1] = child.key
    end
  end
end
return bad`, &bad))
	assert.Empty(t, bad)
}

func TestMouseClickKeepsViewUntilKeyboard(t *testing.T) {
	for name, setup := range map[string]string{
		"global":       ``,
		"window-local": `vim.cmd("setlocal scrolloff=999")`,
	} {
		t.Run(name, func(t *testing.T) {
			v := startDistro(t, opts{})
			var left int
			require.NoError(t, v.ExecLua(`
vim.cmd("enew")
vim.api.nvim_buf_set_lines(0, 0, -1, false, vim.fn.map(vim.fn.range(1, 300), "string(v:val)"))
vim.cmd("normal! 150G")
`+setup+`
local left = vim.api.nvim_get_current_win()
vim.cmd("vsplit | enew")
return left`, &left))
			type view struct{ Win, Top, Line, Row, Mouse int }
			read := func() view {
				var got view
				require.NoError(t, v.ExecLua(`
local win = ...
local cur = vim.api.nvim_get_current_win()
return vim.api.nvim_win_call(win, function()
  return { Win = cur, Top = vim.fn.line("w0"), Line = vim.fn.line("."), Row = vim.fn.winline(), Mouse = vim.fn.getmousepos().line }
end)`, &got, left))
				return got
			}
			testutil.Eventually(t, func() bool {
				var loaded bool
				require.NoError(t, v.ExecLua(`return package.loaded["scrollEOF"] ~= nil`, &loaded))
				return loaded
			}, 5*time.Second)
			start := read()
			require.NoError(t, v.InputMouse("left", "press", "", 0, 30, 10))
			read()
			require.NoError(t, v.InputMouse("left", "release", "", 0, 30, 10))
			testutil.Eventually(t, func() bool {
				got := read()
				return got.Win == left && got.Top == start.Top && got.Line == got.Mouse && got.Line > start.Line
			}, 5*time.Second)
			require.NoError(t, v.FeedKeys("j", "t", false))
			testutil.Eventually(t, func() bool {
				return read().Row == start.Row
			}, 5*time.Second)
		})
	}
}

func TestResizeDuringMouseHoldKeepsScrollEOF(t *testing.T) {
	v := startDistro(t, opts{})
	require.NoError(t, v.ExecLua(`
vim.cmd("enew")
vim.api.nvim_buf_set_lines(0, 0, -1, false, vim.fn.map(vim.fn.range(1, 300), "string(v:val)"))
vim.cmd("normal! 150G")`, nil))
	testutil.Eventually(t, func() bool {
		var loaded bool
		require.NoError(t, v.ExecLua(`return package.loaded["scrollEOF"] ~= nil`, &loaded))
		return loaded
	}, 5*time.Second)
	require.NoError(t, v.InputMouse("left", "press", "", 0, 5, 10))
	require.NoError(t, v.TryResizeUI(120, 20))
	require.NoError(t, v.FeedKeys("j", "t", false))
	testutil.Eventually(t, func() bool {
		var ok bool
		require.NoError(t, v.ExecLua(`
local h = vim.fn.winheight(0)
local half = math.floor(h / 2)
local want = (h % 2 == 0 and half > 0) and half - 1 or half
return h < 30 and vim.go.scrolloff == want`, &ok))
		return ok
	}, 5*time.Second)
}

func TestNotifyIsSnacks(t *testing.T) {
	v := startDistro(t, opts{})
	var got struct {
		Notify bool
		Select bool
	}
	require.NoError(t, v.ExecLua(`
vim.notify("probe")
return { Notify = vim.notify == Snacks.notifier.notify, Select = vim.ui.select == Snacks.picker.select }`, &got))
	assert.True(t, got.Notify)
	assert.True(t, got.Select)
}

func TestDocOpenOnlyForDocs(t *testing.T) {
	v := startDistro(t, opts{})
	got := make(chan string, 4)
	require.NoError(t, v.RegisterHandler("clubmate", func(ev map[string]any) { got <- fmt.Sprint(ev["event"], " ", ev["file"]) }))
	require.NoError(t, v.ExecLua(`package.loaded["clubmate"] = { chan = ... }`, nil, v.ChannelID()))
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, v.Command("ClubmateDocOpen"))
	for _, name := range []string{"a.go", "b.MD", "c.Html"} {
		require.NoError(t, v.Command("edit "+filepath.Join(dir, name)))
		require.NoError(t, v.Command("ClubmateDocOpen"))
	}
	for _, name := range []string{"b.MD", "c.Html"} {
		select {
		case ev := <-got:
			assert.Equal(t, "docOpen "+filepath.Join(dir, name), ev)
		case <-time.After(testutil.Timeout(5 * time.Second)):
			t.Fatal("no docOpen notification")
		}
	}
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
		{"StartsClean", TestStartsClean},
		{"OfflineReadOnly", TestOfflineReadOnly},
		{"LongInstallPath", TestLongInstallPath},
		{"ParsersLoadAndHighlight", TestParsersLoadAndHighlight},
		{"BlinkUsesRust", TestBlinkUsesRust},
		{"CheckhealthClean", TestCheckhealthClean},
	} {
		t.Run(c.name, c.test)
	}
}

func TestLicencesMatchLock(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "THIRD_PARTY_LICENSES.md"))
	require.NoError(t, err)
	licences := string(b)
	f, err := os.Open(filepath.Join("..", "scripts", "nvim-distro.lock"))
	require.NoError(t, err)
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		fields := strings.Fields(s.Text())
		if len(fields) != 5 {
			continue
		}
		heading, ok := map[string]string{
			"plugin":    "### %s %s",
			"parser":    "### %s tree-sitter parser %s",
			"blink-lib": "#### Rust crates in libblink_cmp_fuzzy.dylib (%s %s)",
		}[fields[0]]
		if !ok {
			continue
		}
		want := fmt.Sprintf(heading, fields[1], fields[2])
		assert.True(t, strings.Contains(licences, "\n"+want+"\n"), "THIRD_PARTY_LICENSES.md lacks %q; regenerate with scripts/licenses.sh", want)
	}
	require.NoError(t, s.Err())
}
