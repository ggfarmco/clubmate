package main

import (
	"context"
	"os/exec"
	"strings"
	"time"

	"clubmate/plugins/internal/keychain"
)

func platformVault(id string) (vault, error) {
	primary := keychainStore{keychain.SecurityBin, id, keychainService}
	old := primary
	old.account += oldSuffix
	marker := primary
	marker.service = "Clubmate machine binding"
	return vault{primary, marker, old}, nil
}

func machineFingerprint(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", err
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		name, value, ok := strings.Cut(line, " = ")
		if ok && strings.TrimSpace(name) == `"IOPlatformUUID"` {
			return fingerprint(strings.Trim(strings.TrimSpace(value), `"`))
		}
	}
	return "", errAdmission
}
