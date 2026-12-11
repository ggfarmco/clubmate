package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func testClient(t *testing.T, handler http.HandlerFunc) *client {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return &client{base: srv.URL, host: srv.Listener.Addr().String(), http: srv.Client(), tokens: &tokenSource{keyID: "k", issuer: "i", key: key}}
}

func TestRequestRefusesPathThatCouldChangeTheHost(t *testing.T) {
	var hits atomic.Int32
	c := testClient(t, func(http.ResponseWriter, *http.Request) { hits.Add(1) })

	_, err := c.raw(context.Background(), "@evil.example/x")
	require.ErrorContains(t, err, "must start with /")
	require.Zero(t, hits.Load())
}

func TestUploadRefusesOperationOutsideTheFile(t *testing.T) {
	var puts atomic.Int32
	var srv string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			puts.Add(1)
			return
		}
		ops, _ := json.Marshal([]map[string]any{{"method": "PUT", "url": srv + "/part", "offset": 2, "length": 10}})
		fmt.Fprintf(w, `{"data":{"id":"s1","attributes":{"uploadOperations":%s}}}`, ops)
	})
	srv = c.base
	path := filepath.Join(t.TempDir(), "a.png")
	require.NoError(t, os.WriteFile(path, []byte("abcd"), 0o600))
	p := &planner{c: c}

	err := p.upload(context.Background(), "set1", shot{name: "a.png", path: path, size: 4})
	require.ErrorContains(t, err, "outside the 4 byte file")
	require.Zero(t, puts.Load())
}
