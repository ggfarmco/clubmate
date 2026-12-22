package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"clubmate/pkg/sdui"
)

const testIdentitiesEnv = "CLUBMATE_TEST_IDENTITIES"

var (
	identityLine = regexp.MustCompile(`(?m)^\s*\d+\) [0-9A-F]{40} "(.+)"`)
	notaryLine   = regexp.MustCompile(`"com\.apple\.gke\.notary\.tool\.saved-creds\.([^"]+)"`)
)

func macIdentities(ctx context.Context) ([]sdui.Option, error) {
	if os.Getenv(testModeEnv) == "1" || os.Getenv(testFileEnv) == "1" {
		return namesOf("", strings.FieldsFunc(os.Getenv(testIdentitiesEnv), func(r rune) bool { return r == ',' })), nil
	}
	signing, err := security(ctx, "find-identity", "-p", "codesigning", "-v")
	if err != nil {
		return nil, err
	}
	names := namesOf("", matches(identityLine, signing))
	items, err := security(ctx, "dump-keychain")
	if err != nil {
		return names, err
	}
	return append(names, namesOf("notarytool: ", matches(notaryLine, items))...), nil
}

func security(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, securityTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, securityBin, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = securityWait
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, errors.Join(fmt.Errorf("security %s: %w", args[0], err), ctx.Err())
	}
	return out.Bytes(), nil
}

func matches(line *regexp.Regexp, text []byte) []string {
	var out []string
	for _, m := range line.FindAllSubmatch(text, -1) {
		out = append(out, string(m[1]))
	}
	return out
}

func namesOf(prefix string, names []string) []sdui.Option {
	slices.Sort(names)
	var out []sdui.Option
	for _, name := range slices.Compact(names) {
		out = append(out, sdui.Option{Value: name, Label: prefix + name})
	}
	return out
}
