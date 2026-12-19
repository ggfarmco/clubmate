package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/hookrun"
)

const (
	hooksDir       = ".clubmate"
	setupScript    = ".clubmate/setup.sh"
	teardownScript = ".clubmate/teardown.sh"
	hooksCommand   = "git.worktree-hooks"
	trustPrefix    = "hooks-trust/"
	separator      = "────"
	reviewBytes    = 64 << 10
	approveArgMax  = 200
)

var (
	errChangedInReview = errors.New(hooksDir + "/ changed while the dialog was open")
	errTooLarge        = fmt.Errorf("%s/ holds more than %d KiB to review", hooksDir, reviewBytes>>10)
	errNeedsTrust      = errors.New("needs trust: allow it on the Hooks screen")
)

type hooks struct {
	h           *pluginsdk.Host
	workspaceID string
	primary     string
	env         map[string]string
}

type hookEntry struct {
	rel     string
	mode    fs.FileMode
	content []byte
}

type outcome struct {
	ran       bool
	skipped   string
	untrusted bool
	res       hookrun.Result
}

func (k hooks) run(ctx context.Context, dir, script string) (string, error) {
	out, err := k.execute(ctx, dir, dir, script, true)
	k.record(ctx, script, out, err)
	switch {
	case err != nil:
		return "", err
	case out.skipped != "":
		return fmt.Sprintf("Skipped %s: %s", script, out.skipped), nil
	case out.ran && out.res.ExitCode != 0:
		return "", scriptFailed(script, out.res)
	}
	return "", nil
}

func (k hooks) execute(ctx context.Context, src, cwd, script string, userStarted bool) (outcome, error) {
	path := filepath.Join(src, script)
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return outcome{}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	if !info.Mode().IsRegular() {
		return outcome{skipped: "not a regular file"}, nil
	}
	data, err := readAtMost(path, reviewBytes)
	if err != nil {
		return outcome{}, err
	}
	if len(data) > reviewBytes {
		return outcome{skipped: errTooLarge.Error()}, nil
	}
	if err := k.trust(ctx, src, script, data, userStarted); err != nil {
		return outcome{skipped: rpcMessage(err), untrusted: errors.Is(err, errNeedsTrust)}, nil
	}
	res, err := hookrun.Run(ctx, hookrun.Spec{Dir: cwd, Name: script, Data: data, Env: k.env})
	if err != nil {
		return outcome{}, fmt.Errorf("%s failed: %w", script, err)
	}
	return outcome{ran: true, res: res}, nil
}

func (k hooks) trust(ctx context.Context, dir, script string, data []byte, userStarted bool) error {
	reviewed, entries, err := readTree(filepath.Join(dir, hooksDir))
	if err != nil {
		return err
	}
	key := k.keyOf(script, data, reviewed)
	var trusted bool
	if found, err := k.h.StorageGet(ctx, key, &trusted); err != nil || found && trusted {
		return err
	}
	if !userStarted {
		return errNeedsTrust
	}
	sum := sha256.Sum256(data)
	args := map[string]string{
		"repo":     pathTail(k.primary),
		"worktree": pathTail(dir),
		"sha256":   hex.EncodeToString(sum[:]),
		"size":     fmt.Sprintf("%d bytes, %d lines", len(data), bytes.Count(data, []byte("\n"))),
		"trusts":   fmt.Sprintf("all of %s/ (%d entries, shown below)", hooksDir, len(entries)),
	}
	if err := k.h.Approve(ctx, k.workspaceID, "Run "+script, hooksCommand, args, review(script, data, entries)); err != nil {
		return err
	}
	return k.allowAll(ctx, dir, reviewed)
}

func (k hooks) allowAll(ctx context.Context, dir string, reviewed []byte) error {
	tree, _, err := readTree(filepath.Join(dir, hooksDir))
	if err != nil {
		return err
	}
	if !bytes.Equal(tree, reviewed) {
		return errChangedInReview
	}
	for _, script := range repoScripts(dir) {
		data, err := readAtMost(filepath.Join(dir, script), reviewBytes)
		if err != nil || len(data) > reviewBytes {
			continue
		}
		if err := k.h.StorageSet(ctx, k.keyOf(script, data, tree), true); err != nil {
			return err
		}
	}
	return nil
}

func (k hooks) allTrusted(ctx context.Context, dir string, scripts []string) bool {
	return !slices.ContainsFunc(scripts, func(name string) bool { return !k.trusted(ctx, dir, filepath.Join(hooksDir, name)) })
}

