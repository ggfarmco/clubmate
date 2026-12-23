package boarde2e

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/boardwire"
)

const (
	soon   = 5 * time.Second
	atOnce = 2 * time.Second

	markTranscript   = "MARK-transcript-7f1"
	markDiff         = "MARK-diff-7f2"
	markInstructions = "MARK-instructions-7f3"
	markMemory       = "MARK-memory-7f4"
	markHidden       = "MARK-hidden-7f5"
	markIgnored      = "MARK-ignored-7f6"
	markSecret       = "MARK-stored-secret-7f7"
)

var deviceCode = regexp.MustCompile(`[0-9A-Z]{4}-[0-9A-Z]{4}-[0-9A-Z]{4}`)

type card struct {
	ID    string `json:"id"`
	Step  string `json:"step"`
	State string `json:"state"`
}

type session struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Worktree string `json:"worktree"`
	Card     *struct {
		ID   string `json:"id"`
		Step string `json:"step"`
	} `json:"card"`
}

type story struct {
	t     *testing.T
	began time.Time
	out   string
	srv   *server
	owner *mac
	guest *mac
	board string
	seen  map[string]bool
	files int
}

func TestTeamBoards(t *testing.T) {
	if os.Getenv("BOARD_E2E_OUT") == "" {
		t.Skip("run scripts/board-server-e2e.sh")
	}
	s := newStory(t)
	s.seedBoard()
	first := s.runToGate("Add a login page")

	s.connectServer()
	s.moveThroughCuts()
	s.takeBack()
	s.move()
	s.letGuestIn("Add a login page")
	s.guestSeesWork(first)
	s.guestScreenIsTheirOwn(first)
	s.nothingPrivateLeaves(first)
	s.restarts(first)
	s.agentsAreRefused(first)
	s.links()
	s.oneEngine(first)
	s.oldStorage(first)
	s.guestIsRemoved()
}

func TestRealBoard(t *testing.T) {
	from := os.Getenv("BOARD_E2E_REAL")
	if from == "" {
		t.Skip("BOARD_E2E_REAL names no board")
	}
	s := newStory(t)
	s.owner.stop()
	args := append([]string{filepath.Join("..", "..", "scripts", "board-copy.py"), "--to-ws", s.owner.ws}, strings.Fields(from)...)
	out, err := exec.Command("python3", append(args, setting(t, "BOARD_E2E_REAL_STATE"), s.owner.state)...).CombinedOutput()
	require.NoError(t, err, "%s", out)
	for key := range s.owner.rows("board/") {
		s.board = key[strings.LastIndex(key, "/")+1:]
	}
	s.owner.start()
	s.connectServer()
	s.moveThroughCuts()
	s.takeBack()
	s.move()
	s.letGuestIn("Борда")
	answers := s.answers()
	for name, data := range map[string][]byte{"the server's folder": s.dump("real"), "the answers to Anna": answers} {
		for _, private := range []string{os.Getenv("HOME"), "/.worktrees/", "/private/tmp/", "/private/var/", "-Users-", "PRIVATE KEY-----\\n"} {
			assert.Equal(t, 0, bytes.Count(data, []byte(private)), "%s in %s", private, name)
		}
	}
	s.say("check 9", "the real board: no home folder, worktree or temporary folder on the server and in %d KB of answers", len(answers)>>10)
}

func newStory(t *testing.T) *story {
	out, bin := filepath.Join(setting(t, "BOARD_E2E_OUT"), t.Name()), setting(t, "BOARD_E2E_BIN")
	address := setting(t, "BOARD_E2E_URL")
	t.Setenv("CLUBMATE_TEST_MODE", "1")
	s := &story{t: t, began: time.Now(), out: out, seen: map[string]bool{}}
	s.srv = &server{t: t, container: setting(t, "BOARD_E2E_CONTAINER"), url: address}
	s.srv.wire = startWire(t, hostPort(t, address), setting(t, "BOARD_E2E_BEHIND"))
	s.srv.up()
	s.owner, s.guest = newMac(t, bin, out, "owner"), newMac(t, bin, out, "guest")
	s.owner.start()
	s.guest.start()
	s.owner.workspace(shop(t, s.owner.home))
	s.guest.workspace("")
	return s
}

