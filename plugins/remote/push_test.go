package main

import (
	"cmp"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

const relayToken = "cmr_test"

type fakeRelay struct {
	reply   string
	devices int
	refuse  int
	hang    chan struct{}

	mu         sync.Mutex
	reqs       []relayCall
	registered [][]string
}

type relayCall struct {
	path string
	auth string
	body map[string]any
}

func (f *fixture) withRelay(t *testing.T) *fakeRelay {
	t.Helper()
	relay := &fakeRelay{reply: `{"status":200,"reason":""}`}
	ts := httptest.NewTLSServer(relay)
	t.Cleanup(ts.Close)
	f.relayServer = ts
	f.srv.relay.client = ts.Client()
	require.NoError(t, f.srv.relay.configure(t.Context(), ts.URL, relayToken))
	return relay
}

func (f *fixture) pairNamed(t *testing.T, name string) string {
	t.Helper()
	return f.pairDevice(t, deviceInfo{ID: name, Name: name, Model: "iPhone"}).Token
}

func (f *fixture) pushNotification(t *testing.T, payload string) pushResult {
	t.Helper()
	res, err := f.srv.pushCommand(t.Context(), "prj_1", true, pushArgs{Notification: payload})
	require.NoError(t, err)
	return res
}

func (f *fixture) setPushToken(t *testing.T, token, push, env string) {
	t.Helper()
	d, ok := f.srv.devices.authenticate(t.Context(), token)
	require.True(t, ok)
	raw, err := json.Marshal(pushTokenRequest{Token: push, Environment: env})
	require.NoError(t, err)
	_, err = deviceCommands[devicePushTokenCommand](f.srv, t.Context(), d, raw)
	require.NoError(t, err)
}

func (r *fakeRelay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	raw, _ := io.ReadAll(req.Body)
	if req.URL.Path == relayDevicesPath {
		var d relayDevices
		_ = json.Unmarshal(raw, &d)
		r.mu.Lock()
		r.registered = append(r.registered, d.Tokens)
		status := cmp.Or(r.devices, http.StatusNoContent)
		r.mu.Unlock()
		w.WriteHeader(status)
		return
	}
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	r.mu.Lock()
	r.reqs = append(r.reqs, relayCall{path: req.URL.Path, auth: req.Header.Get("Authorization"), body: body})
	reply := r.reply
	refuse := r.refuse > 0
	r.refuse = max(0, r.refuse-1)
	r.mu.Unlock()
	if r.hang != nil {
		select {
		case <-r.hang:
		case <-req.Context().Done():
		}
		return
	}
	if refuse {
		http.Error(w, "device token not registered for this Mac", http.StatusForbidden)
		return
	}
	if reply == "" {
		http.Error(w, "too many pushes", http.StatusTooManyRequests)
		return
	}
	_, _ = io.WriteString(w, reply)
}

func (r *fakeRelay) requests() []relayCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reqs
}
