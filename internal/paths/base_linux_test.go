package paths

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRemoteBaseLinuxPlatform(t *testing.T) {
	require.ErrorIs(t, VerifyPeer(nil), ErrUntrustedPeer)
}

func TestLinuxPaths(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/state")
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	d, err := Defaults()
	require.NoError(t, err)
	require.Equal(t, "/state/"+dirName(), d.State)
	require.Equal(t, "/run/user/1000/"+dirName(), d.Runtime)
	t.Setenv("XDG_STATE_HOME", "relative")
	require.Equal(t, "/home/test/.local/state/"+dirName(), defaultState("/home/test"))
}