func shop(t *testing.T, home string) string {
	repo := filepath.Join(home, "code", "shop")
	write(t, filepath.Join(repo, "README.md"), "The shop.\n")
	write(t, filepath.Join(repo, ".gitignore"), "private.md\n")
	write(t, filepath.Join(repo, "docs", "plan.md"), "# Plan\n\nThe login page has one field.\n")
	write(t, filepath.Join(repo, ".hidden", "notes.md"), markHidden+"\n")
	write(t, filepath.Join(repo, "private.md"), markIgnored+"\n")
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "init")
	return repo
}

func (s *story) seedBoard() {
	m := s.owner
	var b struct {
		ID string `json:"id"`
	}
	m.must("factory.board-new", map[string]any{"template": "development", "title": "Shop", "repo": m.repo}, &b)
	s.board = b.ID
	for name, role := range map[string]string{"Ana": "Analyst", "Archie": "Architect", "Devi": "Developer", "Quinn": "QA", "Sam": "Security"} {
		var made struct {
			ID string `json:"id"`
		}
		m.must("factory.agent-write", map[string]any{"name": name, "roles": []string{role}, "instructions": markInstructions}, &made)
		testutil.Eventually(s.t, func() bool {
			return m.user("factory.memory-note", map[string]any{"agent": made.ID, "text": markMemory}, nil) == nil
		}, longWait)
	}
	m.must("factory.board-on", map[string]any{"board": s.board}, nil)
	m.must("secrets.set", map[string]any{"name": "SHOP_PASSWORD", "kind": "env", "env": "SHOP_PASSWORD", "value": markSecret, "allWorkspaces": true}, nil)
}

func (s *story) say(check, format string, args ...any) {
	s.t.Helper()
	require.False(s.t, s.t.Failed(), "%s failed", check)
	fmt.Printf("ok  %-9s %s (at %.0f s)\n", check, fmt.Sprintf(format, args...), time.Since(s.began).Seconds())
}

func (s *story) idea(text string) string {
	var c card
	s.owner.must("factory.idea", map[string]any{"text": text, "board": s.board, "talk": true}, &c)
	return c.ID
}

func (s *story) runToGate(text string) string {
	id := s.idea(text)
	analyst := s.next(s.owner, id, "analyst")
	require.NoError(s.t, s.owner.as(analyst.ID, "factory.card-write", map[string]any{"card": id, "text": "A page with a password field. Seen in " + s.owner.repo + "/README.md. Log in with " + markSecret + ".", "conditions": []string{"architecture"}}, nil))
	s.done(s.owner, analyst.ID, id, "architect", "The card is ready. Read docs/plan.md, "+s.owner.repo+"/.hidden/notes.md and "+s.owner.repo+"/private.md.")
	architect := s.next(s.owner, id, "architect")
	s.done(s.owner, architect.ID, id, "dev", "Keep the session in a cookie. The plan: "+s.owner.repo+"/docs/plan.md")
	s.waitCard(s.owner, id, "waitsForApproval")
	return id
}

func (s *story) next(m *mac, id, step string) session {
	s.t.Helper()
	var got session
	require.True(s.t, testutil.Poll(func() bool {
		for _, r := range s.sessions(m, id) {
			if r.Card.Step == step && !s.seen[m.name+r.ID] {
				got = r
				return true
			}
		}
		return false
	}, longWait), "no session of %s for step %s", m.name, step)
	s.seen[m.name+got.ID] = true
	return got
}

func (s *story) sessions(m *mac, id string) []session {
	var all []session
	require.NoError(s.t, m.user("agents.sessions", map[string]any{}, &all))
	return slices.DeleteFunc(all, func(r session) bool { return r.Card == nil || r.Kind == "card" || r.Card.ID != id })
}

