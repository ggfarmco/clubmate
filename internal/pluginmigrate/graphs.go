package pluginmigrate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"clubmate/internal/kv"
	"clubmate/internal/paths"
)

const (
	retiredPlugin = "graphs"
	targetPlugin  = "agents"
	keyPrefix     = "graph/"
	runPrefix     = "run/"
)

func Graphs(ctx context.Context, store *kv.Store, dirs paths.Dirs) error {
	from := dirs.PluginState(retiredPlugin)
	to := filepath.Join(dirs.PluginState(targetPlugin), "graphs")
	moveErr := moveDir(from, to)
	if moveErr != nil {
		moveErr = fmt.Errorf("move graphs state: %w", moveErr)
	}
	oldOut, err := jsonPrefix(filepath.Join(from, "output") + string(filepath.Separator))
	if err != nil {
		return err
	}
	newOut, err := jsonPrefix(filepath.Join(to, "output") + string(filepath.Separator))
	if err != nil {
		return err
	}
	rewrite := func(key string, v json.RawMessage) json.RawMessage {
		if !strings.HasPrefix(key, runPrefix) {
			return v
		}
		return bytes.ReplaceAll(v, oldOut, newOut)
	}
	if _, err := store.MovePlugin(ctx, retiredPlugin, targetPlugin, keyPrefix, rewrite); err != nil {
		return errors.Join(moveErr, fmt.Errorf("move graphs storage: %w", err))
	}
	return moveErr
}

func jsonPrefix(path string) ([]byte, error) {
	raw, err := json.Marshal(path)
	if err != nil {
		return nil, err
	}
	return raw[:len(raw)-1], nil
}

func moveDir(from, to string) error {
	if _, err := os.Lstat(from); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	if err := os.Rename(from, to); err == nil {
		return nil
	} else if _, statErr := os.Lstat(to); statErr != nil {
		return err
	}
	if err := merge(from, to); err != nil {
		return err
	}
	return os.RemoveAll(from)
}

func merge(from, to string) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range entries {
		src, dst := filepath.Join(from, e.Name()), filepath.Join(to, e.Name())
		info, err := os.Lstat(dst)
		if errors.Is(err, fs.ErrNotExist) {
			if err := os.Rename(src, dst); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if e.IsDir() && info.IsDir() {
			if err := merge(src, dst); err != nil {
				return err
			}
			continue
		}
		kept, err := keepAside(src, dst)
		if err != nil {
			return err
		}
		slog.Warn("graphs migration: entry exists in both places, old one kept", "from", src, "kept", kept)
	}
	return nil
}

func keepAside(src, dst string) (string, error) {
	for i := 0; ; i++ {
		name := dst + ".graphs-old"
		if i > 0 {
			name += "." + strconv.Itoa(i)
		}
		if _, err := os.Lstat(name); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		return name, os.Rename(src, name)
	}
}
