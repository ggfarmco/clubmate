package rpc_test

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
)

func TestCoreLogsAppConnectAndDisconnect(t *testing.T) {
	dirs := testutil.ShortDirs(t)
	svc, b := testutil.NewServiceWithBusIn(t, dirs)
	var logs testutil.SyncBuffer
	srv := rpc.NewServer(svc, b, rpc.WithDirs(dirs), rpc.WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	l, err := net.Listen("unix", dirs.CoreSocket())
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, l) }()
	t.Cleanup(func() {
		cancel()
		assert.NoError(t, <-done)
	})

	cli, err := rpc.Dial(t.Context(), dirs.CoreSocket())
	require.NoError(t, err)
	require.NoError(t, cli.Call(t.Context(), "client.register", map[string]any{"handles": []string{"ui.confirm"}}, nil))
	app, err := rpc.Dial(t.Context(), dirs.CoreSocket())
	require.NoError(t, err)
	require.NoError(t, app.Call(t.Context(), "client.register", map[string]any{"handles": []string{"workspace.show", "ui.report"}}, nil))
	pid := fmt.Sprintf("pid=%d", os.Getpid())
	testutil.Eventually(t, func() bool { return strings.Contains(logs.String(), `msg="app connected" `+pid) }, 5*time.Second)

	require.NoError(t, cli.Close())
	require.NoError(t, app.Close())
	testutil.Eventually(t, func() bool { return strings.Contains(logs.String(), `msg="app disconnected" `+pid) }, 5*time.Second)
}