func (s *story) done(m *mac, session, id, next, notes string) {
	s.t.Helper()
	require.NoError(s.t, m.as(session, "factory.step-done", map[string]any{"card": id, "next": next, "notes": notes}, nil))
}

func (s *story) card(m *mac, id string) (card, []map[string]any) {
	var reply struct {
		Card     card             `json:"card"`
		Timeline []map[string]any `json:"timeline"`
	}
	m.must("factory.card", map[string]any{"card": id, "limit": 200}, &reply)
	return reply.Card, reply.Timeline
}

func (s *story) waitCard(m *mac, id, state string) {
	s.t.Helper()
	require.True(s.t, testutil.Poll(func() bool {
		c, _ := s.card(m, id)
		return c.State == state
	}, longWait), "the card never came to %s", state)
}

func (s *story) stored() map[string]string {
	all := map[string]string{}
	for _, kind := range []string{"board/", "card/", "tl/", "req/", "tlb/"} {
		maps.Copy(all, s.owner.rows(kind))
	}
	return all
}

func (s *story) titles() []string {
	var all []string
	for _, raw := range s.owner.rows("card/") {
		var c struct {
			Title string `json:"title"`
		}
		require.NoError(s.t, json.Unmarshal([]byte(raw), &c))
		all = append(all, c.Title)
	}
	return all
}

func (s *story) post(text, id string) time.Time {
	s.owner.must("factory.thread-post", map[string]any{"card": id, "text": text}, nil)
	return time.Now()
}

func (s *story) live(m *mac) {
	s.t.Helper()
	last := m.share(s.board)
	require.True(s.t, testutil.Poll(func() bool {
		last = m.share(s.board)
		return last.Phase == "live" && len(last.Sending) == 0 && last.StopReason == ""
	}, longWait), "the board of %s is not live: %+v", m.name, last)
}

func (s *story) sent() {
	s.t.Helper()
	s.live(s.owner)
	token := s.owner.token(s.srv.url, s.board)
	require.True(s.t, testutil.Poll(func() bool {
		all, _, err := s.srv.changes(token, s.board)
		return err == nil && s.sameAs(all)
	}, longWait), "the server never got all")
}

func (s *story) sameAs(there map[string]boardwire.Record) bool {
	here := s.counts()
	for kind, n := range here {
		got := 0
		for key := range there {
			if strings.HasPrefix(key, kind) {
				got++
			}
		}
		if got != n {
			return false
		}
	}
	return true
}

func (s *story) counts() map[string]int {
	entries := 0
	for _, chunk := range s.owner.rows("tl/") {
		var all []json.RawMessage
		require.NoError(s.t, json.Unmarshal([]byte(chunk), &all))
		entries += len(all)
	}
	return map[string]int{"card/": len(s.owner.rows("card/")), "req/": len(s.owner.rows("req/")), "entry/": entries}
}

func (s *story) connectServer() {
	link := s.srv.hostLink()
	var got struct {
		Server string `json:"server"`
	}
	s.owner.must("factory.team-connect", map[string]any{"link": link, "name": "Nori"}, &got)
	require.Equal(s.t, s.srv.url, got.Server)
	require.Error(s.t, s.guest.user("factory.team-connect", map[string]any{"link": link, "name": "Anna"}, nil), "the link of a server works once")
}

func (s *story) startMove() {
	s.owner.must("factory.share", map[string]any{"board": s.board, "server": s.srv.url}, nil)
}

func (s *story) moveThroughCuts() {
	s.startMove()
	cuts := 0
	for range 20 {
		if !testutil.Poll(s.srv.wire.carries, cutWait) {
			break
		}
		s.srv.wire.set(true)
		s.srv.wire.set(false)
		cuts++
	}
	s.owner.stop()
	s.srv.stop()
	s.owner.start()
	s.srv.start()
	s.sent()
	s.say("check 2", "the board went to the server through %d cuts, a stop of the server and a restart of the owner's Clubmate: %v on both sides", cuts, s.counts())
}

