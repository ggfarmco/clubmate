package main

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/tunnelrelay"
	"clubmate/pkg/apns"
	"clubmate/pkg/report"
)

type signupFixture struct {
	*reportFixture
	apns *fakeAPNS
}

func TestSignupNewKeyPushesOnlyToRegisteredDevices(t *testing.T) {
	f := newSignupFixture(t)

	res, reply := f.signup(t, f.key)
	before := f.push(t, reply.Token, "aa01")
	devices := f.call(t, http.MethodPut, "/v1/devices", reply.Token, `{"tokens":["aa01"]}`)
	after := f.push(t, reply.Token, "aa01")

	require.Equal(t, http.StatusCreated, res.Code)
	assert.Equal(t, macName(f.key.Public().(ed25519.PublicKey)), reply.Name)
	assert.True(t, strings.HasPrefix(reply.Token, tokenPrefix))
	assert.Equal(t, http.StatusForbidden, before)
	assert.Equal(t, http.StatusNoContent, devices.Code)
	assert.Equal(t, http.StatusOK, after)
	assert.Len(t, f.apns.requests(), 1)
	assert.Contains(t, f.logs.String(), "signup "+reply.Name+" new 192.0.2.1\n")
	assert.NotContains(t, f.logs.String(), reply.Token)
}

func TestSignupAgainReplacesTheTokenAndKeepsTheDevices(t *testing.T) {
	f := newSignupFixture(t)
	_, first := f.signup(t, f.key)
	require.Equal(t, http.StatusNoContent, f.call(t, http.MethodPut, "/v1/devices", first.Token, `{"tokens":["aa01"]}`).Code)

	res, again := f.signup(t, f.key)

	require.Equal(t, http.StatusOK, res.Code)
	assert.Equal(t, first.Name, again.Name)
	assert.NotEqual(t, first.Token, again.Token)
	assert.Equal(t, http.StatusUnauthorized, f.push(t, first.Token, "aa01"))
	assert.Equal(t, http.StatusOK, f.push(t, again.Token, "aa01"))
	entries, err := readTokens(f.relay.tokens.path)
	require.NoError(t, err)
	assert.Len(t, entries, 2)
	assert.Contains(t, f.logs.String(), "signup "+again.Name+" again 192.0.2.1\n")
}

func TestSignupRefusals(t *testing.T) {
	tests := []struct {
		name string
		run  func(t *testing.T, f *signupFixture) *httptest.ResponseRecorder
		want int
	}{
		{"signup off", func(t *testing.T, f *signupFixture) *httptest.ResponseRecorder {
			f.relay.signup = nil
			res, _ := f.signup(t, f.key)
			return res
		}, http.StatusNotFound},
		{"banned IP", func(t *testing.T, f *signupFixture) *httptest.ResponseRecorder {
			f.writeBans(t, "ip 192.0.2.0/24\n")
			res, _ := f.signup(t, f.key)
			return res
		}, http.StatusForbidden},
		{"IP limit charged before the body", func(t *testing.T, f *signupFixture) *httptest.ResponseRecorder {
			for range 5 {
				require.Equal(t, http.StatusUnauthorized, f.serve(httptest.NewRequest(http.MethodPost, "/v1/macs", strings.NewReader("{}"))).Code)
			}
			res, _ := f.signup(t, newKey(t, 1))
			assert.NotEmpty(t, res.Header().Get("Retry-After"))
			return res
		}, http.StatusTooManyRequests},
		{"body over 1 KiB", func(t *testing.T, f *signupFixture) *httptest.ResponseRecorder {
			return f.signupWith(t, f.key, `{"x":"`+strings.Repeat("a", maxSignupBody)+`"}`, f.now)
		}, http.StatusRequestEntityTooLarge},
		{"time more than 5 min off", func(t *testing.T, f *signupFixture) *httptest.ResponseRecorder {
			return f.signupWith(t, f.key, "{}", f.now.Add(-report.MaxSkew-time.Second))
		}, http.StatusUnauthorized},
		{"replayed signature", func(t *testing.T, f *signupFixture) *httptest.ResponseRecorder {
			require.Equal(t, http.StatusCreated, f.signupWith(t, f.key, "{}", f.now).Code)
			return f.signupWith(t, f.key, "{}", f.now)
		}, http.StatusUnauthorized},
		{"key limit", func(t *testing.T, f *signupFixture) *httptest.ResponseRecorder {
			for range 3 {
				res, _ := f.signup(t, f.key)
				require.Less(t, res.Code, 300)
			}
			res, _ := f.signup(t, f.key)
			return res
		}, http.StatusTooManyRequests},
		{"global new-key limit", func(t *testing.T, f *signupFixture) *httptest.ResponseRecorder {
			f.relay.signup.newKeys = newLimiter(newKeysPerHour/3600, 1, f.relay.now)
			res, _ := f.signup(t, f.key)
			require.Equal(t, http.StatusCreated, res.Code)
			res, _ = f.signup(t, newKey(t, 1))
			return res
		}, http.StatusTooManyRequests},
		{"global new-key budget refills each hour", func(t *testing.T, f *signupFixture) *httptest.ResponseRecorder {
			f.relay.signup.newKeys = newLimiter(newKeysPerHour/3600, 1, f.relay.now)
			res, _ := f.signup(t, f.key)
			require.Equal(t, http.StatusCreated, res.Code)
			f.now = f.now.Add(time.Hour / newKeysPerHour)
			res, _ = f.signup(t, newKey(t, 1))
			return res
		}, http.StatusCreated},
		{"cap of self-signed entries", func(t *testing.T, f *signupFixture) *httptest.ResponseRecorder {
			f.relay.signup.cap = 1
			res, _ := f.signup(t, f.key)
			require.Equal(t, http.StatusCreated, res.Code)
			res, _ = f.signup(t, newKey(t, 1))
			assert.Equal(t, "sign-up closed\n", res.Body.String())
			return res
		}, http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newSignupFixture(t)

			res := tt.run(t, f)

			assert.Equal(t, tt.want, res.Code)
		})
	}
}

