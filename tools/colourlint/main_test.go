package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	repo        = "../.."
	allowedHits = 88
	rawSwift    = "client/Companion/App/Raw.swift"
	rawLine     = "let ground = Color(.systemGroupedBackground)\n"
)

func tree(t *testing.T, allow string, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	files[allowPath] = allow
	for path, text := range files {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestFlagsARawSystemColour(t *testing.T) {
	_, err := run(tree(t, "", map[string]string{rawSwift: "import SwiftUI\n" + rawLine}))
	if err == nil || !strings.Contains(err.Error(), rawSwift+":2: ") {
		t.Fatalf("run = %v, want a finding at %s:2", err, rawSwift)
	}
}

func TestFlagsWebAndGoColours(t *testing.T) {
	_, err := run(tree(t, "", map[string]string{
		webPath + "/page.css": "a { color: rgb(0 0 0); }\n",
		"plugins/x/view.go":   "package x\n\nconst page = `<style>\nb { color: #A6D85B }`\n",
	}))
	for _, want := range []string{webPath + "/page.css:1: ", "plugins/x/view.go:4: "} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("run = %v, want a finding at %s", err, want)
		}
	}
}

func TestFlagsAHexColourWithAlpha(t *testing.T) {
	_, err := run(tree(t, "", map[string]string{
		rawSwift:            "let ink = 0x151B17FF\n",
		"plugins/x/view.go": "package x\n\nconst ink = \"#A6D85B80\"\n",
	}))
	for _, want := range []string{rawSwift + ":1: 0x151B17FF", "plugins/x/view.go:3: #A6D85B80"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("run = %v, want %s", err, want)
		}
	}
}

func TestAllowListedHitPasses(t *testing.T) {
	if _, err := run(tree(t, rawSwift+"\tColor(.systemGroupedBackground)\treason\n", map[string]string{rawSwift: rawLine})); err != nil {
		t.Fatal(err)
	}
}

func TestOneAllowLinePassesOneHit(t *testing.T) {
	allow := rawSwift + "\tColor(.systemGroupedBackground)\treason\n"
	_, err := run(tree(t, allow, map[string]string{rawSwift: rawLine + rawLine}))
	if err == nil || !strings.Contains(err.Error(), rawSwift+":2: ") {
		t.Fatalf("run = %v, want a finding for the second hit", err)
	}
	_, err = run(tree(t, allow, map[string]string{}))
	if err == nil || !strings.Contains(err.Error(), "no hit left") {
		t.Fatalf("run = %v, want the unused allow line named", err)
	}
}

func TestFlagsAccentColorOutsideTheRoleFiles(t *testing.T) {
	_, err := run(tree(t, "", map[string]string{
		rawSwift:                             "let on = true ? Color.accentColor : .accentColor\n",
		"client/Companion/App/Palette.swift": "let ink = Color.accentColor\n",
	}))
	if err == nil || strings.Count(err.Error(), rawSwift+":1: .accentColor") != 2 || strings.Contains(err.Error(), "Palette.swift:1") {
		t.Fatalf("run = %v, want both uses in %s and none in the role file", err, rawSwift)
	}
}

func TestAnAllowCountIsExact(t *testing.T) {
	use := "let ink = Color.accentColor\n"
	allow := rawSwift + "\t.accentColor\treason\t2\n"
	if _, err := run(tree(t, allow, map[string]string{rawSwift: use + use})); err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]string{use + use + use: rawSwift + ":3: ", use: "no hit left for 1 of "} {
		if _, err := run(tree(t, allow, map[string]string{rawSwift: text})); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("run = %v, want %s", err, want)
		}
	}
}

func TestFlagsAToneFillUsedAsText(t *testing.T) {
	view := "client/Clubmate/SDUI/Raw.swift"
	_, err := run(tree(t, "", map[string]string{view: strings.Join([]string{
		`.foregroundStyle(theme.success)`,
		`.foregroundColor(theme.warning)`,
		`Text("failed").bold().foregroundStyle(failed ? theme.danger : theme.muted)`,
		`.foregroundStyle(theme.dangerInk)`,
		`.foregroundStyle(theme.onWarning, theme.warning)`,
		`.foregroundStyle(theme.toneBg(theme.warning))`,
		`.foregroundStyle(theme.muted).background(theme.warning)`,
		`BadgeLabel(text: "failed", tone: theme.danger)`,
		`SettingsCaption("ok", tone: theme.successInk)`,
	}, "\n")}))
	if err == nil || strings.Count(err.Error(), "use successInk/warningInk/dangerInk for text") != 4 {
		t.Fatalf("run = %v, want four findings", err)
	}
	for _, line := range []string{":1: ", ":2: ", ":3: ", ":8: "} {
		if !strings.Contains(err.Error(), view+line) {
			t.Errorf("run = %v, want a finding at %s%s", err, view, line)
		}
	}
}

func TestScansTheMacPackages(t *testing.T) {
	kit, document := "client/ClubmateKit/Sources/ClubmateKit/Raw.swift", "client/ClubmateDocument/Sources/ClubmateDocument/Raw.swift"
	_, err := run(tree(t, "", map[string]string{kit: rawLine, document: rawLine}))
	for _, want := range []string{kit + ":1: ", document + ":1: "} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("run = %v, want a finding at %s", err, want)
		}
	}
}

func TestAllowListOnlyShrinks(t *testing.T) {
	allowed, err := readAllow(filepath.Join(repo, allowPath))
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, a := range allowed {
		total += a.hits
	}
	if total != allowedHits {
		t.Fatalf("%s passes %d hits, want %d: give a new colour a role; after you remove a hit, lower allowedHits", allowPath, total, allowedHits)
	}
}

func TestBoardHexIsOnlyAWarning(t *testing.T) {
	board := boardPath + "/x/board.css"
	warnings, err := run(tree(t, "", map[string]string{board: ".a{--ink:#000000}\n.b{color:#FFFFFF}\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !strings.HasPrefix(warnings[0], board+": 1 ") || !strings.HasSuffix(warnings[0], " 2") {
		t.Fatalf("warnings = %v, want one for line 2 of %s", warnings, board)
	}
}