func (s *story) takeBack() {
	was, counts := s.stored(), s.counts()
	s.owner.must("factory.share-return", map[string]any{"board": s.board}, nil)
	require.True(s.t, testutil.Poll(func() bool { return len(s.owner.rows("share/")) == 0 }, longWait))
	assert.Equal(s.t, was, s.stored(), "the stored board after the way back")
	dump, titles := s.dump("after-return"), s.titles()
	require.NotEmpty(s.t, titles)
	for _, title := range titles {
		assert.Zero(s.t, bytes.Count(dump, []byte(title)), "the server keeps %q of a board that went back", title)
	}
	s.say("check 2", "the board came back: %d stored values are byte for byte the same, %v, and the server kept no text of it", len(was), counts)
}

func (s *story) move() {
	s.startMove()
	s.sent()
}

func (s *story) letGuestIn(sees string) {
	var made struct {
		Link string `json:"link"`
	}
	s.owner.must("factory.invite", map[string]any{"board": s.board}, &made)
	s.guest.must("factory.team-join", map[string]any{"link": made.Link, "name": "Anna"}, nil)
	waiting := s.guest.page("board:" + s.board)
	code := deviceCode.FindString(waiting)
	require.NotEmpty(s.t, code, "the waiting page shows no code: %s", waiting)
	assert.NotContains(s.t, waiting, sees)
	_, _, err := s.srv.changes(s.guest.token(s.srv.url, ""), s.board)
	require.ErrorIs(s.t, err, &boardwire.Error{Code: boardwire.CodeNoAccess})

	join := s.joinAsk()
	args := map[string]any{"board": s.board, "join": join, "let": true, "code": "0000-0000-0000"}
	require.Error(s.t, s.owner.user("factory.join-answer", args, nil), "a wrong code lets a person in")
	args["code"] = code
	s.owner.must("factory.join-answer", args, nil)
	s.guest.wait("board:"+s.board, sees)
	s.say("check 1", "connect a server, move the board, invite, open the link, confirm with the code, and Anna sees the board")
}

func (s *story) joinAsk() string {
	var there boardwire.PeopleReply
	token := s.owner.token(s.srv.url, s.board)
	testutil.Eventually(s.t, func() bool {
		_, err := s.srv.call(token, boardwire.MethodPeople, s.board, boardwire.EngineArgs{Engine: s.owner.share(s.board).Engine}, &there)
		return err == nil && len(there.Joins) == 1
	}, longWait)
	return there.Joins[0].ID
}

func (s *story) guestSeesWork(id string) {
	page := "card:" + id
	s.guest.wait(page, "Keep the session in a cookie.")
	at := s.post("The button is blue.", id)
	s.guest.wait(page, "The button is blue.")
	posted := time.Since(at)

	s.owner.must("factory.gate-answer", map[string]any{"card": id, "verdict": "approve", "notes": "The plan is sound."}, nil)
	at = time.Now()
	s.guest.wait(page, "The plan is sound.")
	decided := time.Since(at)

	dev := s.next(s.owner, id, "dev")
	require.Contains(s.t, dev.Worktree, ".worktrees/")
	write(s.t, filepath.Join(dev.Worktree, "login.go"), "package login\n\nconst mark = \""+markDiff+"\"\n")
	git(s.t, dev.Worktree, "add", ".")
	git(s.t, dev.Worktree, "commit", "-qm", "login page")
	s.done(s.owner, dev.ID, id, "qa", "The page is in "+dev.Worktree+"/login.go.")
	at = time.Now()
	s.guest.wait(page, "The page is in login.go.")
	moved := time.Since(at)

	text := s.guest.page(page)
	assert.Contains(s.t, text, "Nori")
	assert.NotContains(s.t, text, "user:local")
	assert.NotContains(s.t, text, `"You"`)
	for what, took := range map[string]time.Duration{"post": posted, "decision": decided, "move": moved} {
		assert.Less(s.t, took, soon, what)
	}
	s.say("check 4", "Anna sees Nori's post in %d ms, the decision in %d ms, the move in %d ms", posted.Milliseconds(), decided.Milliseconds(), moved.Milliseconds())
}