func (k hooks) trusted(ctx context.Context, dir, script string) bool {
	data, err := readAtMost(filepath.Join(dir, script), reviewBytes)
	if err != nil || len(data) > reviewBytes {
		return false
	}
	key, _, err := k.trustKey(dir, script, data)
	if err != nil {
		return false
	}
	var trusted bool
	found, err := k.h.StorageGet(ctx, key, &trusted)
	return err == nil && found && trusted
}

func (k hooks) trustKey(dir, script string, data []byte) (string, []hookEntry, error) {
	tree, entries, err := readTree(filepath.Join(dir, hooksDir))
	if err != nil {
		return "", nil, err
	}
	return k.keyOf(script, data, tree), entries, nil
}

func (k hooks) keyOf(script string, data, tree []byte) string {
	sum := sha256.Sum256(data)
	bound := sha256.Sum256(slices.Concat([]byte(script), []byte{0}, sum[:], tree))
	return trustPrefix + k.repoHash() + "/" + hex.EncodeToString(bound[:])
}

func (k hooks) repoHash() string {
	repo := sha256.Sum256([]byte(gitrepo.Canonical(k.primary)))
	return hex.EncodeToString(repo[:])
}

func pathTail(path string) string {
	r := []rune(path)
	if len(r) <= approveArgMax {
		return path
	}
	return "…" + string(r[len(r)-approveArgMax+1:])
}

func readTree(root string) ([]byte, []hookEntry, error) {
	info, err := os.Lstat(root)
	if err != nil {
		return nil, nil, err
	}
	if !info.IsDir() {
		return nil, nil, errors.New(hooksDir + " is not a folder")
	}
	h := sha256.New()
	var entries []hookEntry
	budget := reviewBytes
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == root {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		var content []byte
		switch {
		case d.IsDir():
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			content = []byte(target)
		case d.Type().IsRegular():
			if content, err = readAtMost(path, budget); err != nil {
				return err
			}
		}
		if budget -= len(rel) + len(content); budget < 0 {
			return errTooLarge
		}
		if !d.IsDir() {
			entries = append(entries, hookEntry{rel: filepath.Join(hooksDir, rel), mode: d.Type(), content: content})
		}
		fmt.Fprintf(h, "%s\x00%s\x00%d\x00", rel, d.Type(), len(content))
		h.Write(content)
		return nil
	})
	return h.Sum(nil), entries, err
}

func readAtMost(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, int64(n)+1))
}

func review(script string, data []byte, entries []hookEntry) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n%s", separator, script, displayable(string(data), false))
	writeEntries(&b, script, entries)
	return b.String()
}

func reviewAll(entries []hookEntry) string {
	var b strings.Builder
	writeEntries(&b, "", entries)
	return strings.TrimPrefix(b.String(), "\n")
}

func writeEntries(b *strings.Builder, script string, entries []hookEntry) {
	for _, e := range entries {
		name := displayable(e.rel, true)
		switch {
		case e.rel == script:
		case e.mode&fs.ModeSymlink != 0:
			fmt.Fprintf(b, "\n%s %s → %s\n", separator, name, displayable(string(e.content), true))
		case e.mode.IsRegular():
			fmt.Fprintf(b, "\n%s %s\n%s", separator, name, displayable(string(e.content), false))
		default:
			fmt.Fprintf(b, "\n%s %s (not a regular file)\n", separator, name)
		}
	}
}

func displayable(text string, name bool) string {
	var b strings.Builder
	lineStart := true
	for _, r := range strings.ToValidUTF8(text, "\uFFFD") {
		rule := lineStart && !name && ruleLike(r)
		lineStart = r == '\n'
		switch {
		case r == '─', rule, name && (r == '\n' || r == '\t' || r == '→'):
			fmt.Fprintf(&b, `\u{%x}`, r)
		case r == '\n' || r == '\t' || !unicode.IsControl(r) && !unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp):
			b.WriteRune(r)
		default:
			fmt.Fprintf(&b, `\u{%x}`, r)
		}
	}
	return b.String()
}

func ruleLike(r rune) bool {
	return r > unicode.MaxASCII && (unicode.Is(unicode.Pd, r) || r >= '\u2500' && r <= '\u257F')
}

func scriptFailed(script string, res hookrun.Result) error {
	cause := fmt.Sprintf("exit status %d", res.ExitCode)
	if res.TimedOut {
		cause = "timed out"
	}
	if res.Tail != "" {
		return fmt.Errorf("%s failed: %s: %s", script, cause, res.Tail)
	}
	return fmt.Errorf("%s failed: %s", script, cause)
}
