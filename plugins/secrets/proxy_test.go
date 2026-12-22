package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
)

const apiToken = "ghp_dummy/value+0123456789"

type upstream struct {
	*httptest.Server
	host string
}

func newProxyEnv(t *testing.T, serve http.HandlerFunc) (*testEnv, *upstream) {
	t.Helper()
	srv := httptest.NewTLSServer(serve)
	t.Cleanup(srv.Close)
	e := newEnv(t)
	e.setup = func(p *plugin) {
		p.transport.TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig
	}
	e.restart()
	return e, &upstream{Server: srv, host: strings.TrimPrefix(srv.URL, "https://")}
}

func (e *testEnv) setAPI(base string, more ...map[string]any) {
	e.t.Helper()
	args := []map[string]any{{"kind": kindHTTP, "base": base, "policy": policyAuto}}
	e.set("GH_TOKEN", apiToken, append(args, more...)...)
}

func (e *testEnv) call(method, token, path string, body io.Reader, header ...string) *http.Response {
	e.t.Helper()
	req, err := http.NewRequestWithContext(e.t.Context(), method, e.p.proxy.url+"/c/"+token+path, body)
	require.NoError(e.t, err)
	for i := 0; i < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	client := &http.Client{Transport: &http.Transport{DisableCompression: true, DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	require.NoError(e.t, err)
	e.t.Cleanup(func() { res.Body.Close() })
	return res
}

func bodyOf(t *testing.T, res *http.Response) string {
	t.Helper()
	raw, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return string(raw)
}

func TestProxyAddsTheCredentialAndAudits(t *testing.T) {
	t.Parallel()
	var got *http.Request
	var sent string
	e, up := newProxyEnv(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		got, sent = r, string(raw)
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, "made")
	})
	f := e.agents(agt1)
	e.setAPI(up.URL+"/v1/", map[string]any{"policy": policySession})
	hook := e.hook(`{"decision":"defer"}`)
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		ask := e.waitAsks(f, 1)
		assert.Equal(t, "GH_TOKEN → POST "+up.host+"/v1/repos/a b\nNot shown here: a query, more headers and a body.", ask.Text)
		e.answer(ask, secretsapi.AnswerSession)
	}()

	res := e.call("POST", e.sessionToken(agt1), "/GH_TOKEN/repos/a%20b?page=2", strings.NewReader("hello"),
		"Authorization", "Bearer mine", "Cookie", "a=b", "Proxy-Authorization", "x", "X-HTTP-Method-Override", "DELETE", "X_Original_URL", "/admin", "Accept-Encoding", "gzip", "X-Trace", "7")

	<-answered
	assert.Equal(t, []string{"query", "headers", "body"}, hook.got(secretsapi.HookRequested)[0].Hidden)
	assert.Equal(t, http.StatusCreated, res.StatusCode)
	assert.Equal(t, "made", bodyOf(t, res))
	assert.Equal(t, "hello", sent)
	assert.Equal(t, "/v1/repos/a%20b?page=2", got.RequestURI)
	assert.Equal(t, up.host, got.Host)
	assert.Equal(t, "Bearer "+apiToken, got.Header.Get("Authorization"))
	assert.Equal(t, "identity", got.Header.Get("Accept-Encoding"))
	assert.Equal(t, "7", got.Header.Get("X-Trace"))
	for _, name := range []string{"Cookie", "Proxy-Authorization", "X-Http-Method-Override", "X_original_url"} {
		assert.Empty(t, got.Header.Values(name), name)
	}
	uses := e.uses("GH_TOKEN")
	require.Len(t, uses, 1)
	assert.Equal(t, Record{Session: agt1, SessionTitle: "Session 1", Workspace: testWorkspace, Caller: "session", Secret: "GH_TOKEN", Mode: modeProxy, Target: "POST " + up.host + "/v1/repos/a b", Decision: decisionAllowed, Why: whySession, Device: "mac", Result: "HTTP 201", HookHash: "abc"}, withoutTime(uses[0]))
}

func withoutTime(r Record) Record {
	r = withoutID(r)
	r.DurationMS = 0
	return r
}

