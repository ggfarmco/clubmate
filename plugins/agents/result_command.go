package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/imaging"
	"clubmate/plugins/agents/internal/transcript"
)

const (
	shotsDir = "shots"

	changedRunes   = 400
	resultItems    = 3
	itemRunes      = 200
	resultShots    = 6
	shotLabelRunes = 80
)

var (
	shotExts = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}

	errResultOwn    = errors.New("an agent writes the result of its own session only")
	errResultAgent  = errors.New("a result needs an agent session of Clubmate")
	errResultChild  = errors.New("a child session has no result page: put this in your last message, the session that started you reads it")
	errResultCard   = errors.New("the result of a card's step goes to the board: pass changed, check, notDone and shots with factory_step_done at the end of the developer's step")
	errResultNone   = errors.New("this session has no result page")
	errNoChanged    = errors.New("changed is required: what is different now, in the user's words")
	errResultUser   = errors.New("only the user shows or hides a transcript")
	errResultNoTurn = errors.New("the session has no turn yet")
)

type resultFold struct {
	Opened int `json:"opened,omitempty"`
	Shown  int `json:"shown,omitempty"`
}

type resultArgs struct {
	Session string      `json:"session"`
	Changed string      `json:"changed"`
	Check   []string    `json:"check"`
	NotDone []string    `json:"notDone"`
	Shots   []shotInput `json:"shots"`
}

