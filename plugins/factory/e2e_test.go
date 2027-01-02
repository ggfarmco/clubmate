package main_test

import (
	"clubmate/pkg/contract"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/plugin"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const flowWait = 30 * time.Second

type flowRow struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Home     string `json:"home"`
	Status   string `json:"status"`
	Worktree string `json:"worktree"`
	NeedsYou bool   `json:"needsYou"`
	Card     *struct {
		ID   string `json:"id"`
		Step string `json:"step"`
	} `json:"card"`
}

type flowCard struct {
	ID           string         `json:"id"`
	Step         string         `json:"step"`
	State        string         `json:"state"`
	Loops        map[string]int `json:"loops"`
	OutsideWakes int            `json:"outsideWakes"`
	Marks        struct {
		DecidedForYou bool `json:"decidedForYou"`
	} `json:"marks"`
	Landing *struct {
		Asked  bool   `json:"asked"`
		Commit string `json:"commit"`
	} `json:"landing"`
}

type flowEntry struct {
	By         string `json:"by"`
	Kind       string `json:"kind"`
	From       string `json:"from"`
	To         string `json:"to"`
	Step       string `json:"step"`
	Text       string `json:"text"`
	Back       bool   `json:"back"`
	ByFallback bool   `json:"byFallback"`
}

type flowCardReply struct {
	Card     flowCard    `json:"card"`
	Timeline []flowEntry `json:"timeline"`
	Requests []struct {
		ID      string `json:"id"`
		Kind    string `json:"kind"`
		Verdict *struct {
			Kind string `json:"kind"`
		} `json:"verdict"`
	} `json:"requests"`
}

type flow struct {
	t       *testing.T
	h       *testutil.PluginHarness
	ws      string
	repo    string
	fakeLog string
	seen    map[string]bool
}