func TestAnAnswerIsForTheRequestThatAsked(t *testing.T) {
	t.Parallel()
	var sent []string
	e, up := newProxyEnv(t, func(_ http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		sent = append(sent, string(raw))
	})
	f := e.agents(agt1)
	e.p.askWait = 0
	e.setAPI(up.URL, map[string]any{"policy": policyEach})
	token := e.sessionToken(agt1)
	post := func(body io.Reader, header ...string) int {
		return e.call("POST", token, "/GH_TOKEN/x", body, header...).StatusCode
	}
	require.Equal(t, http.StatusForbidden, post(strings.NewReader("one")))
	e.answer(f.asked()[0], secretsapi.AnswerOnce)

	assert.Equal(t, http.StatusForbidden, post(strings.NewReader("two")))
	assert.Equal(t, http.StatusForbidden, post(nil))
	assert.Equal(t, http.StatusForbidden, post(strings.NewReader("one"), "X-Account", "other"))
	assert.Equal(t, http.StatusForbidden, post(strings.NewReader("one"), "Accept", "text/x-other"))
	assert.Equal(t, http.StatusOK, post(strings.NewReader("one")))
	assert.Equal(t, []string{"one"}, sent)
}

func TestAReplacedTokenIsNotSentFromTheCache(t *testing.T) {
	t.Parallel()
	got := ""
	e, up := newProxyEnv(t, func(_ http.ResponseWriter, r *http.Request) { got = r.Header.Get("Authorization") })
	e.agents(agt1)
	e.setAPI(up.URL)
	token := e.sessionToken(agt1)
	e.call("GET", token, "/GH_TOKEN/x", nil)
	require.Equal(t, "Bearer "+apiToken, got)

	require.NoError(t, e.user("secrets.delete", map[string]any{"name": "GH_TOKEN"}, nil))
	e.setAPI(up.URL, map[string]any{"value": "another-dummy-token"})
	e.call("GET", token, "/GH_TOKEN/x", nil)

	assert.Equal(t, "Bearer another-dummy-token", got)
}

func TestPathFormsCannotLeaveTheAllowlist(t *testing.T) {
	t.Parallel()
	seen := ""
	e, up := newProxyEnv(t, func(_ http.ResponseWriter, r *http.Request) { seen = r.RequestURI })
	e.agents(agt1)
	e.setAPI(up.URL, map[string]any{"paths": []string{"/repos/example/"}, "methods": []string{"get"}})
	token := e.sessionToken(agt1)

	for path, want := range map[string]string{
		"/repos/example":                  "/repos/example",
		"/repos/example/app/":             "/repos/example/app/",
		"/repos//example/./app":           "/repos/example/app",
		"/repos/example/a%3Fb":            "/repos/example/a%3Fb",
		"/repos/example/100%25":           "/repos/example/100%25",
		"/repos/x/../example/app":         "/repos/example/app",
		"/repos/example2":                 "",
		"/repos/example/../../user":       "",
		"/repos/example/%2e%2e/%2E./user": "",
		"/repos/example/%252e%252e/user":  "",
		"/repos/example/..%2f..%2fuser":   "",
		"/repos/example/..%5cuser":        "",
		"/repos/example/..;/..;/user":     "",
		"/repos/example/%00":              "",
		"//user":                          "",
		"":                                "",
	} {
		seen = ""
		res := e.call("GET", token, "/GH_TOKEN"+path, nil)
		assert.Equal(t, want, seen, path)
		assert.Equal(t, want == "", res.StatusCode == http.StatusForbidden, path)
	}
	assert.Equal(t, http.StatusForbidden, e.call("DELETE", token, "/GH_TOKEN/repos/example", nil).StatusCode)
	assert.Equal(t, http.StatusForbidden, e.call("GET", token, "/GH_TOKEN/repos/example", nil, "Connection", "Upgrade", "Upgrade", "websocket").StatusCode)
}

func TestRedirectDoesNotCarryTheCredential(t *testing.T) {
	t.Parallel()
	var other atomic.Int64
	away := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { other.Add(1) }))
	defer away.Close()
	e, up := newProxyEnv(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, away.URL+"/next?key="+url.QueryEscape(r.URL.Query().Get("key")), http.StatusFound)
	})
	e.agents(agt1)
	e.setAPI(up.URL, map[string]any{"query": "key"})

	res := e.call("GET", e.sessionToken(agt1), "/GH_TOKEN/x?key=mine&%6Bey=mine", nil)

	assert.Equal(t, http.StatusFound, res.StatusCode)
	assert.Equal(t, away.URL+"/next?key=‹GH_TOKEN›", res.Header.Get("Location"))
	assert.Zero(t, other.Load())
}

