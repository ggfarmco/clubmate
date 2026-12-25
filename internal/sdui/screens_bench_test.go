package sdui_test

import (
	"bytes"
	"log/slog"
	"os"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
)

func BenchmarkScreenPathAgentsMain(b *testing.B) {
	tree, err := os.ReadFile("testdata/agents-main.json")
	require.NoError(b, err)
	tree = bytes.TrimSpace(tree)
	screen := append(append([]byte(`{"meta":{},"tree":`), tree...), '}')
	end := bytes.LastIndex(screen, []byte("```\\n\""))
	require.Positive(b, end)
	grown := slices.Insert(slices.Clone(screen), end+len("```\\n"), []byte(" more")...)
	s := internalsdui.NewScreenStore()
	sub, _ := s.Open(listKey, internalsdui.OpenOpts{Owner: screenOwner, Env: regularEnv})
	defer sub.Close()
	renders := [][]byte{screen, grown}
	var frame []byte
	step := func(i int) {
		_, err := s.Render(b.Context(), listKey, screenOwner, renders[i%2])
		require.NoError(b, err)
		<-sub.Ready()
		next, ok := sub.Take()
		require.True(b, ok)
		frame, err = next.AppendJSON(frame[:0])
		require.NoError(b, err)
		sub.Ack(next.Rev)
	}
	step(0)
	b.SetBytes(int64(len(screen)))
	b.ReportAllocs()
	for i := 1; b.Loop(); i++ {
		step(i)
	}
}

func BenchmarkScreenPathAgentsMainAdapter(b *testing.B) {
	tree, err := os.ReadFile("testdata/agents-main.json")
	require.NoError(b, err)
	tree = bytes.TrimSpace(tree)
	end := bytes.LastIndex(tree, []byte("```\\n\""))
	require.Positive(b, end)
	trees := [][]byte{tree, slices.Insert(slices.Clone(tree), end+len("```\\n"), []byte(" more")...)}
	sections := internalsdui.NewSections([]internalsdui.Section{{SectionDef: internalsdui.SectionDef{ID: screenOwner}, Plugin: screenOwner}})
	routes := internalsdui.NewRoutes([]internalsdui.ScreenRoute{{ScreenDef: internalsdui.ScreenDef{ID: listRoute, Legacy: &internalsdui.LegacyDef{Slot: listSlot}}, Plugin: screenOwner}})
	rig := func() (*internalsdui.Store, *internalsdui.ScreenStore, *internalsdui.Adapter) {
		store, screens := internalsdui.NewStore(), internalsdui.NewScreenStore()
		return store, screens, internalsdui.NewAdapter(store, screens, sections, routes, nil, slog.New(slog.DiscardHandler))
	}
	slotRender := func(b *testing.B, store *internalsdui.Store, i int) {
		_, err := store.RenderJSON(b.Context(), ws, "cron.status", "", screenOwner, trees[i%2])
		require.NoError(b, err)
	}
	frameOf := func(b *testing.B, sub *internalsdui.ScreenSub, buf []byte) []byte {
		<-sub.Ready()
		next, ok := sub.Take()
		require.True(b, ok)
		buf, err := next.AppendJSON(buf[:0])
		require.NoError(b, err)
		sub.Ack(next.Rev)
		return buf
	}
	b.Run("slot render alone", func(b *testing.B) {
		store, _, _ := rig()
		for i := 0; b.Loop(); i++ {
			slotRender(b, store, i)
		}
	})
	b.Run("slot as a screen", func(b *testing.B) {
		store, _, adapter := rig()
		slotRender(b, store, 0)
		sub := adapter.OpenSlot(ws, "cron.status", screenOwner, internalsdui.OpenOpts{Env: regularEnv})
		defer sub.Close()
		frame := frameOf(b, sub, nil)
		for i := 1; b.Loop(); i++ {
			slotRender(b, store, i)
			frame = frameOf(b, sub, frame)
		}
	})
	b.Run("screen as a slot", func(b *testing.B) {
		_, screens, adapter := rig()
		adapter.Sync(ws, "")
		for i := 0; b.Loop(); i++ {
			_, err := screens.Render(b.Context(), internalsdui.NewScreenKey(ws, "", listRoute, nil), screenOwner, append(append([]byte(`{"meta":{},"tree":`), trees[i%2]...), '}'))
			require.NoError(b, err)
		}
	})
}