func TestIdeaGoesToMainThroughTheBoard(t *testing.T) {
	f := newFlow(t)
	var b boardView
	require.NoError(t, f.user("factory.board-new", map[string]any{"template": "development", "title": "Dev", "repo": f.repo}, &b))
	var devi struct {
		ID string `json:"id"`
	}
	for name, role := range map[string]string{"Ana": "Analyst", "Archie": "Architect", "Devi": "Developer", "Quinn": "QA", "Sam": "Security"} {
		made := devi
		require.NoError(t, f.user("factory.agent-write", map[string]any{"name": name, "roles": []string{role}}, &made))
		if role == "Developer" {
			devi = made
		}
	}
	testutil.Eventually(t, func() bool {
		return f.user("factory.memory-note", map[string]any{"agent": devi.ID, "text": "Keep login.go small."}, nil) == nil
	}, flowWait)
	require.NoError(t, f.user("factory.board-on", map[string]any{"board": b.ID}, nil))
	orchestrator := f.outsideSession()
	trigger := map[string]any{"name": "Card done", "on": "factory.card.done", "command": "agents.hub-post", "args": `{"channel":"workspace","text":"card {{payload.card}} landed as {{payload.commit}}"}`}
	require.NoError(t, f.as(orchestrator, "triggers.add", trigger, nil))

	var idea cardView
	require.NoError(t, f.user("factory.idea", map[string]any{"text": "Add a login page", "board": b.ID, "talk": true}, &idea))
	card := idea.ID
	analyst := f.nextSession(card, "analyst")
	require.NoError(t, f.as(analyst.ID, "factory.card-write", map[string]any{"card": card, "text": "A login page with a password field.", "conditions": []string{"architecture"}}, nil))
	f.stepDone(analyst.ID, card, "architect", "The card is ready.")

	architect := f.nextSession(card, "architect")
	f.stepDone(architect.ID, card, "dev", "Keep the session in a cookie.")
	f.waitCard(card, func(c flowCard) bool { return c.State == "waitsForApproval" })
	f.waitOnlyCardNeedsYou(card)

	readyBefore := f.events("agents.ready")
	require.NoError(t, f.h.Sup.Restart("agents"))
	f.waitMore("agents.ready", readyBefore)
	f.waitOnlyCardNeedsYou(card)
	stopped := f.events("factory.ready")
	require.NoError(t, f.h.Sup.Restart("factory"))
	f.waitMore("factory.ready", stopped)
	f.waitOnlyCardNeedsYou(card)

	gate := f.openGate(card)
	f.passDeadline(gate)
	require.NoError(t, f.user("factory.board-write", map[string]any{"board": b.ID, "perDay": 7}, nil))
	require.NoError(t, f.user("factory.board-on", map[string]any{"board": b.ID}, nil))
	decider := f.nextSession(card, "architect")
	require.NoError(t, f.as(decider.ID, "factory.verdict", map[string]any{"request": gate, "verdict": "approve", "notes": "The plan is sound."}, nil))

	dev := f.nextSession(card, "dev")
	require.NotEmpty(t, dev.Worktree)
	testutil.Eventually(t, func() bool {
		raw, err := os.ReadFile(f.fakeLog)
		return err == nil && strings.Contains(string(raw), "## Your memory\\n- Keep login.go small.")
	}, flowWait)
	require.NoError(t, f.as(dev.ID, "factory.memory-note", map[string]any{"agent": devi.ID, "text": "The form needs an error text."}, nil))
	f.commit(dev.Worktree, "login.go", "package login\n")
	f.stepDone(dev.ID, card, "qa", "The login page is in login.go.")
	qa := f.nextSession(card, "qa")
	f.stepDone(qa.ID, card, "dev", "The form shows no error text.")
	f.waitCard(card, func(c flowCard) bool { return c.Step == "dev" && c.State == "working" })

	require.NoError(t, f.as(orchestrator, "factory.thread-post", map[string]any{"card": card, "text": "@Developer check the logout link too."}, nil))
	f.waitCard(card, func(c flowCard) bool { return c.OutsideWakes == 1 })
	testutil.Eventually(t, func() bool { return f.prompts("check the logout link too") == 1 }, flowWait)

	f.commit(dev.Worktree, "login.go", "package login\n\nconst errorText = \"wrong password\"\n")
	f.stepDone(dev.ID, card, "qa", "The form shows an error text now.")
	f.waitCard(card, func(c flowCard) bool { return c.Step == "qa" && c.State == "working" })
	f.stepDone(qa.ID, card, "security", "The error text shows.")

	factoryBefore := f.events("factory.ready")
	require.NoError(t, f.h.Sup.Restart("factory"))
	f.waitMore("factory.ready", factoryBefore)

	security := f.nextSession(card, "security")
	f.stepDone(security.ID, card, "merge", "No findings.")
	f.waitCard(card, func(c flowCard) bool { return c.Landing != nil && c.Landing.Asked })
	require.NoError(t, f.as(security.ID, "git.land", map[string]any{"path": security.Worktree, "message": "feat: add a login page"}, nil))
	done := f.waitCard(card, func(c flowCard) bool { return c.State == "done" })
	require.NotNil(t, done.Landing)
	commit := done.Landing.Commit
	require.NotEmpty(t, commit)

	f.waitHub(orchestrator, "card "+card+" landed as "+commit)

	posted := testutil.WaitEvents(t, f.h.Bus, "notify.posted", func(events []bus.Event) bool { return len(withRequest(events, "card:"+card)) > 0 })

	var reply flowCardReply
	require.NoError(t, f.user("factory.card", map[string]any{"card": card}, &reply))
	assert.Equal(t, []string{
		"move analyst→architect",
		"verdict approve at architect by model:fable",
		"move architect→dev",
		"move dev→qa",
		"move qa→dev back",
		"move dev→qa",
		"move qa→security",
		"move security→merge",
		"mark landed " + commit[:9],
		"move merge→done",
	}, routeOf(reply.Timeline))
	assert.True(t, reply.Card.Marks.DecidedForYou)

	assert.Equal(t, map[string]int{"analyst": 1, "architect": 2, "dev": 1, "qa": 1, "security": 1}, f.sessionsPerStep(card))

	cardSessions := f.cardSessions(card)
	for _, ev := range posted {
		var p struct {
			Session string `json:"session"`
		}
		require.NoError(t, json.Unmarshal(ev.Payload, &p))
		assert.NotContains(t, cardSessions, p.Session, "a card session posted %s", ev.Payload)
	}
	assert.Len(t, withRequest(posted, "card:"+card), 1, "a restart posted the waiting gate again")
	withdrawn := testutil.WaitEvents(t, f.h.Bus, "agents.changed", func(events []bus.Event) bool { return len(resolvedOnly(withRequest(events, "card:"+card))) > 0 })
	assert.Len(t, resolvedOnly(withRequest(withdrawn, "card:"+card)), 1, "a restart withdrew the notification of a waiting gate")
	assert.Empty(t, fromFactory(posted))

	f.waitPage("steps:"+card, "2 visits")
	journal, err := f.h.ScreenClient(t).Open(t.Context(), f.ws, "factory.journal", sdui.Params{"board": b.ID, "card": card})
	require.NoError(t, err)
	testutil.Eventually(t, func() bool { return strings.Contains(string(journal.Tree()), "sent it back") }, flowWait)
}

func withRequest(events []bus.Event, request string) []bus.Event {
	return slices.DeleteFunc(slices.Clone(events), func(ev bus.Event) bool {
		return !strings.Contains(string(ev.Payload), `"request":"`+request+`"`)
	})
}

