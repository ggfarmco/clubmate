package main

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/keychain"
)

const (
	testModeEnv       = "CLUBMATE_TEST_MODE"
	teamKeysDir       = "team-keys"
	teamKeyService    = "Clubmate team server"
	teamKeyLabel      = "Clubmate team server key"
	teamKeyUnreadable = "the key of the team server is not readable from the Keychain"
)

var errNoTeamKey = errors.New("no key of this team server")

type serverKeys func(account string) keychain.Store

func openServerKeys() serverKeys {
	if os.Getenv(testModeEnv) == "1" {
		return fileServerKeys(filepath.Join(pluginsdk.StateDir(), teamKeysDir))
	}
	return func(account string) keychain.Store {
		return keychain.Item{Bin: keychain.SecurityBin, Service: teamKeyService, Account: account, Label: teamKeyLabel, Missing: errNoTeamKey, Unreadable: teamKeyUnreadable}
	}
}

func fileServerKeys(dir string) serverKeys {
	return func(account string) keychain.Store {
		return keychain.File{Path: filepath.Join(dir, strings.ReplaceAll(account, "/", "_")), Missing: errNoTeamKey}
	}
}

func (k serverKeys) load(ctx context.Context, account string) ([]byte, error) {
	stored, err := k(account).Load(ctx)
	if err != nil {
		return nil, err
	}
	key, err := base64.StdEncoding.DecodeString(stored)
	if err != nil {
		return nil, errors.New("the stored key of the team server is damaged")
	}
	return key, nil
}

func (k serverKeys) save(ctx context.Context, account string, key []byte) error {
	return k(account).Save(ctx, base64.StdEncoding.EncodeToString(key))
}
