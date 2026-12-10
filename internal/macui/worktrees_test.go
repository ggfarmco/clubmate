package macui_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func gitIn(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t"}, args...)...)
	cmd.Env = append(cleanEnv(), env...)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
	return strings.TrimSpace(string(out))
}

func (in *instance) newRepo(name string) string {
	in.t.Helper()
	repo := filepath.Join(filepath.Dir(in.repo), name)
	require.NoError(in.t, os.MkdirAll(repo, 0o755))
	gitIn(in.t, repo, nil, "init", "-q", "-b", "main")
	gitIn(in.t, repo, nil, "commit", "-q", "--allow-empty", "-m", "init")
	return repo
}

func (in *instance) worktree(repo, branch, date string) string {
	in.t.Helper()
	path := filepath.Join(filepath.Dir(in.repo), "wt", filepath.Base(repo)+"-"+branch)
	gitIn(in.t, repo, nil, "worktree", "add", "-q", "-b", branch, path)
	gitIn(in.t, path, []string{"GIT_AUTHOR_DATE=" + date, "GIT_COMMITTER_DATE=" + date}, "commit", "-q", "--allow-empty", "-m", branch)
	return path
}

func (in *instance) folders() []string {
	in.t.Helper()
	var list []struct {
		ID      string `json:"id"`
		Folders []struct {
			Path string `json:"path"`
		} `json:"folders"`
	}
	in.json(&list, "workspace", "list")
	for _, w := range list {
		if w.ID == in.workspace {
			out := make([]string, 0, len(w.Folders))
			for _, f := range w.Folders {
				out = append(out, f.Path)
			}
			return out
		}
	}
	return nil
}

func (in *instance) sheet() *window {
	in.t.Helper()
	return in.snapshot().kind("sheet")
}

func TestFolderRowMenuActions(t *testing.T) {
	app := start(t, "macui-wt-folder-menu", "")
	side := app.worktree(app.repo, "side", "2026-11-03T10:00:00")
	app.focusPlugin("agents", "agents.sidebar")
	app.idleSession("Hello")
	app.cm("command", "run", "agents.new", "prompt=Hello", "worktree="+side)
	row := "sessions#wt:" + app.repo
	choose := func(in *instance, entry string) {
		in.t.Helper()
		in.eventually("the folder has its row", func() bool { return in.snapshot().main().has(row) })
		_, _ = in.run("--json", "ui", "menu", row, entry, "--context")
	}

	t.Run("Switch branch… opens the folder's branch picker", func(t *testing.T) {
		in := app.at(t)
		choose(in, "Switch branch…")
		in.eventually("the branch picker opens", func() bool { return in.statusBar("picker") == "Switch repo to branch" })
		in.key("esc")
		in.eventually("esc closes the picker", func() bool { return !in.snapshot().main().has("picker") })
	})
	t.Run("New worktree… asks for the branch of this folder", func(t *testing.T) {
		in := app.at(t)
		choose(in, "New worktree…")
		var p *element
		in.eventually("the New Worktree dialog shows", func() bool {
			p = in.sheet().node("prompt")
			return p != nil
		})
		assert.Equal(t, "New Worktree", p.Label)
	})
}

func TestNewFolderNote(t *testing.T) {
	in := start(t, "macui-wt-new-folder", "")
	ext := in.newRepo("ext")
	in.focusPlugin("agents", "agents.sidebar")
	session := in.idleSession("Hello")
	in.cm("command", "run", "agents.afk", "session="+session, "on=true")
	in.connect(session, ext)
	in.eventually("the status line names the folder AFK added", func() bool {
		return in.statusBar("statusbar.folders") == "New folder ext · added while you were away"
	})
	in.pointer("click", "statusbar.folders.seen")
	in.eventually("Seen clears the note", func() bool { return !in.snapshot().main().has("statusbar.folders") })
	var list []struct {
		ID      string `json:"id"`
		Folders []struct {
			Path string `json:"path"`
			Seen bool   `json:"seen"`
		} `json:"folders"`
	}
	in.eventually("the folder is seen", func() bool {
		in.json(&list, "workspace", "list")
		for _, w := range list {
			for _, f := range w.Folders {
				if w.ID == in.workspace && f.Path == ext {
					return f.Seen
				}
			}
		}
		return false
	})
}

