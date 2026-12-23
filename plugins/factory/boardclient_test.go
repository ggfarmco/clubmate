package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/boardwire"
)

func fakeServer(t *testing.T, hi boardwire.Hello, rest http.HandlerFunc) *boardClient {
	t.Setenv("CLUBMATE_TEST_MODE", "1")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == boardwire.PathHello {
			_ = json.NewEncoder(w).Encode(hi)
			return
		}
		rest(w, r)
	}))
	t.Cleanup(ts.Close)
	c, err := newBoardClient(ts.URL, []byte("cmb_test"))
	require.NoError(t, err)
	t.Cleanup(c.close)
	return c
}

func TestClientRefusesPlainHTTP(t *testing.T) {
	t.Setenv("CLUBMATE_TEST_MODE", "")
	for _, server := range []string{"http://boards.example.com", "http://127.0.0.1:1", "boards.example.com"} {
		_, err := newBoardClient(server, nil)
		assert.Error(t, err, server)
	}
}

func TestClientSaysWhichSideIsOld(t *testing.T) {
	called := func(http.ResponseWriter, *http.Request) { t.Error("a call after an old hello") }
	err := fakeServer(t, boardwire.Hello{Protocol: 9, Min: 9}, called).call(t.Context(), boardwire.MethodMe, "", nil, nil)
	assert.ErrorIs(t, err, errOldClient)
	err = fakeServer(t, boardwire.Hello{Protocol: 0, Min: 0}, called).call(t.Context(), boardwire.MethodMe, "", nil, nil)
	assert.ErrorIs(t, err, errOldServer)
}

func TestClientTellsARefusalFromADeadServer(t *testing.T) {
	refusal := boardwire.Reply{Error: &boardwire.Error{Code: boardwire.CodeStaleStorage, Message: "old", Revision: &boardwire.Revision{N: 4, ID: "x"}}}
	c := fakeServer(t, boardwire.Hello{Protocol: 1, Min: 1}, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cmb_test" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(refusal)
	})
	err := c.call(t.Context(), boardwire.MethodPublish, "fb_1", boardwire.PublishArgs{}, nil)
	var e *boardwire.Error
	require.ErrorAs(t, err, &e)
	assert.Equal(t, refusal.Error, e)
	assert.NotErrorIs(t, err, errNoServer)

	c.token = ""
	assert.ErrorIs(t, c.call(t.Context(), boardwire.MethodMe, "", nil, nil), errNoServer, "a proxy that answers for a dead server")
}

func TestClientStaysOnItsServer(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("the token went to another server") }))
	defer other.Close()
	c := fakeServer(t, boardwire.Hello{Protocol: 1, Min: 1}, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	})
	assert.Error(t, c.call(t.Context(), boardwire.MethodMe, "", nil, nil))
}

func TestFollowComesBackAfterSilence(t *testing.T) {
	var streams atomic.Int32
	c := fakeServer(t, boardwire.Hello{Protocol: 1, Min: 1}, func(w http.ResponseWriter, r *http.Request) {
		n := streams.Add(1)
		if n > 1 {
			fmt.Fprintf(w, ": hi\n\ndata: {\"board\":\"fb_%d\",\"seq\":%d}\n\n", n, n)
		}
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	c.quiet, c.first = 50*time.Millisecond, time.Millisecond
	var joined, seen atomic.Int32
	go func() {
		c.follow(t.Context(), func() { joined.Add(1) }, func() {}, func(ev boardwire.Event) { seen.Store(int32(ev.Seq)) })
	}()
	testutil.Eventually(t, func() bool { return seen.Load() >= 2 && joined.Load() >= 2 }, 5*time.Second)
}

func TestFollowGoesOnAfterARefusal(t *testing.T) {
	var streams atomic.Int32
	c := fakeServer(t, boardwire.Hello{Protocol: 1, Min: 1}, func(w http.ResponseWriter, r *http.Request) {
		if streams.Add(1) == 1 {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprintf(w, `{"error": {"code": %q, "message": "closed"}}`, boardwire.CodeNoAccess)
			return
		}
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	c.first = time.Millisecond
	var joined atomic.Int32
	go func() { c.follow(t.Context(), func() { joined.Add(1) }, func() {}, func(boardwire.Event) {}) }()
	testutil.Eventually(t, func() bool { return joined.Load() == 1 }, 5*time.Second)
}

func TestBlobWithAnotherHashIsRefused(t *testing.T) {
	c := fakeServer(t, boardwire.Hello{Protocol: 1, Min: 1}, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("text")) })
	sum := sha256.Sum256([]byte("text"))
	good, into := hex.EncodeToString(sum[:]), filepath.Join(t.TempDir(), "a", "doc.md")

	require.ErrorIs(t, c.getBlob(t.Context(), "fb_1", "00"+good[2:], into), errWrongBlob)
	assert.NoFileExists(t, into)
	require.NoError(t, c.getBlob(t.Context(), "fb_1", good, into))
	assert.FileExists(t, into)
}
