package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
)

func TestDiffBlockOutlastsAFenceInTheDiff(t *testing.T) {
	t.Parallel()
	assert.True(t, strings.HasPrefix(diffBlock(" ```\n````\n"), "`````diff\n"))
	assert.True(t, strings.HasSuffix(diffBlock(" ```\n````\n"), "\n`````"))
	assert.True(t, strings.HasPrefix(diffBlock("plain"), "```diff\n"))
}

func TestTomorrowIsCappedAndNeverFollowsALink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, nightTomorrow), []byte(strings.Repeat("x", tomorrowCap+10)), 0o600))
	assert.True(t, strings.HasSuffix(readTomorrow(dir), "\n… 10 more bytes cut"))

	link := t.TempDir()
	require.NoError(t, os.Symlink(filepath.Join(dir, nightTomorrow), filepath.Join(link, nightTomorrow)))
	assert.Empty(t, readTomorrow(link))
}

func TestNightLogDirs(t *testing.T) {
	t.Parallel()
	projects := filepath.Join("/h", ".claude", "projects")
	assert.Equal(t, []string{
		filepath.Join(projects, "-private-s-App-Support-night-improve"),
		filepath.Join(projects, "-s-App-Support-night-improve"),
	}, nightLogDirs("/h", "/s/App Support/night", "/private/s/App Support/night", "/s/App Support/night/improve"))
	assert.Equal(t, []string{filepath.Join(projects, "-s-night-improve")}, nightLogDirs("/h", "/s/night", "/s/night", "/s/night/improve"))
}

func TestNightLogDirsRefuseAPathOutsideTheNight(t *testing.T) {
	t.Parallel()
	for _, sandbox := range []string{"/s/night", "/s/other", "/s/night/../other", "/s", "/"} {
		assert.Empty(t, nightLogDirs("/h", "/s/night", "/s/night", sandbox), sandbox)
	}
}

func TestUnreadLedgerIsNotOverwritten(t *testing.T) {
	t.Parallel()
	h, sets := unreadableStorage(t)
	a := &app{host: h}
	a.wire()

	a.nightShift.noteNight(t.Context(), &session{})
	a.nightShift.nightOver(t.Context())

	assert.Zero(t, sets.Load())
}

func TestClearNightKeepsUnreadLedger(t *testing.T) {
	t.Parallel()
	h, sets := unreadableStorage(t)
	a := &app{host: h}
	a.wire()

	assert.Error(t, a.nightShift.clearNight(t.Context(), "2026-11-21"))
	assert.Zero(t, sets.Load())
}

func unreadableStorage(t *testing.T) (*pluginsdk.Host, *atomic.Int32) {
	t.Helper()
	sets := &atomic.Int32{}
	coreSide, pluginSide := net.Pipe()
	core := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(coreSide), jsonrpc2.HandlerWithError(func(_ context.Context, _ *jsonrpc2.Conn, req *jsonrpc2.Request) (any, error) {
		if req.Method == "storage.get" {
			return nil, errors.New("storage is down")
		}
		if req.Method == "storage.set" {
			sets.Add(1)
		}
		return nil, nil
	}))
	t.Cleanup(func() { core.Close() })
	ready := make(chan *pluginsdk.Host, 1)
	go func() {
		_ = pluginsdk.RunConn(t.Context(), pluginSide, pluginsdk.Plugin{
			Init: func(_ context.Context, h *pluginsdk.Host) error {
				ready <- h
				return nil
			},
		})
	}()
	require.NoError(t, core.Call(t.Context(), "plugin.initialize", map[string]any{"protocol": 1, "pluginId": "test"}, nil))
	return <-ready, sets
}

func TestTomorrowSwappedForALinkDuringTheReadStaysUnread(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	secret := filepath.Join(t.TempDir(), "secret")
	require.NoError(t, os.WriteFile(secret, []byte("outside the sandbox"), 0o600))
	path, next := filepath.Join(dir, nightTomorrow), filepath.Join(dir, "next")
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			assert.NoError(t, os.WriteFile(next, []byte("notes"), 0o600))
			assert.NoError(t, os.Rename(next, path))
			assert.NoError(t, os.Symlink(secret, next))
			assert.NoError(t, os.Rename(next, path))
		}
	}()
	defer func() {
		stop.Store(true)
		<-done
	}()

	for range 2000 {
		require.NotContains(t, readTomorrow(dir), "outside")
	}
}
