package macui_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/kv"
	"clubmate/internal/rpc"
	"clubmate/pkg/contract"
)

func TestSettingsLocalPages(t *testing.T) {
	in := start(t, "macui-local-pages", "")
	require.NotEmpty(t, in.workspace)
	in.key("cmd+,")
	settings := func(id string) {
		t.Helper()
		in.eventually("Settings shows "+id, func() bool { return in.snapshot().kind("settings").has(id) })
	}
	open := func(id string) {
		t.Helper()
		settings(id)
		in.pointer("click", id)
	}
	sheet := func(id string) {
		t.Helper()
		in.eventually("sheet shows "+id, func() bool { return in.snapshot().kind("sheet").has(id) })
	}
	closeSheet := func() {
		in.key("esc")
		in.eventually("the sheet closes", func() bool { return in.snapshot().kind("sheet") == nil })
	}
	open("settings.sidebar.secrets")
	open("add")
	sheet("name")
	sheet("value")
	closeSheet()
	open("tabs#audit")
	in.eventually("Audit replaces Secrets", func() bool {
		w := in.snapshot().kind("settings")
		return w.has("tabs#audit") && !w.has("add")
	})
	open("tabs#secrets")
	open("importEnv")
	sheet("cancel")
	closeSheet()
	open("settings.sidebar.workspace")
	open("settings.row.workspace/Hooks")
	settings("events")
	settings("search")
	w := in.snapshot().kind("settings")
	header := w.node("settings.page")
	require.NotNil(t, header)
	require.GreaterOrEqual(t, w.node("search").Frame.Y, header.Frame.Y+header.Frame.Height)
	open("new")
	sheet("submit")
	closeSheet()
	settings("events")
	open("events#PreToolUse")
	require.True(t, in.snapshot().key().has("events"))
	in.key("cmd+n")
	sheet("submit")
	closeSheet()
	settings("events")
}

func TestSecretsDestinationBeforeSettingsAndOverEdit(t *testing.T) {
	in := start(t, "macui-secret-nav", "")
	c, err := rpc.Dial(t.Context(), filepath.Join(in.dir, "run", "core.sock"))
	require.NoError(t, err)
	defer c.Close()
	require.NoError(t, c.SignIn(t.Context()))
	open := func(at contract.Place) {
		t.Helper()
		var result contract.ClientOpenResult
		require.NoError(t, c.Call(t.Context(), contract.MethodClientOpen, at, &result))
		require.True(t, result.Delivered)
	}
	db, err := kv.Open(filepath.Join(in.dir, "state", "plugins.db"))
	require.NoError(t, err)
	const request = "req_1234567890abcdef"
	require.NoError(t, db.Set(t.Context(), "secrets", "request/"+request, []byte(`{"id":"req_1234567890abcdef","name":"EXAMPLE_CHECK","kind":"http","session":"agt_test","why":"Test request"}`)))
	require.NoError(t, db.Close())
	edit := contract.Place{Route: "secrets.edit", Params: map[string]string{"request": request}}
	open(edit)
	in.eventually("Add opens from a closed Settings window", func() bool {
		s := in.snapshot()
		return s.kind("settings").has("tabs#secrets") && s.kind("sheet").has("value")
	})
	assertPlace := func(want contract.Place) {
		t.Helper()
		var places []contract.ClientScreen
		require.NoError(t, c.Call(t.Context(), contract.MethodWhere, contract.WhereParams{}, &places))
		for _, p := range places {
			if p.Route == want.Route && p.Workspace == want.Workspace {
				require.Equal(t, want.Params, p.Params)
				return
			}
		}
		t.Fatalf("no open %s", want.Route)
	}
	assertPlace(edit)
	audit := contract.Place{Route: "secrets.settings", Params: map[string]string{"tab": "audit", "secret": "EXAMPLE_CHECK"}}
	open(audit)
	in.eventually("filtered Audit replaces the sheet", func() bool {
		s := in.snapshot()
		return s.kind("sheet") == nil && s.kind("settings").has("bySecret") && s.kind("settings").has("clear")
	})
	assertPlace(audit)
	in.pointer("click", "tabs#secrets")
	in.eventually("Secrets is usable after Audit", func() bool { return in.snapshot().kind("settings").has("add") })
}