func resolvedOnly(events []bus.Event) []bus.Event {
	return slices.DeleteFunc(slices.Clone(events), func(ev bus.Event) bool {
		return !strings.Contains(string(ev.Payload), `"kind":"resolved"`)
	})
}

const fakeForge = `#!/bin/bash
D="$FAKE_FORGE"
echo "$(basename "$0") $*" >> "$D/log"
[ -f "$D/offline" ] && { echo "error connecting to the host: check your internet connection" >&2; exit 1; }
case "$(basename "$0") $*" in
"gh api "*" user" | "glab api "*" user") echo '{"login":"sam","username":"sam"}' ;;
"gh repo view "*) echo '{"viewerPermission":"WRITE"}' ;;
"glab api "*" projects/acme%2Fshop") echo '{"permissions":{"project_access":{"access_level":30}}}' ;;
"gh pr create "* | *"--method POST"*) touch "$D/made"; echo "HTTP 504" >&2; exit 1 ;;
"gh pr list "* | *"/merge_requests?"*) if [ -f "$D/made" ]; then echo '[{"number":7,"iid":7}]'; else echo '[]'; fi ;;
"gh pr view "* | *"/merge_requests/7") cat "$D/pr" ;;
"gh pr checks "*) echo '[{"bucket":"fail","name":"unit","link":"https://ci.example/1"}]'; exit 1 ;;
*"/reviewers") echo '[]' ;;
*) echo "no answer for $*" >&2; exit 1 ;;
esac
`

const fakeSSH = `#!/bin/bash
[ -f "$FAKE_FORGE/offline" ] && { echo "ssh: Could not resolve hostname" >&2; exit 255; }
run="${@: -1}"
exec "${run%% *}" "$(cat "$FAKE_FORGE/bare")"
`

type prFlow struct {
	*flow
	host  string
	forge string
	bare  string
	team  string
	board boardView
}

type prCard struct {
	Card struct {
		State   string `json:"state"`
		Step    string `json:"step"`
		Landing *struct {
			Asked  bool   `json:"asked"`
			Commit string `json:"commit"`
		} `json:"landing"`
		PR *struct {
			Number int             `json:"number"`
			Base   string          `json:"base"`
			Unread json.RawMessage `json:"unread"`
			Failed []struct{}      `json:"failed"`
			Undo   *struct {
				Kind string `json:"kind"`
			} `json:"undo"`
		} `json:"pr"`
	} `json:"card"`
	Timeline []flowEntry `json:"timeline"`
}

