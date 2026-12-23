package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/apns"
)

const validPush = `{"token":"aa01","environment":"development","type":"alert","collapseID":"ntf_1","payload":{"aps":{"alert":{"body":"secret text"}}}}`

type fixture struct {
	url       string
	apns      *fakeAPNS
	closeAPNS func()
	tokens    string
	studio    string
	logs      *bytes.Buffer
	limiter   *limiter
	devices   string
}

type fakeAPNS struct {
	status int
	reason string

	mu   sync.Mutex
	reqs []apnsRequest
}

type apnsRequest struct {
	path   string
	header http.Header
	body   string
}

func TestPushNeedsAMacToken(t *testing.T) {
	f := newFixture(t)

	noToken, _ := f.post(t, "", validPush)
	wrong, _ := f.post(t, "cmr_wrong", validPush)

	assert.Equal(t, http.StatusUnauthorized, noToken)
	assert.Equal(t, http.StatusUnauthorized, wrong)
	assert.Empty(t, f.apns.requests())
}

func newFixture(t *testing.T, opts ...func(*relay)) *fixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tokens")
	studio, err := addToken(path, "studio")
	require.NoError(t, err)
	toks, err := loadTokens(path)
	require.NoError(t, err)
	fake := &fakeAPNS{status: http.StatusOK}
	apnsServer := httptest.NewServer(fake)
	t.Cleanup(apnsServer.Close)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	client := apns.NewClient(key, "ABC123", "TEAM")
	client.Hosts = map[string]string{apns.EnvDevelopment: apnsServer.URL + "/dev", apns.EnvProduction: apnsServer.URL + "/prod"}
	now := time.Unix(1_800_000_000, 0)
	devicesPath := filepath.Join(t.TempDir(), "devices.json")
	devices, err := loadBindings(devicesPath)
	require.NoError(t, err)
	f := &fixture{
		apns:      fake,
		closeAPNS: apnsServer.Close,
		tokens:    path,
		studio:    studio,
		logs:      &bytes.Buffer{},
		limiter:   newLimiter(pushRate, pushBurst, func() time.Time { return now }),
		devices:   devicesPath,
	}
	r := &relay{tokens: toks, devices: devices, apns: client, limiter: f.limiter, log: log.New(f.logs, "", 0), now: func() time.Time { return now }}
	for _, o := range opts {
		o(r)
	}
	ts := httptest.NewServer(r.handler())
	t.Cleanup(ts.Close)
	f.url = ts.URL
	return f
}

func (f *fixture) post(t *testing.T, token, body string) (int, string) {
	t.Helper()
	return f.do(t, http.MethodPost, "/v1/push", token, body)
}

func (f *fixture) do(t *testing.T, method, path, token, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, f.url+path, strings.NewReader(body))
	require.NoError(t, err)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return res.StatusCode, string(raw)
}

func (a *fakeAPNS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	a.mu.Lock()
	a.reqs = append(a.reqs, apnsRequest{path: r.URL.Path, header: r.Header.Clone(), body: string(raw)})
	status, reason := a.status, a.reason
	a.mu.Unlock()
	w.WriteHeader(status)
	if reason != "" {
		_ = json.NewEncoder(w).Encode(map[string]string{"reason": reason})
	}
}

func (a *fakeAPNS) requests() []apnsRequest {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.reqs
}
