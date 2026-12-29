package hub

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
)

type Feed struct {
	log      *Log
	mu       sync.Mutex
	excluded map[string]bool
}

func NewFeed(log *Log) *Feed {
	return &Feed{log: log, excluded: map[string]bool{}}
}

func (f *Feed) Write(ctx context.Context, workspaceID, home, channel string, titleOf func(root string) string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	h, err := f.log.load(ctx, workspaceID)
	if err != nil {
		logError("hub: feed read", err)
		return
	}
	f.exclude(ctx, home)
	dir := filepath.Join(home, feedDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		logError("hub: feed dir", err)
		return
	}
	heading, name := workspaceChannel, workspaceChannel+".md"
	if root, ok := familyRoot(channel); ok {
		heading, name = familyFeed(root, titleOf(root))
		removeOld(dir, name, root)
	}
	logError("hub: feed write", files.Save(filepath.Join(dir, name), []byte(feedText(h.Messages, channel, heading))))
}

func removeOld(dir, name, root string) {
	entries, _ := os.ReadDir(dir)
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	for _, n := range oldFeeds(names, name, root) {
		logError("hub: remove old feed", os.Remove(filepath.Join(dir, n)))
	}
}

func (f *Feed) exclude(ctx context.Context, home string) {
	if f.excluded[home] {
		if _, err := os.Stat(filepath.Join(home, feedDir)); err == nil {
			return
		}
	}
	if addExclude(ctx, home) {
		f.excluded[home] = true
	}
}

func addExclude(ctx context.Context, home string) bool {
	out, err := gitrepo.Run(ctx, home, "rev-parse", "--git-path", "info/exclude")
	if err != nil {
		return false
	}
	path := strings.TrimSpace(string(out))
	if !filepath.IsAbs(path) {
		path = filepath.Join(home, path)
	}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		logError("hub: read exclude", err)
		return false
	}
	if slices.Contains(strings.Split(string(data), "\n"), excludeLine) {
		return true
	}
	if len(data) > 0 && !strings.HasSuffix(string(data), "\n") {
		data = append(data, '\n')
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		logError("hub: exclude dir", err)
		return false
	}
	err = os.WriteFile(path, append(data, excludeLine+"\n"...), 0o644)
	logError("hub: write exclude", err)
	return err == nil
}

func logError(what string, err error) {
	pluginsdk.LogError("agents", what, err)
}