func TestPullRequestUntilMerged(t *testing.T) {
	t.Run("github", func(t *testing.T) {
		f := newPRFlow(t, "github.com")
		card, dev, sam := f.toGate("security")
		f.approveTogether(card)
		f.waitPR(card, func(c prCard) bool { return c.Card.Landing != nil && c.Card.Landing.Asked })
		open := map[string]any{"card": card, "title": "Add a page", "body": "Why"}
		require.ErrorContains(t, f.as(sam.ID, "factory.pr-open", open, nil), "no passing test run")
		assert.Empty(t, f.pushed(card))
		f.test(sam)
		f.hostSays(sam, map[string]any{"state": "OPEN"})
		var opened struct {
			Number int `json:"number"`
		}
		require.NoError(t, f.as(sam.ID, "factory.pr-open", open, &opened))
		assert.Equal(t, 7, opened.Number)
		head := gitText(t, sam.Worktree, "rev-parse", "HEAD")
		assert.Equal(t, head, f.pushed(card))
		assert.Contains(t, f.said(), "--base develop")
		c := f.waitPR(card, func(c prCard) bool { return c.Card.State == "pullRequest" })
		assert.Equal(t, "develop", c.Card.PR.Base)

		before := f.events("factory.ready")
		require.NoError(t, f.h.Sup.Restart("factory"))
		f.waitMore("factory.ready", before)
		require.NoError(t, os.WriteFile(filepath.Join(f.forge, "offline"), nil, 0o600))
		c = f.waitPR(card, func(c prCard) bool { return c.Card.PR.Unread != nil })
		assert.Equal(t, "pullRequest", c.Card.State)
		require.NoError(t, os.Remove(filepath.Join(f.forge, "offline")))

		f.hostSays(sam, map[string]any{"state": "OPEN", "statusCheckRollup": []map[string]any{{"name": "unit", "status": "COMPLETED", "conclusion": "FAILURE"}}})
		require.NoError(t, f.user("factory.pr-check", map[string]any{}, nil))
		f.waitPR(card, func(c prCard) bool { return len(c.Card.PR.Failed) > 0 })
		f.waitPage("card:"+card, "check failed")
		require.NoError(t, f.user("factory.pr-act", map[string]any{"card": card, "do": "back"}, nil))
		f.waitPR(card, func(c prCard) bool { return c.Card.Step == "dev" && c.Card.State == "working" })
		f.commit(dev.Worktree, "fix.go", "package fix\n")
		f.hostSays(dev, map[string]any{"state": "OPEN"})
		f.stepDone(dev.ID, card, "qa", "Fixed.")
		require.NoError(t, f.user("factory.move", map[string]any{"card": card, "step": "merge"}, nil))
		f.waitPR(card, func(c prCard) bool { return c.Card.Landing != nil && c.Card.Landing.Asked })
		f.test(dev)
		opened.Number = 0
		testutil.Eventually(t, func() bool { return f.as(dev.ID, "factory.pr-open", open, &opened) == nil }, flowWait)
		assert.Equal(t, 7, opened.Number)
		assert.Equal(t, gitText(t, dev.Worktree, "rev-parse", "HEAD"), f.pushed(card))
		assert.Equal(t, 1, strings.Count(f.said(), "pr create"))

		f.hostSays(dev, map[string]any{"state": "CLOSED"})
		f.waitPR(card, func(c prCard) bool { return c.Card.State == "prClosed" })
		f.hostSays(dev, map[string]any{"state": "OPEN"})
		f.waitPR(card, func(c prCard) bool { return c.Card.State == "pullRequest" })

		commit := f.merge(card, "squash")
		f.hostSays(dev, map[string]any{"state": "MERGED", "mergeCommit": map[string]string{"oid": commit}})
		f.waitDone(card, commit, "commit")
		require.NoError(t, f.user("factory.pr-check", map[string]any{}, nil))
		testutil.Never(t, func() bool { return f.events("factory.card.done") > 1 || f.sessionsPerStep(card)["retro"] > 0 }, time.Second)
		testutil.Eventually(t, func() bool { _, err := os.Stat(dev.Worktree); return err != nil }, flowWait)
	})
	t.Run("gitlab", func(t *testing.T) {
		f := newPRFlow(t, "gitlab.com")
		card, _, sam := f.toGate("security")
		require.NoError(t, f.user("factory.gate-answer", map[string]any{"card": card, "verdict": "approve"}, nil))
		f.waitPR(card, func(c prCard) bool { return c.Card.Landing != nil && c.Card.Landing.Asked })
		f.test(sam)
		f.hostSays(sam, map[string]any{"state": "opened"})
		require.NoError(t, f.as(sam.ID, "factory.pr-open", map[string]any{"card": card, "title": "Add a page"}, nil))
		f.waitPR(card, func(c prCard) bool { return c.Card.State == "pullRequest" && c.Card.PR.Number == 7 })
		f.waitPage("card:"+card, "MR !7")
		commit := f.merge(card, "merge")
		f.hostSays(sam, map[string]any{"state": "merged", "merge_commit_sha": commit})
		f.waitDone(card, commit, "mainline")
	})
}

