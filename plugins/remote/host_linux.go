package main

import (
	"context"
	"os"
	"path/filepath"

	"clubmate/pkg/pluginsdk"
)

func platformVault(id string) (vault, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return vault{}, err
	}
	state := filepath.Dir(filepath.Dir(pluginsdk.StateDir()))
	return fileVault(filepath.Join(home, ".clubmate-host-keys"), state, id)
}
func machineFingerprint(ctx context.Context) (string, error) {
	b, err := os.ReadFile("/etc/machine-id")
	if err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	return fingerprint(string(b))
}
