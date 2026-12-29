package main

import (
	"strings"
	"testing"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"

	"github.com/stretchr/testify/require"
)

func TestOnlyTheDeviceThatRewoundCanTakeTheTextForOneMinute(t *testing.T) {
	now := time.Now()
	q := turnQueueSection{Returned: []sdui.Returned{{ID: "one", Device: "A", At: now}, {ID: "two", Device: "B", At: now}}}
	sc := sdui.Screen{Tree: sdui.GiveBack(sdui.Form("f"), q.Returned)}
	raw, err := sdui.CompileScreen(sc, sdui.AnyRoute, nil)
	require.NoError(t, err)
	live, err := sdui.ReadLive(raw)
	require.NoError(t, err)
	for _, device := range []string{"A", "B"} {
		view := sdui.View{Device: device}
		got := string(view.Of(live.Tree).JSON())
		require.Contains(t, got, `"device":"`+device+`"`)
		require.Equal(t, 1, strings.Count(got, `"device"`))
	}
	require.False(t, q.took("one", "B", now.Add(time.Minute-time.Nanosecond)))
	require.Len(t, q.Returned, 2)
	require.True(t, q.took("one", "A", now))
	require.Len(t, q.Returned, 1)
	require.True(t, q.took("two", "A", now.Add(time.Minute)))
	require.Empty(t, q.Returned)
}

func TestAgentSubjectAloneRefusesComposerActions(t *testing.T) {
	for _, action := range []string{actTook, actSendAgain, actUnqueue} {
		ev := pluginsdk.UIEvent{Action: action, By: contract.Subject{Kind: contract.KindAgent, Person: contract.PersonOwner}, Through: pluginsdk.ViaCore}
		require.True(t, refusedPress(ev, false))
		ev.By.Kind = contract.KindApp
		require.False(t, refusedPress(ev, false))
		ev.Agent = true
		require.True(t, refusedPress(ev, false))
	}
}

func TestWaitLeavesSteeringToACP(t *testing.T) {
	s := &session{}
	s.queue = []queuedPrompt{{ID: "in-flight", Text: "once", Steering: true}}
	require.Nil(t, s.takeUserPrompts())
	require.Len(t, s.queue, 1)
}

func TestChatUsesOnlyUploadedFilesFromAnotherDevice(t *testing.T) {
	c := &chatRoutes{}
	ev := chatAct{UIEvent: pluginsdk.UIEvent{By: contract.Subject{Person: contract.PersonOwner, Kind: contract.KindApp, Device: "phone"}, Via: pluginsdk.ViaRemote}}
	for _, kind := range []string{attachSelection, attachFileKind, attachImage} {
		file := chatAttachment{attachment: attachment{Kind: kind, Path: "/example"}}
		_, err := c.messageAttachment(t.Context(), ev, file)
		require.ErrorIs(t, err, errBadAttachment)
		ev.Through = pluginsdk.ViaCore
		_, err = c.attached(t.Context(), ev.UIEvent, file)
		require.ErrorIs(t, err, errBadAttachment)
		ev.Through = ""
		file.Ref = "unused"
		if kind == attachSelection {
			_, err = c.attached(t.Context(), ev.UIEvent, file)
			require.ErrorIs(t, err, errBadAttachment)
		}
	}
}