func newPRFlow(t *testing.T, host string) *prFlow {
	t.Helper()
	bin, dir := t.TempDir(), t.TempDir()
	for _, tool := range []string{"gh", "glab"} {
		require.NoError(t, os.WriteFile(filepath.Join(bin, tool), []byte(fakeForge), 0o755))
	}
	require.NoError(t, os.WriteFile(filepath.Join(bin, "ssh"), []byte(fakeSSH), 0o755))
	f := &prFlow{host: host, forge: dir, flow: newFlowOn(t, `{"resume":true,"prompt":[]}`, "FAKE_FORGE="+dir, "PATH="+bin+":"+os.Getenv("PATH"), "CLUBMATE_FACTORY_PR_CHECK=200ms")}
	f.bare, f.team = filepath.Join(t.TempDir(), "origin.git"), filepath.Join(t.TempDir(), "team")
	runGitIn(t, f.repo, "init", "-q", "--bare", f.bare)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bare"), []byte(f.bare), 0o600))
	runGitIn(t, f.repo, "remote", "add", "origin", "git@"+host+":acme/shop.git")
	runGitIn(t, f.repo, "push", "-q", f.bare, "main:main", "main:develop")
	runGitIn(t, f.repo, "fetch", "-q", f.bare, "refs/heads/*:refs/remotes/origin/*")
	runGitIn(t, f.repo, "clone", "-q", "-b", "develop", f.bare, f.team)
	require.NoError(t, os.MkdirAll(filepath.Join(f.team, ".clubmate"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(f.team, ".clubmate", "land-test.sh"), []byte("#!/bin/sh\nexit 0\n"), 0o755))
	f.teamCommit("tests of the team")
	require.NoError(t, f.user("factory.board-new", map[string]any{"template": "development", "title": "Dev", "repo": f.repo, "base": "develop"}, &f.board))
	for name, role := range map[string]string{"Devi": "Developer", "Sam": "Security"} {
		require.NoError(t, f.user("factory.agent-write", map[string]any{"name": name, "roles": []string{role}}, nil))
	}
	require.NoError(t, f.user("factory.merge-set", map[string]any{"board": f.board.ID, "to": "", "ends": "pr"}, nil))
	require.NoError(t, f.user("factory.board-on", map[string]any{"board": f.board.ID}, nil))
	return f
}

func (f *prFlow) toGate(last string) (string, flowRow, flowRow) {
	f.t.Helper()
	var made cardView
	require.NoError(f.t, f.user("factory.card-add", map[string]any{"board": f.board.ID, "title": "Add a page"}, &made))
	require.NoError(f.t, f.user("factory.move", map[string]any{"card": made.ID, "step": "dev"}, nil))
	dev := f.nextSession(made.ID, "dev")
	require.Equal(f.t, gitText(f.t, f.team, "rev-parse", "HEAD"), gitText(f.t, dev.Worktree, "rev-parse", "HEAD"))
	f.commit(dev.Worktree, "page.go", "package page\n")
	f.stepDone(dev.ID, made.ID, "qa", "Done.")
	require.NoError(f.t, f.user("factory.move", map[string]any{"card": made.ID, "step": last}, nil))
	sam := f.nextSession(made.ID, last)
	f.stepDone(sam.ID, made.ID, "merge", "Fine.")
	f.waitPR(made.ID, func(c prCard) bool { return c.Card.State == "waitsForApproval" })
	return made.ID, dev, sam
}

func (f *prFlow) test(row flowRow) {
	f.t.Helper()
	require.NoError(f.t, f.as(row.ID, "git.test", map[string]any{"path": row.Worktree, "into": "origin/develop"}, nil))
}

func (f *prFlow) hostSays(row flowRow, set map[string]any) {
	f.t.Helper()
	head := gitText(f.t, row.Worktree, "rev-parse", "HEAD")
	base := gitText(f.t, f.team, "rev-parse", "HEAD")
	pr := map[string]any{"number": 7, "url": "https://github.com/acme/shop/pull/7", "title": "Add a page", "headRefOid": head, "baseRefName": "develop", "baseRefOid": base, "mergeable": "MERGEABLE"}
	if f.host == "gitlab.com" {
		pr = map[string]any{"iid": 7, "web_url": "https://gitlab.com/acme/shop/-/merge_requests/7", "title": "Add a page", "sha": head, "target_branch": "develop", "diff_refs": map[string]string{"start_sha": base}}
	}
	for k, v := range set {
		pr[k] = v
	}
	raw, err := json.Marshal(pr)
	require.NoError(f.t, err)
	next := filepath.Join(f.forge, "next")
	require.NoError(f.t, os.WriteFile(next, raw, 0o600))
	require.NoError(f.t, os.Rename(next, filepath.Join(f.forge, "pr")))
}

func (f *prFlow) merge(card, how string) string {
	f.t.Helper()
	runGitIn(f.t, f.team, "fetch", "-q", "origin")
	f.teamCommit("other work")
	branch := "origin/" + f.branch(card)
	runGitIn(f.t, f.team, "push", "-q", "origin", branch+":refs/pull/7/head", branch+":refs/merge-requests/7/head")
	if how == "squash" {
		runGitIn(f.t, f.team, "merge", "-q", "--squash", branch)
		runGitIn(f.t, f.team, "commit", "-qm", "Add a page (#7)")
	} else {
		runGitIn(f.t, f.team, "merge", "-q", "--no-ff", "-m", "Merge the page", branch)
	}
	runGitIn(f.t, f.team, "push", "-q", "origin", "develop")
	return gitText(f.t, f.team, "rev-parse", "HEAD")
}

func (f *prFlow) teamCommit(text string) {
	f.t.Helper()
	require.NoError(f.t, os.WriteFile(filepath.Join(f.team, "team.txt"), []byte(text), 0o600))
	runGitIn(f.t, f.team, "add", ".")
	runGitIn(f.t, f.team, "commit", "-qm", text)
	runGitIn(f.t, f.team, "push", "-q", "origin", "develop")
}

func (f *prFlow) branch(card string) string {
	f.t.Helper()
	for line := range strings.Lines(gitText(f.t, f.repo, "for-each-ref", "--format=%(refname:short)", "refs/heads/factory")) {
		return strings.TrimSpace(line)
	}
	require.FailNow(f.t, "card "+card+" has no branch")
	return ""
}

func (f *prFlow) pushed(card string) string {
	return gitText(f.t, f.repo, "--git-dir", f.bare, "for-each-ref", "--format=%(objectname)", "refs/heads/"+f.branch(card))
}

func (f *prFlow) said() string {
	raw, _ := os.ReadFile(filepath.Join(f.forge, "log"))
	return string(raw)
}

func (f *prFlow) waitPR(card string, cond func(prCard) bool) prCard {
	f.t.Helper()
	var got prCard
	testutil.Eventually(f.t, func() bool {
		got = prCard{}
		require.NoError(f.t, f.user("factory.card", map[string]any{"card": card}, &got))
		return cond(got)
	}, flowWait)
	return got
}

func (f *prFlow) waitDone(card, commit, undo string) {
	f.t.Helper()
	c := f.waitPR(card, func(c prCard) bool { return c.Card.State == "done" && c.Card.PR.Undo != nil })
	assert.Equal(f.t, commit, c.Card.Landing.Commit)
	assert.Equal(f.t, undo, c.Card.PR.Undo.Kind)
	events := testutil.WaitEvents(f.t, f.h.Bus, "factory.card.done", func(events []bus.Event) bool { return len(events) > 0 })
	require.Len(f.t, events, 1)
	assert.Contains(f.t, string(events[0].Payload), commit)
}

func gitText(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	require.NoError(t, err)
	return strings.TrimSpace(string(out))
}

func newFlow(t *testing.T) *flow {
	t.Helper()
	return newFlowOn(t, `{"resume":true,"prompt":[]}`)
}

func newFlowOn(t *testing.T, script string, env ...string) *flow {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	path := filepath.Join(t.TempDir(), "script.json")
	require.NoError(t, os.WriteFile(path, []byte(script), 0o600))
	f := &flow{t: t, fakeLog: filepath.Join(t.TempDir(), "fake.jsonl"), seen: map[string]bool{}}
	h := testutil.NewHarness(t, plugin.WithEnv(append([]string{
		"CLUBMATE_AGENTS_COMMAND=" + testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakeagent"),
		"FAKEAGENT_SCRIPT=" + path,
		"FAKEAGENT_LOG=" + f.fakeLog,
		"CLUBMATE_TEST_MODE=1",
		"CLUBMATE_AGENTS_END_HOLD=0s",
		"CLUBMATE_AGENTS_SLOTS_DEFAULT=off",
	}, env...)...))
	h.Start(t,
		testutil.BuildPluginDir(t, "clubmate/plugins/factory", "plugins/factory/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/agents", "plugins/agents/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/memory", "plugins/memory/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/triggers", "plugins/triggers/plugin.json"),
	)
	f.h = h
	f.waitMore("agents.ready", 0)
	f.waitMore("factory.ready", 0)
	f.repo = scratchRepo(t)
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{f.repo})
	require.NoError(t, err)
	f.ws = p.ID
	testutil.Eventually(t, func() bool { return f.user("agents.sessions", map[string]any{}, nil) == nil }, flowWait)
	return f
}

