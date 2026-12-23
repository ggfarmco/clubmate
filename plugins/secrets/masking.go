package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/internal/secretmask"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
)

const (
	viaMemory  = "memory"
	viaFactory = "factory"

	leakPrefix  = "leak/"
	leakKeep    = 90 * 24 * time.Hour
	notifyWait  = 5 * time.Second
	copyBuffer  = 64 << 10
	leakTitle   = "Stored value masked"
	leakMessage = "A stored value in your message was replaced with %s. If it is no secret, turn off Mask for %s in Settings › Secrets."
	leakSeen    = "The value of %s came up in %s. Clubmate stored and shows %s in its place."
)

var (
	errNoMask     = errors.New("a stored value could not be read to mask it, try again")
	errReportFile = errors.New("path: only a file of a report")

	leakPlaces = map[string]string{
		secretsapi.SurfaceTranscript: "the transcript",
		secretsapi.SurfaceMessage:    "a message",
		secretsapi.SurfaceHub:        "the agent hub",
	}
)

type leakBook struct {
	At   time.Time `json:"at"`
	Seen []string  `json:"seen"`
}

func (p *plugin) maskValuesCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if err := pluginOnly(cmd, viaAgents); err != nil {
		return nil, err
	}
	values, whole := p.maskValues(ctx)
	return secretsapi.MaskValues{Values: values, Partly: !whole}, nil
}

func (p *plugin) maskTextCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if err := pluginOnly(cmd, viaMemory, viaFactory); err != nil && !isUser(cmd) {
		return nil, err
	}
	var in contract.MaskedText
	if err := decode(cmd.Args, &in); err != nil {
		return nil, err
	}
	m, whole := p.masker(ctx)
	if !whole {
		return nil, errNoMask
	}
	text, names := m.Mask(in.Text)
	return contract.MaskedText{Text: text, Names: names, Values: p.maskedCount()}, nil
}

func (p *plugin) maskFileCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnly
	}
	var in struct {
		Path string `json:"path"`
	}
	if err := decode(cmd.Args, &in); err != nil {
		return nil, err
	}
	path, err := p.reportFile(in.Path)
	if err != nil {
		return nil, err
	}
	m, whole := p.masker(ctx)
	if !whole {
		return nil, errNoMask
	}
	return maskFile(ctx, m, path)
}

func (p *plugin) reportFile(path string) (string, error) {
	root, err := filepath.EvalSymlinks(p.reportDir)
	if err != nil {
		return "", errReportFile
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", errReportFile
	}
	full := filepath.Join(dir, filepath.Base(path))
	rel, err := filepath.Rel(root, full)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return "", errReportFile
	}
	if fi, err := os.Lstat(full); err != nil || !fi.Mode().IsRegular() {
		return "", errReportFile
	}
	return full, nil
}

func maskFile(ctx context.Context, m *secretmask.Masker, path string) (contract.MaskedFile, error) {
	in, err := os.Open(path)
	if err != nil {
		return contract.MaskedFile{}, fmt.Errorf("mask a report file: %w", err)
	}
	defer in.Close()
	out, err := os.CreateTemp(filepath.Dir(path), ".mask-")
	if err != nil {
		return contract.MaskedFile{}, fmt.Errorf("mask a report file: %w", err)
	}
	defer os.Remove(out.Name())
	defer out.Close()
	names, text, err := maskCopy(ctx, m, in, out)
	if err != nil {
		return contract.MaskedFile{}, fmt.Errorf("mask a report file: %w", err)
	}
	fi, err := in.Stat()
	if err != nil {
		return contract.MaskedFile{}, fmt.Errorf("mask a report file: %w", err)
	}
	if !text || len(names) == 0 {
		return contract.MaskedFile{Bytes: fi.Size(), Names: names, Skipped: !text}, nil
	}
	if fi, err = out.Stat(); err == nil {
		err = errors.Join(out.Close(), os.Rename(out.Name(), path))
	}
	if err != nil {
		return contract.MaskedFile{}, fmt.Errorf("mask a report file: %w", err)
	}
	return contract.MaskedFile{Bytes: fi.Size(), Names: names}, nil
}