func TestFolderListOpensFromTheDock(t *testing.T) {
	in := start(t, "macui-wt-folder-list", "")
	ext := in.newRepo("ext")
	in.focusPlugin("agents", "agents.sidebar")
	session := in.idleSession("Hello")
	in.cm("command", "run", "agents.afk", "session="+session, "on=true")
	in.connect(session, ext)
	home, row, item := filepath.Base(in.repo), "sessions#wt:"+ext, "folders.list#wt:"+ext
	list := func(what string, check func(w *window) bool) {
		t.Helper()
		in.eventually(what, func() bool {
			w := in.snapshot().kind("popover")
			return w != nil && w.has("folders.title") && check(w)
		})
	}
	labelled := func(want string) func(w *window) bool {
		return func(w *window) bool { return w.has(item) && w.node(item).Label == want }
	}
	closed := func(what string) {
		t.Helper()
		in.eventually(what, func() bool { return in.snapshot().kind("popover") == nil })
	}

	in.pointer("click", "statusbar.folders.show")
	list("the note opens the list with the new folder", labelled("ext · new"))
	in.key("esc")
	closed("⎋ closes the list")
	in.pointer("click", "statusbar.folders.seen")
	in.cm("command", "run", "agents.new", "prompt=Hello", "worktree="+ext)
	in.eventually("the groups name their folder", func() bool {
		w := in.snapshot().main()
		return w.has(row) && w.node(row).Label == "ext · main" && w.node("sessions#wt:"+in.repo).Label == home+" · main"
	})

	in.focusPlugin("backlog", "backlog.sidebar")
	in.pointer("click", "dock.folders")
	list("Seen cleared new and the session is counted", labelled("ext · 1"))
	in.key("j", "return")
	in.eventually("↩ puts the tree cursor on the folder's group in Agents", func() bool {
		e := in.snapshot().main().node(row)
		return in.selected("dock#agents") && e != nil && slices.Contains(strings.Fields(e.Role), "focused")
	})

	in.key("ctrl+cmd+s")
	in.eventually("the dock goes with the sidebar", func() bool { return !in.snapshot().main().has("dock.folders") })
	require.NoError(t, os.Rename(ext, ext+"-moved"))
	in.key("cmd+k")
	in.eventually("the palette has the keys", func() bool { return in.snapshot().key().Responder == "NSTextView" })
	in.key(append(strings.Split("folders", ""), "return")...)
	list("⌘K opens the list without the dock, and a folder gone from the disk is missing", labelled("ext · missing · 1"))
	_, _ = in.run("--json", "ui", "menu", item, "Remove from "+home+"…", "--context")
	in.eventually("the folder's menu opens the Remove folder sheet", func() bool { return in.sheet() != nil })
}

