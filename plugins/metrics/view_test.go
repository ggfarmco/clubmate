package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func TestSettingsStates(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.Parse("2006-01-02 15:04", s)
		require.NoError(t, err)
		return v.In(time.FixedZone("", 3600))
	}
	on := &consent{ID: "0123", SinceDay: "2026-12-28"}
	sent := lastSent{Day: "2027-02-02", Upto: "2027-02-02", At: at("2027-02-03 01:06")}
	now := at("2027-02-03 09:00")
	const body = "{\n}\n"
	tests := []struct {
		name string
		view settingsView
		want []string
	}{
		{
			name: "off",
			view: settingsView{Sends: true, Now: at("2026-12-27 10:00"), Preview: dayPreview{Day: "2026-12-26", State: "Preview", Body: body}},
			want: []string{"share=false", "Off. Nothing is sent. Measurements stay on this Mac for 90 days.", "Dec 26 · Preview · 1 KB", "This preview for Dec 26 was never sent. Clubmate creates a random ID when you turn on sharing."},
		},
		{
			name: "just on",
			view: settingsView{Sends: true, Now: at("2026-12-27 10:00"), Share: sharing{consent: on}},
			want: []string{"share=true", "First upload after 02:00 on Dec 29. It will cover Dec 28."},
		},
		{
			name: "sent",
			view: settingsView{Sends: true, Now: now, Share: sharing{consent: on, last: sent}, Preview: dayPreview{Day: "2027-02-02", State: "Sent", Body: body}},
			want: []string{"share=true", "Data for Feb 2 was sent today at 02:06.", "Feb 2 · Sent · 1 KB", "This is the exact data for Feb 2 that was sent."},
		},
		{
			name: "no answer",
			view: settingsView{Sends: true, Now: now, Share: sharing{consent: on, waiting: 3, last: lastSent{Day: "2027-01-30", FailedSince: at("2027-01-31 01:00")}}, Preview: dayPreview{Day: "2027-02-02", State: "Waiting", Body: body}},
			want: []string{"share=true", "The server hasn’t responded since Jan 31. Three days of data are waiting on this Mac. Clubmate retries every hour.", "Feb 2 · Waiting · 1 KB", "This is the exact data for Feb 2. It waits to be sent."},
		},
		{
			name: "a refused day",
			view: settingsView{Sends: true, Now: now, Share: sharing{consent: on, last: lastSent{Day: "2027-01-31"}, reject: map[string]string{"2027-02-02": "0.0.200"}}, Preview: dayPreview{Day: "2027-02-02", State: "Refused", Body: body}},
			want: []string{"share=true", "The server refused the data for Feb 2. Clubmate tries again after an update.", "Feb 2 · Refused · 1 KB", "This is the exact data for Feb 2. The server refused it."},
		},
		{
			name: "a refused day before a sent one",
			view: settingsView{Sends: true, Now: now, Share: sharing{consent: on, last: sent, reject: map[string]string{"2027-02-01": "0.0.200"}}},
			want: []string{"Data for Feb 2 was sent today at 02:06."},
		},
		{
			name: "off is not saved",
			view: settingsView{Sends: true, Now: now, Share: sharing{consent: on, paused: true, failed: true, last: sent}},
			want: []string{"share=true", "Couldn’t save your choice. Sending is paused and will resume when Clubmate restarts. Turn the switch off again to retry."},
		},
		{
			name: "on is not saved",
			view: settingsView{Sends: true, Now: now, Share: sharing{failed: true}},
			want: []string{"share=false", "Couldn’t save your choice. Nothing is sent. Turn the switch on again to retry."},
		},
		{
			name: "off again",
			view: settingsView{Sends: true, Now: now, Share: sharing{last: sent}},
			want: []string{"share=false", "Off. Nothing more is sent. The server will delete all previously sent data by May 3."},
		},
		{
			name: "development build",
			view: settingsView{Now: now},
			want: []string{"Speed data", "Measurements stay on this Mac. Only release builds can send them.", "Development build"},
		},
		{
			name: "report",
			view: settingsView{Sends: true, Now: now, Report: &reportConfig{Workspace: "ws_1", PageID: "app/speed.md", Updated: at("2027-02-03 02:10"), Starts: []string{"Slower start"}, Actions: map[string]actionState{loaded: {Open: &finding{}}}}},
			want: []string{"Speed report", "Updated at 03:10 · 1 slower, 1 faster.", "Open → ws_1 wiki app/speed.md"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page := settingsPage(tt.view)
			require.NoError(t, internalsdui.Validate(page))
			assert.Subset(t, words(page), tt.want)
			if !tt.view.Sends {
				assert.NotContains(t, strings.Join(words(page), "\n"), "share=")
			}
		})
	}
}

func TestSwitchInSettings(t *testing.T) {
	f, r := newShareFixture(t)
	press := func(ev pluginsdk.UIEvent) error {
		ev.Slot, ev.Action, ev.Value = settingsSlot, actionShare, json.RawMessage(`true`)
		_, err := f.uiEvent(t.Context(), ev)
		return err
	}
	for _, other := range []pluginsdk.UIEvent{{Agent: true}, {Caller: "backlog"}, {Via: "agents"}, {Device: "dev_1"}} {
		require.ErrorIs(t, press(other), errUserOnly)
	}
	_, err := f.uiEvent(t.Context(), pluginsdk.UIEvent{Slot: settingsSlot, Action: actionOpen})
	require.NoError(t, err)
	assert.Empty(t, f.storedID())

	require.NoError(t, press(pluginsdk.UIEvent{}))
	assert.Contains(t, words(f.core.drawn), "share=true")
	require.NoError(t, f.round(12, 2))

	_, bodies := r.take()
	require.Len(t, bodies, 1)
	assert.Contains(t, words(f.core.drawn), "copy "+bodies[0])

	f.core.noDrop = errors.New("disk full")
	require.Error(t, f.share(false))
	assert.Contains(t, words(f.core.drawn), "Couldn’t save your choice. Sending is paused and will resume when Clubmate restarts. Turn the switch off again to retry.")
}

func words(n sdui.Node) []string {
	var out []string
	for _, key := range []string{"text", "title", "summary", "label"} {
		if s, ok := n.Props[key].(string); ok {
			out = append(out, strings.ReplaceAll(s, space, " "))
		}
	}
	if s, ok := n.Props["copy"].(string); ok {
		out = append(out, "copy "+s)
	}
	if on, ok := n.Props["value"].(bool); ok {
		out = append(out, n.ID+"="+strconv.FormatBool(on))
	}
	if p, ok := n.Props["openPage"].(map[string]any); ok {
		out = append(out, fmt.Sprintf("%s → %v %v %v", n.Props["label"], p["workspace"], p["section"], p["page"]))
	}
	for _, c := range n.Children {
		out = append(out, words(c)...)
	}
	return out
}
