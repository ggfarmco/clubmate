package main

import (
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"clubmate/internal/testutil"
	"clubmate/internal/tunnelrelay"
	"clubmate/pkg/report"
	"clubmate/plugins/internal/relayaddr"
)

type signupStep struct {
	status     int
	retryAfter string
}

type fakeSignup struct {
	srv *httptest.Server

	mu      sync.Mutex
	steps   []signupStep
	keys    []string
	tokens  []string
	calls   int
	revoked map[string]bool

	hold chan struct{}
	held atomic.Int32
}

func newFakeSignup(t *testing.T, steps ...signupStep) *fakeSignup {
	t.Helper()
	s := &fakeSignup{steps: steps, revoked: map[string]bool{}}
	s.srv = httptest.NewServer(http.HandlerFunc(s.handle))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *fakeSignup) handle(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	switch {
	case r.Method == http.MethodPost && r.URL.Path == relayMacsPath:
		if s.hold != nil {
			s.held.Add(1)
			select {
			case <-s.hold:
			case <-r.Context().Done():
				return
			}
		}
		s.signup(w, r)
	case r.URL.Path == relayDevicesPath:
		if s.isRevoked(token) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == macStreamPath:
		w.Header().Set(tunnelrelay.HeaderRelay, "1")
		if s.isRevoked(token) {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set(tunnelrelay.HeaderStream, "s-"+token)
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, ": ok\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	case r.URL.Path == macTicketsPath:
		w.Header().Set(tunnelrelay.HeaderRelay, "1")
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *fakeSignup) signup(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	sec, _ := strconv.ParseInt(r.Header.Get(report.HeaderTime), 10, 64)
	pub, err := report.Verify(r, body, time.Unix(sec, 0))
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.keys = append(s.keys, hex.EncodeToString(pub))
	var step signupStep
	if len(s.steps) > 0 {
		step, s.steps = s.steps[0], s.steps[1:]
	}
	if step.status != 0 {
		if step.retryAfter != "" {
			w.Header().Set("Retry-After", step.retryAfter)
		}
		http.Error(w, "refused", step.status)
		return
	}
	token := "cmr_" + strconv.Itoa(s.calls)
	s.tokens = append(s.tokens, token)
	w.WriteHeader(http.StatusCreated)
	_, _ = fmt.Fprintf(w, `{"token":%q,"name":"k-test"}`, token)
}

func (s *fakeSignup) isRevoked(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.revoked[token]
}

func (s *fakeSignup) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func newSignupFixture(t *testing.T, steps ...signupStep) (*fixture, *fakeSignup) {
	t.Helper()
	fs := newFakeSignup(t, steps...)
	t.Setenv(testModeEnv, "1")
	t.Setenv(relayaddr.URLEnv, fs.srv.URL)
	f := newFixture(t)
	f.srv.relay.dir = t.TempDir()
	f.srv.relay.first, f.srv.relay.max = 5*time.Millisecond, 20*time.Millisecond
	f.srv.relay.setAccess(true)
	return f, fs
}

func TestSignUpRunsOnlyWhileCompanionAccessIsOn(t *testing.T) {
	f, fs := newSignupFixture(t, signupStep{status: http.StatusServiceUnavailable}, signupStep{status: http.StatusServiceUnavailable}, signupStep{status: http.StatusServiceUnavailable})
	relay := f.srv.relay
	relay.setAccess(false)

	relay.ensure()
	testutil.Never(t, func() bool { return fs.callCount() > 0 }, 200*time.Millisecond)
	relay.setAccess(true)
	relay.ensure()
	testutil.Eventually(t, func() bool { return fs.callCount() >= 1 }, 10*time.Second)
	relay.setAccess(false)
	var seen int
	testutil.Eventually(t, func() bool {
		n := fs.callCount()
		stable := n == seen
		seen = n
		return stable
	}, 10*time.Second)
	count := fs.callCount()

	testutil.Never(t, func() bool { return fs.callCount() > count }, 200*time.Millisecond)
	assert.Equal(t, detailAccessOff, relay.view(false).Detail)
}