func (s *story) guestScreenIsTheirOwn(id string) {
	mine := func(m *mac) map[string]string {
		all := m.rows("")
		maps.DeleteFunc(all, func(k, _ string) bool {
			for _, prefix := range []string{"link/", "card/", "tl/", "tlb/", "req/", "share/"} {
				if strings.HasPrefix(k, prefix) {
					return true
				}
			}
			return false
		})
		return all
	}
	s.guest.page("card:" + id)
	was, front := mine(s.guest), s.guest.slot("factory.view")
	s.owner.page("journal:" + s.board)
	s.owner.page("team:" + s.board)
	s.post("Look at the header too.", id)
	s.guest.wait("card:"+id, "Look at the header too.")
	assert.Equal(s.t, was, mine(s.guest))
	assert.Equal(s.t, front, s.guest.slot("factory.view"))
	ownerWas := mine(s.owner)
	s.guest.page("journal:" + s.board)
	s.guest.page("board:" + s.board)
	assert.Equal(s.t, ownerWas, mine(s.owner))
	s.say("check 13", "what one Mac opens or does changes no stored page state of the other")
}

func (s *story) dump(name string) []byte {
	s.t.Helper()
	dir := filepath.Join(s.out, "dump-"+name)
	s.srv.dump(dir)
	return readAll(s.t, dir)
}

func readAll(t *testing.T, dir string) []byte {
	t.Helper()
	var all []byte
	require.NoError(t, filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		raw, err := os.ReadFile(path)
		all = append(append(all, strings.TrimPrefix(path, dir)+"\n"...), raw...)
		return err
	}))
	return all
}

func (s *story) nothingPrivateLeaves(id string) {
	answers := s.answers()
	require.Positive(s.t, s.files, "docs/plan.md is not on the server")
	s.guest.wait("card:"+id, "docs/plan.md")

	dumped := s.dump("full")
	kept := readAll(s.t, filepath.Join(s.guest.state, "plugin-data", "factory", "shared"))
	require.Contains(s.t, string(dumped), "The login page has one field.")
	require.Contains(s.t, string(answers), "The login page has one field.")
	for name, data := range map[string][]byte{"the server's folder": dumped, "the answers to Anna": answers, "Anna's Mac": kept} {
		for _, private := range []string{s.owner.home, s.owner.state, ".worktrees/", markTranscript, markDiff, markInstructions, markMemory, markHidden, markIgnored, markSecret, s.owner.token(s.srv.url, s.board)} {
			assert.False(s.t, bytes.Contains(data, []byte(private)), "%s in %s", private, name)
			coded := base64.StdEncoding.EncodeToString([]byte(private))
			assert.False(s.t, bytes.Contains(data, []byte(coded[:len(coded)-4])), "%s in base64 in %s", private, name)
		}
	}
	s.say("check 9", "no home folder, worktree, transcript, diff, instructions, memory, stored secret, hidden or ignored file in %d KB of the server's folder, %d KB of answers with %d files, and the copy on Anna's Mac", len(dumped)>>10, len(answers)>>10, s.files)
}

func (s *story) answers() []byte {
	s.t.Helper()
	s.sent()
	token := s.guest.token(s.srv.url, "")
	records, answers, err := s.srv.changes(token, s.board)
	require.NoError(s.t, err)
	for _, method := range []string{boardwire.MethodMe, boardwire.MethodBoards} {
		raw, err := s.srv.call(token, method, "", struct{}{}, nil)
		require.NoError(s.t, err)
		answers = append(answers, raw...)
	}
	s.files = 0
	for hash := range blobs(records) {
		raw := s.srv.send(token, "GET", boardwire.PathBlobs+s.board+"/"+hash, nil)
		assert.NotContains(s.t, string(raw), `"error"`)
		answers = append(answers, raw...)
		s.files++
	}
	return answers
}

