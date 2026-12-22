package main

import (
	"errors"
	"os"
	"path/filepath"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/keychain"
)

const (
	testModeEnv     = "CLUBMATE_TEST_MODE"
	keychainService = "Clubmate voice key"
	keychainAccount = "elevenlabs"
	keychainLabel   = "Clubmate ElevenLabs key"
	keyFileName     = "scribe.key"
	keyUnreadable   = "the ElevenLabs key is not readable from the Keychain"
)

var errNoKey = errors.New("no ElevenLabs key")

func newKeyStore() keychain.Store {
	if os.Getenv(testModeEnv) == "1" {
		return fileKeyStore(filepath.Join(pluginsdk.StateDir(), keyFileName))
	}
	return keychain.Item{Bin: keychain.SecurityBin, Service: keychainService, Account: keychainAccount, Label: keychainLabel, Missing: errNoKey, Unreadable: keyUnreadable}
}

func fileKeyStore(path string) keychain.Store {
	return keychain.File{Path: path, Missing: errNoKey}
}
