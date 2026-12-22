package macui_test

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const paletteRow = "palette#"

func (in *instance) call(v any, id string, args map[string]any) {
	in.t.Helper()
	raw, err := json.Marshal(args)
	require.NoError(in.t, err)
	in.json(v, "command", "run", id, "--args", string(raw))
}

func (in *instance) paletteRows() []element {
	in.t.Helper()
	var rows []element
	for _, e := range in.snapshot().main().elements {
		if strings.HasPrefix(e.ID, paletteRow) {
			rows = append(rows, e)
		}
	}
	slices.SortFunc(rows, func(a, b element) int { return cmp.Compare(a.Frame.Y, b.Frame.Y) })
	return rows
}

func (in *instance) paletteTitles(n int) []string {
	in.t.Helper()
	var titles []string
	for _, row := range in.paletteRows() {
		title, _, _ := strings.Cut(strings.TrimPrefix(row.Label, "#1 | "), " | ")
		titles = append(titles, title)
	}
	return titles[:min(n, len(titles))]
}

func (in *instance) openPalette() {
	in.t.Helper()
	in.key("cmd+k")
	in.eventually("⌘K shows its field with the keys", func() bool {
		s := in.snapshot()
		return s.main().has("palette") && s.key().Responder == "NSTextView"
	})
}

func (in *instance) pickInPalette(text, id string) {
	in.t.Helper()
	in.openPalette()
	in.typed(text)
	in.eventually(text+" selects "+id, func() bool { return hasRole(in.snapshot().main().node(paletteRow+id), "selected") })
	in.key("return")
}

func (in *instance) onScreenWithKeys(activity string) {
	in.t.Helper()
	in.eventually(activity+" shows with the keys", func() bool {
		w := in.snapshot().main()
		return !w.has("palette") && w.screen() == activity && w.mainHasKeys()
	})
}

