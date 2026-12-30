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
	return uvCommand(uv, "run", "--script", filepath.Join(dir, "server.py"), "--engine", engine)
}

// uvCommand keeps Python's bytecode out of the app bundle: a __pycache__ folder
// beside server.py breaks the seal of the signed app, and Gatekeeper then calls
// the app damaged.
func uvCommand(uv string, args ...string) (*exec.Cmd, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(uv, args...)
	cmd.Env = append(os.Environ(), "PYTHONPYCACHEPREFIX="+filepath.Join(cache, "clubmate", "voice-pycache"))
	return cmd, nil
}