func TestSignupAgainAfterExpiryIsANewMacWithNoDevices(t *testing.T) {
	f := newSignupFixture(t)
	_, first := f.signup(t, f.key)
	require.Equal(t, http.StatusNoContent, f.call(t, http.MethodPut, "/v1/devices", first.Token, `{"tokens":["aa01"]}`).Code)
	f.now = f.now.Add(unusedTTL + idleTTL)

	res, again := f.signup(t, f.key)

	require.Equal(t, http.StatusCreated, res.Code)
	assert.Equal(t, http.StatusForbidden, f.push(t, again.Token, "aa01"))
}

func TestSignupGivesTheNewKeySlotBackWhenTheDeviceFileFails(t *testing.T) {
	f := newSignupFixture(t)
	f.relay.signup.newKeys = newLimiter(newKeysPerHour/3600, 1, f.relay.now)
	good := f.relay.devices.path
	f.relay.devices.path = filepath.Join(t.TempDir(), "missing", "devices.json")

	res, _ := f.signup(t, f.key)
	f.relay.devices.path = good
	retry, _ := f.signup(t, f.key)

	assert.Equal(t, http.StatusInternalServerError, res.Code)
	assert.Equal(t, http.StatusCreated, retry.Code)
}

func TestSignupBannedKeyLosesItsToken(t *testing.T) {
	f := newSignupFixture(t)
	_, reply := f.signup(t, f.key)
	f.writeBans(t, "key "+report.KeyID(f.key.Public().(ed25519.PublicKey))+"\n")

	res, _ := f.signup(t, f.key)

	assert.Equal(t, http.StatusForbidden, res.Code)
	assert.Equal(t, http.StatusUnauthorized, f.push(t, reply.Token, "aa01"))
	assert.Contains(t, f.logs.String(), "signup refused 403 192.0.2.1\n")
}

func TestSignupBearerLeavesAReportAnonymous(t *testing.T) {
	f := newSignupFixture(t)
	_, reply := f.signup(t, f.key)

	res := f.send(t, reportRequest{bearer: reply.Token})
	list := f.list(t, "")

	require.Equal(t, http.StatusCreated, res.Code)
	require.Len(t, list, 1)
	assert.False(t, list[0].Trusted)
	assert.Empty(t, list[0].Mac)
}

