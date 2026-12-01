package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAvailabilityOpensClosedTerritoriesAndClosesExcludedOnes(t *testing.T) {
	var mu sync.Mutex
	patched := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/apps/app1/appAvailabilityV2":
			_, _ = w.Write([]byte(`{"data":{"type":"appAvailabilities","id":"av1","attributes":{"availableInNewTerritories":true}}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v2/appAvailabilities/av1/territoryAvailabilities":
			_, _ = w.Write([]byte(`{"data":[` +
				`{"type":"territoryAvailabilities","id":"ta-usa","attributes":{"available":false},"relationships":{"territory":{"data":{"type":"territories","id":"USA"}}}},` +
				`{"type":"territoryAvailabilities","id":"ta-chn","attributes":{"available":true},"relationships":{"territory":{"data":{"type":"territories","id":"CHN"}}}},` +
				`{"type":"territoryAvailabilities","id":"ta-deu","attributes":{"available":true},"relationships":{"territory":{"data":{"type":"territories","id":"DEU"}}}}]}`))
		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/v1/territoryAvailabilities/"):
			var body struct {
				Data struct {
					Attributes struct {
						Available bool `json:"available"`
					} `json:"attributes"`
				} `json:"data"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			mu.Lock()
			patched[strings.TrimPrefix(r.URL.Path, "/v1/territoryAvailabilities/")] = body.Data.Attributes.Available
			mu.Unlock()
			_, _ = w.Write([]byte(`{"data":null}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	p := &planner{
		c:   &client{base: srv.URL, host: srv.Listener.Addr().String(), http: srv.Client(), tokens: &tokenSource{keyID: "K", issuer: "I", key: key}},
		s:   store{AllTerritories: true, ExcludedTerritories: []string{"CHN"}},
		app: &resource{ID: "app1"},
	}

	require.NoError(t, p.availability(context.Background()))
	require.Len(t, p.changes, 1)
	require.Equal(t, []string{"open USA", "close CHN"}, p.changes[0].lines)
	require.NoError(t, p.changes[0].apply(context.Background()))
	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, map[string]bool{"ta-usa": true, "ta-chn": false}, patched)
}

func TestApplyCreatesAMissingVersionReleasedAfterApproval(t *testing.T) {
	var created string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/apps":
			_, _ = w.Write([]byte(`{"data":[{"type":"apps","id":"app1"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/apps/app1/appStoreVersions":
			_, _ = w.Write([]byte(`{"data":[]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/appStoreVersions":
			var body struct {
				Data struct {
					Attributes map[string]string `json:"attributes"`
				} `json:"data"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			created = body.Data.Attributes["versionString"] + " " + body.Data.Attributes["releaseType"]
			_, _ = w.Write([]byte(`{"data":{"type":"appStoreVersions","id":"v11","attributes":{"versionString":"1.1"}}}`))
		default:
			http.NotFound(w, r)
		}
	})
	p := &planner{c: c, s: store{BundleID: "b", Version: "1.1"}}

	require.NoError(t, p.build(context.Background(), false))
	require.Empty(t, created)
	require.Len(t, p.changes, 1)
	require.Equal(t, []string{"none → 1.1, released after approval"}, p.changes[0].lines)
	require.NoError(t, p.findVersion(context.Background(), true))
	require.Equal(t, "1.1 AFTER_APPROVAL", created)
	require.Equal(t, "v11", p.version.ID)
}
