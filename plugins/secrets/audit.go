package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/secrets/sign"
)

const (
	modeRun    = "run"
	modeProxy  = "proxy"
	modeSign   = "sign"
	modeFetch  = "fetch"
	modeChange = "change"
	modeLeak   = "leak"

	callerSession  = "session"
	callerTerminal = "terminal"
	callerTest     = "test"
	callerUser     = "user"

	decisionAdded   = "added"
	decisionChanged = "changed"
	decisionDeleted = "deleted"

	decisionExported = "exported"

	settingsKey    = "settings"
	defaultDays    = 90
	pruneEvery     = 24 * time.Hour
	auditFileExt   = ".jsonl"
	auditTime      = "20060102T150405.000000000Z"
	defaultRecords = 50
	maxRecords     = 500
	sessionsWait   = 5 * time.Second
)

var (
	errExportPath = errors.New("path: give an absolute path for the file")
	errStopScan   = errors.New("enough records")
	errFileExists = errors.New("this file exists. Pick another name")
)

type Record struct {
	ID           string    `json:"id"`
	At           time.Time `json:"at"`
	Session      string    `json:"session,omitempty"`
	SessionTitle string    `json:"sessionTitle,omitempty"`
	Workspace    string    `json:"workspace,omitempty"`
	Caller       string    `json:"caller,omitempty"`
	Secret       string    `json:"secret"`
	Mode         string    `json:"mode"`
	Target       string    `json:"target,omitempty"`
	Decision     string    `json:"decision,omitempty"`
	Why          string    `json:"why,omitempty"`
	Device       string    `json:"device,omitempty"`
	Result       string    `json:"result,omitempty"`
	DurationMS   int64     `json:"durationMs,omitempty"`
	Reason       string    `json:"reason,omitempty"`
	HookHash     string    `json:"hookHash,omitempty"`

	Sign *SignRecord `json:"sign,omitempty"`

	hooks  verdicts
	seen   hookSeen
	spaces []string
}

type SignRecord struct {
	Format      string      `json:"format"`
	Summary     []sign.Line `json:"summary,omitempty"`
	PayloadHash string      `json:"payloadHash"`
	Signature   string      `json:"signature,omitempty"`
	TxHash      string      `json:"txHash,omitempty"`
}

type auditLine struct {
	Record
	Finished bool `json:"finished,omitempty"`
}

type settings struct {
	AuditDays int `json:"auditDays"`
}

type auditFilter struct {
	Secret   string    `json:"secret"`
	Session  string    `json:"session"`
	Decision string    `json:"decision"`
	Since    time.Time `json:"since"`
	Before   string    `json:"before"`
	Limit    int       `json:"limit"`

	sessions map[string]bool
	words    []string
}

type auditReply struct {
	Records []Record `json:"records"`
	More    int      `json:"more,omitempty"`
}

type exportArgs struct {
	auditFilter
	Path string `json:"path"`
}

type exportReply struct {
	Path    string `json:"path"`
	Records int    `json:"records"`
}

func (p *plugin) audit(_ context.Context, r Record) (Record, error) {
	if r.At.IsZero() {
		r.At = p.now()
	}
	r.At = r.At.UTC()
	if v, ok := r.hooks[r.Secret]; ok {
		r.Reason, r.HookHash = v.reason, v.hash
	}
	r.ID = fmt.Sprintf("%s-%06d", r.At.Format(auditTime), p.auditSeq.Add(1)%1e6)
	if err := p.appendAudit(auditLine{Record: r}); err != nil {
		return r, err
	}
	p.noteUse(r)
	p.observe(r)
	return r, nil
}

func (p *plugin) finish(_ context.Context, r Record) error {
	defer p.redraw()
	return p.appendAudit(auditLine{Record: r, Finished: true})
}

func (p *plugin) auditChange(ctx context.Context, name string, spaces []string, decision, target string) {
	_, err := p.audit(ctx, Record{Caller: callerUser, Secret: name, Mode: modeChange, Decision: decision, Target: target, spaces: spaces})
	logError("record a change of "+name, err)
}

func (p *plugin) appendAudit(line auditLine) error {
	raw, err := json.Marshal(line)
	if err != nil {
		return fmt.Errorf("record the use: %w", err)
	}
	p.auditMu.Lock()
	defer p.auditMu.Unlock()
	if err := os.MkdirAll(p.auditDir, 0o700); err != nil {
		return fmt.Errorf("record the use: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(p.auditDir, line.At.Format(time.DateOnly)+auditFileExt), os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("record the use: %w", err)
	}
	if cutLine(f) {
		raw = append([]byte{'\n'}, raw...)
	}
	_, err = f.Write(append(raw, '\n'))
	if err = errors.Join(err, f.Close()); err != nil {
		return fmt.Errorf("record the use: %w", err)
	}
	p.redrawTrails()
	return nil
}

func cutLine(f *os.File) bool {
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return false
	}
	last := make([]byte, 1)
	_, err = f.ReadAt(last, info.Size()-1)
	return err == nil && last[0] != '\n'
}

func (p *plugin) auditCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var f auditFilter
	if err := decode(cmd.Args, &f); err != nil {
		return nil, err
	}
	if !isUser(cmd) {
		if cmd.Caller == "" {
			return nil, errUserOnly
		}
		f.sessions = p.sessionsBelow(ctx, cmd.WorkspaceID, cmd.Caller)
	}
	return p.readAudit(f)
}

