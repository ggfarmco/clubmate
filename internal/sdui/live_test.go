package sdui_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/sdui"
)

func TestTheCoreRefusesBrokenFrames(t *testing.T) {
	def := internalsdui.ScreenRoute{ScreenDef: internalsdui.ScreenDef{ID: "a.b", Actions: map[string]internalsdui.ActionDef{"ok": {Repeat: "safe", Offline: "queue"}, "once": {}, "sign": {Secret: true}}}, Plugin: "a"}
	store := internalsdui.NewLiveStore(internalsdui.NewRoutes([]internalsdui.ScreenRoute{def}), func(string, string) {})
	var sent []string
	sub, err := store.Join(def, sdui.ScreenAt{Route: "a.b"}, sdui.View{Rights: []string{"work.see"}}, func(f json.RawMessage) { sent = append(sent, string(f)) })
	require.NoError(t, err)
	sub.Name("s1")
	for name, ops := range map[string]string{
		"an unknown op":            `[{"op":"explode","id":"x"}]`,
		"an unknown type":          `[{"op":"insert","parent":"x","node":{"type":"nope","id":"n"}}]`,
		"a right the client lacks": `[{"op":"insert","parent":"x","node":{"type":"text","id":"n","children":[{"type":"text","id":"m","right":"admin"}]}}]`,
		"a right in a set":         `[{"op":"set","id":"x","fields":{"right":"admin"}}]`,
		"an unknown screen":        `[{"op":"set","id":"x","fields":{"on":{"tap":{"do":"seq","steps":[{"do":"push","route":"no.where"}]}}}}]`,
		"a queue without a repeat": `[{"op":"set","id":"x","fields":{"on":{"tap":{"do":"event","action":"once","offline":"queue"}}}}]`,
		"a secret with no mark":    `[{"op":"set","id":"x","fields":{"on":{"tap":{"do":"event","action":"sign"}}}}]`,
		"no ops":                   ``,
	} {
		sent = nil
		require.Error(t, store.Frame("a", sdui.ViewFrame{View: sub.View(), Epoch: "e", Base: 1, Rev: 2, Ops: json.RawMessage(ops)}), name)
		assert.Equal(t, []string{`{"sub":"s1","epoch":"e","base":1,"rev":2,"reset":true}`}, sent, name)
	}
	sent = nil
	good := `[{"op":"insert","parent":"x","node":{"type":"text","id":"n","right":"work.see","on":{"tap":{"do":"event","action":"ok","offline":"queue"}}}}]`
	require.NoError(t, store.Frame("a", sdui.ViewFrame{View: sub.View(), Epoch: "e", Base: 1, Rev: 2, Ops: json.RawMessage(good)}))
	assert.Equal(t, []string{`{"sub":"s1","epoch":"e","base":1,"rev":2,"ops":` + good + `}`}, sent)
	require.ErrorIs(t, store.Frame("b", sdui.ViewFrame{View: sub.View(), Reset: true}), internalsdui.ErrNotOpen)
}
