package macui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func (in *instance) setting(id string) string {
	in.t.Helper()
	e := in.snapshot().kind("settings").node(id)
	if e == nil {
		return ""
	}
	return e.Label
}

func (in *instance) typed(text string) {
	in.t.Helper()
	keys := make([]string, 0, len(text))
	for _, r := range text {
		key, named := map[rune]string{' ': "space", '>': "shift+.", '#': "shift+3"}[r]
		if !named {
			key = string(r)
		}
		keys = append(keys, key)
	}
	in.key(keys...)
}

func (in *instance) findSetting(query, anchor string) {
	in.t.Helper()
	in.key("cmd+f")
	in.eventually("the search has the keyboard", func() bool { return strings.Contains(in.snapshot().kind("settings").Responder, "Text") })
	in.typed(query)
	in.eventually(query+" finds "+anchor, func() bool { return in.setting("settings.hit."+anchor) != "" })
	in.eventually(anchor+" is selected", func() bool { return strings.HasSuffix(in.setting("settings.hit."+anchor), " · selected") })
	in.key("return")
	in.eventually("↩ lands on "+anchor, func() bool { return strings.HasSuffix(in.setting("settings.row."+anchor), " · landed") })
}

func (in *instance) stays(id, label string) {
	in.t.Helper()
	testutil.Never(in.t, func() bool { return in.setting(id) != label }, 600*time.Millisecond)
}

func TestSettingsSearchLandsBeforeItActs(t *testing.T) {
	in := start(t, "settings", "", "-NSTreatUnknownArgumentsAsOpen", "NO", "--settings-tab", "agents", "--remote-fixture", "relay-connected")
	prompt := filepath.Join(in.dir, "state", "plugin-data", "agents", "self", "prompt.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(prompt), 0o700))
	require.NoError(t, os.WriteFile(prompt, []byte("be brief"), 0o600))
	in.cm("ui", "present", "settings")
	in.eventually("the plugin's rows are drawn", func() bool { return in.setting("settings.switch.Plain language") == "on" })

	t.Run("a switch turns only on the second return", func(t *testing.T) {
		in := in.at(t)
		in.findSetting("plain language", "agents.settings/plain-language")
		assert.Equal(t, "on", in.setting("settings.switch.Plain language"))
		in.key("return")
		in.eventually("the switch is off", func() bool { return in.setting("settings.switch.Plain language") == "off" })
	})
	t.Run("return does not touch a control that cuts something off", func(t *testing.T) {
		in := in.at(t)
		in.findSetting("allow companion", "native/allowDevices")
		in.key("return")
		in.stays("settings.switch.Allow companion devices", "on")
		in.findSetting("cron", "plugins/cron")
		in.key("return")
		in.stays("settings.switch.Cron", "on")
	})
	t.Run("return does not start an import session", func(t *testing.T) {
		in := in.at(t)
		control := "settings.control.native/neovimImport.Import ~/.config/nvim…"
		in.findSetting("neovim config", "native/neovimImport")
		require.True(t, in.snapshot().kind("settings").has(control))
		in.key("return")
		in.stays(control, "")
		assert.Empty(t, in.sessions())
	})
	t.Run("a secret leaves the field on return", func(t *testing.T) {
		in := in.at(t)
		in.findSetting("elevenlabs key", "voice.settings/scribeKey")
		in.key("return")
		in.eventually("the field has the keyboard", func() bool { return strings.Contains(in.snapshot().kind("settings").Responder, "Text") })
		in.key("space")
		in.eventually("the field shows one character", func() bool { return in.setting("settings.field.ElevenLabs key") == "1 characters" })
		in.key("return")
		in.eventually("the field is empty", func() bool { return in.setting("settings.field.ElevenLabs key") == "0 characters" })
	})
	t.Run("a refused choice goes back to the stored one", func(t *testing.T) {
		in := in.at(t)
		menu := "settings.menu.Model"
		in.findSetting("elevenlabs key", "voice.settings/scribeKey")
		stored := in.setting(menu)
		require.NotEmpty(t, stored)
		refused := func() bool { return in.snapshot().kind("settings").has("banner") }
		for range 2 {
			in.eventually("no refusal is shown", func() bool { return !refused() })
			in.cm("ui", "menu", menu, "ElevenLabs Scribe v3 · cloud")
			in.eventually("the refusal is shown", refused)
			in.eventually("the menu shows the stored model", func() bool { return in.setting(menu) == stored })
		}
	})
	t.Run("a reset asks before it is sent", func(t *testing.T) {
		in := in.at(t)
		alert := func() bool { return in.snapshot().kind("sheet") != nil }
		in.findSetting("prompt and skills", "agents.settings/self-reset")
		in.key("return")
		testutil.Never(t, alert, 600*time.Millisecond)
		in.key("tab")
		in.key("return")
		in.eventually("the reset asks", alert)
		in.key("esc")
		in.eventually("the question closes", func() bool { return !alert() })
		assert.FileExists(t, prompt)
	})
	t.Run("the search keeps its letters over the shortcut list", func(t *testing.T) {
		in := in.at(t)
		in.cm("ui", "click", "settings.sidebar.shortcuts")
		in.eventually("the shortcut list is shown", func() bool { return in.snapshot().kind("settings").hasPrefix("shortcuts.row.") })
		in.cm("ui", "click", "settings.search")
		in.eventually("the search has the keyboard", func() bool { return strings.Contains(in.snapshot().kind("settings").Responder, "Text") })
		in.typed("j/key")
		in.eventually("every letter is typed", func() bool { return in.setting("settings.search") == "j/key" })
	})
}

func TestTakingASecretRequestOpensItsSettingsPage(t *testing.T) {
	in := start(t, "macui-secret-request", "", "-NSTreatUnknownArgumentsAsOpen", "NO", "--settings-tab", "voice")
	in.focusPlugin("agents", "agents.sidebar")
	sid := in.newSession("prompt=Hello")
	in.show(sid)
	in.runAs(sid, "command", "run", "secrets.request", "name=GH_TOKEN", "kind=http", "why=push the release")
	take := sid + "/offer/of-1/take"
	in.eventually("the card shows", func() bool { return in.snapshot().main().has(take) })

	in.pointer("click", take)

	in.eventually("Settings shows Secrets", func() bool {
		return strings.HasSuffix(in.setting("settings.sidebar.secrets"), " · selected") && in.setting("settings.page") == "Secrets"
	})
	in.eventually("the Add sheet is up", func() bool { return in.snapshot().kind("sheet") != nil })
}
