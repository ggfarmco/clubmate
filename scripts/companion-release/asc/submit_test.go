package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func fakeSubmitServer(t *testing.T, itemStatus int, itemBody string) (*planner, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var calls []string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.Path+" "+strings.Join(strings.Fields(string(body)), ""))
		mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/apps":
			_, _ = w.Write([]byte(`{"data":[{"type":"apps","id":"app1"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/apps/app1/appStoreVersions":
			_, _ = w.Write([]byte(`{"data":[{"type":"appStoreVersions","id":"v11","attributes":{"versionString":"1.1"}}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/reviewSubmissions":
			_, _ = w.Write([]byte(`{"data":[]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/reviewSubmissions":
			_, _ = w.Write([]byte(`{"data":{"type":"reviewSubmissions","id":"sub1"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/reviewSubmissions/sub1/items":
			_, _ = w.Write([]byte(`{"data":[]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/reviewSubmissionItems":
			w.WriteHeader(itemStatus)
			_, _ = w.Write([]byte(itemBody))
		case r.Method == http.MethodPatch && r.URL.Path == "/v1/reviewSubmissions/sub1":
			_, _ = w.Write([]byte(`{"data":{"type":"reviewSubmissions","id":"sub1"}}`))
		default:
			http.NotFound(w, r)
		}
	})
	p := &planner{c: c, s: store{BundleID: "com.clubmate.companion", Version: "1.1"}}
	return p, func() []string {
		mu.Lock()
		defer mu.Unlock()
		var writes []string
		for _, call := range calls {
			if !strings.HasPrefix(call, "GET") {
				writes = append(writes, call)
			}
		}
		return writes
	}
}

func TestSubmitAddsTheVersionToANewSubmissionAndSubmitsIt(t *testing.T) {
	p, writes := fakeSubmitServer(t, http.StatusCreated, `{"data":{"type":"reviewSubmissionItems","id":"item1"}}`)
	var out bytes.Buffer

	require.NoError(t, runSubmit(context.Background(), p, &out))
	require.Equal(t, []string{
		`POST /v1/reviewSubmissions {"data":{"attributes":{"platform":"IOS"},"relationships":{"app":{"data":{"id":"app1","type":"apps"}}},"type":"reviewSubmissions"}}`,
		`POST /v1/reviewSubmissionItems {"data":{"relationships":{"appStoreVersion":{"data":{"id":"v11","type":"appStoreVersions"}},"reviewSubmission":{"data":{"id":"sub1","type":"reviewSubmissions"}}},"type":"reviewSubmissionItems"}}`,
		`PATCH /v1/reviewSubmissions/sub1 {"data":{"attributes":{"submitted":true},"id":"sub1","type":"reviewSubmissions"}}`,
	}, writes())
	require.Equal(t, "version 1.1 submitted for review (review submission sub1)\n", out.String())
}

func TestSubmitRefusedNamesTheBlockersAndDoesNotSubmit(t *testing.T) {
	p, writes := fakeSubmitServer(t, http.StatusConflict, `{"errors":[{"status":"409","code":"STATE_ERROR.ENTITY_STATE_INVALID",`+
		`"detail":"appStoreVersions is not in valid state.","meta":{"associatedErrors":{"/v1/appStoreVersions/v11":[`+
		`{"code":"APP_DATA_USAGES_REQUIRED","detail":"App Privacy is not published."}]}}}]}`)

	err := runSubmit(context.Background(), p, io.Discard)
	require.ErrorContains(t, err, "blocker APP_DATA_USAGES_REQUIRED: App Privacy is not published.")
	require.Len(t, writes(), 2)
}