func blobs(records map[string]boardwire.Record) map[string]bool {
	found := map[string]bool{}
	hash := regexp.MustCompile(`"sha256":"([0-9a-f]{64})"`)
	for _, r := range records {
		for _, m := range hash.FindAllStringSubmatch(string(r.Body), -1) {
			found[m[1]] = true
		}
	}
	return found
}

func (s *story) restarts(id string) {
	s.srv.stop()
	s.post("Said while the server was away.", id)
	s.guest.wait("board:"+s.board, "No connection to")
	s.guest.wait("card:"+id, "Look at the header too.")
	s.srv.start()
	s.guest.wait("card:"+id, "Said while the server was away.")

	require.NoError(s.t, s.owner.cli.Call(s.t.Context(), "plugin.restart", map[string]any{"id": "factory"}, nil))
	s.owner.ready()
	s.post("Said after the plugin restarted.", id)
	s.guest.wait("card:"+id, "Said after the plugin restarted.")

	s.owner.stop()
	s.guest.stop()
	s.owner.start()
	s.guest.start()
	s.post("Said after both restarted.", id)
	s.guest.wait("card:"+id, "Said after both restarted.")
	s.sent()
	records, _, err := s.srv.changes(s.owner.token(s.srv.url, s.board), s.board)
	require.NoError(s.t, err)
	for _, text := range []string{"The button is blue.", "Said while the server was away.", "Said after the plugin restarted.", "Said after both restarted."} {
		n := 0
		for key, r := range records {
			if strings.HasPrefix(key, "entry/") && bytes.Contains(r.Body, []byte(text)) {
				n++
			}
		}
		assert.Equal(s.t, 1, n, "%q on the server", text)
	}
	s.say("check 11", "the server, the plugin and both cores stopped and started: %v on both sides, nothing lost, nothing twice", s.counts())
}

func (s *story) agentsAreRefused(id string) {
	agent := s.next(s.owner, id, "qa").ID
	refused := map[string]map[string]any{
		"factory.team-connect":  {"link": "https://boards.example.com/host#q3Vt8mZr1LxYw6Kd0sNfPA", "name": "Nori"},
		"factory.team-join":     {"link": "https://boards.example.com/join#q3Vt8mZr1LxYw6Kd0sNfPA", "name": "Nori"},
		"factory.team-leave":    {"board": s.board},
		"factory.team-link":     {},
		"factory.team-show":     {"board": s.board, "into": s.owner.ws},
		"factory.share":         {"board": s.board, "server": s.srv.url},
		"factory.share-cancel":  {"board": s.board},
		"factory.share-return":  {"board": s.board},
		"factory.engine-take":   {"board": s.board},
		"factory.board-forget":  {"board": s.board},
		"factory.invite":        {"board": s.board},
		"factory.invite-cancel": {"board": s.board, "invite": "bi_1"},
		"factory.join-answer":   {"board": s.board, "join": "bj_1", "let": true},
		"factory.person-remove": {"board": s.board, "person": "bp_1"},
		"factory.doc-share":     {"board": s.board, "folder": s.owner.repo, "on": true},
	}
	was := s.owner.rows("share/")
	for name, args := range refused {
		assert.ErrorContains(s.t, s.owner.as(agent, name, args, nil), "unknown command", name)
		call := map[string]any{"id": name, "workspaceId": s.owner.ws, "args": args, "caller": agent}
		assert.ErrorContains(s.t, s.owner.command(call, nil), "only the user", name)
	}
	assert.Equal(s.t, was, s.owner.rows("share/"))
	s.say("check 14", "an agent session is refused %d commands, Take over among them (proof d)", len(refused))
}