func (p *plugin) readAudit(f auditFilter) (auditReply, error) {
	if f.Limit <= 0 {
		f.Limit = defaultRecords
	}
	f.Limit = min(f.Limit, maxRecords)
	reply := auditReply{Records: []Record{}}
	err := p.scanAudit(f, func(r Record) error {
		if len(reply.Records) == f.Limit {
			reply.More++
			return nil
		}
		reply.Records = append(reply.Records, r)
		return nil
	})
	return reply, err
}

func (p *plugin) exportCmd(_ context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var in exportArgs
	if err := decode(cmd.Args, &in); err != nil {
		return nil, err
	}
	return p.export(in)
}

func (p *plugin) export(in exportArgs) (exportReply, error) {
	path, err := userPath(in.Path)
	if err != nil {
		return exportReply{}, err
	}
	var records []Record
	if err := p.scanAudit(in.auditFilter, func(r Record) error {
		records = append(records, r)
		return nil
	}); err != nil {
		return exportReply{}, err
	}
	f, err := newUserFile(path)
	if err != nil {
		return exportReply{}, err
	}
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for _, r := range slices.Backward(records) {
		err = errors.Join(err, enc.Encode(r))
	}
	if err = errors.Join(err, w.Flush(), f.Close()); err != nil {
		return exportReply{}, fmt.Errorf("write %s: %w", path, err)
	}
	return exportReply{Path: path, Records: len(records)}, nil
}

func (f auditFilter) keeps(r Record) bool {
	switch {
	case f.Secret != "" && r.Secret != f.Secret,
		f.Session != "" && r.Session != f.Session,
		f.Decision != "" && r.Decision != f.Decision,
		f.Before != "" && r.ID >= f.Before,
		len(f.words) > 0 && !slices.Contains(f.words, r.word()),
		f.sessions != nil && !f.sessions[r.Session]:
		return false
	}
	return true
}

func (p *plugin) scanAudit(f auditFilter, each func(Record) error) error {
	days, err := p.auditFiles()
	if err != nil {
		return err
	}
	finished := map[string]Record{}
	for _, day := range slices.Backward(days) {
		if !f.Since.IsZero() && strings.TrimSuffix(day, auditFileExt) < f.Since.UTC().Format(time.DateOnly) {
			return nil
		}
		records, err := p.auditDay(day, finished)
		if err != nil {
			return err
		}
		for _, r := range slices.Backward(records) {
			if r.At.Before(f.Since) || !f.keeps(r) {
				continue
			}
			if err := each(r); errors.Is(err, errStopScan) {
				return nil
			} else if err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *plugin) auditDay(day string, finished map[string]Record) ([]Record, error) {
	raw, err := os.ReadFile(filepath.Join(p.auditDir, day))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the audit log: %w", err)
	}
	var records []Record
	for text := range bytes.Lines(raw) {
		var line auditLine
		if json.Unmarshal(text, &line) != nil {
			continue
		}
		if line.Finished {
			finished[line.ID] = line.Record
			continue
		}
		records = append(records, line.Record)
	}
	for i, r := range records {
		if done, ok := finished[r.ID]; ok {
			records[i] = done
			delete(finished, r.ID)
		}
	}
	slices.SortStableFunc(records, func(a, b Record) int { return strings.Compare(a.ID, b.ID) })
	return records, nil
}

func (p *plugin) auditFiles() ([]string, error) {
	entries, err := os.ReadDir(p.auditDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("read the audit log: %w", err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), auditFileExt) {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

func (p *plugin) pruneLoop(ctx context.Context) {
	t := time.NewTicker(pruneEvery)
	defer t.Stop()
	for {
		logError("drop old audit records", p.prune(ctx))
		p.pruneLeaks(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (p *plugin) prune(ctx context.Context) error {
	set, err := p.settings(ctx)
	if err != nil {
		return err
	}
	days, err := p.auditFiles()
	if err != nil {
		return err
	}
	oldest := p.now().UTC().AddDate(0, 0, -set.AuditDays).Format(time.DateOnly)
	p.auditMu.Lock()
	defer p.auditMu.Unlock()
	for _, day := range days {
		if strings.TrimSuffix(day, auditFileExt) < oldest {
			err = errors.Join(err, os.Remove(filepath.Join(p.auditDir, day)))
		}
	}
	return err
}

func (p *plugin) settings(ctx context.Context) (settings, error) {
	set := settings{AuditDays: defaultDays}
	if _, err := p.h.StorageGet(ctx, settingsKey, &set); err != nil {
		return settings{}, fmt.Errorf("read the settings: %w", err)
	}
	return set, nil
}

func (p *plugin) sessionsBelow(ctx context.Context, workspace, session string) map[string]bool {
	below := map[string]bool{session: true}
	ctx, cancel := context.WithTimeout(ctx, sessionsWait)
	defer cancel()
	var list []agentsapi.Session
	if err := p.h.RunCommand(ctx, cmdid.AgentsSessions, workspace, struct{}{}, &list); err != nil {
		logError("read the sessions below "+session, err)
		return below
	}
	for grown := true; grown; {
		grown = false
		for _, s := range list {
			if !below[s.ID] && (below[s.ParentSession] || below[s.HandoffFrom]) {
				below[s.ID], grown = true, true
			}
		}
	}
	return below
}

func userPath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(path) {
		return "", errExportPath
	}
	return filepath.Clean(path), nil
}

func newUserFile(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil, errFileExists
	}
	return f, err
}
