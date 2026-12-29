package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/core"
	"clubmate/internal/kv"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/tunnel"
)

func TestClosedAccessRefusesEverything(t *testing.T) {
	g := newAccess()
	close(g.ready)
	for _, cmd := range []string{"remote.offer", "remote.enable", "remote.pair", "remote.set-tunnel", "remote.tunnel-rotate", "remote.set-push-relay", "remote.revoke", "remote.report-upload", "remote.push", "remote.devices", "remote.invite", "remote.replace"} {
		_, err := g.command(t.Context(), nil, pluginsdk.CommandRun{ID: cmd, By: ownerHereSubject})
		require.ErrorIs(t, err, errAdmission, cmd)
	}
	for id := range ownerHere {
		_, err := g.command(t.Context(), nil, pluginsdk.CommandRun{ID: id, By: pluginsdk.Subject{Kind: contract.KindApp, Person: contract.PersonOwner, Device: "phone"}})
		require.ErrorIs(t, err, errUnknownCommand, id)
	}
	for _, act := range []string{actAllow, actTunnel, actRotate, actRevoke, actPushOn, "invite", "replace"} {
		_, err := g.settingsAction(t.Context(), pluginsdk.UIEvent{Action: act, By: ownerHereSubject})
		require.ErrorIs(t, err, errAdmission, act)
	}
	for _, s := range []*server{{}, {access: func() bool { return true }}, {attempts: fixtureBudget{}}} {
		for _, path := range []string{tunnel.PairPath, tunnel.StreamPath, tunnel.StreamUpPath, tunnel.ProbePath, tunnel.WitnessPath} {
			for _, verb := range []string{http.MethodGet, http.MethodPost} {
				w := httptest.NewRecorder()
				s.handler().ServeHTTP(w, httptest.NewRequest(verb, path, nil))
				require.Equal(t, http.StatusForbidden, w.Code, path)
			}
		}
	}
	require.Nil(t, g.open.Load())
}

func TestPrimaryReadClassifiesKeychain(t *testing.T) {
	for _, tc := range []struct {
		script  string
		missing bool
	}{{"exit 44", true}, {"exit 36", false}, {"echo ''", false}, {"echo broken", false}} {
		bin := filepath.Join(t.TempDir(), "security")
		require.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\n"+tc.script+"\n"), 0700))
		_, err := readStatic(t.Context(), keychainStore{bin: bin, account: "original", service: keychainService})
		require.Error(t, err)
		require.Equal(t, tc.missing, errors.Is(err, errNoKey), tc.script)
	}
}

// The existing relay fixtures pass a fileStore directly. Issue their key
// here, never through an environment switch in the production plugin.
type fileStore struct{ path string }

func (f fileStore) open() (vault, error) {
	if err := os.Chmod(filepath.Dir(f.path), 0700); err != nil {
		return vault{}, err
	}
	return vault{privateFile(f.path), privateFile(f.path + ".binding"), privateFile(f.path + ".old")}, nil
}
func (f fileStore) attach(ctx context.Context, _ kvStore) (*machineCheck, error) {
	v := machineVerifier{store: func(string) keyStore { return f }, fingerprint: func(context.Context) (string, error) { return "fixture", nil }, call: func(_ context.Context, p contract.AdmissionParams) (contract.AdmissionResult, error) {
		state := contract.AdmissionVerify
		if p.Action == contract.AdmissionVerify {
			state = contract.AdmissionReady
		}
		return contract.AdmissionResult{State: state, Computer: "test", Generation: "1", Check: state}, nil
	}}
	return v.resolve(ctx, contract.AdmissionResult{State: "new", Computer: "test", Generation: "1", Check: "new"})
}

type testAccount struct {
	fileStore
	dir, state, id string
}

func (a testAccount) open() (vault, error) { return fileVault(a.dir, a.state, a.id) }

type hostTest struct {
	t          *testing.T
	db         *kv.Store
	v          machineVerifier
	dir, state string
}

