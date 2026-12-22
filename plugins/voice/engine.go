package main

import (
	"os"
	"os/exec"
	"path/filepath"
)

func engineCommand(name, dirEnv, engine string) (*exec.Cmd, error) {
	uv, err := findUV()
	if err != nil {
		return nil, err
	}
	dir := os.Getenv(dirEnv)
	if dir == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		dir = filepath.Join(filepath.Dir(exe), name)
	}
	return exec.Command(uv, "run", "--script", filepath.Join(dir, "server.py"), "--engine", engine), nil
}
