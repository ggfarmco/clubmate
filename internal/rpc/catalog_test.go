package rpc

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/sdui"
	"clubmate/pkg/contract"
)

type catalogRouter struct{ Router }

func (catalogRouter) Commands() []Command {
	return []Command{{CommandDef: CommandDef{ID: "test.cmd", Right: contract.RightWorkSee}}}
}

func TestCatalogRechecksTheCurrentLineAndPluginList(t *testing.T) {
	var s Server
	section := sdui.Section{SectionDef: sdui.SectionDef{ID: "test"}}
	route := sdui.ScreenRoute{ScreenDef: sdui.ScreenDef{ID: "test.view", Right: contract.RightWorkSee}}
	s.SetUI(sdui.NewSections([]sdui.Section{section}), sdui.NewRoutes([]sdui.ScreenRoute{route}), catalogRouter{})
	person := "vasya"
	read := func(method handlerFunc, tag string, rights ...string) catalogReply {
		s.grants = func(person string) []contract.Grant {
			return []contract.Grant{{Person: person, Workspace: "ws", Rights: rights}}
		}
		ctx := withLine(t.Context(), &line{by: contract.Subject{Person: person, Kind: contract.KindApp, Device: "phone"}})
		args := json.RawMessage(`{"workspace":"ws","ifTag":"` + tag + `"}`)
		result, err := method(ctx, &args)
		require.NoError(t, err)
		return result.(catalogReply)
	}
	for id, method := range map[string]handlerFunc{"test.cmd": s.uiMethods()["command.list"], "test.view": s.screenMethods()["ui.screens"]} {
		first := read(method, "", contract.RightWorkSee)
		require.Contains(t, string(first.Items), id)
		same := read(method, first.Tag, contract.RightWorkSee)
		require.Empty(t, same.Items)
		require.Equal(t, first.Tag, same.Tag)
		revoked := read(method, first.Tag)
		require.NotEmpty(t, revoked.Items)
		require.NotContains(t, string(revoked.Items), id)
		require.Equal(t, first, read(method, revoked.Tag, contract.RightWorkSee))
	}
	person = contract.PersonOwner
	sections := s.uiMethods()["ui.sections"]
	first := read(sections, "")
	require.Contains(t, string(first.Items), "test")
	require.Empty(t, read(sections, first.Tag).Items)
	s.SetUI(sdui.NewSections(nil), sdui.NewRoutes(nil), catalogRouter{})
	require.JSONEq(t, "[]", string(read(sections, first.Tag).Items))
}
