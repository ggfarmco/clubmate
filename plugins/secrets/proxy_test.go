package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
