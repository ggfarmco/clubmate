package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"os"
	"path/filepath"

	"clubmate/plugins/internal/tuihost"
)

const bundledCLI = "tools/clubmate"

//go:embed client.lua
var clientLua string

func (c *client) link(root string) error {
	cli, err := clubmateCLI()
	if err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(clientLua))
	return c.exec(clientLua, nil, cli, root, hex.EncodeToString(sum[:]))
}

func clubmateCLI() (string, error) {
	if cli := tuihost.Bundled(bundledCLI); cli != "" {
		return cli, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(exe), "..", "..", filepath.Base(bundledCLI)), nil
}