type shotInput struct {
	Label  string `json:"label"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type resultReply struct {
	Turn int `json:"turn"`
}

type resultGetArgs struct {
	Session string `json:"session"`
	Gate    bool   `json:"gate"`
}

type resultGetReply struct {
	Result *resultFacts `json:"result,omitempty"`
	Node   *sdui.Node   `json:"node,omitempty"`
	Landed bool         `json:"landed,omitempty"`
}

type resultFacts struct {
	Turn     int              `json:"turn"`
	Changed  string           `json:"changed,omitempty"`
	Check    []string         `json:"check,omitempty"`
	NotDone  []string         `json:"notDone,omitempty"`
	Shots    []sdui.Shot      `json:"shots,omitempty"`
	Landings []landingSummary `json:"landings,omitempty"`
	Branch   string           `json:"branch,omitempty"`
	Files    int              `json:"files,omitempty"`
	Tests    string           `json:"tests,omitempty"`
}

type landingSummary struct {
	Commit  string `json:"commit"`
	Into    string `json:"into"`
	Subject string `json:"subject,omitempty"`
}

type resultFoldArgs struct {
	Session string `json:"session"`
	Open    bool   `json:"open"`
}

type shotFile struct {
	path string
	name string
	data []byte
}

func (a *app) resultCommand(_ context.Context, cmd pluginsdk.CommandRun, args resultArgs) (any, error) {
	words, err := args.words()
	if err != nil {
		return nil, err
	}
	id, err := resultSession(cmd, args.Session)
	if err != nil {
		return nil, err
	}
	s, err := a.lookup(cmd.WorkspaceID, id)
	if err != nil {
		return nil, err
	}
	rec := s.snapshot()
	if err := resultRefused(rec, a.factoryCard(cmd, s)); err != nil {
		return nil, err
	}
	defer s.results.HoldWords()()
	rec = s.snapshot()
	dir := shotsPath(a.stateDir, rec.ID)
	shots, err := readShots(rec.Worktree, dir, args.Shots)
	if err != nil {
		return nil, err
	}
	made, err := copyShots(shots)
	if err != nil {
		return nil, errors.Join(err, removeAll(made))
	}
	for i := range args.Shots {
		shot := sdui.Shot{Label: strings.TrimSpace(args.Shots[i].Label), After: storedShot(shots[2*i+1], args.Shots[i].After)}
		if args.Shots[i].Before != "" {
			shot.Before = new(storedShot(shots[2*i], args.Shots[i].Before))
		}
		words.Shots = append(words.Shots, shot)
	}
	turn, kept, err := s.recordResult(words)
	if err != nil {
		return nil, errors.Join(err, removeAll(made))
	}
	dropOldShots(dir, kept)
	s.changed(changeUpdate, true)
	return resultReply{Turn: turn}, nil
}

func (a *app) resultGetCommand(ctx context.Context, cmd pluginsdk.CommandRun, args resultGetArgs) (any, error) {
	s, err := a.lookupFor(cmd, args.Session)
	if err != nil {
		return nil, err
	}
	a.refreshResult(ctx, s)
	v, ok := s.resultState("").view(s.snapshot().ID)
	if !ok {
		return resultGetReply{}, nil
	}
	v.Gate = args.Gate
	nodes := v.nodes()
	if shots, ok := v.shots(); ok {
		nodes = append(nodes, shots)
	}
	node := sdui.WithGap(sdui.VStack(nodes...), gapBlock)
	reply := resultGetReply{Result: factsOf(v.Result), Node: &node}
	for _, l := range v.Result.Landings {
		reply.Landed = reply.Landed || l.Default
	}
	return reply, nil
}

func (a *app) resultFoldCommand(_ context.Context, cmd pluginsdk.CommandRun, args resultFoldArgs) (any, error) {
	if !a.userWord(cmd) {
		return nil, errResultUser
	}
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	s.showTranscript(args.Open, false)
	return nil, nil
}

func (args resultArgs) words() (transcript.Words, error) {
	w := transcript.Words{Changed: strings.TrimSpace(args.Changed)}
	switch n := utf8.RuneCountInString(w.Changed); {
	case n == 0:
		return w, errNoChanged
	case n > changedRunes:
		return w, fmt.Errorf("changed has %d characters, the limit is %d: say it shorter", n, changedRunes)
	case len(args.Shots) > resultShots:
		return w, fmt.Errorf("shots takes at most %d, not %d", resultShots, len(args.Shots))
	}
	var err error
	if w.Check, err = shortItems("check", args.Check); err != nil {
		return w, err
	}
	if w.NotDone, err = shortItems("notDone", args.NotDone); err != nil {
		return w, err
	}
	for i, shot := range args.Shots {
		switch {
		case strings.TrimSpace(shot.After) == "":
			return w, fmt.Errorf("shots[%d]: after is required", i)
		case utf8.RuneCountInString(shot.Label) > shotLabelRunes:
			return w, fmt.Errorf("shots[%d]: label is longer than %d characters", i, shotLabelRunes)
		}
	}
	return w, nil
}

func shortItems(name string, items []string) ([]string, error) {
	if len(items) > resultItems {
		return nil, fmt.Errorf("%s takes at most %d items, not %d: keep what matters most", name, resultItems, len(items))
	}
	var out []string
	for i, item := range items {
		item = strings.TrimSpace(item)
		switch n := utf8.RuneCountInString(item); {
		case n == 0:
			return nil, fmt.Errorf("%s[%d] is empty", name, i)
		case n > itemRunes:
			return nil, fmt.Errorf("%s[%d] has %d characters, the limit is %d", name, i, n, itemRunes)
		}
		out = append(out, item)
	}
	return out, nil
}

func resultSession(cmd pluginsdk.CommandRun, session string) (string, error) {
	switch {
	case !cmd.Agent:
		return session, nil
	case cmd.Caller == "":
		return "", errResultAgent
	case session != "" && session != cmd.Caller:
		return "", errResultOwn
	}
	return cmd.Caller, nil
}

func resultRefused(rec record, board bool) error {
	switch {
	case rec.closed() && !board:
		return errClosed
	case rec.ParentSession != "" && !rec.isAside() && rec.Run == nil && rec.GateFor == nil:
		return errResultChild
	case !mayHaveResult(rec):
		return errResultNone
	case rec.Card != nil && !board:
		return errResultCard
	}
	return nil
}

func shotsPath(stateDir, session string) string {
	return filepath.Join(stateDir, uploadsDir, session, shotsDir)
}

func ownsShot(dir, path string) bool {
	base, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	resolved, err := filepath.EvalSymlinks(path)
	return err == nil && filepath.Dir(resolved) == base
}

func readShots(root, dir string, shots []shotInput) ([]shotFile, error) {
	out := make([]shotFile, 2*len(shots))
	for i, shot := range shots {
		for j, source := range []string{shot.Before, shot.After} {
			if source == "" {
				continue
			}
			if !filepath.IsAbs(source) {
				source = filepath.Join(root, source)
			}
			data, mime, err := imaging.Bytes(source)
			if err == nil && shotExts[mime] == "" {
				err = imaging.ErrNotImage
			}
			if err != nil {
				return nil, fmt.Errorf("shots[%d]: %s: %w", i, source, err)
			}
			sum := sha256.Sum256(data)
			name := hex.EncodeToString(sum[:]) + shotExts[mime]
			out[2*i+j] = shotFile{name: name, path: filepath.Join(dir, name), data: data}
		}
	}
	return out, nil
}

func copyShots(shots []shotFile) ([]string, error) {
	var made []string
	for _, f := range shots {
		if f.path == "" || files.IsFile(f.path) {
			continue
		}
		if err := files.Save(f.path, f.data); err != nil {
			return made, fmt.Errorf("copy a screenshot: %w", err)
		}
		made = append(made, f.path)
	}
	return made, nil
}

func removeAll(paths []string) error {
	var errs []error
	for _, p := range paths {
		errs = append(errs, os.Remove(p))
	}
	return errors.Join(errs...)
}

func storedShot(f shotFile, source string) sdui.ImageRef {
	ref := imaging.Ref(f.path, "")
	ref.Rel = filepath.Base(source)
	return ref
}

func (s *session) recordResult(words transcript.Words) (turn int, shots []string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	switch {
	case s.deleted:
		return 0, nil, errClosed
	case s.turn == 0:
		return 0, nil, errResultNoTurn
	}
	s.recordTurnLocked(s.turn, actorClubmate, kindResult, words)
	return s.turn, s.work.ShotFiles(), nil
}

func dropOldShots(dir string, keep []string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	kept := map[string]bool{}
	for _, path := range keep {
		kept[filepath.Base(path)] = true
	}
	for _, e := range entries {
		if !kept[e.Name()] {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

func factsOf(r transcript.Result) *resultFacts {
	f := &resultFacts{Turn: r.Turn, Files: len(r.Files), Tests: r.Tests.State}
	if w := r.Words; w != nil {
		f.Changed, f.Check, f.NotDone, f.Shots = w.Changed, w.Check, w.NotDone, w.Shots
	}
	if r.Branch != nil {
		f.Branch = r.Branch.Name
	}
	for _, l := range r.Landings {
		f.Landings = append(f.Landings, landingSummary{Commit: l.Commit, Into: l.Into, Subject: landedSubject(l)})
	}
	return f
}
