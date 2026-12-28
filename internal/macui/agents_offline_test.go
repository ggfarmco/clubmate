package macui_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAgentsNewFromKeptScreens(t *testing.T) {
	for _, name := range []string{"workspace", "folder"} {
		t.Run(name, func(t *testing.T) {
			in := start(t, "macui-new-"+name, "")
			require.NotEmpty(t, in.workspace)
			in.focusPlugin("agents", "agents.sidebar")
			in.eventually("the Agents list is live", func() bool {
				list := in.snapshot().main().node("screen:agents.sidebar")
				return list != nil && strings.Contains(list.Label, "live")
			})
			// The live list precedes the background index. Wait for the two
			// persisted forms without opening either of them.
			in.eventually("both New forms are on disk", func() bool {
				db := filepath.Join(in.dir, "state", "client", "screens.db")
				out, err := exec.Command("sqlite3", "-readonly", db, `SELECT count(*) FROM screens WHERE json_extract(key, '$[2]')='agents.new'`).Output()
				return err == nil && strings.TrimSpace(string(out)) == "2"
			})
			in.cm("ui", "present", "core.cut")
			in.eventually("the list shows its copy", func() bool {
				list := in.snapshot().main().node("screen:agents.sidebar")
				return list != nil && strings.Contains(list.Label, "copy")
			})
			if name == "folder" {
				in.key("cmd+k")
				in.eventually("the palette opens", func() bool { return in.snapshot().main().has("palette") })
				for _, k := range []string{"n", "e", "w", "space", "s", "e", "s", "s", "i", "o", "n", "space", "i", "n"} {
					in.key(k)
				}
				id := "palette#folder:newSession:" + in.repo
				in.eventually("the folder has New session", func() bool { return in.snapshot().main().has(id) })
				in.pointer("click", id)
			} else {
				in.key("cmd+n")
			}
			in.eventually("New has its composer offline", func() bool { return in.snapshot().key().has("start.attach") })
		})
	}
}

func TestAsideFromAgentMessage(t *testing.T) {
	in := start(t, "macui-quote", asideScript)
	require.NotEmpty(t, in.workspace)
	in.focusPlugin("agents", "agents.sidebar")
	parent := in.doneWithOpenItems("Tell me about lists")
	in.eventually("the last answer is visible", func() bool {
		return in.snapshot().main().find(func(e element) bool { return strings.HasPrefix(e.ID, parent+"/msg/agent/") }) != nil
	})
	before := in.sessions()
	in.pointer("click", parent+"/composer")
	in.key("cmd+\\")
	child := in.added(before)
	in.eventually("the side chat opens beside the parent", func() bool {
		w := in.snapshot().main()
		return w.has(parent+"/composer") && w.has(child.ID+"/forked") && focusedSession(w) == child.ID
	})
}

func TestLinkedNewAfterReconnect(t *testing.T) {
	for _, mode := range []string{"key", "palette"} {
		t.Run(mode, func(t *testing.T) {
			in := start(t, "macui-linked-"+mode, "")
			require.NotEmpty(t, in.workspace)
			in.focusPlugin("agents", "agents.sidebar")
			before := in.sessions()
			in.cm("agent", "spawn", "--branch", "one", "linked")
			s := in.added(before)
			require.NotEmpty(t, s.Worktree)
			require.NotEqual(t, in.repo, s.Worktree)
			in.show(s.ID)
			in.eventually("linked session opens", func() bool { return in.snapshot().main().has(s.ID + "/composer") })
			db := filepath.Join(in.dir, "state", "client", "screens.db")
			in.eventually("linked New cached", func() bool {
				out, err := exec.Command("sqlite3", "-readonly", db, `SELECT key FROM screens WHERE json_extract(key,'$[2]')='agents.new'`).Output()
				return err == nil && strings.Contains(strings.ReplaceAll(string(out), `\/`, "/"), s.Worktree)
			})
			in.cm("ui", "present", "core.cut")
			in.eventually("offline", func() bool {
				list := in.snapshot().main().node("screen:agents.sidebar")
				return list != nil && strings.Contains(list.Label, "copy")
			})
			if mode == "palette" {
				in.key("cmd+k")
				in.eventually("palette", func() bool { return in.snapshot().main().has("palette") })
				for _, k := range []string{"n", "e", "w", "space", "s", "e", "s", "s", "i", "o", "n", "space", "i", "n"} {
					in.key(k)
				}
				id := "palette#folder:newSession:" + s.Worktree
				in.eventually("linked target", func() bool { return in.snapshot().main().has(id) })
				in.pointer("click", id)
			} else {
				in.key("cmd+n")
			}
			in.eventually("New", func() bool { return in.snapshot().key().has("start.attach") })
			in.pointer("click", "start")
			in.key("h", "i", "cmd+return")
			in.eventually("queued for linked worktree", func() bool {
				out, err := exec.Command("sqlite3", "-readonly", filepath.Join(in.dir, "state", "client", "kept.db"), `SELECT json_extract(body, '$.act.value.root') FROM queue WHERE json_extract(body, '$.act.action')='start'`).Output()
				return err == nil && strings.TrimSpace(string(out)) == s.Worktree
			})
			in.cm("ui", "present", "core.cut", "--hide")
			started := in.added(append(before, s))
			require.Equal(t, s.Worktree, started.Worktree)
		})
	}
}