func newHost(t *testing.T) *hostTest {
	h := &hostTest{t: t, dir: filepath.Join(t.TempDir(), "keys"), state: t.TempDir()}
	var err error
	h.db, err = kv.Open(filepath.Join(h.state, "plugins.db"))
	require.NoError(t, err)
	t.Cleanup(func() { h.db.Close() })
	h.v.legacyGet = func(ctx context.Context, key string, out any) (bool, error) {
		raw, ok, err := h.db.Get(ctx, "remote", key)
		if !ok || err != nil {
			return ok, err
		}
		return true, json.Unmarshal(raw, out)
	}
	h.v.fingerprint = func(context.Context) (string, error) { return "machine-A", nil }
	h.v.store = func(id string) keyStore { return testAccount{dir: h.dir, state: h.state, id: id} }
	return h
}
func (h *hostTest) start() *core.Computer {
	c, err := core.OpenComputer(h.t.Context(), h.db)
	require.NoError(h.t, err)
	h.v.call = c.AdmitContext
	return c
}
func (h *hostTest) set(ns, k string, value any) {
	b, err := json.Marshal(value)
	require.NoError(h.t, err)
	require.NoError(h.t, h.db.Set(h.t.Context(), ns, k, b))
}
func (h *hostTest) store(id string) vault {
	v, err := h.v.store(id).open()
	require.NoError(h.t, err)
	return v
}
func TestExternalStorageAndRestart(t *testing.T) {
	ctx := t.Context()
	h := newHost(t)
	h.start()
	m, err := h.v.begin(ctx)
	require.NoError(t, err)
	h.start()
	again, err := h.v.begin(ctx)
	require.NoError(t, err)
	require.Equal(t, m.record, again.record)
	path := string(m.vault.primary.(privateFile))
	require.NoError(t, checkOwner(h.dir, os.ModeDir|0700))
	require.NoError(t, checkOwner(path, 0600))
	require.NoError(t, os.Chmod(path, 0644))
	_, err = h.v.begin(ctx)
	require.Error(t, err)
	require.NoError(t, os.Chmod(path, 0600))
	_, err = fileVault(filepath.Join(h.state, "inside"), h.state, "A")
	require.Error(t, err)
	require.NoError(t, os.Rename(path, path+".saved"))
	_, err = h.v.begin(ctx)
	require.ErrorIs(t, err, errNoKey)
	require.NoFileExists(t, path)
	require.NoError(t, os.Rename(path+".saved", path))
	_, err = h.v.begin(ctx)
	require.NoError(t, err)
	h.v.fingerprint = func(context.Context) (string, error) { return "machine-B", nil }
	_, err = h.v.begin(ctx)
	require.Error(t, err)
	newer, err := h.v.reset(ctx)
	require.NoError(t, err)
	require.NotEqual(t, m.record.Computer, newer.record.Computer)
	require.NotEqual(t, m.record.PublicKey, newer.record.PublicKey)
	require.NotEqual(t, m.record.Generation, newer.record.Generation)
}
func TestResumeAfterLostSetupResponse(t *testing.T) {
	h := newHost(t)
	h.start()
	ctx := t.Context()
	r, err := h.v.call(ctx, contract.AdmissionParams{Action: contract.AdmissionBegin})
	require.NoError(t, err)
	h.start()
	m, err := h.v.begin(ctx)
	require.NoError(t, err)
	require.NotEqual(t, r.Computer, m.record.Computer)
	_, err = readStatic(ctx, h.store(r.Computer).primary)
	require.ErrorIs(t, err, errNoKey)
}

func TestLinuxServiceVault(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux service")
	}
	home := t.TempDir()
	state := filepath.Join(home, "state", "plugin-data", "remote")
	require.NoError(t, os.MkdirAll(state, 0700))
	t.Setenv("HOME", home)
	t.Setenv("CLUBMATE_PLUGIN_STATE_DIR", state)
	v, err := newKeyStore("A").open()
	require.NoError(t, err)
	require.Equal(t, filepath.Join(home, ".clubmate-host-keys"), filepath.Dir(string(v.primary.(privateFile))))
	key := staticFor(t)
	require.NoError(t, saveStatic(t.Context(), v.primary, key))
	v, err = newKeyStore("A").open()
	require.NoError(t, err)
	got, err := readStatic(t.Context(), v.primary)
	require.NoError(t, err)
	require.Equal(t, key.Public(), got.Public())
	if _, err := os.Stat("/etc/machine-id"); err == nil {
		id, err := machineFingerprint(t.Context())
		require.NoError(t, err)
		require.Len(t, id, 64)
	}
}

func TestPrimaryBeforeTunnelOperations(t *testing.T) {
	ctx := t.Context()
	h := legacyHost(t, nil, true, nil)
	h.start()
	// Even a prior successful tunnel or a valid old key cannot create a
	// missing primary, or reach the relay on a failed verification.
	v := h.store("A")
	require.NoError(t, saveStatic(ctx, v.old, staticFor(t)))
	tc := &tunnelClient{ctx: ctx, on: true, url: "https://unused.invalid", keys: deniedAccount{verifier: h.v}, now: time.Now}
	require.Error(t, tc.configure(ctx, true))
	_, err := tc.hostKeys(ctx)
	require.Error(t, err)
	_, err = tc.pairInfo(ctx)
	require.Error(t, err)
	require.Error(t, tc.rotate(ctx))
	_, err = v.primary.Load(ctx)
	require.ErrorIs(t, err, errNoKey)
	require.Nil(t, tc.info())
}

type deniedAccount struct {
	machineAccount
	verifier machineVerifier
}

func (a deniedAccount) attach(ctx context.Context, _ kvStore) (*machineCheck, error) {
	return a.verifier.attach(ctx, "A")
}

type admissionPipe chan string

