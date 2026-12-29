package macui_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFactoryNewCardOverBoard(t *testing.T) {
	in := start(t, "macui-idea", "")
	in.cm("command", "run", "factory.board-new", "template=development", "title=Another", "repo="+in.repo)
	var b struct{ ID string }
	in.json(&b, "command", "run", "factory.board-new", "template=development", "title=Workshop", "repo="+in.repo)
	require.NotEmpty(t, b.ID)
	in.focusPlugin("factory", "factory.sidebar")
	in.eventually("Factory starts on Needs you", func() bool { return in.shows("factory:page/needs") && in.selected("needs#needs") })
	in.pointer("click", "boards#"+b.ID)
	board := "factory:page/board:" + b.ID
	back := func() bool { s := in.snapshot(); return s.main().screen() == board && s.kind("sheet") == nil }
	in.eventually("the board opens", back)
	open := func() {
		in.pointer("click", "plus")
		in.eventually("New card opens over the board", func() bool {
			s := in.snapshot()
			return s.main().screen() == board && s.kind("sheet") != nil && s.kind("sheet").has("idea/add")
		})
	}
	open()
	in.key("esc")
	in.eventually("Esc returns to the board", back)
	open()
	in.key("esc")
	in.eventually("Esc returns again", back)
	in.focusPlugin("backlog", "backlog.sidebar")
	in.focusPlugin("factory", "factory.sidebar")
	in.eventually("returning to Factory keeps the sheet closed", back)
	open()
	in.pointer("click", "text")
	in.key("a", "d", "w", "x")
	in.cm("ui", "present", "core.cut")
	in.eventually("the open sheet explains why submission is blocked", func() bool {
		return in.snapshot().kind("sheet").has("screen.offline")
	})
	in.key("cmd+return")
	in.cm("ui", "present", "core.cut", "--hide")
	in.eventually("the sheet is ready for an explicit press", func() bool {
		w := in.snapshot().kind("sheet")
		return w.has("idea/add") && !w.has("screen.offline")
	})
	in.pointer("click", "idea/add")
	in.eventually("Add card closes the sheet", func() bool { return in.snapshot().kind("sheet") == nil })
	var result []struct{ Title string }
	in.json(&result, "command", "run", "factory.cards", "board="+b.ID)
	require.Len(t, result, 1)
	require.Equal(t, "adwx", result[0].Title)
}

func TestFactoryBoardTiles(t *testing.T) {
	in := start(t, "macui-board-tiles", "")
	var board struct{ ID string }
	in.json(&board, "command", "run", "factory.board-new", "template=development", "title=Product", "repo="+in.repo)
	require.NotEmpty(t, board.ID)
	var ids []string
	for _, title := range []string{"Morning blue", "Evening gold"} {
		var card struct{ ID string }
		in.json(&card, "command", "run", "factory.card-add", "board="+board.ID, "title="+title, "text="+title)
		require.NotEmpty(t, card.ID)
		ids = append(ids, card.ID)
	}
	in.focusPlugin("factory", "factory.sidebar")
	row := "boards#" + board.ID
	in.eventually("Product appears", func() bool { return in.snapshot().main().has(row) })
	in.pointer("click", row)
	tile := board.ID + "/board#"
	both := func() bool {
		w := in.snapshot().main()
		return w.has(tile+ids[0]) && w.has(tile+ids[1])
	}
	in.eventually("both tiles appear", both)
	for _, id := range ids {
		in.pointer("click", tile+id)
		link := "card:" + id + "/pages#board:" + board.ID
		in.eventually("the selected card opens", func() bool { return in.snapshot().main().has(link) })
		in.pointer("click", link)
		in.eventually("both tiles return", both)
	}
}

func TestFactoryThreadKeys(t *testing.T) {
	in := start(t, "macui-thread", "")
	var board, card struct{ ID string }
	in.json(&board, "command", "run", "factory.board-new", "template=development", "title=Product", "repo="+in.repo)
	require.NotEmpty(t, board.ID)
	in.json(&card, "command", "run", "factory.card-add", "board="+board.ID, "title=Violet", "text=Violet")
	require.NotEmpty(t, card.ID)
	in.focusPlugin("factory", "factory.sidebar")
	row, tile := "boards#"+board.ID, board.ID+"/board#"+card.ID
	in.eventually("Product appears", func() bool { return in.snapshot().main().has(row) })
	in.pointer("click", row)
	in.eventually("Violet appears", func() bool { return in.snapshot().main().has(tile) })
	in.pointer("click", tile)
	for _, page := range []string{"card:", "timeline:"} {
		post := page + card.ID + "/post"
		folded := func() bool {
			w := in.snapshot().main()
			return w.has(post) && !w.has(post+"/text")
		}
		in.eventually("the thread is folded on "+page, folded)
		for _, key := range []string{"t", "shift+2"} {
			in.key(key)
			in.eventually(key+" focuses the thread on "+page, func() bool {
				w := in.snapshot().key()
				return w != nil && w.Focus == post+"/text" && w.has(post+"/send")
			})
			in.key("a", "d", "w", "x", "esc")
			in.eventually("Escape returns to "+page, folded)
		}
		if page == "card:" {
			in.key("f")
		}
	}
}

