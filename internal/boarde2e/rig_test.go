package boarde2e

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/boardwire"
	"clubmate/pkg/sdui"
)

const (
	longWait = 90 * time.Second
	stopWait = 30 * time.Second
	cutWait  = 5 * time.Second
)

type server struct {
	t         *testing.T
	container string
	url       string
	wire      *wire
}

type wire struct {
	to string

	mu    sync.Mutex
	conns map[net.Conn]bool
	cut   bool
}

func startWire(t *testing.T, listen, to string) *wire {
	t.Helper()
	l, err := net.Listen("tcp", listen)
	require.NoError(t, err)
	w := &wire{to: to, conns: map[net.Conn]bool{}}
	t.Cleanup(func() {
		l.Close()
		w.set(true)
	})
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go w.carry(c)
		}
	}()
	return w
}

func (w *wire) carry(in net.Conn) {
	defer in.Close()
	out, err := net.Dial("tcp", w.to)
	if err != nil {
		return
	}
	defer out.Close()
	w.mu.Lock()
	if w.cut {
		w.mu.Unlock()
		return
	}
	w.conns[in], w.conns[out] = true, true
	w.mu.Unlock()
	done := make(chan struct{}, 2)
	pipe := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		done <- struct{}{}
	}
	go pipe(out, in)
	go pipe(in, out)
	<-done
	w.mu.Lock()
	delete(w.conns, in)
	delete(w.conns, out)
	w.mu.Unlock()
}

func (w *wire) carries() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.conns) > 0
}

func (w *wire) set(cut bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.cut = cut
	if cut {
		for c := range w.conns {
			c.Close()
		}
		clear(w.conns)
	}
}

func (s *server) docker(args ...string) string {
	s.t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	require.NoError(s.t, err, "docker %s: %s", args[0], out)
	return strings.TrimSpace(string(out))
}

func (s *server) hostLink() string {
	s.t.Helper()
	out, err := exec.Command("docker", "exec", s.container, "/clubmate-board-server", "host-link", "-dir", "/data", "-url", s.url).Output()
	require.NoError(s.t, err)
	return strings.TrimSpace(string(out))
}

func (s *server) stop() { s.docker("stop", "-t", "15", s.container) }

func (s *server) start() {
	s.t.Helper()
	s.docker("start", s.container)
	s.up()
}

func (s *server) up() {
	s.t.Helper()
	testutil.Eventually(s.t, func() bool {
		res, err := http.Get(s.url + boardwire.PathHello)
		if err != nil {
			return false
		}
		res.Body.Close()
		return res.StatusCode == http.StatusOK
	}, longWait)
}

func (s *server) dump(to string) {
	s.t.Helper()
	s.stop()
	require.NoError(s.t, os.RemoveAll(to))
	s.docker("cp", s.container+":/data", to)
	s.start()
}

func (s *server) edit(query string) {
	s.t.Helper()
	dir := filepath.Join(s.t.TempDir(), "data")
	s.stop()
	s.docker("cp", s.container+":/data", dir)
	db, err := sql.Open("sqlite", filepath.Join(dir, "boards.db"))
	require.NoError(s.t, err)
	_, err = db.Exec(query)
	require.NoError(s.t, err)
	require.NoError(s.t, db.Close())
	s.docker("cp", filepath.Join(dir, "boards.db"), s.container+":/data/boards.db")
	s.start()
}

func (s *server) call(token, method, board string, args, out any) (raw []byte, err error) {
	body, err := json.Marshal(args)
	require.NoError(s.t, err)
	body, err = json.Marshal(boardwire.Call{Method: method, Board: board, Args: body})
	require.NoError(s.t, err)
	raw = s.send(token, http.MethodPost, boardwire.PathRPC, body)
	var reply boardwire.Reply
	require.NoError(s.t, json.Unmarshal(raw, &reply), "%s", raw)
	if reply.Error != nil {
		return raw, reply.Error
	}
	if out != nil {
		require.NoError(s.t, json.Unmarshal(reply.Result, out))
	}
	return raw, nil
}

func (s *server) join(args boardwire.JoinArgs) (out boardwire.JoinReply, err error) {
	s.t.Helper()
	body, err := json.Marshal(args)
	require.NoError(s.t, err)
	var reply boardwire.Reply
	require.NoError(s.t, json.Unmarshal(s.send("", http.MethodPost, boardwire.PathJoin, body), &reply))
	if reply.Error != nil {
		return out, reply.Error
	}
	return out, json.Unmarshal(reply.Result, &out)
}

func (s *server) send(token, method, path string, body []byte) []byte {
	s.t.Helper()
	req, err := http.NewRequest(method, s.url+path, bytes.NewReader(body))
	require.NoError(s.t, err)
	req.Header.Set(boardwire.ProtocolHeader, strconv.Itoa(boardwire.Protocol))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(s.t, err)
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	require.NoError(s.t, err)
	return raw
}