func (p admissionPipe) Handle(ctx context.Context, c *jsonrpc2.Conn, r *jsonrpc2.Request) {
	p <- r.Method
	_ = c.Reply(ctx, r.ID, contract.AdmissionResult{State: contract.AdmissionDenied, Check: "denied"})
}
func TestDeniedInitOnlyCallsAdmission(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	a := newAccess()
	client, plugin := net.Pipe()
	calls := make(admissionPipe, 16)
	conn := jsonrpc2.NewConn(ctx, jsonrpc2.NewPlainObjectStream(client), calls)
	defer conn.Close()
	done := make(chan error, 1)
	go func() {
		done <- pluginsdk.RunConn(ctx, plugin, pluginsdk.Plugin{Init: a.init, Command: a.command, Shutdown: a.shutdown})
	}()
	require.NoError(t, conn.Call(ctx, "plugin.initialize", map[string]any{"protocol": pluginsdk.ProtocolVersion, "pluginId": "remote"}, nil))
	select {
	case <-a.ready:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	require.Nil(t, a.open.Load())
	require.Len(t, calls, 1)
	require.Equal(t, contract.MethodAdmission, <-calls)
	_ = conn.Close()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func verifiedTestTunnel(t *testing.T, key *tunnel.Static, now func() time.Time) *tunnelClient {
	t.Helper()
	f := fileStore{path: filepath.Join(t.TempDir(), "key")}
	m, err := f.attach(t.Context(), nil)
	require.NoError(t, err)
	require.NoError(t, saveStatic(t.Context(), m.vault.primary, key))
	m.record.PublicKey = key.Public()
	require.NoError(t, m.vault.save(t.Context(), m.record))
	return &tunnelClient{keys: f, machine: m, static: key, now: now}
}

func TestLossClosesRelayAndRevokesReadyCheck(t *testing.T) {
	ctx := t.Context()
	h := newHost(t)
	c := h.start()
	m, err := h.v.begin(ctx)
	require.NoError(t, err)
	client := newTunnelClient(ctx, nil, nil, newKeyStore(m.record.Computer), nil, func() {})
	client.machine = m
	client.allowed = true
	owner := &server{access: func() bool { return true }, tun: client}
	require.True(t, owner.admitted())
	_, first, err := tunnel.Initiate(m.primary.Public(), nil, nil, "")
	require.NoError(t, err)
	ch, _, err := tunnel.Respond(tunnel.SocketChannel(first), first, []*tunnel.Static{m.primary}, nil)
	require.NoError(t, err)
	client.sess.add("live", ch, false)
	_, line, end := client.sess.begin(ctx, tunnel.ReqFrame{Ch: "live", ID: "one", Kind: kindStream})
	defer end()
	cancelled, cancel := context.WithCancel(ctx)
	defer cancel()
	fingerprint := m.verifier.fingerprint
	m.verifier.fingerprint = func(read context.Context) (string, error) {
		cancel()
		return fingerprint(read)
	}
	_, err = client.hostKeys(cancelled)
	client.keyMu.Lock()
	client.keyMu.Unlock()
	m.verifier.fingerprint = fingerprint
	require.Error(t, err)
	require.NoError(t, line.Err())
	require.NoError(t, client.ctx.Err())
	check := m.challenge.Check
	path := string(m.vault.primary.(privateFile))
	require.NoError(t, os.Chmod(path, 0644))
	_, err = client.hostKeys(ctx)
	require.Error(t, err)
	assert.Zero(t, client.sess.count())
	assert.ErrorIs(t, line.Err(), context.Canceled)
	assert.ErrorIs(t, context.Cause(client.ctx), errAdmission)
	assert.False(t, owner.admitted())
	assert.ErrorIs(t, client.dispatch(ctx, macConn{}, macFrame{event: frameReq}), errAdmission)
	again, _, finish := client.sess.begin(ctx, tunnel.ReqFrame{Ch: "live", ID: "two"})
	if finish != nil {
		finish()
	}
	assert.Nil(t, again)
	d := contract.DeviceBinding{Device: "test", Person: contract.PersonOwner, PublicKey: m.primary.Public(), TokenHash: hashToken("token"), TicketHash: hashToken("ticket"), Operation: "test", Invitation: "test"}
	bind := contract.AdmissionParams{Action: contract.AdmissionBind, Check: check, Machine: m.record.MachineBinding, Expected: &contract.LineAdmission{MachineGeneration: m.record.Generation}, Device: &d}
	_, err = c.AdmitContext(ctx, bind)
	assert.ErrorIs(t, err, core.ErrAdmissionPending)
	require.NoError(t, os.Chmod(path, 0600))
	_, err = client.hostKeys(ctx)
	require.Error(t, err)
	next, err := h.v.begin(ctx)
	require.NoError(t, err)
	require.Equal(t, m.record, next.record)
	require.NotEqual(t, check, next.challenge.Check)
	bind.Check = next.challenge.Check
	_, err = c.AdmitContext(ctx, bind)
	require.NoError(t, err)
}

func TestATestAppLeavesTheKeychainAlone(t *testing.T) {
	t.Setenv(testModeEnv, "1")
	t.Setenv("CLUBMATE_PLUGIN_STATE_DIR", t.TempDir())
	v, err := newKeyStore("A").open()
	require.NoError(t, err)
	require.IsType(t, privateFile(""), v.primary)
	require.IsType(t, privateFile(""), v.old)
}