func TestEchoedTokenIsMaskedInHeadersAndBody(t *testing.T) {
	t.Parallel()
	e, up := newProxyEnv(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Echo", r.Header.Get("X-Api-Key"))
		w.Header().Set("Set-Cookie", "session=1")
		w.Header().Set("Trailer", "X-Late")
		if r.URL.Path == "/zip" {
			w.Header().Set("Content-Encoding", "gzip")
		}
		half := len(apiToken) / 2
		_, _ = io.WriteString(w, "you sent "+apiToken[:half])
		w.(http.Flusher).Flush()
		_, _ = io.WriteString(w, apiToken[half:]+".")
		w.Header().Set("X-Late", apiToken)
	})
	e.agents(agt1)
	e.setAPI(up.URL, map[string]any{"header": "X-Api-Key", "template": "key {value}"})
	token := e.sessionToken(agt1)

	res := e.call("GET", token, "/GH_TOKEN/x", nil)

	assert.Equal(t, "key ‹GH_TOKEN›", res.Header.Get("X-Echo"))
	assert.Equal(t, "you sent ‹GH_TOKEN›.", bodyOf(t, res))
	assert.Empty(t, res.Header.Values("Set-Cookie"))
	assert.Empty(t, res.Trailer)
	zipped := e.call("GET", token, "/GH_TOKEN/zip", nil)
	assert.Equal(t, http.StatusBadGateway, zipped.StatusCode)
	assert.NotContains(t, bodyOf(t, zipped), "you sent")
}

func TestStreamedReplyIsNotHeldBack(t *testing.T) {
	t.Parallel()
	next := make(chan struct{})
	e, up := newProxyEnv(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: one\n\n")
		w.(http.Flusher).Flush()
		<-next
		_, _ = io.WriteString(w, "data: two\n\n")
	})
	e.agents(agt1)
	e.setAPI(up.URL)

	res := e.call("GET", e.sessionToken(agt1), "/GH_TOKEN/events", nil)
	events := bufio.NewReader(res.Body)
	first, err := events.ReadString('\n')
	close(next)

	require.NoError(t, err)
	assert.Equal(t, "data: one\n", first)
	rest, err := io.ReadAll(events)
	require.NoError(t, err)
	assert.Equal(t, "\ndata: two\n\n", string(rest))
}

func TestUnknownCallerGets403(t *testing.T) {
	t.Parallel()
	var hits atomic.Int64
	e, up := newProxyEnv(t, func(http.ResponseWriter, *http.Request) { hits.Add(1) })
	e.agents(agt1)
	e.setAPI(up.URL)
	e.set("DB", "postgres://dummy")
	e.setAPI(up.URL, map[string]any{"name": "ELSEWHERE", "allWorkspaces": false, "scope": []string{"ws_2"}})
	good := e.sessionToken(agt1)

	for _, tt := range []struct{ token, path, want string }{
		{"cst_x.y", "/GH_TOKEN/x", errNoCaller.Error()},
		{e.sessionToken("agt_00000000000000ff"), "/GH_TOKEN/x", errCallerGone.Error()},
		{good, "/NOPE/x", "there is no secret NOPE"},
		{good, "/DB/x", "DB is no API token"},
		{good, "/ELSEWHERE/x", "ELSEWHERE does not work in this workspace"},
	} {
		res := e.call("GET", tt.token, tt.path, nil)
		assert.Equal(t, http.StatusForbidden, res.StatusCode, tt.want)
		assert.Contains(t, bodyOf(t, res), tt.want)
	}
	assert.Zero(t, hits.Load())
	assert.Equal(t, decisionRefused, e.uses("ELSEWHERE")[0].Decision)
}

func (e *testEnv) callerURL() string {
	e.t.Helper()
	var out secretsapi.Token
	require.NoError(e.t, e.run(pluginsdk.CommandRun{ID: "secrets.caller-token", Via: "agents"}, secretsapi.SessionToken(agt1), &out))
	return out.URL
}

func TestProxyKeepsItsPortAfterARestart(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.agents(agt1)
	first := e.callerURL()
	assert.Equal(t, e.p.proxy.url, first)

	e.restart()
	assert.Equal(t, first, e.callerURL())

	e.p.stop()
	testutil.Eventually(t, func() bool {
		other, err := net.Listen("tcp4", strings.TrimPrefix(first, "http://"))
		if err == nil {
			t.Cleanup(func() { other.Close() })
		}
		return err == nil
	}, 5*time.Second)
	e.start()
	assert.NotEqual(t, first, e.callerURL())
}

