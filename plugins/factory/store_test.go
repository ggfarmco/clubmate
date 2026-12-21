package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
)

type memKV struct {
	mu         sync.Mutex
	data       map[string][]byte
	failPrefix string
	hang       bool
}

func newMemKV() *memKV {
	return &memKV{data: map[string][]byte{}}
}

func (k *memKV) hangLists() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.hang = true
}

func (k *memKV) StorageList(ctx context.Context, prefix string) ([]string, error) {
	k.mu.Lock()
	if k.hang {
		k.mu.Unlock()
		<-ctx.Done()
		return nil, ctx.Err()
	}
	defer k.mu.Unlock()
	var keys []string
	for key := range k.data {
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys, nil
}

func (k *memKV) StorageGet(_ context.Context, key string, out any) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	raw, ok := k.data[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(raw, out)
}

func (k *memKV) StorageSet(_ context.Context, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.failPrefix != "" && strings.HasPrefix(key, k.failPrefix) {
		return errors.New("storage is down")
	}
	k.data[key] = raw
	return nil
}

func (k *memKV) StorageDelete(_ context.Context, key string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.data, key)
	return nil
}

func (k *memKV) StorageDeletePrefix(_ context.Context, prefix string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	for key := range k.data {
		if strings.HasPrefix(key, prefix) {
			delete(k.data, key)
		}
	}
	return nil
}

func TestParseAddress(t *testing.T) {
	tests := []struct {
		in       string
		kind     string
		ref      string
		runtime  string
		model    string
		err      error
		anyErr   bool
		isFiller bool
	}{
		{in: "user:local", kind: "user", ref: "local", isFiller: true},
		{in: "agent:fa_1", kind: "agent", ref: "fa_1", isFiller: true},
		{in: "model:fable", kind: "model", ref: "fable", runtime: "claude", model: "fable", isFiller: true},
		{in: "model:codex/gpt-5.5", kind: "model", ref: "codex/gpt-5.5", runtime: "codex", model: "gpt-5.5", isFiller: true},
		{in: "model:codex/", anyErr: true},
		{in: "model:/fable", anyErr: true},
		{in: "session:agt_1", kind: "session", ref: "agt_1"},
		{in: "cron:j1", kind: "cron", ref: "j1"},
		{in: "trigger:t1", kind: "trigger", ref: "t1"},
		{in: "peer:mac/agent:fa_1", err: ErrRemoteAddress},
		{in: "", anyErr: true},
		{in: "user:", anyErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			kind, ref, err := ParseAddress(tt.in)
			switch {
			case tt.err != nil:
				assert.ErrorIs(t, err, tt.err)
			case tt.anyErr:
				assert.Error(t, err)
			default:
				require.NoError(t, err)
				assert.Equal(t, tt.kind, kind)
				assert.Equal(t, tt.ref, ref)
				runtime, model := modelOf(Address(tt.in))
				assert.Equal(t, tt.runtime, runtime)
				assert.Equal(t, tt.model, model)
			}
			assert.Equal(t, tt.isFiller, fillerKind(Address(tt.in)))
		})
	}
}

func TestTimelineAppendsInChunksAndReloads(t *testing.T) {
	kv := newMemKV()
	boardOf := func(ws, card string) (string, bool) { return "fb_1", card == "fc_1" }
	tl := newTimeline(kv, time.Now, boardOf)

	for i := range 51 {
		_, err := tl.append(t.Context(), "w", "fc_1", Entry{By: "user:local", Kind: "post", Text: string(rune('a' + i%26))})
		require.NoError(t, err)
	}
	_, err := tl.append(t.Context(), "w", "fc_missing", Entry{By: "user:local", Kind: "post"})
	require.Error(t, err)
	_, err = tl.append(t.Context(), "w", "fc_1", Entry{By: "user:local", Kind: "bogus"})
	require.Error(t, err)

	var first, second []Entry
	_, err = kv.StorageGet(t.Context(), "tl/w/fc_1/000000", &first)
	require.NoError(t, err)
	_, err = kv.StorageGet(t.Context(), "tl/w/fc_1/000001", &second)
	require.NoError(t, err)
	assert.Len(t, first, 50)
	assert.Len(t, second, 1)
	var refs []JournalRef
	_, err = kv.StorageGet(t.Context(), "tlb/w/fb_1/000000", &refs)
	require.NoError(t, err)
	assert.Len(t, refs, 51)
	assert.Equal(t, "fc_1", refs[0].Card)

	again := newTimeline(kv, time.Now, boardOf)
	require.NoError(t, again.load(t.Context(), "w", "fc_1"))
	all := again.list("w", "fc_1", 0, 100)
	require.Len(t, all, 51)
	assert.Equal(t, first[0], all[0])
	assert.Equal(t, second[0], all[50])
	page := again.list("w", "fc_1", 40, 10)
	require.Len(t, page, 10)
	assert.Equal(t, all[30], page[0])
	assert.Equal(t, all[39], page[9])

	_, err = again.append(t.Context(), "w", "fc_1", Entry{By: "user:local", Kind: "post", Text: "next"})
	require.NoError(t, err)
	var third []Entry
	_, err = kv.StorageGet(t.Context(), "tl/w/fc_1/000001", &third)
	require.NoError(t, err)
	assert.Len(t, third, 2)
}

type fakePublisher struct {
	mu     sync.Mutex
	topics []string
	body   []json.RawMessage
	err    error
}

func (p *fakePublisher) Publish(_ context.Context, topic string, payload any) (pluginsdk.Event, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return pluginsdk.Event{}, p.err
	}
	raw, err := json.Marshal(payload)
	p.topics = append(p.topics, topic)
	p.body = append(p.body, raw)
	return pluginsdk.Event{}, err
}

func TestEmitPublishesTheContractFieldsAndSwallowsAFailure(t *testing.T) {
	pub := &fakePublisher{}
	a := &app{pub: pub}
	a.emit(t.Context(), topicCardMoved, CardMoved{Workspace: "w", Card: "fc_1", Number: 4, Board: "fb_1", From: "qa", To: "dev", By: "user:local", Back: true})
	a.emit(t.Context(), topicBoardChanged, BoardChanged{Workspace: "w", Board: "fb_1", Version: 2, Live: true})

	require.Equal(t, []string{"factory.card.moved", "factory.board.changed"}, pub.topics)
	var moved map[string]any
	require.NoError(t, json.Unmarshal(pub.body[0], &moved))
	assert.Equal(t, map[string]any{"workspace": "w", "card": "fc_1", "number": float64(4), "board": "fb_1", "from": "qa", "to": "dev", "by": "user:local", "back": true}, moved)
	var changed map[string]any
	require.NoError(t, json.Unmarshal(pub.body[1], &changed))
	assert.Equal(t, map[string]any{"workspace": "w", "board": "fb_1", "version": float64(2), "live": true}, changed)

	pub.err = errors.New("bus closed")
	a.emit(t.Context(), topicCardDone, CardDone{Workspace: "w", Card: "fc_1", Board: "fb_1"})
	assert.Len(t, pub.topics, 2)
}
