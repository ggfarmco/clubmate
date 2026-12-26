package main

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

const (
	sectionID       = "processes"
	killedTopic     = "processes.killed"
	refreshInterval = time.Second
	autoKillEvery   = 10 * time.Second
	hiddenSteps     = 10
	bytesPerKiB     = 1024
)

type app struct {
	histMu sync.Mutex
	hist   *history
	memKiB int64

	autoMu   sync.Mutex
	mu       sync.Mutex
	last     *sample
	sampling *sampling
	screens  map[screenKey]int
	present  map[string]bool
	auto     map[string]bool
	skipped  int
}

func main() {
	a := newApp(memoryKiB())
	pluginsdk.Main(pluginsdk.Plugin{Init: a.init, Command: a.command, BusEvent: a.busEvent})
}

func newApp(memKiB int64) *app {
	return &app{hist: newHistory(), memKiB: memKiB, screens: map[screenKey]int{}, present: map[string]bool{}, auto: map[string]bool{}}
}

func (a *app) init(ctx context.Context, h *pluginsdk.Host) error {
	a.addRoutes(h)
	for _, prefix := range oldPrefixes {
		if err := h.StorageDeletePrefix(ctx, prefix); err != nil {
			return err
		}
	}
	if err := a.loadAutoKill(ctx, h); err != nil {
		return err
	}
	ready, err := h.Publish(ctx, h.PluginID()+".ready", nil)
	if err != nil {
		return err
	}
	present, err := h.Presence(ctx)
	if err != nil {
		return err
	}
	for _, id := range present {
		a.setPresent(id, true)
	}
	for _, pattern := range []string{contract.TopicUIOpened, contract.TopicUIIdle, "workspace.*"} {
		if _, err := h.Subscribe(ctx, pattern, ready.Seq); err != nil {
			return err
		}
	}
	for _, id := range present {
		a.announce(ctx, h, id)
	}
	go pluginsdk.Every(ctx, refreshInterval, func() { a.tick(ctx, h) })
	go pluginsdk.Every(ctx, autoKillEvery, func() { a.sweepAll(ctx, h) })
	return nil
}

func (a *app) busEvent(ctx context.Context, h *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	switch ev.Topic {
	case contract.TopicUIOpened, contract.TopicUIIdle:
		var p contract.UIPresence
		if !decode(ev, &p) {
			return
		}
		a.setPresent(p.Workspace, ev.Topic == contract.TopicUIOpened)
		if ev.Topic == contract.TopicUIOpened {
			a.announce(ctx, h, p.Workspace)
		}
	case contract.TopicWorkspaceCreated:
		var p contract.WorkspaceChanged
		if decode(ev, &p) {
			a.announce(ctx, h, p.Workspace)
		}
	case contract.TopicWorkspaceDeleted:
		var p contract.WorkspaceDeleted
		if decode(ev, &p) {
			a.drop(ctx, h, p.Workspace)
		}
	}
}

func decode(ev pluginsdk.Event, into any) bool {
	if err := json.Unmarshal(ev.Payload, into); err != nil {
		logError(ev.Topic, err)
		return false
	}
	return true
}

func logError(what string, err error) {
	pluginsdk.LogError("processes", what, err)
}

func memoryKiB() int64 {
	total, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		logError("hw.memsize", err)
		return 0
	}
	return int64(total / bytesPerKiB)
}
