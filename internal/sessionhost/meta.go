package sessionhost

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/files"
)

const Protocol = 1

type Config struct {
	ID           string        `json:"id"`
	WorkspaceID  string        `json:"workspaceId"`
	Title        string        `json:"title"`
	Owner        string        `json:"owner"`
	Command      []string      `json:"command"`
	Cwd          string        `json:"cwd"`
	Env          []string      `json:"env"`
	UnsetEnv     []string      `json:"unsetEnv"`
	PathAppend   []string      `json:"pathAppend"`
	Socket       string        `json:"socket"`
	MetaPath     string        `json:"metaPath"`
	Scrollback   int           `json:"scrollback"`
	StallTimeout time.Duration `json:"stallTimeout,omitempty"`
}

type Meta struct {
	contract.SessionInfo
	HostStart time.Time  `json:"hostStart"`
	ExitedAt  *time.Time `json:"exitedAt"`
	Proto     int        `json:"proto"`
}

func ReadMeta(path string) (Meta, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Meta{}, fmt.Errorf("read meta: %w", err)
	}
	var m Meta
	if err := json.Unmarshal(data, &m); err != nil {
		return Meta{}, fmt.Errorf("decode meta %s: %w", path, err)
	}
	return m, nil
}

func WriteMeta(path string, m Meta) error {
	data, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("encode meta: %w", err)
	}
	if err := files.Replace(path, data, 0o600); err != nil {
		return fmt.Errorf("write meta: %w", err)
	}
	return nil
}