func TestPaletteOpensEachKindAndRemembersIt(t *testing.T) {
	in := start(t, "macui-palette", "")
	closed := make([]string, 27)
	for i := range closed {
		closed[i] = in.spawnDone(fmt.Sprintf("Harbour map %d", i+1))
		in.cm("command", "run", "agents.close", "session="+closed[i])
	}
	var task struct {
		ID int `json:"id"`
	}
	in.call(&task, "backlog.add", map[string]any{"title": "Rename the invoice"})
	in.cm("command", "run", "backlog.done", fmt.Sprintf("id=%d", task.ID), "owner=test")
	in.cm("command", "run", "wiki.write", "page=guides/deploy.md", "content=# Deploy notes\n\nBody.\n", "summary=seed")
	var board, card struct {
		ID string `json:"id"`
	}
	in.call(&board, "factory.board-new", map[string]any{"template": "development", "repo": in.repo, "base": "main"})
	in.call(&card, "factory.card-add", map[string]any{"board": board.ID, "title": "Garden gate"})
	doc := filepath.Join(in.repo, "docs", "tides.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(doc), 0o755))
	require.NoError(t, os.WriteFile(doc, []byte("# Tides\n"), 0o600))
	require.False(t, in.snapshot().main().has("sessions#"+closed[0]), "the first closed session has no row in the sidebar")

	session, cardPage, page := "agents:session/"+closed[0], "factory:page/card:"+card.ID, "wiki:page/repo/guides/deploy.md"
	taskPage := fmt.Sprintf("backlog:task/%d", task.ID)
	in.pickInPalette("harbour map 1", session)
	in.onScreenWithKeys(session)
	in.pickInPalette("INVO", taskPage)
	in.onScreenWithKeys(taskPage)
	in.pickInPalette("deploy", page)
	in.onScreenWithKeys(page)
	in.pickInPalette("#1", cardPage)
	in.onScreenWithKeys(cardPage)
	docRow := "docs:file/" + in.canonical(doc)
	in.pickInPalette("tides", docRow)
	in.eventually("the doc shows in the popup with the keys", func() bool {
		s := in.snapshot()
		return !s.main().has("palette") && s.key().Focus == "doc"
	})

	in.openPalette()
	in.typed("1")
	in.eventually("the number puts the card and then the task on top", func() bool {
		rows := in.paletteRows()
		return len(rows) > 2 && rows[0].ID == paletteRow+cardPage && rows[1].ID == paletteRow+taskPage
	})
	in.key("delete")
	recents := []string{"Deploy notes", "Rename the invoice", "Harbour map 1"}
	in.eventually("the empty field shows what was opened, without the card and the doc on the screen", func() bool { return slices.Equal(in.paletteTitles(3), recents) })
	in.key("esc", "esc")

	in.restart()
	in.cm("command", "run", "wiki.delete", "page=guides/deploy.md")
	in.key("cmd+1")
	in.eventually("Agents is in front", func() bool { return strings.HasPrefix(in.snapshot().main().screen(), "agents:") })
	after := []string{"Garden gate", "tides.md", "Rename the invoice"}
	in.openPalette()
	in.eventually("after a restart the deleted page is gone and the card that was left is first", func() bool { return slices.Equal(in.paletteTitles(3), after) })
	in.key("esc")

	in.openPalette()
	in.typed("zq zq")
	in.eventually("with nothing found the search row is selected", func() bool { return hasRole(in.snapshot().main().node(paletteRow+"search"), "selected") })
	in.key("return")
	in.eventually("the sidebar search of Agents has the text and the keys", func() bool {
		s := in.snapshot()
		n := in.sdui("search")
		return !s.main().has("palette") && n != nil && n.Props["value"] == "zq zq" && s.key().Focus == "search"
	})
}

func (in *instance) canonical(path string) string {
	in.t.Helper()
	real, err := filepath.EvalSymlinks(path)
	require.NoError(in.t, err)
	return real
}

func TestPaletteKeysFollowTheScreenAndARebind(t *testing.T) {
	in := start(t, "macui-palette-keys", "", "-NSTreatUnknownArgumentsAsOpen", "NO", "-shortcutOverrides", `{ "app.toggle-sidebar" = ("cmd+shift+y"); }`)
	side := func(text, title string) string {
		in.openPalette()
		in.typed(text)
		var side string
		in.eventually(text+" finds "+title, func() bool {
			for _, row := range in.paletteRows() {
				if name, rest, _ := strings.Cut(row.Label, " | "); name == title {
					side = rest
					return true
				}
			}
			return false
		})
		in.key("esc")
		in.eventually("esc closes ⌘K", func() bool { return !in.snapshot().main().has("palette") })
		return side
	}
	assert.Equal(t, "⇧⌘Y", side(">toggle side", "Toggle sidebar"))
	assert.Equal(t, "Keep Awake", side(">turn off", "Turn off Keep Awake"))
	in.key("cmd+1")
	assert.Equal(t, "Backlog", side(">new back", "New backlog task"))
	in.focusPlugin("backlog", "backlog.sidebar")
	assert.Equal(t, "⌘N", side(">new back", "New backlog task"))
}

func (in *instance) recentTitles(what string, want ...string) {
	in.t.Helper()
	in.openPalette()
	in.eventually(what, func() bool { return slices.Equal(in.paletteTitles(len(want)), want) })
	in.key("esc")
	in.eventually("esc closes ⌘K", func() bool { return !in.snapshot().main().has("palette") })
}

func TestPaletteRecentsAreOnlyWhatTheUserOpened(t *testing.T) {
	in := start(t, "macui-palette-recents", "")
	in.cm("command", "run", "wiki.write", "page=guides/deploy.md", "content=# Deploy notes\n\nBody.\n", "summary=seed")
	var board, card struct {
		ID string `json:"id"`
	}
	in.call(&board, "factory.board-new", map[string]any{"template": "development", "repo": in.repo, "base": "main"})
	in.call(&card, "factory.card-add", map[string]any{"board": board.ID, "title": "Garden gate"})
	lead := in.spawnDone("Harbour lead")
	in.spawnDone("Harbour second")
	in.spawnDone("Harbour third")

	in.pickInPalette("deploy", "wiki:page/repo/guides/deploy.md")
	in.onScreenWithKeys("wiki:page/repo/guides/deploy.md")
	in.pickInPalette("harbour lead", "agents:session/"+lead)
	in.onScreenWithKeys("agents:session/" + lead)
	in.cm("command", "run", "ui.focus", "section=agents", "slot=agents.sidebar")
	in.key("j", "j", "k", "j")
	in.recentTitles("steps in the sidebar open nothing", "Deploy notes", "New terminal")

	in.focusPlugin("factory", "factory.sidebar")
	in.cm("ui", "click", "pages#board:"+board.ID)
	in.eventually("the board shows", func() bool { return in.snapshot().main().screen() == "factory:page/board:"+board.ID })
	in.key("tab", "j", "l", "h")
	require.True(t, in.snapshot().main().mainHasKeys())
	in.recentTitles("the board's cursor opens nothing", "Harbour lead", "Deploy notes", "New terminal")
	in.cm("ui", "click", board.ID+"/board#"+card.ID)
	in.onScreen("factory:page/card:" + card.ID)
	in.key("cmd+1")

	in.cm("plugin", "disable", "wiki")
	in.recentTitles("a page of a plugin that is off is hidden", "Garden gate", "New terminal")
	in.pickInPalette("garden", "factory:page/card:"+card.ID)
	in.onScreen("factory:page/card:" + card.ID)
	in.cm("plugin", "enable", "wiki")
	in.key("cmd+1")
	in.recentTitles("it comes back with its plugin", "Garden gate", "Deploy notes", "New terminal")

	in.stopNvims()
	in.cm("core", "stop")
	core := in.command("core", "start")
	core.Env = append(core.Env, "CLUBMATE_WIKI_DIR="+in.dir+"/wiki", "CLUBMATE_HOME_WORKSPACE_DIR="+in.dir+"/home", "CLUBMATE_AGENTS_COMMAND="+filepath.Join(root, "build", "mac-ui", "fakeagent"))
	require.NoError(t, core.Run())
	in.relaunch()
	in.key("cmd+1")
	in.recentTitles("a core restart keeps them", "Garden gate", "Deploy notes", "New terminal")
}

func (in *instance) onScreen(activity string) {
	in.t.Helper()
	in.eventually(activity+" shows", func() bool { return in.snapshot().main().screen() == activity })
}