func scratchRepo(t *testing.T) string {
	t.Helper()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(repo, "README.md"), []byte("demo\n"), 0o600))
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "."}, {"commit", "-qm", "init"}} {
		runGitIn(t, repo, args...)
	}
	return repo
}

func runGitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

func (f *flow) user(id string, args map[string]any, out any) error {
	return f.h.Client(f.t).Call(f.t.Context(), "command.run", map[string]any{"id": id, "workspaceId": f.ws, "args": args}, out)
}

func (f *flow) as(session, id string, args map[string]any, out any) error {
	return f.h.Client(f.t).Call(f.t.Context(), "command.run", map[string]any{"id": id, "workspaceId": f.ws, "args": args, "agent": true, "caller": session}, out)
}

func (f *flow) events(topic string) int {
	return len(testutil.WaitEvents(f.t, f.h.Bus, topic, func([]bus.Event) bool { return true }))
}

func (f *flow) waitMore(topic string, before int) {
	f.t.Helper()
	testutil.WaitEvents(f.t, f.h.Bus, topic, func(events []bus.Event) bool { return len(events) > before })
}

func (f *flow) rows() []flowRow {
	var rows []flowRow
	require.NoError(f.t, f.user("agents.sessions", map[string]any{}, &rows))
	return rows
}

func (f *flow) outsideSession() string {
	var out struct {
		Session string `json:"session"`
	}
	require.NoError(f.t, f.user("agents.new", map[string]any{"title": "Orchestrator"}, &out))
	require.NotEmpty(f.t, out.Session)
	return out.Session
}

