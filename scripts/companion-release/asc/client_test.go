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

func TestAllFollowsNextLinksAndKeepsOrder(t *testing.T) {
	var srv string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			fmt.Fprint(w, `{"data":[{"id":"3"}],"included":[{"id":"i2"}]}`)
			return
		}
		fmt.Fprintf(w, `{"data":[{"id":"1"},{"id":"2"}],"included":[{"id":"i1"}],"links":{"next":%q}}`, srv+"/v1/items?page=2")
	})
	srv = c.base

	items, included, err := c.all(context.Background(), "/v1/items")
	require.NoError(t, err)
	require.Equal(t, []string{"1", "2", "3"}, ids(items))
	require.Equal(t, []string{"i1", "i2"}, ids(included))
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

func ids(rs []resource) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.ID)
	}
	return out
}