func TestSignupEntrySurvivesARestart(t *testing.T) {
	f := newSignupFixture(t)
	_, reply := f.signup(t, f.key)

	toks, err := loadTokens(f.relay.tokens.path)
	require.NoError(t, err)
	name, self, ok := toks.lookup(reply.Token, f.now, nil)
	names, err := tokenNames(toks.path)
	require.NoError(t, err)
	_, addErr := addToken(toks.path, "k-mine")

	assert.True(t, ok)
	assert.True(t, self)
	assert.Equal(t, reply.Name, name)
	require.Len(t, toks.entries, 2)
	assert.Equal(t, []byte(f.key.Public().(ed25519.PublicKey)), toks.entries[1].key)
	assert.Equal(t, f.now.Unix(), toks.entries[1].at)
	assert.Equal(t, []string{"studio", reply.Name + selfMark}, names)
	assert.ErrorIs(t, addErr, errSelfName)
}

func TestSelfSignedMacWithNoDeviceSetPushesNowhere(t *testing.T) {
	f := newSignupFixture(t)
	_, reply := f.signup(t, f.key)
	require.NoError(t, os.Remove(f.relay.devices.path))
	devices, err := loadBindings(f.relay.devices.path)
	require.NoError(t, err)
	f.relay.devices = devices

	lost := f.push(t, reply.Token, "aa01")
	manual := f.push(t, f.studio, "aa01")
	res, again := f.signup(t, f.key)
	reloaded, err := loadBindings(f.relay.devices.path)
	require.NoError(t, err)

	assert.Equal(t, http.StatusForbidden, lost)
	assert.Equal(t, http.StatusOK, manual)
	require.Equal(t, http.StatusOK, res.Code)
	assert.Equal(t, http.StatusForbidden, f.push(t, again.Token, "aa01"))
	assert.Contains(t, reloaded.macs, reply.Name)
}

func TestSignupOnRefusesToStartWithoutADevicesFile(t *testing.T) {
	t.Setenv("PUSH_RELAY_DEVICES", "")

	err := run([]string{"-signup", "on", "-tokens", filepath.Join(t.TempDir(), "tokens")}, io.Discard)

	assert.ErrorIs(t, err, errSignupMem)
}

func TestUnusedSelfSignedMacExpiresAndFreesTheCap(t *testing.T) {
	f := newSignupFixture(t)
	f.relay.signup.cap = 1
	_, unused := f.signup(t, f.key)
	tickets := filepath.Join(t.TempDir(), "tickets.json")
	seed := fmt.Sprintf(`{%q:[{"h":%q}],"studio":[{"h":%q}]}`, unused.Name, strings.Repeat("a", 64), strings.Repeat("b", 64))
	require.NoError(t, os.WriteFile(tickets, []byte(seed), 0o600))
	tun, err := tunnelrelay.New(f.relay.tunnelConfig(tickets))
	require.NoError(t, err)
	f.relay.tun = tun
	f.now = f.now.Add(unusedTTL)

	expired := f.push(t, unused.Token, "aa01")
	res, _ := f.signup(t, newKey(t, 1))
	entries, err := readTokens(f.relay.tokens.path)
	require.NoError(t, err)
	left, err := os.ReadFile(tickets)
	require.NoError(t, err)

	assert.Equal(t, http.StatusUnauthorized, expired)
	assert.Equal(t, http.StatusCreated, res.Code)
	assert.Len(t, entries, 2)
	assert.False(t, slices.ContainsFunc(entries, func(e tokenEntry) bool { return e.name == unused.Name }))
	assert.NotContains(t, f.relay.devices.macs, unused.Name)
	assert.JSONEq(t, fmt.Sprintf(`{"studio":[{"h":%q}]}`, strings.Repeat("b", 64)), string(left))
}

func TestUsedSelfSignedMacOutlivesARestartUntilIdle(t *testing.T) {
	f := newSignupFixture(t)
	_, used := f.signup(t, f.key)
	_, unused := f.signup(t, newKey(t, 1))
	require.Equal(t, http.StatusNoContent, f.call(t, http.MethodPut, "/v1/devices", used.Token, `{"tokens":["aa01"]}`).Code)
	restart := func() {
		toks, err := loadTokens(f.relay.tokens.path)
		require.NoError(t, err)
		devices, err := loadBindings(f.relay.devices.path)
		require.NoError(t, err)
		f.relay.tokens, f.relay.devices = toks, devices
	}
	names := func() []string {
		names, err := tokenNames(f.relay.tokens.path)
		require.NoError(t, err)
		return names
	}

	restart()
	f.now = f.now.Add(unusedTTL)
	f.relay.housekeep(f.now)
	restart()
	afterWeek := names()
	_, unusedBound := f.relay.devices.macs[unused.Name]
	push := f.push(t, used.Token, "aa01")
	f.now = f.now.Add(idleTTL)
	f.relay.housekeep(f.now)
	restart()

	assert.Equal(t, []string{"studio", used.Name + selfMark}, afterWeek)
	assert.False(t, unusedBound)
	assert.Equal(t, http.StatusOK, push)
	assert.Equal(t, []string{"studio"}, names())
	assert.NotContains(t, f.relay.devices.macs, used.Name)
}