func TestSettingsPushKeepsConfirmedValue(t *testing.T) {
	in := start(t, "macui-push", "")
	require.NotEmpty(t, in.workspace)
	in.key("cmd+,")
	in.eventually("Devices topic", func() bool { return in.snapshot().kind("settings").has("settings.sidebar.phone") })
	in.pointer("click", "settings.sidebar.phone")
	in.eventually("Push fold", func() bool { return in.snapshot().kind("settings").has("settings.fold.phone/Push to phone") })
	in.pointer("click", "settings.fold.phone/Push to phone")
	const toggle = "settings.switch.Push to phone from repo"
	const notice = "settings.offline.connections"
	check := func(offline, on bool) bool {
		w := in.snapshot().kind("settings")
		n := w.node(toggle)
		if n == nil || w.has(notice) != offline {
			return false
		}
		if offline && !strings.Contains(w.node(notice).Label, "offline") {
			return false
		}
		return n.Label == map[bool]string{true: "on", false: "off"}[on]
	}
	confirmed := func() bool {
		var state struct{ On bool }
		in.json(&state, "command", "run", "remote.push-rule")
		return state.On
	}
	in.eventually("Push is on", func() bool { return check(false, true) })
	require.True(t, confirmed())
	in.cm("ui", "present", "core.cut")
	in.eventually("offline explanation", func() bool { return check(true, true) })
	in.pointer("click", toggle)
	require.True(t, check(true, true))
	in.cm("ui", "present", "core.cut", "--hide")
	in.eventually("reconnected on the same page", func() bool { return check(false, true) })
	require.True(t, confirmed())
	in.pointer("click", toggle)
	in.eventually("online change reaches core and page", func() bool { return !confirmed() && check(false, false) })
}

func TestGateDraftAfterRestartAndCancel(t *testing.T) {
	in := start(t, "macui-gate-draft", "")
	var gate struct{ ID string }
	in.json(&gate, "command", "run", "agents.gate-add", "repo="+in.repo, "into=amber")
	require.NotEmpty(t, gate.ID)
	in.key("cmd+k")
	in.eventually("palette opens", func() bool { return in.snapshot().main().has("palette") })
	in.key("o", "p", "e", "n", "space", "g", "a", "t", "e", "s")
	in.eventually("Open gates is available", func() bool { return in.snapshot().main().has("palette#command:agents.gates-open") })
	in.key("return")
	click := func(kind, id string) {
		t.Helper()
		in.eventually(id, func() bool { return in.snapshot().kind(kind).has(id) })
		in.pointer("click", id)
	}
	open := func() {
		click("settings", "gates#"+gate.ID)
		click("settings", gate.ID+"/gateEdit")
		click("sheet", "like")
	}
	click("settings", "gates#"+gate.ID)
	click("settings", gate.ID+"/gateOpenGraph")
	in.eventually("the linked graph opens in Settings", func() bool {
		return in.snapshot().kind("settings").has("graph:opus-review/graph")
	})
	click("settings", "settings/back")
	click("settings", gate.ID+"/gateEdit")
	click("sheet", "like")
	in.key("cmd+a", "c", "o", "r", "a", "l")
	in.cm("plugin", "restart", "agents")
	in.eventually("Agents serves gates again", func() bool {
		_, err := in.run("command", "run", "agents.gates")
		return err == nil
	})
	click("sheet", "cancel")
	click("settings", "settings/back")
	open()
	// Append to what the field shows. A stale form would save coralx.
	in.key("cmd+right", "x")
	click("sheet", "submit")
	in.eventually("Save closes the form", func() bool { return in.snapshot().kind("sheet") == nil })
	var result struct{ Gates []struct{ Into string } }
	in.json(&result, "command", "run", "agents.gates")
	require.Len(t, result.Gates, 1)
	require.Equal(t, "amberx", result.Gates[0].Into)
}