func maskCopy(ctx context.Context, m *secretmask.Masker, in io.Reader, out io.Writer) ([]string, bool, error) {
	w := bufio.NewWriterSize(out, copyBuffer)
	stream := m.Stream()
	var names []string
	buf := make([]byte, copyBuffer)
	cut, text := 0, true
	for {
		if ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		n, err := in.Read(buf[cut:])
		n += cut
		whole := n
		if err == nil && text {
			whole = wholeRunes(buf[:n])
		}
		text = text && utf8.Valid(buf[:whole])
		got, found := stream.Push(buf[:whole])
		cut = copy(buf, buf[whole:n])
		names = append(names, found...)
		if _, werr := w.Write(got); werr != nil {
			return nil, true, werr
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, true, err
		}
	}
	got, found := stream.Close()
	_, err := w.Write(got)
	names = append(names, found...)
	slices.Sort(names)
	return slices.Compact(names), text, errors.Join(err, w.Flush())
}

func wholeRunes(b []byte) int {
	for i := len(b) - 1; i >= max(0, len(b)-utf8.UTFMax); i-- {
		if utf8.RuneStart(b[i]) {
			if utf8.FullRune(b[i:]) {
				return len(b)
			}
			return i
		}
	}
	return len(b)
}

func (p *plugin) leakSeenCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if err := pluginOnly(cmd, viaAgents); err != nil {
		return nil, err
	}
	var in secretsapi.LeakArgs
	if err := decode(cmd.Args, &in); err != nil {
		return nil, err
	}
	if in.Session == "" || leakPlaces[in.Surface] == "" {
		return nil, errBadArgs
	}
	return nil, p.leakSeen(ctx, in)
}

func (p *plugin) leakSeen(ctx context.Context, in secretsapi.LeakArgs) error {
	first, err := p.newLeaks(ctx, in)
	if len(first) > 0 {
		go p.notifyLeak(p.bg, in, first)
	}
	return err
}

func (p *plugin) newLeaks(ctx context.Context, in secretsapi.LeakArgs) ([]string, error) {
	p.leakMu.Lock()
	defer p.leakMu.Unlock()
	var book leakBook
	if _, err := p.h.StorageGet(ctx, leakPrefix+in.Session, &book); err != nil {
		return nil, fmt.Errorf("read the masked values of a session: %w", err)
	}
	known := map[string]bool{}
	for _, mark := range book.Seen {
		_, name, _ := strings.Cut(mark, "/")
		known[name] = true
	}
	var first []string
	var errs error
	fresh := false
	for _, name := range in.Names {
		mark := in.Surface + "/" + name
		if _, ok, _ := p.secret(ctx, name); !ok || slices.Contains(book.Seen, mark) {
			continue
		}
		if _, err := p.audit(ctx, Record{Session: in.Session, SessionTitle: clipLine(in.Title, maxNameShown), Workspace: in.Workspace, Caller: callerSession, Secret: name, Mode: modeLeak, Target: "seen in " + leakPlaces[in.Surface] + ", masked"}); err != nil {
			errs = errors.Join(errs, err)
			continue
		}
		book.Seen, fresh = append(book.Seen, mark), true
		if !known[name] {
			first, known[name] = append(first, name), true
		}
	}
	if !fresh {
		return nil, errs
	}
	book.At = p.now().UTC()
	if err := p.h.StorageSet(ctx, leakPrefix+in.Session, book); err != nil {
		errs = errors.Join(errs, fmt.Errorf("store the masked values of a session: %w", err))
	}
	return first, errs
}

func (p *plugin) notifyLeak(ctx context.Context, in secretsapi.LeakArgs, names []string) {
	ctx, cancel := context.WithTimeout(ctx, notifyWait)
	defer cancel()
	list := make([]string, len(names))
	for i, name := range names {
		list[i] = "‹" + name + "›"
	}
	shown := strings.Join(list, ", ")
	message := fmt.Sprintf(leakSeen, strings.Join(names, ", "), leakPlaces[in.Surface], shown)
	if in.Surface == secretsapi.SurfaceMessage {
		message = fmt.Sprintf(leakMessage, shown, shown)
	}
	note := contract.Notification{WorkspaceID: in.Workspace, Session: in.Session, Title: leakTitle, Message: message, Kind: "info", Source: "secrets"}
	logError("notify about a masked value", p.h.Call(ctx, "notify.post", note, nil))
}

func (p *plugin) pruneLeaks(ctx context.Context) {
	keys, err := p.h.StorageList(ctx, leakPrefix)
	logError("list the masked values", err)
	for _, key := range keys {
		var book leakBook
		if ok, err := p.h.StorageGet(ctx, key, &book); err == nil && ok && p.now().Sub(book.At) > leakKeep {
			logError("forget the masked values of an old session", p.h.StorageDelete(ctx, key))
		}
	}
}