func TestSessionSearchAndOpen(t *testing.T) {
	in := start(t, "macui-find", "")
	require.NotEmpty(t, in.workspace)
	in.focusPlugin("agents", "agents.sidebar")
	a := in.doneWithOpenItems("violet")
	b := in.doneWithOpenItems("yellow")
	in.eventually("second chat", func() bool { return in.snapshot().main().has(b + "/composer") })
	in.pointer("click", "search")
	in.key("v", "i", "o", "l", "e", "t")
	in.eventually("find first", func() bool { return in.snapshot().main().has("searchResults#" + a) })
	in.pointer("click", "searchResults#"+a)
	in.eventually("open and clear", func() bool { w := in.snapshot().main(); return w.has(a+"/composer") && !w.has("searchResults#"+a) })
}

func TestOpenAnswersAcrossSessions(t *testing.T) {
	in := start(t, "macui-two-answers", "")
	require.NotEmpty(t, in.workspace)
	in.focusPlugin("agents", "agents.sidebar")
	a := in.doneWithOpenItems("violet")
	b := in.doneWithOpenItems("yellow")
	in.key("opt+o")
	for _, id := range []string{b, a} {
		q := id + "/open/oi-1"
		in.eventually("question", func() bool { return in.snapshot().main().has(q+"#question") || in.snapshot().main().has(q+"#Global") })
		if !in.snapshot().main().has(q + "#Global") {
			in.pointer("click", q+"#question")
		}
		in.eventually("option", func() bool { return in.snapshot().main().has(q + "#Global") })
		in.pointer("click", q+"#Global")
	}
	in.pointer("click", "openQueue/send")
	in.eventually("both answers accepted", func() bool {
		var sessions []struct {
			ID        string
			OpenCount int
		}
		in.json(&sessions, "command", "run", "agents.sessions")
		answered := 0
		for _, s := range sessions {
			if (s.ID == a || s.ID == b) && s.OpenCount == 2 {
				answered++
			}
		}
		return answered == 2
	})
}

func TestCleanupPaletteAndCancel(t *testing.T) {
	in := start(t, "macui-cleanup", "")
	require.NotEmpty(t, in.workspace)
	linked := in.worktree(in.repo, "disposable", "2026-11-03T10:00:00")
	in.focusPlugin("agents", "agents.sidebar")
	open := func() {
		in.key("cmd+k")
		in.eventually("palette", func() bool { return in.snapshot().main().has("palette") })
		for _, k := range []string{"c", "l", "e", "a", "n", "space", "u", "p"} {
			in.key(k)
		}
		id := "palette#folder:cleanUp:" + in.repo
		in.eventually("cleanup target", func() bool { return in.snapshot().main().has(id) })
		in.pointer("click", id)
		in.eventually("cleanup sheet", func() bool { return in.snapshot().key().has("cleanupSheet/cancel") })
	}
	open()
	in.pointer("click", "cleanupSheet/tick/"+linked)
	in.pointer("click", "cleanupSheet/cancel")
	in.eventually("dismiss", func() bool { return !in.snapshot().key().has("cleanupSheet/cancel") })
	require.DirExists(t, linked)
	open()
	in.pointer("click", "cleanupSheet/tick/"+linked)
	in.eventually("one checked", func() bool {
		button := in.snapshot().key().node("cleanupSheet/remove")
		return button != nil && strings.Contains(button.Label, "1")
	})
	in.pointer("click", "cleanupSheet/remove")
	in.eventually("removed selected checkout", func() bool { _, err := os.Stat(linked); return os.IsNotExist(err) })
	require.DirExists(t, in.repo)
}

func TestOpenDeleteAfterAutoAdvance(t *testing.T) {
	for _, pick := range []string{"Per workspace", "Global"} {
		t.Run(pick, func(t *testing.T) {
			in := start(t, "macui-open-delete", "")
			require.NotEmpty(t, in.workspace)
			in.focusPlugin("agents", "agents.sidebar")
			sid := in.doneWithOpenItems("Choose scope")
			items := func() string {
				var queue []struct {
					Session string
					Items   []struct{ ID string }
				}
				in.json(&queue, "command", "run", "agents.open-queue")
				var ids []string
				for _, row := range queue {
					if row.Session == sid {
						for _, item := range row.Items {
							ids = append(ids, item.ID)
						}
					}
				}
				return strings.Join(ids, ",")
			}
			require.Equal(t, "oi-1,oi-2,oi-3", items())
			first, second := sid+"/open/oi-1#", sid+"/open/oi-2#"
			in.key("opt+o")
			in.eventually("open queue", func() bool {
				w := in.snapshot().main()
				return w.has("openQueue/send") && (w.has(first+"question") || w.has(first+pick))
			})
			expand := func() {
				if !in.snapshot().main().has(first + pick) {
					in.pointer("click", first+"question")
				}
				in.eventually("first answer visible", func() bool { return in.snapshot().main().has(first + pick) })
			}
			expand()
			in.pointer("click", first+pick)
			in.eventually("second question expanded", func() bool {
				w := in.snapshot().main()
				return w.has(first+"question") && w.has(second+"Fast") && w.has(second+"Slow")
			})
			in.key("delete")
			var remaining string
			in.eventually("Delete removes one item", func() bool { remaining = items(); return remaining != "oi-1,oi-2,oi-3" })
			require.Equal(t, "oi-1,oi-3", remaining)
			in.eventually("second question gone", func() bool {
				w := in.snapshot().main()
				return !w.has(second+"Fast") && !w.has(second+"question") && (w.has(first+"question") || w.has(first+pick))
			})
			expand()
			require.True(t, in.selected(first+pick), "the first answer must survive Delete")
			in.pointer("click", "openQueue/send")
			in.eventually("only the offer remains", func() bool { return items() == "oi-3" })
		})
	}
}