func (s *server) changes(token, board string) (map[string]boardwire.Record, []byte, error) {
	all, answers, since := map[string]boardwire.Record{}, []byte{}, int64(0)
	for {
		var got boardwire.ChangesReply
		raw, err := s.call(token, boardwire.MethodChanges, board, boardwire.ChangesArgs{Since: since}, &got)
		answers = append(answers, raw...)
		if err != nil {
			return nil, answers, err
		}
		for _, r := range got.Put {
			all[r.Key] = r
		}
		if since = got.Seq; !got.More {
			return all, answers, nil
		}
	}
}

type mac struct {
	t     *testing.T
	name  string
	bin   string
	home  string
	state string
	run   string
	fake  string
	log   string
	repo  string
	ws    string

	cmd *exec.Cmd
	cli *rpc.Client
}

func newMac(t *testing.T, bin, out, name string) *mac {
	t.Helper()
	run, err := os.MkdirTemp("/tmp", "cm-board.")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(run) })
	m := &mac{
		t: t, name: name, bin: bin, run: run, home: filepath.Join(out, name+"-home"), state: filepath.Join(out, name),
		fake: filepath.Join(out, name+"-agents.jsonl"), log: filepath.Join(out, name+"-core.log"),
	}
	require.NoError(t, os.MkdirAll(m.home, 0o700))
	t.Cleanup(m.stop)
	return m
}

func (m *mac) start() {
	m.t.Helper()
	log, err := os.OpenFile(m.log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(m.t, err)
	defer log.Close()
	m.cmd = exec.Command(filepath.Join(m.bin, "clubmate-core"))
	m.cmd.Stdout, m.cmd.Stderr = log, log
	m.cmd.Env = []string{
		"HOME=" + m.home, "USER=nori", "LOGNAME=nori", "SHELL=/bin/sh", "TMPDIR=" + os.TempDir(),
		"PATH=" + filepath.Join(os.Getenv("BOARD_E2E_OUT"), "bin") + ":/usr/bin:/bin:/usr/sbin:/sbin",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"CLUBMATE_STATE_DIR=" + m.state, "CLUBMATE_RUNTIME_DIR=" + m.run, "CLUBMATE_TEST_MODE=1", "CLUBMATE_TEST_CLAUDE=1", "CLUBMATE_SHELL_ENV=0",
		"CLUBMATE_REMOTE_LISTEN=127.0.0.1:0", "CLUBMATE_AGENTS_END_HOLD=0s", "CLUBMATE_AGENTS_SLOTS_DEFAULT=off", "CLUBMATE_AGENTS_RUNS_HERE_AGAIN=1s",
		"CLUBMATE_AGENTS_COMMAND=" + filepath.Join(os.Getenv("BOARD_E2E_OUT"), "bin", "fakeagent"), "FAKEAGENT_SCRIPT=" + os.Getenv("BOARD_E2E_SCRIPT"), "FAKEAGENT_LOG=" + m.fake,
		"CLUBMATE_WIKI_DIR=" + filepath.Join(m.state, "wiki"), "CLUBMATE_HOME_WORKSPACE_DIR=" + filepath.Join(m.state, "home"),
	}
	require.NoError(m.t, m.cmd.Start())
	testutil.Eventually(m.t, func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		c, err := rpc.Dial(ctx, filepath.Join(m.run, "core.sock"))
		if err != nil {
			return false
		}
		m.cli = c
		return true
	}, longWait)
	if m.ws != "" {
		m.ready()
	}
}

func (m *mac) ready() {
	m.t.Helper()
	testutil.Eventually(m.t, func() bool {
		return m.user("factory.boards", map[string]any{}, nil) == nil && m.user("agents.sessions", map[string]any{}, nil) == nil
	}, longWait)
}

func (m *mac) stop() {
	if m.cmd == nil {
		return
	}
	if m.cli != nil {
		m.cli.Close()
	}
	done := make(chan struct{})
	cmd := m.cmd
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-done:
	case <-time.After(testutil.Timeout(stopWait)):
		_ = cmd.Process.Kill()
		<-done
	}
	m.cmd, m.cli = nil, nil
}

func (m *mac) workspace(repo string) {
	m.t.Helper()
	var ws struct {
		ID string `json:"id"`
	}
	args := map[string]any{"name": m.name}
	if m.repo = repo; repo != "" {
		args["repos"] = []string{repo}
	}
	require.NoError(m.t, m.cli.Call(m.t.Context(), "workspace.create", args, &ws))
	m.ws = ws.ID
	m.ready()
}

func (m *mac) user(id string, args map[string]any, out any) error {
	return m.command(map[string]any{"id": id, "workspaceId": m.ws, "args": args}, out)
}

func (m *mac) as(session, id string, args map[string]any, out any) error {
	return m.command(map[string]any{"id": id, "workspaceId": m.ws, "args": args, "agent": true, "caller": session}, out)
}

func (m *mac) command(call map[string]any, out any) error {
	ctx, cancel := context.WithTimeout(m.t.Context(), time.Minute)
	defer cancel()
	return m.cli.Call(ctx, "command.run", call, out)
}