func TestAPITokenGoesToAProgramOnlyWithAnEnvName(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.agents(agt1)
	e.setAPI("https://api.example.com")
	_, err := e.begin(e.sessionToken(agt1), []string{argvGH}, "GH_TOKEN")
	require.ErrorContains(t, err, "GH_TOKEN has no env name")

	require.NoError(t, e.user("secrets.set", map[string]any{"name": "GH_TOKEN", "env": "GITHUB_TOKEN"}, nil))
	run, err := e.begin(e.sessionToken(agt1), []string{argvGH}, "GH_TOKEN")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"GITHUB_TOKEN": apiToken}, run.Env)
}

func TestAPITokenRuleIsChecked(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for i, rule := range []map[string]any{
		nil,
		{"base": "http://api.example.com"},
		{"base": "https://user@api.example.com"},
		{"base": "https://api.example.com?x=1"},
		{"base": "https:///x"},
		{"base": "https://api.example.com", "header": "Host", "template": "{value}"},
		{"base": "https://api.example.com", "header": "X Key", "template": "{value}"},
		{"base": "https://api.example.com", "header": "X-Key", "template": "none"},
		{"base": "https://api.example.com", "header": "X-Key", "template": "{value}\r\nX: y"},
		{"base": "https://api.example.com", "header": "X-Key", "template": "{value}", "query": "key"},
		{"base": "https://api.example.com", "methods": []string{"CONNECT"}},
		{"base": "https://api.example.com", "paths": []string{"repos"}},
		{"base": "https://api.example.com", "paths": []string{"/a%2fb"}},
	} {
		args := setArgs("T", apiToken, map[string]any{"kind": kindHTTP}, rule)
		assert.Error(t, e.user("secrets.set", args, nil), fmt.Sprint(i, rule))
	}
	assert.Error(t, e.user("secrets.set", setArgs("T", "two\nlines of text", map[string]any{"kind": kindHTTP, "base": "https://api.example.com"}), nil))

	e.setAPI("https://API.example.com:443/v1/", map[string]any{"methods": []string{"get", "POST"}, "paths": []string{"/a//b/"}})
	s, _, err := e.p.secret(t.Context(), "GH_TOKEN")
	require.NoError(t, err)
	assert.Equal(t, &HTTPRule{Base: "https://api.example.com/v1", Header: "Authorization", Template: "Bearer {value}", Methods: []string{"GET", "POST"}, Paths: []string{"/a/b"}}, s.HTTP)
	var list []map[string]any
	require.NoError(t, e.agent("secrets.list", agt1, nil, &list))
	assert.Equal(t, "$CLUBMATE_SECRETS_URL/c/$CLUBMATE_SECRETS_CALLER/GH_TOKEN", list[0]["proxy"])
}

func TestAPITokenSheet(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	require.NoError(t, e.ui(actAdd, "add", nil))
	form := map[string]any{"name": "GH_TOKEN", "value": apiToken, "base": "api.github.com", "sent": sentHeader, "header": "X-Api-Key", "methods": "get, post", "paths": "repos", "env": ""}
	require.NoError(t, e.ui(actSent, "sent", sentHeader))
	require.NoError(t, e.ui(actSave, e.sheet(), form))
	e.shows("Start it with https://")
	e.shows("Put {value} where the key goes")
	e.shows("Start each path with /")

	form["base"], form["header"], form["paths"] = "https://api.github.com", "X-Api-Key: {value}", ""
	require.NoError(t, e.ui(actSave, e.sheet(), form))
	e.shows("API token · api.github.com · GET, POST")
	s, _, err := e.p.secret(t.Context(), "GH_TOKEN")
	require.NoError(t, err)
	assert.Equal(t, &HTTPRule{Base: "https://api.github.com", Header: "X-Api-Key", Template: "{value}", Methods: []string{"GET", "POST"}}, s.HTTP)
	assert.Empty(t, s.Env)

	require.NoError(t, e.ui(actOpen, "secrets", "GH_TOKEN"))
	e.shows("X-Api-Key: {value}")
	require.NoError(t, e.ui(actSave, e.sheet(), map[string]any{"methods": "GET"}))
	testutil.Eventually(t, func() bool { s, _, _ := e.p.secret(t.Context(), "GH_TOKEN"); return len(s.HTTP.Methods) == 1 }, 5*time.Second)
	assert.Equal(t, apiToken, e.value("GH_TOKEN"))
}