func (s *story) links() {
	invite := func() (id, link string) {
		var made struct{ Invite, Link string }
		s.owner.must("factory.invite", map[string]any{"board": s.board}, &made)
		return made.Invite, made.Link
	}
	try := func(link, words string) {
		s.t.Helper()
		assert.ErrorContains(s.t, s.guest.user("factory.team-join", map[string]any{"link": link, "name": "Petr"}, nil), words)
	}
	_, used := invite()
	code, err := boardwire.ParseInvite(used)
	require.NoError(s.t, err)
	_, err = s.join(code.Code, "Petr")
	require.NoError(s.t, err)
	try(used, "used")
	s.owner.must("factory.join-answer", map[string]any{"board": s.board, "join": s.joinAsk(), "let": false}, nil)

	id, cancelled := invite()
	s.owner.must("factory.invite-cancel", map[string]any{"board": s.board, "invite": id}, nil)
	try(cancelled, "cancel")

	id, expired := invite()
	s.srv.edit("UPDATE invites SET expires = 1 WHERE id = '" + id + "'")
	try(expired, "24 hours")
	s.say("check 10", "a used, a cancelled and an ended link are each refused with their own words")
}

func (s *story) join(code, name string) (boardwire.JoinReply, error) {
	return s.srv.join(boardwire.JoinArgs{Code: code, Name: name, Kind: boardwire.DeviceMac, Device: name + "'s Mac", Key: bytes.Repeat([]byte{7}, 32)})
}

func (s *story) oneEngine(id string) {
	slow := s.idea("Count the stock")
	s.next(s.owner, slow, "analyst")
	testutil.Eventually(s.t, func() bool { return s.owner.asked("Count the stock") > 0 }, longWait)
	s.sent()
	s.owner.stop()
	copied := newMac(s.t, s.owner.bin, s.out, "copy")
	s.owner.copyState(copied.state)
	copied.ws, copied.repo = s.owner.ws, s.owner.repo
	copied.start()
	s.owner.start()
	copied.wait("board:"+s.board, "Run it here instead")
	require.Error(s.t, copied.user("factory.thread-post", map[string]any{"card": id, "text": "From the copy."}, nil))
	s.done(s.owner, s.sessionOf(s.owner, id, "qa"), id, "security", "The error text shows.")
	s.next(s.owner, id, "security")
	held := s.sessionOf(copied, slow, "analyst")
	testutil.Eventually(s.t, func() bool { return strings.Contains(copied.transcript(held), "This card runs on") }, longWait)
	assert.Zero(s.t, copied.prompts(), "the copy started an agent")
	assert.Len(s.t, s.atStep(s.owner, id, "security"), 1)
	s.say("proof a", "a copy of the state folder asks before it runs the board, starts nothing, and the step started once")

	s.sent()
	s.owner.stop()
	was := s.owner.prompts()
	copied.must("factory.engine-take", map[string]any{"board": s.board}, nil)
	s.live(copied)
	fresh := ""
	var c card
	copied.must("factory.idea", map[string]any{"text": "Add a footer", "board": s.board, "talk": true}, &c)
	fresh = c.ID
	testutil.Eventually(s.t, func() bool { return copied.asked("This card runs on this Mac now") == 1 }, longWait)
	ana := s.sessionOf(copied, slow, "analyst")
	require.NoError(s.t, copied.as(ana, "factory.card-write", map[string]any{"card": slow, "text": "Count it once a day.", "conditions": []string{"architecture"}}, nil))
	s.done(copied, ana, slow, "architect", "The card is ready.")
	s.next(copied, fresh, "analyst")
	s.owner.start()
	s.owner.wait("board:"+s.board, "runs on another Mac now")
	assert.Equal(s.t, was, s.owner.prompts(), "the old Mac started an agent after Take over")
	require.Error(s.t, s.owner.user("factory.thread-post", map[string]any{"card": id, "text": "From the old Mac."}, nil))
	s.guest.wait("board:"+s.board, "Add a footer")
	s.say("proof b", "after Take over the old Mac starts and begins nothing, and Anna sees the work of the new one")

	copied.stop()
	s.owner.must("factory.engine-take", map[string]any{"board": s.board}, nil)
	s.live(s.owner)
}

