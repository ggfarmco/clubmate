package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStatsCountsLiveSelfSignedMacsAndTheirDevices(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	ago := func(d time.Duration) int64 { return now.Add(-d).Unix() }
	self := func(name string, at, used int64) string {
		sum := sha256.Sum256([]byte(name))
		key := bytes.Repeat([]byte{name[2]}, 32)
		return tokenEntry{name: name, hash: sum[:], key: key, at: at, used: used}.line()
	}
	dir := t.TempDir()
	tokensPath := filepath.Join(dir, "tokens")
	sum := sha256.Sum256([]byte("studio"))
	lines := "studio " + hex.EncodeToString(sum[:]) + "\n" +
		self("k-a", ago(40*day), ago(2*time.Hour)) +
		self("k-b", ago(3*day), 0) +
		self("k-c", ago(60*day), ago(20*day)) +
		self("k-d", ago(10*day), 0)
	require.NoError(t, os.WriteFile(tokensPath, []byte(lines), 0o600))
	devicesPath := filepath.Join(dir, "devices.json")
	devices, err := json.Marshal(map[string][]string{"studio": {"x"}, "k-a": {"y", "z"}, "k-d": {"w"}, "k-gone": {"v"}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(devicesPath, devices, 0o600))

	var out bytes.Buffer
	require.NoError(t, statsCommand([]string{"-tokens", tokensPath, "-devices", devicesPath}, now, &out))

	assert.Equal(t, `self-signed Macs              4 (live 3)
hand-made tokens              1
live, never used              1
used in 1 / 7 / 30 days       1 / 1 / 2
(re)signed up in 7 / 30 days  1 / 1
devices                       3 on 2 Macs
`, out.String())
}
