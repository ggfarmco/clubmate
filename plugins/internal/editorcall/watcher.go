package editorcall

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/plugins/internal/editorapi"
)

const (
	pluginChangedTopic = "plugin.changed"

	editorsPlugin = "editors"
	readTimeout   = 5 * time.Second
)

type Caller interface {
	Call(ctx context.Context, method string, params, result any) error
}

type Host interface {
	Caller
	Own(reason string) context.Context
	RunCommand(ctx context.Context, id, workspaceID string, args, out any) error
}

type Bus interface {
	Subscribe(ctx context.Context, topic string, after int64) (string, error)
}

type pluginStatus struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
}

type Watcher struct {
	host    Host
	changed func()

	reading sync.Mutex

	mu    sync.Mutex
	state editorapi.State
}

func New(host Host, changed func()) *Watcher {
	return &Watcher{host: host, changed: changed, state: editorapi.NeovimState()}
}

func PluginOn(ctx context.Context, host Caller, id string) (on, known bool, err error) {
	var list []pluginStatus
	if err := host.Call(ctx, "plugin.list", struct{}{}, &list); err != nil {
		return false, false, err
	}
	i := slices.IndexFunc(list, func(p pluginStatus) bool { return p.ID == id })
	return i >= 0 && list[i].Enabled, i >= 0, nil
}

func (w *Watcher) Start(ctx context.Context, bus Bus, after int64) error {
	for _, topic := range []string{pluginChangedTopic, editorapi.TopicChanged} {
		if _, err := bus.Subscribe(ctx, topic, after); err != nil {
			return err
		}
	}
	go w.Refresh(context.WithoutCancel(ctx))
	return nil
}

func (w *Watcher) State() editorapi.State {
	if w == nil {
		return editorapi.NeovimState()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.state
}

func (w *Watcher) Handle(topic string, payload json.RawMessage) {
	if w == nil {
		return
	}
	if topic == pluginChangedTopic {
		var p pluginStatus
		if json.Unmarshal(payload, &p) != nil || p.ID != editorsPlugin {
			return
		}
	} else if topic != editorapi.TopicChanged {
		return
	}
	go w.Refresh(w.host.Own("read the editor state"))
}

func (w *Watcher) Refresh(ctx context.Context) {
	w.reading.Lock()
	defer w.reading.Unlock()
	st, ok := w.read(ctx)
	if ok && w.keep(st) {
		w.changed()
	}
}

func (w *Watcher) read(ctx context.Context) (st editorapi.State, ok bool) {
	if w.answers(ctx, &st) {
		return st, true
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	on, known, err := PluginOn(ctx, w.host, editorsPlugin)
	return editorapi.State{}, err == nil && known && !on
}

func (w *Watcher) answers(ctx context.Context, st *editorapi.State) bool {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	return w.host.RunCommand(ctx, cmdid.EditorsState, "", nil, st) == nil
}

func (w *Watcher) keep(st editorapi.State) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if reflect.DeepEqual(w.state, st) {
		return false
	}
	w.state = st
	return true
}
