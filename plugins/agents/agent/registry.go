package agent

import (
	"slices"
	"strings"
	"sync"
)

const first = "claude"

var (
	mu       sync.RWMutex
	registry = map[string]Agent{}
)

func Register(a Agent) {
	mu.Lock()
	defer mu.Unlock()
	registry[a.ID()] = a
}

func Get(id string) (Agent, bool) {
	mu.RLock()
	defer mu.RUnlock()
	a, ok := registry[id]
	return a, ok
}

func IDs() []string {
	mu.RLock()
	defer mu.RUnlock()
	ids := make([]string, 0, len(registry))
	for id := range registry {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b string) int {
		switch {
		case a == first:
			return -1
		case b == first:
			return 1
		}
		return strings.Compare(a, b)
	})
	return ids
}

func Default() string {
	return first
}
