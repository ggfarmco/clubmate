package editorcall

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorapi"
)

const (
	pluginChangedTopic = "plugin.changed"

	editorsPlugin = "editors"
	nvimPlugin    = "editor-nvim"
	reviewHidden  = "hidden"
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

	mu       sync.Mutex
	state    editorapi.State
	answered bool
}

func New(host Host, changed func()) *Watcher {
	return &Watcher{host: host, changed: changed, state: editorapi.NeovimState(true)}
}

func CoreState(ctx context.Context, host Caller) (editorapi.State, error) {
	var core struct {
		Review string `json:"review"`
	}
	if err := host.Call(ctx, "editor.state", struct{}{}, &core); err != nil {
		return editorapi.State{}, err
	}
	return editorapi.NeovimState(core.Review != reviewHidden), nil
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
	pluginsdk.LogError(editorsPlugin, "read the editor state", w.Load(ctx))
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
		return editorapi.NeovimState(true)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.state
}

func (w *Watcher) Load(ctx context.Context) error {
	st, err := CoreState(ctx, w.host)
	if err != nil {
		return err
	}
	w.keep(st, false)
	return nil
}

func (w *Watcher) Handle(topic string, payload json.RawMessage) {
	if w == nil {
		return
	}
	if topic == pluginChangedTopic {
		var p pluginStatus
		if json.Unmarshal(payload, &p) != nil || p.ID != editorsPlugin && p.ID != nvimPlugin {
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
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	st, answered, ok := w.read(ctx)
	if ok && w.keep(st, answered) {
		w.changed()
	}
}

func (w *Watcher) read(ctx context.Context) (st editorapi.State, answered, ok bool) {
	if w.host.RunCommand(ctx, cmdid.EditorsState, "", nil, &st) == nil {
		return st, true, true
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), readTimeout)
	defer cancel()
	if on, known, err := PluginOn(ctx, w.host, editorsPlugin); err == nil && known && !on {
		return editorapi.State{}, false, true
	}
	if w.hasAnswer() {
		return editorapi.State{}, false, false
	}
	st, err := CoreState(ctx, w.host)
	return st, false, err == nil
}

func (w *Watcher) hasAnswer() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.answered
}

func (w *Watcher) keep(st editorapi.State, answered bool) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.answered = answered
	if reflect.DeepEqual(w.state, st) {
		return false
	}
	w.state = st
	return true
}