func (f *flow) nextSession(card, step string) flowRow {
	f.t.Helper()
	var got flowRow
	testutil.Eventually(f.t, func() bool {
		for _, r := range f.rows() {
			if r.Card != nil && r.Kind != "card" && r.Card.ID == card && r.Card.Step == step && !f.seen[r.ID] {
				got = r
				return true
			}
		}
		return false
	}, flowWait)
	f.seen[got.ID] = true
	return got
}

func (f *flow) stepDone(session, card, next, notes string) {
	f.t.Helper()
	args := map[string]any{"card": card, "next": next, "notes": notes, "now": "The step is done."}
	if next == "architect" {
		args["what"], args["why"], args["how"] = "A login page.", "People cannot sign in.", "With a password."
	}
	require.NoError(f.t, f.as(session, "factory.step-done", args, nil))
}

func (f *flow) cardReply(card string) flowCardReply {
	var reply flowCardReply
	require.NoError(f.t, f.user("factory.card", map[string]any{"card": card}, &reply))
	return reply
}

func (f *flow) waitCard(card string, cond func(flowCard) bool) flowCard {
	f.t.Helper()
	var got flowCard
	testutil.Eventually(f.t, func() bool {
		got = f.cardReply(card).Card
		return cond(got)
	}, flowWait)
	return got
}

func (f *flow) passDeadline(request string) {
	f.t.Helper()
	key := "req/" + f.ws + "/" + request
	var stored struct {
		Value map[string]any `json:"value"`
	}
	require.NoError(f.t, f.h.PluginCallResult(f.t, "factory", "storage.get", map[string]any{"key": key}, &stored))
	require.NotEmpty(f.t, stored.Value["deadline"])
	stored.Value["deadline"] = time.Now().Add(-time.Minute)
	require.NoError(f.t, f.h.PluginCall(f.t, "factory", "storage.set", map[string]any{"key": key, "value": stored.Value}))
	before := f.events("factory.ready")
	require.NoError(f.t, f.h.Sup.Restart("factory"))
	f.waitMore("factory.ready", before)
}

func (f *flow) openGate(card string) string {
	f.t.Helper()
	for _, r := range f.cardReply(card).Requests {
		if r.Kind == "gate" && r.Verdict == nil {
			return r.ID
		}
	}
	require.FailNow(f.t, "the card has no open gate")
	return ""
}

func (f *flow) waitOnlyCardNeedsYou(card string) {
	f.t.Helper()
	testutil.Eventually(f.t, func() bool {
		var needs []flowRow
		for _, r := range f.rows() {
			if r.NeedsYou {
				needs = append(needs, r)
			}
		}
		return len(needs) == 1 && needs[0].ID == card && needs[0].Kind == "card" && needs[0].Home == "factory"
	}, flowWait)
}

func (f *flow) git(args ...string) string {
	f.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", f.repo}, args...)...).CombinedOutput()
	require.NoError(f.t, err, string(out))
	return strings.TrimSpace(string(out))
}

func (f *flow) land(s flowRow, message string) error {
	return f.as(s.ID, "git.land", map[string]any{"path": s.Worktree, "message": message}, nil)
}

func (f *flow) commit(worktree, file, text string) {
	f.t.Helper()
	require.NoError(f.t, os.WriteFile(filepath.Join(worktree, file), []byte(text), 0o600))
	runGitIn(f.t, worktree, "add", ".")
	runGitIn(f.t, worktree, "commit", "-qm", "work on "+file)
}

func (f *flow) prompts(text string) int {
	raw, err := os.ReadFile(f.fakeLog)
	if err != nil {
		return 0
	}
	n := 0
	for line := range strings.Lines(string(raw)) {
		var rec struct {
			Method string `json:"method"`
			Params struct {
				Prompt []struct {
					Text string `json:"text"`
				} `json:"prompt"`
			} `json:"params"`
		}
		if json.Unmarshal([]byte(line), &rec) != nil || rec.Method != "session/prompt" {
			continue
		}
		if slices.ContainsFunc(rec.Params.Prompt, func(p struct {
			Text string `json:"text"`
		}) bool {
			return strings.Contains(p.Text, text)
		}) {
			n++
		}
	}
	return n
}

func (f *flow) waitHub(session, text string) {
	f.t.Helper()
	testutil.Eventually(f.t, func() bool {
		var out []struct {
			Text string `json:"text"`
		}
		if f.as(session, "agents.hub-read", map[string]any{"channel": "workspace"}, &out) != nil {
			return false
		}
		return slices.ContainsFunc(out, func(m struct {
			Text string `json:"text"`
		}) bool {
			return strings.Contains(m.Text, text)
		})
	}, flowWait)
}

