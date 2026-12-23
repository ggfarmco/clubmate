package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/editorapi"
)

const strictNrev = `#!/bin/sh
case "$1 $2" in "sent "*@*) echo "$@" >>"$0.log" ;; *) exit 1 ;; esac
`

type lossyFactory struct {
	kept    map[string][]byte
	posts   int
	offline bool
}

func TestSendWhoseReplyWasLostIsNotSentAgainAfterARestart(t *testing.T) {
	nrev := filepath.Join(t.TempDir(), "nrev")
	require.NoError(t, os.WriteFile(nrev, []byte(strictNrev), 0o700))
	start := func() *app {
		return &app{nrev: nrev, reviews: map[string]*review{}, held: map[string]heldComments{}, sendTurns: map[string]chan struct{}{}, sentAt: map[string]time.Time{}}
	}
	factory := &lossyFactory{kept: map[string][]byte{}, offline: true}
	tree := t.TempDir()
	rec := newSendRecord(tree, editorapi.ReviewCard{ID: "fc_1", Number: 48}, []editorapi.ReviewComment{{ID: 7, UpdatedAt: "t1"}}, time.Now())

	require.ErrorContains(t, start().sendToCard(t.Context(), factory, "ws", tree, rec, nil), "Can't tell if the last send reached #48")
	factory.offline = false
	arrived, err := start().settleSend(t.Context(), factory, "ws", tree)
	require.NoError(t, err)

	assert.True(t, arrived)
	assert.Equal(t, 1, factory.posts)
	assert.Empty(t, factory.kept)
	marked, err := os.ReadFile(nrev + ".log")
	require.NoError(t, err)
	assert.Equal(t, "sent 7@t1 --to #48\n", string(marked))
}

func (f *lossyFactory) RunCommand(_ context.Context, id, _ string, _, out any) error {
	if id == cardSendCmd {
		f.posts++
		return context.DeadlineExceeded
	}
	if id != cmdid.FactoryReviewCard || f.offline {
		return context.DeadlineExceeded
	}
	*out.(*editorapi.ReviewCard) = editorapi.ReviewCard{ID: "fc_1", Sent: true}
	return nil
}

func (f *lossyFactory) StorageGet(_ context.Context, key string, out any) (bool, error) {
	raw, ok := f.kept[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(raw, out)
}

func (f *lossyFactory) StorageSet(_ context.Context, key string, v any) error {
	raw, err := json.Marshal(v)
	f.kept[key] = raw
	return err
}

func (f *lossyFactory) StorageDelete(_ context.Context, key string) error {
	delete(f.kept, key)
	return nil
}

func (f *lossyFactory) Render(context.Context, string, string, sdui.Node) (int64, error) {
	return 0, nil
}

func (f *lossyFactory) Publish(context.Context, string, any) (pluginsdk.Event, error) {
	return pluginsdk.Event{}, nil
}