// A gate names two documents. Each opens over the same gate, and Esc and the
// keys of the card page keep their place.
func TestFactoryGateDocuments(t *testing.T) {
	in := start(t, "macui-gate", `{"resume": true, "prompt": [{"sleep": 120000}]}`)
	docs := make([]string, 2)
	for i, name := range []string{"one.md", "two.md"} {
		docs[i] = filepath.Join(in.repo, name)
		require.NoError(t, os.WriteFile(docs[i], []byte("# Document "+name+"\n"), 0o600))
	}
	var board, card struct{ ID string }
	in.json(&board, "command", "run", "factory.board-new", "template=development", "title=Product", "repo="+in.repo)
	for name, role := range map[string]string{"Ana": "Analyst", "Archie": "Architect", "Devi": "Developer", "Quinn": "QA", "Sam": "Security"} {
		in.cm("command", "run", "factory.agent-write", "name="+name, "roles="+role, "instructions=x")
	}
	in.cm("command", "run", "factory.board-on", "board="+board.ID)
	in.json(&card, "command", "run", "factory.idea", "text=Two documents", "board="+board.ID, "talk=true")
	run := func(step, id string, args map[string]any) {
		var session string
		in.eventually(step+" works", func() bool {
			var list []struct {
				ID, Kind string
				Card     struct{ Step string }
			}
			in.json(&list, "command", "run", "agents.sessions")
			for _, s := range list {
				if s.Kind != "card" && s.Card.Step == step {
					session = s.ID
				}
			}
			return session != ""
		})
		args["card"] = card.ID
		data, err := json.Marshal(args)
		require.NoError(t, err)
		cmd := in.command("command", "run", id, "--agent", "--args", string(data))
		cmd.Env = append(cmd.Env, "CLUBMATE_AGENT_SESSION="+session)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	run("analyst", "factory.card-write", map[string]any{"text": "Body", "conditions": []string{"architecture"}})
	run("analyst", "factory.step-done", map[string]any{"next": "architect", "notes": "Ready."})
	run("architect", "factory.step-done", map[string]any{"next": "dev", "notes": "Read.", "docs": []map[string]string{
		{"path": docs[0], "kind": "design", "name": "One"}, {"path": docs[1], "kind": "design", "name": "Two"},
	}})

	in.focusPlugin("factory", "factory.sidebar")
	click := func(what string, match func(element) bool) {
		var id string
		in.eventually(what+" is there", func() bool {
			e := in.snapshot().main().find(match)
			if e != nil {
				id = e.ID
			}
			return e != nil
		})
		in.pointer("click", id)
	}
	page := func(route string) bool { return strings.Contains(in.snapshot().main().screen(), "page/"+route+":") }
	document := func(name string) func() bool {
		return func() bool {
			e := in.snapshot().main().node("screen:docs.popup")
			return name == "" && e == nil || name != "" && e != nil && strings.Contains(e.Label, name)
		}
	}
	click("the gate", func(e element) bool { return e.Label == "Decide" })
	in.eventually("the gate opens", func() bool { return page("gate") })
	for i, name := range []string{"one.md", "two.md"} {
		click(name, func(e element) bool { return strings.HasSuffix(e.ID, "/list#"+strconv.Itoa(i)) })
		in.eventually(name+" opens", document(name))
		in.key("esc")
		in.eventually("Esc closes "+name, document(""))
		require.True(t, page("gate"), "Esc went to the page under the document")
	}
	in.key("cmd+[")
	in.eventually("Back opens the card", func() bool { return page("card") })
	selected := func(name string) func() bool {
		return func() bool {
			return in.snapshot().main().find(func(e element) bool {
				return strings.Contains(e.ID, "/files#") && strings.Contains(e.Role, "selected") && strings.HasSuffix(e.Label, name)
			}) != nil
		}
	}
	for _, name := range []string{"One", "Two"} {
		in.key("j")
		in.eventually("the cursor is on "+name, selected(name))
	}
	in.key("return")
	in.eventually("Two opens from the keys", document("Two"))
}
