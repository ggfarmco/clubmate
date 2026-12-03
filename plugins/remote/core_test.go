package main

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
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

	"clubmate/internal/plugin"
	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/report"
)

const alphaManifest = `{"id":"alpha","name":"alpha","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"alpha.say","title":"Say","remote":true}],"sections":[{"id":"alpha","title":"Alpha"}]}}`

func TestRemoteThroughCore(t *testing.T) {
	t.Setenv(listenEnv, "127.0.0.1:0")
	h := testutil.NewHarness(t)
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", nil)
	require.NoError(t, err)
	h.Start(t, testutil.BuildPluginDir(t, "clubmate/plugins/remote", "plugins/remote/plugin.json"), testutil.EchoPluginDirAs(t, alphaManifest))
	testutil.Eventually(t, func() bool {
		sts := h.Sup.Statuses()
		return len(sts) == 2 && sts[0].State == "running" && sts[1].State == "running"
	}, 10*time.Second)
	c := h.Client(t)
	var pr pairResult
	testutil.Eventually(t, func() bool {
		return c.Call(t.Context(), "command.run", map[string]any{"id": "remote.pair", "workspaceId": ""}, &pr) == nil
	}, 10*time.Second)
	link, err := url.Parse(pr.Link)
	require.NoError(t, err)
	base := "http://" + net.JoinHostPort(link.Query().Get("h"), link.Query().Get("p"))

	res := post(t, base, "/v1/pair", "", pairRequest{Code: pr.Code, Device: deviceInfo{ID: "phone", Name: "iPhone", Model: "iPhone"}})
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	var paired pairResponse
	require.NoError(t, json.NewDecoder(res.Body).Decode(&paired))
	var hello helloResult
	testutil.Eventually(t, func() bool {
		rpcCall(t, base, paired.Token, "hello", nil, &hello)
		return len(hello.Commands) > 0
	}, 10*time.Second)
	var said map[string]any
	rpcCall(t, base, paired.Token, "command", map[string]any{"id": "alpha.say", "workspace": p.ID, "args": map[string]any{"text": "hi"}}, &said)
	_, stream := openEvents(t, base, paired.Token, "")
	require.Equal(t, ": connected", frame(t, stream))
	id := streamID(t, stream)
	_, err = h.Bus.Publish(t.Context(), "agents.changed", "test", json.RawMessage(`{"workspace":"`+p.ID+`"}`))
	require.NoError(t, err)
	busFrame := frame(t, stream)
	rpcCall(t, base, paired.Token, "uiWatch", map[string]any{"stream": id, "workspace": p.ID, "slots": []string{"alpha.main"}}, new(json.RawMessage))
	var echoed map[string]any
	rpcCall(t, base, paired.Token, "uiEvent", map[string]any{"workspace": p.ID, "slot": "alpha.main", "nodeId": "x", "action": "say", "value": "hi"}, &echoed)
	var present []string
	require.NoError(t, c.Call(t.Context(), "ui.presence", struct{}{}, &present))
	replayed := frame(t, stream)
	require.NoError(t, h.PluginCall(t, "alpha", "ui.render", map[string]any{"workspaceId": p.ID, "slot": "alpha.main", "tree": map[string]any{"type": "empty", "props": map[string]any{"text": "hi"}}}))
	rpcCall(t, base, paired.Token, "pushToken", pushTokenRequest{Token: "aa01", Environment: "production"}, new(json.RawMessage))
	var devices []deviceView
	require.NoError(t, c.Call(t.Context(), "command.run", map[string]any{"id": "remote.devices", "workspaceId": ""}, &devices))

	assert.Equal(t, []string{"alpha.say"}, hello.Commands)
	assert.Equal(t, "alpha", said["plugin"])
	assert.Contains(t, busFrame, `"workspace":"`+p.ID+`"`)
	assert.Equal(t, "event: ui\ndata: {\"workspace\":\""+p.ID+`","slot":"alpha.main","rev":1,"tree":{"type":"text","props":{"text":"hello"}}}`, replayed)
	assert.Equal(t, "event: ui\ndata: {\"workspace\":\""+p.ID+`","slot":"alpha.main","rev":2,"tree":{"props":{"text":"hi"},"type":"empty"}}`, frame(t, stream))
	assert.Equal(t, []string{p.ID}, present)
	assert.Equal(t, map[string]any{"said": "hi", "plugin": "alpha"}, echoed)
	require.Len(t, devices, 1)
	assert.True(t, devices[0].Connected)
	assert.True(t, devices[0].Push)
	assert.True(t, strings.HasPrefix(pr.Link, "clubmate://pair?v=1&c="+pr.Code+"&h=127.0.0.1&p="))
}

