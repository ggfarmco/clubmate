package macui_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSettingsFontMenus(t *testing.T) {
	for _, tc := range []struct{ name, tab, picker string }{
		{"interface font", "general", "font.interface"},
		{"agents pane font", "agents", "font.agents"},
		{"agents chat font", "agents", "font.chat"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := start(t, "macui-settings-"+strings.TrimPrefix(tc.picker, "font."), "", "-NSTreatUnknownArgumentsAsOpen", "NO", "--settings-tab", tc.tab)
			in.cm("ui", "present", "settings")
			picker := tc.picker
			in.eventually("the font picker shows", func() bool { return in.snapshot().kind("settings").has(picker) })
			in.reveal("settings", picker)

			menu := in.pointer("click", picker).Menu
			require.NotEmpty(t, menu)
			assert.Equal(t, 1, checked(menu), "one family has the ✓")
			assert.NotContains(t, titles(menu), "Font", "no stray picker header")
			more := moreFonts(menu)
			require.NotNil(t, more)
			assert.Equal(t, "More fonts", more.Title)
			assert.NotContains(t, titles(more.Children), "More fonts")
			family := more.Children[0].Title

			in.pointer("menu", picker, "More fonts > "+family)
			in.eventually("the submenu names the picked family", func() bool {
				more := moreFonts(in.pointer("click", picker).Menu)
				return more != nil && more.Title == "More fonts · "+family
			})
			reopened := in.pointer("click", picker).Menu
			assert.Equal(t, 0, checked(reopened), "no top-level ✓ once a More fonts family is picked")
			assert.Equal(t, 1, checked(moreFonts(reopened).Children))
		})
	}
}

func TestSettingsFallbackMenuPicksAFamilyForAnotherInterfaceFont(t *testing.T) {
	in := start(t, "macui-settings-fallback", "", "-NSTreatUnknownArgumentsAsOpen", "NO", "--settings-tab", "general", "-interfaceFontFamily", "Atkinson Hyperlegible Next")
	in.cm("ui", "present", "settings")
	in.eventually("the fallback picker shows", func() bool { return in.snapshot().kind("settings").has("font.fallback") })
	in.reveal("settings", "font.fallback")

	menu := in.pointer("click", "font.fallback").Menu
	require.NotEmpty(t, menu)
	assert.Equal(t, "JetBrains Mono · built in", menu[0].Title)
	assert.True(t, menu[0].Checked, "the built-in font is the default")
	assert.NotContains(t, titles(menu), "System", "no terminal or system entries in a fallback menu")

	in.pointer("menu", "font.fallback", "Menlo")
	in.eventually("Menlo has the ✓", func() bool {
		items := in.pointer("click", "font.fallback").Menu
		i := slices.IndexFunc(items, func(m menuItem) bool { return m.Title == "Menlo" })
		return i >= 0 && items[i].Checked && !items[0].Checked
	})
}

func TestSettingsHeaderSwitchTurnsPluginOnAndOff(t *testing.T) {
	in := start(t, "macui-settings-switch", "", "-NSTreatUnknownArgumentsAsOpen", "NO", "--settings-tab", "lazygit")
	in.cm("ui", "present", "settings")
	in.eventually("the header switch shows", func() bool { return in.snapshot().kind("settings").has("settings.plugin.enabled") })

	in.pointer("click", "settings.plugin.enabled")
	in.eventually("lazygit is on and Restart shows", func() bool {
		return in.pluginEnabled("lazygit") && in.snapshot().kind("settings").has("settings.plugin.restart")
	})

	in.pointer("click", "settings.plugin.enabled")
	in.eventually("lazygit is off and Restart is gone", func() bool {
		return !in.pluginEnabled("lazygit") && !in.snapshot().kind("settings").has("settings.plugin.restart")
	})
}

func (in *instance) pluginEnabled(id string) bool {
	var plugins []struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	in.json(&plugins, "plugin", "list")
	for _, p := range plugins {
		if p.ID == id {
			return p.Enabled
		}
	}
	in.t.Fatalf("no plugin %s", id)
	return false
}

func titles(items []menuItem) []string {
	out := make([]string, 0, len(items))
	for _, i := range items {
		out = append(out, i.Title)
	}
	return out
}

func checked(items []menuItem) int {
	n := 0
	for _, i := range items {
		if i.Checked {
			n++
		}
	}
	return n
}

func moreFonts(items []menuItem) *menuItem {
	for i := range items {
		if strings.HasPrefix(items[i].Title, "More fonts") {
			return &items[i]
		}
	}
	return nil
}