func (m *mac) must(id string, args map[string]any, out any) {
	m.t.Helper()
	require.NoError(m.t, m.user(id, args, out), "%s on the Mac of %s", id, m.name)
}

func (m *mac) page(id string) string {
	m.t.Helper()
	kind, item, _ := strings.Cut(id, ":")
	if kind == "card" {
		return m.live("factory.card", sdui.Params{"card": item})
	}
	return m.live("factory."+kind, sdui.Params{"board": item})
}

// live reads a page on its route, as a client of its own does. A page that is not there is empty.
func (m *mac) live(route string, params sdui.Params) string {
	m.t.Helper()
	conn, err := rpc.Dial(m.t.Context(), filepath.Join(m.run, "core.sock"))
	require.NoError(m.t, err)
	defer conn.Close()
	require.NoError(m.t, conn.SignIn(m.t.Context()))
	screen, err := testutil.NewScreenClient(conn).Open(m.t.Context(), m.ws, route, params)
	if err != nil {
		return ""
	}
	return plain(screen.Tree())
}

func (m *mac) wait(page, text string) time.Duration {
	m.t.Helper()
	began, last := time.Now(), ""
	ok := testutil.Poll(func() bool {
		last = m.page(page)
		return strings.Contains(last, text)
	}, longWait)
	require.True(m.t, ok, "%q never came on %s of %s: %s", text, page, m.name, last)
	return time.Since(began)
}

func plain(raw []byte) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	var v any
	if json.Unmarshal(raw, &v) != nil || enc.Encode(v) != nil {
		return string(raw)
	}
	return b.String()
}

func (m *mac) rows(prefix string) map[string]string {
	m.t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(m.state, "plugins.db")+"?mode=ro&_pragma=busy_timeout(5000)")
	require.NoError(m.t, err)
	defer db.Close()
	found, err := db.Query("SELECT key, value FROM kv WHERE plugin = 'factory' AND substr(key, 1, ?) = ?", len(prefix), prefix)
	require.NoError(m.t, err)
	defer found.Close()
	out := map[string]string{}
	for found.Next() {
		var k, v string
		require.NoError(m.t, found.Scan(&k, &v))
		out[k] = v
	}
	require.NoError(m.t, found.Err())
	return out
}

func (m *mac) share(board string) (sh struct {
	Phase      string               `json:"phase"`
	Engine     int64                `json:"engine"`
	Rev        boardwire.Revision   `json:"rev"`
	Sending    []boardwire.Revision `json:"sending"`
	StopReason string               `json:"stopReason"`
}) {
	m.t.Helper()
	if v := m.rows("share/" + m.ws + "/" + board)["share/"+m.ws+"/"+board]; v != "" {
		require.NoError(m.t, json.Unmarshal([]byte(v), &sh))
	}
	return sh
}

func (m *mac) token(serverURL, board string) string {
	m.t.Helper()
	account := serverURL
	if board != "" {
		account += "#" + board
	}
	found, err := filepath.Glob(filepath.Join(m.state, "plugin-data", "factory", "team-keys", "*"))
	require.NoError(m.t, err)
	want := strings.ReplaceAll(account, "/", "_")
	for _, path := range found {
		if filepath.Base(path) != want {
			continue
		}
		raw, err := os.ReadFile(path)
		require.NoError(m.t, err)
		token, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		require.NoError(m.t, err)
		return string(token)
	}
	if board != "" {
		return m.token(serverURL, "")
	}
	require.FailNow(m.t, "no token", "%s in %v", want, found)
	return ""
}

func (m *mac) prompts() int {
	raw, err := os.ReadFile(m.fake)
	if err != nil {
		return 0
	}
	return bytes.Count(raw, []byte(`"session/prompt"`))
}

func (m *mac) copyState(to string) {
	m.t.Helper()
	require.Nil(m.t, m.cmd, "stop the Mac before its state is copied")
	require.NoError(m.t, os.RemoveAll(to))
	out, err := exec.Command("cp", "-R", m.state, to).CombinedOutput()
	require.NoError(m.t, err, "%s", out)
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Nori", "-c", "user.email=nori@example.com"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
}

func write(t *testing.T, path, text string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
}

func setting(t *testing.T, name string) string {
	t.Helper()
	v := os.Getenv(name)
	require.NotEmpty(t, v, "%s: run scripts/board-server-e2e.sh", name)
	return v
}

func hostPort(t *testing.T, address string) string {
	t.Helper()
	u, err := url.Parse(address)
	require.NoError(t, err)
	return u.Host
}

func (m *mac) asked(text string) int {
	raw, err := os.ReadFile(m.fake)
	if err != nil {
		return 0
	}
	n := 0
	for line := range bytes.Lines(raw) {
		if bytes.Contains(line, []byte(`"session/prompt"`)) && bytes.Contains(line, []byte(text)) {
			n++
		}
	}
	return n
}

func (m *mac) transcript(session string) string {
	m.t.Helper()
	var out json.RawMessage
	m.must("agents.transcript", map[string]any{"session": session}, &out)
	return plain(out)
}
