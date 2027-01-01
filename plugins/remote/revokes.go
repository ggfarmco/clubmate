package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"clubmate/pkg/contract"
	"clubmate/pkg/files"
)

const revokesFile = "revokes.json"

// revokeWish is a revoke that the core has not confirmed. It names one pairing, so a later one of the same device stays.
type revokeWish struct {
	Device     string `json:"device"`
	Generation string `json:"generation,omitempty"`
	// Operation made the pairing. It is all that is known of one whose answer got lost.
	Operation string `json:"operation,omitempty"`
}

func (w revokeWish) names(b contract.DeviceBinding) bool {
	return w.Device == b.Device && (w.Generation != "" && w.Generation == b.Generation || w.Operation != "" && w.Operation == b.Operation)
}

// revokeList keeps the open revokes in a file of the plugin: the core, which has the storage, is what does not answer then.
type revokeList struct {
	path string
	// saveMu keeps the writes of the file in order, outside mu.
	saveMu sync.Mutex
	mu     sync.Mutex
	open   map[string]revokeWish
}

// load reads the file of the last run. A file that cannot be read stays beside the new one, and the devices come as the core has them.
func (l *revokeList) load(dir string) {
	if dir == "" {
		return
	}
	l.path = filepath.Join(dir, revokesFile)
	raw, err := os.ReadFile(l.path)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	var list []revokeWish
	if err == nil {
		err = json.Unmarshal(raw, &list)
	}
	if err != nil {
		logf("read the open revokes: %v", err)
		if err := os.Rename(l.path, l.path+".damaged"); err != nil {
			logf("keep the damaged revokes: %v", err)
		}
		return
	}
	for _, w := range list {
		l.add(w)
	}
}

func (l *revokeList) add(w revokeWish) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open == nil {
		l.open = map[string]revokeWish{}
	}
	l.open[w.Device] = w
}

func (l *revokeList) remove(w revokeWish) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open[w.Device] == w {
		delete(l.open, w.Device)
	}
}

func (l *revokeList) list() []revokeWish {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Collect(maps.Values(l.open))
}

func (l *revokeList) names(b contract.DeviceBinding) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.open[b.Device].names(b)
}

// save writes what is open now. A failure is logged only: the revoke itself goes on in memory.
func (l *revokeList) save() {
	if l.path == "" {
		return
	}
	l.saveMu.Lock()
	defer l.saveMu.Unlock()
	raw, err := json.Marshal(l.list())
	if err == nil {
		err = files.ReplaceSynced(l.path, raw, 0o600)
	}
	if err != nil {
		logf("save the open revokes: %v", err)
	}
}
