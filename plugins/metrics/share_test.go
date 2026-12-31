package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/metrics"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/relayaddr"
)

type fakeRelay struct {
	*httptest.Server

	mu     sync.Mutex
	paths  []string
	bodies []string
	reply  func(day string, w http.ResponseWriter, req *http.Request)
}

func (r *fakeRelay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	r.paths, r.bodies = append(r.paths, req.Method+" "+req.URL.Path), append(r.bodies, string(body))
	reply := r.reply
	r.mu.Unlock()
	if reply != nil {
		reply(filepath.Base(req.URL.Path), w, req)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (r *fakeRelay) take() (paths, bodies []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	paths, bodies = r.paths, r.bodies
	r.paths, r.bodies = nil, nil
	return paths, bodies
}

func newShareFixture(t *testing.T) (*fixture, *fakeRelay) {
	t.Helper()
	r := &fakeRelay{}
	r.Server = httptest.NewServer(r)
	t.Cleanup(r.Close)
	t.Setenv(relayaddr.TestModeEnv, "1")
	t.Setenv(relayaddr.URLEnv, r.URL)
	f := newFixture(t, sample{days: 20})
	f.clock = sampleStart.AddDate(0, 0, 10).Add(12 * time.Hour)
	return f, r
}

func (f *fixture) share(on bool) error {
	args, err := json.Marshal(consentArgs{Kind: metrics.KindSpeed, On: on})
	require.NoError(f.t, err)
	_, err = f.command(f.t.Context(), pluginsdk.CommandRun{By: testutil.Owner, ID: "metrics.consent", Args: args})
	return err
}

func (f *fixture) round(day, hour int) error {
	f.clock = sampleStart.AddDate(0, 0, day).Add(time.Duration(hour) * time.Hour)
	return f.runSharing(f.t.Context())
}

func (f *fixture) previewOf(day string) string {
	out, err := f.command(f.t.Context(), pluginsdk.CommandRun{By: testutil.Owner, ID: "metrics.preview", Args: json.RawMessage(`{"day":"` + day + `"}`)})
	require.NoError(f.t, err)
	return out.(previewState).Document
}

func (f *fixture) storedID() string {
	var c consent
	_, err := f.core.StorageGet(f.t.Context(), consentKey, &c)
	require.NoError(f.t, err)
	return c.ID
}

func TestOnlyWholeDaysAfterTheConsentAreSent(t *testing.T) {
	f, r := newShareFixture(t)
	require.NoError(t, f.round(10, 12))
	assert.Contains(t, f.previewOf(""), `"id":"example"`)
	require.NoError(t, f.share(true))
	require.NoError(t, f.round(10, 14))
	require.NoError(t, f.round(11, 12))
	require.NoError(t, f.round(12, 0))
	paths, _ := r.take()
	assert.Empty(t, paths)

	require.NoError(t, f.round(12, 1))
	require.NoError(t, f.round(12, 2))
	f.restart()
	f.machine.os = "28"
	require.NoError(t, f.round(12, 3))
	f.machine.os = "27"

	paths, bodies := r.take()
	require.Equal(t, []string{"PUT /v1/metrics/speed/2027-01-03"}, paths)
	assert.Equal(t, f.previewOf("2027-01-03"), bodies[0])
	doc, err := metrics.CheckShape(metrics.KindSpeed, []byte(bodies[0]))
	require.NoError(t, err)
	assert.Equal(t, f.storedID(), doc.ID)
	assert.Equal(t, "27 m5", doc.OS+" "+doc.Chip)
}