func (f *flow) cardSessions(card string) []string {
	var out []string
	for _, r := range f.rows() {
		if r.Card != nil && r.Kind != "card" && r.Card.ID == card {
			out = append(out, r.ID)
		}
	}
	return out
}

func (f *flow) sessionsPerStep(card string) map[string]int {
	out := map[string]int{}
	for _, r := range f.rows() {
		if r.Card != nil && r.Kind != "card" && r.Card.ID == card {
			out[r.Card.Step]++
		}
	}
	return out
}

func (f *flow) waitPage(page, text string) {
	f.t.Helper()
	kind, card, _ := strings.Cut(page, ":")
	params := sdui.Params{"card": card}
	if kind != "card" {
		params["view"] = kind
	}
	client := f.h.ScreenClient(f.t)
	client.Env = sdui.Env{Idiom: "desktop", Width: "regular", Input: "pointer"}
	sc, err := client.Open(f.t.Context(), f.ws, "factory.card", params)
	require.NoError(f.t, err)
	testutil.Eventually(f.t, func() bool { return strings.Contains(string(sc.Tree()), text) }, flowWait)
}

func fromFactory(events []bus.Event) []bus.Event {
	var out []bus.Event
	for _, ev := range events {
		if ev.Source == "plugin:factory" {
			out = append(out, ev)
		}
	}
	return out
}

func routeOf(entries []flowEntry) []string {
	var out []string
	for _, e := range entries {
		switch {
		case e.Kind == "move" && e.Back:
			out = append(out, "move "+e.From+"→"+e.To+" back")
		case e.Kind == "move":
			out = append(out, "move "+e.From+"→"+e.To)
		case e.Kind == "verdict":
			out = append(out, "verdict "+e.Text+" at "+e.Step+" by "+e.By)
		case e.Kind == "mark" && strings.HasPrefix(e.Text, "landed "):
			out = append(out, "mark "+e.Text)
		}
	}
	return out
}

// approveOf is the button Approve of a page that names the destination and the account, with the token of its update.
func approveOf(t *testing.T, tree []byte) (node, seen string) {
	t.Helper()
	if !strings.Contains(string(tree), "acme/shop") || !strings.Contains(string(tree), "as sam") {
		return "", ""
	}
	var root sdui.Node
	require.NoError(t, json.Unmarshal(tree, &root))
	var walk func(sdui.Node)
	walk = func(n sdui.Node) {
		if n.Props["action"] == "approve" {
			value, _ := n.On["tap"].Value.(map[string]any)
			node = n.ID
			seen, _ = value["seen"].(string)
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(root)
	return node, seen
}

func (f *flow) approveTogether(card string) {
	t := f.t
	p := sdui.Params{"card": card, "request": f.openGate(card)}
	clients := []*testutil.ScreenClient{f.h.ScreenClient(t), f.h.ScreenClient(t)}
	clients[0].Env = sdui.Env{Idiom: "desktop", Width: "regular", Input: "pointer"}
	var pages [2]*testutil.OpenScreen
	for i, c := range clients {
		sc, err := c.Open(t.Context(), f.ws, "factory.gate", p)
		require.NoError(t, err)
		pages[i] = sc
	}
	// An approval of a page that changed since is refused, and the user presses again on the new page.
	round := 0
	testutil.Eventually(t, func() bool {
		var presses [2]contract.ScreenAct
		for i, sc := range pages {
			node, seen := approveOf(t, sc.Tree())
			if node == "" {
				return false
			}
			presses[i] = contract.ScreenAct{Workspace: f.ws, Route: "factory.gate", Params: p, Node: node, Action: "approve", Seen: seen, RequestID: "rq_" + []string{"mac", "phone"}[i] + "_gate_" + strconv.Itoa(round)}
		}
		// The button of the phone has the token in its id.
		if presses[0].Seen == "" || !strings.Contains(presses[1].Node, presses[0].Seen) {
			return false
		}
		round++
		var wg sync.WaitGroup
		var replies [2]contract.ScreenActed
		var errs [2]error
		for i, c := range clients {
			wg.Go(func() { errs[i] = c.Call(t.Context(), "ui.act", presses[i], &replies[i]) })
		}
		wg.Wait()
		if !replies[0].OK && !replies[1].OK {
			t.Logf("approve, round %d: %+v %v", round, replies, errs)
		}
		return replies[0].OK || replies[1].OK
	}, flowWait)
	n := 0
	for _, entry := range f.cardReply(card).Timeline {
		if entry.Kind == "verdict" && entry.Step == "merge" {
			n++
		}
	}
	require.Equal(t, 1, n)
}