func TestScreenThroughCore(t *testing.T) {
	t.Setenv(listenEnv, "127.0.0.1:0")
	h := testutil.NewHarness(t, plugin.WithEnv("ECHO_ACT_SCREEN=alpha.item"))
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", nil)
	require.NoError(t, err)
	h.Start(t, testutil.BuildPluginDir(t, "clubmate/plugins/remote", "plugins/remote/plugin.json"), testutil.EchoPluginDirAs(t, screenManifest))
	c := h.Client(t)
	var pr pairResult
	testutil.Eventually(t, func() bool {
		return c.Call(t.Context(), "command.run", map[string]any{"id": "remote.pair", "workspaceId": ""}, &pr) == nil
	}, 10*time.Second)
	link, err := url.Parse(pr.Link)
	require.NoError(t, err)
	base := "http://" + net.JoinHostPort(link.Query().Get("h"), link.Query().Get("p"))
	res := post(t, base, "/v1/pair", "", pairRequest{Code: pr.Code, Device: deviceInfo{ID: "phone", Name: "iPhone", Model: "iPhone"}})
	defer res.Body.Close()
	var paired pairResponse
	require.NoError(t, json.NewDecoder(res.Body).Decode(&paired))
	var hello helloResult
	rpcCall(t, base, paired.Token, "hello", helloRequest{App: &phoneApp{Version: "1.3", Build: "1600", UI: &phoneUI{V: 2, Nodes: map[string]int{"text": 1}}}}, &hello)
	_, stream := openEvents(t, base, paired.Token, "")
	require.Equal(t, ": connected", frame(t, stream))
	id := streamID(t, stream)

	rpcCall(t, base, paired.Token, "uiOpen", map[string]any{"stream": id, "sid": "s1", "workspace": p.ID, "route": "alpha.item", "params": map[string]string{"id": "7"}, "env": phoneEnv}, new(json.RawMessage))
	full := nextUI2(t, stream)
	var acted map[string]any
	rpcCall(t, base, paired.Token, "uiAct", map[string]any{"workspace": p.ID, "route": "alpha.item", "params": map[string]string{"id": "7"}, "action": "bump", "requestId": "a1"}, &acted)
	patch := nextUI2(t, stream)
	var present []string
	require.NoError(t, c.Call(t.Context(), "ui.presence", struct{}{}, &present))

	require.NotNil(t, hello.UI2)
	assert.JSONEq(t, `[{"id":"alpha.item","params":["id"],"plugin":"alpha","presentation":"push","scope":"workspace"}]`, string(mustJSON(t, hello.UI2.Routes)))
	assert.Equal(t, "s1", full["sid"])
	assert.JSONEq(t, `{"type":"text","id":"$","props":{"text":"0"}}`, string(mustJSON(t, full["tree"])))
	assert.Equal(t, "a1", acted["result"])
	assert.Equal(t, "s1", patch["sid"])
	assert.Greater(t, patch["rev"], full["rev"])
	assert.NotEmpty(t, patch["ops"])
	assert.Equal(t, []string{p.ID}, present)
}