func TestTokenAddAndSignupAtOnceLoseNoLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens")
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	toks, err := loadTokens(path)
	require.NoError(t, err)
	const n = 20
	var wg sync.WaitGroup
	errs := make(chan error, 2*n)
	for i := range n {
		wg.Go(func() {
			_, err := addToken(path, fmt.Sprintf("mac-%d", i))
			errs <- err
		})
		wg.Go(func() {
			_, _, _, err := toks.signup(newKey(t, i).Public().(ed25519.PublicKey), time.Now(), func(bool, int) error { return nil })
			errs <- err
		})
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		require.NoError(t, err)
	}
	entries, err := readTokens(path)
	require.NoError(t, err)
	names := map[string]bool{}
	for _, e := range entries {
		names[e.name] = true
	}
	assert.Len(t, entries, 2*n)
	assert.Len(t, names, 2*n)
}

func newSignupFixture(t *testing.T) *signupFixture {
	t.Helper()
	f := newReportFixture(t)
	fake := &fakeAPNS{status: http.StatusOK}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	client := apns.NewClient(key, "ABC123", "TEAM")
	client.Hosts = map[string]string{apns.EnvDevelopment: srv.URL + "/dev", apns.EnvProduction: srv.URL + "/prod"}
	devices, err := loadBindings(filepath.Join(t.TempDir(), "devices.json"))
	require.NoError(t, err)
	f.relay.apns = client
	f.relay.devices = devices
	f.relay.limiter = newLimiter(pushRate, pushBurst, f.relay.now)
	f.relay.signup = newSignupLimits(f.relay.now)
	return &signupFixture{reportFixture: f, apns: fake}
}

func (f *signupFixture) signup(t *testing.T, key ed25519.PrivateKey) (*httptest.ResponseRecorder, signupReply) {
	t.Helper()
	f.now = f.now.Add(time.Second)
	res := f.signupWith(t, key, "{}", f.now)
	var reply signupReply
	if res.Code == http.StatusCreated || res.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &reply))
	}
	return res, reply
}

func (f *signupFixture) signupWith(t *testing.T, key ed25519.PrivateKey, body string, at time.Time) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/macs", strings.NewReader(body))
	report.Sign(req, key, []byte(body), at)
	return f.serve(req)
}

func (f *signupFixture) push(t *testing.T, token, device string) int {
	t.Helper()
	return f.call(t, http.MethodPost, "/v1/push", token, strings.Replace(validPush, `"aa01"`, `"`+device+`"`, 1)).Code
}

func (f *signupFixture) call(t *testing.T, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	return f.serve(req)
}

func TestSelfSignedMacGetsTheSmallerDailyQuota(t *testing.T) {
	f := newSignupFixture(t)
	_, self := f.signup(t, f.key)
	cfg := f.relay.tunnelConfig("")
	cfg.Log = nil
	tun, err := tunnelrelay.New(cfg)
	require.NoError(t, err)
	f.relay.tun, f.relay.tunnel = tun, tun.Handler()
	ts := httptest.NewServer(f.relay.handler())
	t.Cleanup(ts.Close)
	t.Cleanup(tun.Shutdown)
	daily := func(token string) int64 {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+"/v1/mac/stream", nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode)
		br := bufio.NewReader(res.Body)
		for {
			line, err := br.ReadString('\n')
			require.NoError(t, err)
			if data, ok := strings.CutPrefix(line, "data: "); ok {
				var limits struct {
					BytesPerDay int64 `json:"bytesPerDay"`
				}
				require.NoError(t, json.Unmarshal([]byte(data), &limits))
				return limits.BytesPerDay
			}
		}
	}

	assert.Equal(t, int64(512<<20), daily(self.Token))
	assert.Equal(t, int64(2<<30), daily(f.studio))
}