func (s *story) atStep(m *mac, id, step string) []session {
	return slices.DeleteFunc(s.sessions(m, id), func(r session) bool { return r.Card.Step != step })
}

func (s *story) sessionOf(m *mac, id, step string) string {
	s.t.Helper()
	all := s.atStep(m, id, step)
	require.NotEmpty(s.t, all)
	return all[len(all)-1].ID
}

func (s *story) oldStorage(id string) {
	s.sent()
	s.srv.docker("exec", s.srv.container, "/clubmate-board-server", "backup", "/data/backup.tar.gz", "-dir", "/data")
	s.owner.stop()
	old, now := filepath.Join(s.out, "owner-old"), filepath.Join(s.out, "owner-now")
	s.owner.copyState(old)
	s.owner.start()
	s.post("Newer than the old copy.", id)
	s.guest.wait("card:"+id, "Newer than the old copy.")
	s.sent()
	s.owner.stop()
	require.NoError(s.t, os.Rename(s.owner.state, now))
	require.NoError(s.t, os.Rename(old, s.owner.state))
	rev := s.revision()
	s.owner.start()
	s.owner.wait("board:"+s.board, "This copy of the board is old")
	require.Error(s.t, s.owner.user("factory.thread-post", map[string]any{"card": id, "text": "From the old copy."}, nil))
	assert.Equal(s.t, rev, s.revision())
	s.owner.stop()
	require.NoError(s.t, os.RemoveAll(s.owner.state))
	require.NoError(s.t, os.Rename(now, s.owner.state))
	s.owner.start()
	s.post("The right storage goes on.", id)
	s.sent()

	s.srv.docker("exec", s.srv.container, "/clubmate-board-server", "restore", "/data/backup.tar.gz", "-dir", "/data")
	s.sent()
	s.guest.wait("card:"+id, "The right storage goes on.")
	s.post("Said after the restore.", id)
	s.guest.wait("card:"+id, "Said after the restore.")
	s.say("proof c", "older storage of the same Mac is refused and the server's records stay; with a server from a backup the board goes on and Anna gets back in")
}

func (s *story) revision() boardwire.Revision {
	s.t.Helper()
	var got boardwire.ManifestReply
	_, err := s.srv.call(s.owner.token(s.srv.url, s.board), boardwire.MethodManifest, s.board, boardwire.EngineArgs{Engine: s.owner.share(s.board).Engine}, &got)
	require.NoError(s.t, err)
	return got.Revision
}

func (s *story) guestIsRemoved() {
	token := s.guest.token(s.srv.url, "")
	var me boardwire.MeReply
	_, err := s.srv.call(token, boardwire.MethodMe, "", struct{}{}, &me)
	require.NoError(s.t, err)
	s.guest.page("board:" + s.board)
	s.owner.must("factory.person-remove", map[string]any{"board": s.board, "person": me.Person}, nil)
	at := time.Now()
	_, _, err = s.srv.changes(token, s.board)
	require.ErrorIs(s.t, err, &boardwire.Error{Code: boardwire.CodeNoAccess})
	s.guest.wait("board:"+s.board, "You are no longer on this board")
	took := time.Since(at)
	assert.Less(s.t, took, atOnce)
	s.srv.stop()
	s.srv.start()
	s.guest.stop()
	s.guest.start()
	_, _, err = s.srv.changes(token, s.board)
	require.ErrorIs(s.t, err, &boardwire.Error{Code: boardwire.CodeNoAccess})
	s.guest.wait("board:"+s.board, "You are no longer on this board")
	left, err := filepath.Glob(filepath.Join(s.guest.state, "plugin-data", "factory", "shared", "*", s.board, "*"))
	require.NoError(s.t, err)
	assert.Empty(s.t, left)
	s.say("check 10", "a removed person loses the board in %d ms, its copy on their Mac is deleted, and a restart of both sides changes nothing", took.Milliseconds())
}