func (in *instance) tryAs(caller string, args ...string) (string, error) {
	cmd := exec.Command(in.cli, args...)
	cmd.Env = append(cleanEnv(), "CLUBMATE_STATE_DIR="+in.dir+"/state", "CLUBMATE_RUNTIME_DIR="+in.dir+"/run", "CLUBMATE_WORKSPACE_ID="+in.workspace, "CLUBMATE_AGENT_SESSION="+caller)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (in *instance) runAs(caller string, args ...string) string {
	in.t.Helper()
	out, err := in.tryAs(caller, args...)
	require.NoError(in.t, err, "cm %s as %s: %s", strings.Join(args, " "), caller, out)
	return out
}

func (in *instance) connect(caller string, repos ...string) {
	in.t.Helper()
	list := make([]map[string]string, 0, len(repos))
	for _, r := range repos {
		list = append(list, map[string]string{"path": r, "reason": "needs it", "landsBy": "merge", "source": "test"})
	}
	data, err := json.Marshal(map[string]any{"repos": list})
	require.NoError(in.t, err)
	in.runAs(caller, "command", "run", "--agent", "agents.connect-repo", "--args", string(data))
}

func (in *instance) idleSession(prompt string) string {
	in.t.Helper()
	var spawned struct {
		Session string `json:"session"`
	}
	in.json(&spawned, "agent", "spawn", prompt)
	in.eventually("the session's turn ends", func() bool {
		for _, s := range in.sessions() {
			if s.ID == spawned.Session {
				return s.Status != "running" && s.Status != "starting"
			}
		}
		return false
	})
	in.show(spawned.Session)
	return spawned.Session
}

func TestAFKFolderRemoveSheet(t *testing.T) {
	in := start(t, "macui-wt-afk", "")
	ext := in.newRepo("ext")
	in.focusPlugin("agents", "agents.sidebar")
	session := in.idleSession("Hello")
	in.cm("command", "run", "agents.afk", "session="+session, "on=true")
	in.connect(session, ext)
	in.eventually("an AFK connect adds the folder by itself", func() bool { return len(in.folders()) == 2 })
	button := session + "/folderRemove/" + ext
	in.eventually("the AFK row offers Remove from repo…", func() bool {
		e := in.snapshot().main().node(button)
		return e != nil && e.Label == "Remove from repo…"
	})
	ask := func() {
		in.pointer("click", button)
		in.eventually("Remove from repo… opens the Remove folder sheet", func() bool {
			w := in.sheet()
			return w != nil && w.Key && w.has("folderSheet/remove")
		})
	}
	closed := func() bool { return in.sheet() == nil }

	ask()
	in.key("esc")
	in.eventually("esc closes the sheet", closed)
	assert.Len(t, in.folders(), 2)
	ask()
	in.pointer("click", "folderSheet/cancel")
	in.eventually("Cancel closes the sheet", closed)
	assert.Len(t, in.folders(), 2)
	assert.True(t, in.snapshot().main().has(button), "the folder stays, so the row still offers to remove it")
}

func TestConnectCardAndComposer(t *testing.T) {
	app := start(t, "macui-wt-connect", "")
	app.focusPlugin("agents", "agents.sidebar")
	cardRows := func(in *instance, names ...string) []element {
		var out []element
		for _, e := range in.snapshot().main().elements {
			if strings.Contains(e.ID, "/connect/") && strings.Contains(e.ID, "#") && slices.Contains(names, e.Label) {
				out = append(out, e)
			}
		}
		return out
	}
	roles := func(rows []element, role string) int {
		n := 0
		for _, r := range rows {
			if slices.Contains(strings.Fields(r.Role), role) {
				n++
			}
		}
		return n
	}
	sent := func(in *instance, session, text string) {
		in.t.Helper()
		in.eventually("the prompt reaches the session as "+text, func() bool {
			return strings.Contains(in.cm("--json", "command", "run", "agents.transcript", "session="+session), text)
		})
	}

	t.Run("a click on the composer takes the keys from the card", func(t *testing.T) {
		in := app.at(t)
		session := in.idleSession("Hello")
		in.connect(session, in.newRepo("conn-a"), in.newRepo("conn-b"))
		in.eventually("the card shows and takes the keys", func() bool {
			rows := cardRows(in, "conn-a", "conn-b")
			return len(rows) == 2 && roles(rows, "focused") == 1
		})
		in.pointer("click", session+"/composer/0")
		in.eventually("the card lets go", func() bool { return roles(cardRows(in, "conn-a", "conn-b"), "focused") == 0 })
		in.focusIn(session)
		in.key("a", "l", "p", "h", "a", "space", "b", "e", "t", "a")
		assert.Equal(t, 2, roles(cardRows(in, "conn-a", "conn-b"), "selected"), "space must not untick a repo")
		in.key("return")
		sent(in, session, "alpha beta")
	})
	t.Run("a card arriving while a draft is typed leaves the caret in the composer", func(t *testing.T) {
		in := app.at(t)
		session := in.idleSession("Hi again")
		in.key("--focus", session+"/composer/0", "d", "r", "a", "f", "t")
		in.focusIn(session)
		in.connect(session, in.newRepo("conn-c"), in.newRepo("conn-d"))
		in.eventually("the card shows", func() bool { return len(cardRows(in, "conn-c", "conn-d")) == 2 })
		testutil.Never(t, func() bool {
			return focusedSession(in.snapshot().key()) != session || roles(cardRows(in, "conn-c", "conn-d"), "focused") != 0
		}, 500*time.Millisecond)
		in.key("space", "m", "o", "r", "e", "return")
		sent(in, session, "draft more")
		assert.Equal(t, 2, roles(cardRows(in, "conn-c", "conn-d"), "selected"))
	})
}

func TestArchiveTaskFromTheRowMenu(t *testing.T) {
	in := start(t, "macui-wt-archive", "")
	in.focusPlugin("agents", "agents.sidebar")
	var spawned struct {
		Session string `json:"session"`
	}
	in.json(&spawned, "command", "run", "agents.new", "prompt=Plan the change", "finish=merge")
	owner := spawned.Session
	in.eventually("the owner's turn ends", func() bool {
		for _, s := range in.sessions() {
			if s.ID == owner {
				return s.Status == "done"
			}
		}
		return false
	})
	task, err := json.Marshal(map[string]any{"slug": "arch", "repos": []map[string]any{{"path": in.repo, "order": 1, "landsBy": "merge", "source": "test"}}})
	require.NoError(t, err)
	in.runAs(owner, "command", "run", "--agent", "agents.task", "--args", string(task))
	var kid struct {
		Session  string `json:"session"`
		Worktree string `json:"worktree"`
	}
	require.NoError(t, json.Unmarshal([]byte(in.runAs(owner, "--json", "command", "run", "--agent", "agents.new", "repo="+in.repo, "slug=arch", "prompt=work", "kind=feature", "size=S")), &kid))
	in.eventually("the child's worktree exists", func() bool { _, err := os.Stat(kid.Worktree); return err == nil })
	in.eventually("the child's turn ends", func() bool {
		for _, s := range in.sessions() {
			if s.ID == kid.Session {
				return s.Status == "done"
			}
		}
		return false
	})
	require.NoError(t, os.WriteFile(filepath.Join(kid.Worktree, "arch.txt"), []byte("change\n"), 0o600))
	gitIn(t, kid.Worktree, nil, "add", ".")
	gitIn(t, kid.Worktree, nil, "commit", "-qm", "change")
	in.runAs(kid.Session, "command", "run", "--agent", "agents.task-report", "state=ready")
	gitIn(t, in.repo, nil, "merge", "-q", "--no-ff", "-m", "land", "feat/arch")
	in.eventually("the child reports merged once it is its turn to land", func() bool {
		_, err := in.tryAs(kid.Session, "command", "run", "--agent", "agents.task-report", "state=merged")
		return err == nil
	})

	row := "sessions#" + owner
	in.eventually("the owner's row menu picks Archive Task…", func() bool {
		_, err := in.run("--json", "ui", "menu", row, "Archive Task…", "--context")
		return err == nil
	})
	in.eventually("the Archive sheet is the key window", func() bool {
		w := in.sheet()
		return w != nil && w.Key && w.has("archiveSheet/archive")
	})
	in.key("cmd+return")
	in.eventually("cmd+return archives: the owner closes", func() bool {
		for _, s := range in.sessions() {
			if s.ID == owner {
				return s.Status == "closed"
			}
		}
		return false
	})
	in.eventually("the sheet closes", func() bool { return in.sheet() == nil })
	assert.NoDirExists(t, kid.Worktree)
}

func TestCleanUpFromRowMenu(t *testing.T) {
	in := start(t, "macui-wt-rowmenu", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	in.focusPlugin("agents", "agents.sidebar")
	var spawned struct {
		Session string `json:"session"`
	}
	in.json(&spawned, "command", "run", "agents.new", "prompt=Hello", "worktree="+side)
	row := "sessions#wt:" + side
	in.eventually("the side worktree has a row with a menu", func() bool {
		_, err := in.run("--json", "ui", "menu", row, "Clean up worktrees…", "--context")
		return err == nil
	})
	in.eventually("Clean up worktrees… opens the Clean up sheet", func() bool {
		w := in.sheet()
		return w != nil && w.Key && w.find(func(e element) bool { return strings.HasPrefix(e.ID, "cleanupSheet/") }) != nil
	})
}