const screenManifest = `{"id":"alpha","name":"alpha","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"sections":[{"id":"alpha","title":"Alpha"}],"screens":[{"id":"alpha.item","params":["id"]}]}}`

func nextUI2(t *testing.T, r *bufio.Reader) map[string]any {
	t.Helper()
	for {
		data, ok := strings.CutPrefix(frame(t, r), "event: ui2\ndata: ")
		if !ok {
			continue
		}
		var out map[string]any
		require.NoError(t, json.Unmarshal([]byte(data), &out))
		return out
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return raw
}

func rpcCall(t *testing.T, base, token, method string, params, out any) {
	t.Helper()
	body := rpcReply(t, base, token, method, params)
	require.Nil(t, body.Error)
	require.NoError(t, json.Unmarshal(body.Result, out))
}

func rpcReply(t *testing.T, base, token, method string, params any) reply {
	t.Helper()
	raw, err := json.Marshal(params)
	require.NoError(t, err)
	res := post(t, base, "/v1/rpc", token, rpcRequest{Method: method, Params: raw})
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	var body reply
	require.NoError(t, json.NewDecoder(res.Body).Decode(&body))
	return body
}

func TestPhoneReportThroughCore(t *testing.T) {
	t.Setenv(listenEnv, "127.0.0.1:0")
	t.Setenv(testModeEnv, "1")
	uploads := make(chan []byte, 1)
	var tries atomic.Int32
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != reportsPath {
			return
		}
		body, _ := io.ReadAll(r.Body)
		if tries.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		uploads <- body
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"rpt_phone"}`)
	}))
	t.Cleanup(relay.Close)
	h := testutil.NewHarness(t)
	rpc.WithDirs(h.Dirs)(h.Srv)
	h.Start(t, testutil.BuildPluginDir(t, "clubmate/plugins/remote", "plugins/remote/plugin.json"))
	c := h.Client(t)
	var pr pairResult
	testutil.Eventually(t, func() bool {
		return c.Call(t.Context(), "command.run", map[string]any{"id": "remote.pair", "workspaceId": ""}, &pr) == nil
	}, 10*time.Second)
	require.NoError(t, c.Call(t.Context(), "command.run", map[string]any{"id": "remote.set-push-relay", "workspaceId": "", "args": map[string]any{"url": relay.URL, "token": "mac"}}, nil))
	link, err := url.Parse(pr.Link)
	require.NoError(t, err)
	base := "http://" + net.JoinHostPort(link.Query().Get("h"), link.Query().Get("p"))
	res := post(t, base, "/v1/pair", "", pairRequest{Code: pr.Code, Device: deviceInfo{ID: "phone", Name: "Cali's iPhone", Model: "iPhone17,1"}})
	defer res.Body.Close()
	var paired pairResponse
	require.NoError(t, json.NewDecoder(res.Body).Decode(&paired))

	big := make([]byte, 11<<20)
	_, err = rand.Read(big)
	require.NoError(t, err)
	params := phoneReportParams("r1")
	params["files"] = []map[string]any{{"name": "phone/events.log", "data": []byte("12:00 offline")}, {"name": "phone/screenshot.png", "data": big}}
	first := rpcReply(t, base, paired.Token, "report", params)
	require.NotNil(t, first.Error)
	assert.Equal(t, codeFailed, first.Error.Code)
	var sent phoneReportResult
	rpcCall(t, base, paired.Token, "report", params, &sent)

	assert.Equal(t, "rpt_phone", sent.ID)
	meta, err := report.ReadMeta(<-uploads)
	require.NoError(t, err)
	assert.Equal(t, [3]string{"phone", "Cali's iPhone", "can't connect"}, [3]string{meta.Source, meta.Device, meta.Text})
	assert.Contains(t, meta.Files, "phone/events.log")
	assert.Contains(t, meta.Files, "logs/plugins/remote.log")
}
