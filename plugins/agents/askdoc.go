package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/agents/internal/askdoc"
	"clubmate/plugins/agents/internal/provenance"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
	"clubmate/plugins/internal/gitrepo"
)

const (
	actAsk    = "ask"
	askPrefix = "ask:"

	askStatusPending   = "pending"
	askStatusDeclined  = "declined"
	askStatusWithdrawn = "withdrawn"

	askNextText     = "End your turn; Clubmate prompts you with the answers."
	askWithdrawText = "The doc is closed; no answers come. Go on without them."
	askDeclineAway  = "The user is away: put your picks in your reply and go on."
	askDeclineNight = "No one answers at night: put your picks in your reply and go on."
	askDeclineChild = "Ask your parent in your final message."
	askChainWarning = "Several question cards in a row: put all your questions in one ask doc (agents_ask_doc) instead of another card."
	askSummaryLead  = "Asks:"
	askRefTTL       = 5 * time.Second
	askHeadRef      = "HEAD"
	askGitNotFound  = 128

	boardRenderMethod = "board.render"
)

var (
	errAskNotHTML    = errors.New("an ask doc is an .html file")
	errAskBoardScope = errors.New("the board is not in this workspace (a link that points out of it does not count)")
	errAskNoNext     = errors.New("no other session waits for you")
	errAskOpen       = errors.New("questions are still open")
	errAskPath       = errors.New("an excerpt's file is relative to the worktree and stays inside it")
	errAskNoFile     = errors.New("the file is not in this commit")
	errAskNoCommit   = errors.New("the ref is not a commit")
)

type askDocArgs struct {
	Path     string `json:"path"`
	Title    string `json:"title"`
	Session  string `json:"session"`
	Request  string `json:"request"`
	Withdraw string `json:"withdraw"`
}

type askDocResult struct {
	Request  string   `json:"request,omitempty"`
	Status   string   `json:"status"`
	Next     string   `json:"next"`
	Warnings []string `json:"warnings,omitempty"`
	Replaced []string `json:"replaced,omitempty"`
}

type askDocRead struct {
	Title string   `json:"title"`
	Path  string   `json:"path"`
	HTML  string   `json:"html"`
	Rev   int      `json:"rev"`
	State askState `json:"state"`
}

type askEventArgs struct {
	Session   string       `json:"session"`
	Request   string       `json:"request"`
	Event     askEventText `json:"event"`
	RequestID string       `json:"requestId"`
	From      string       `json:"from"`
}

type askEventResult struct {
	State   askState `json:"state"`
	Request string   `json:"request,omitempty"`
	Opened  any      `json:"opened,omitempty"`
}

type askEventText askdoc.Event

func (e *askEventText) UnmarshalJSON(raw []byte) error {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		raw = []byte(text)
	}
	return json.Unmarshal(raw, (*askdoc.Event)(e))
}

type docReadResult struct {
	Path string `json:"path"`
	HTML string `json:"html"`
	Kind string `json:"kind"`
}

type askRefCache struct {
	mu sync.Mutex
	at map[string]time.Time
	by map[string]string
}

func (c *askRefCache) resolve(ctx context.Context, worktree, ref string) string {
	k := worktree + "\x00" + ref
	c.mu.Lock()
	if at, ok := c.at[k]; ok && time.Since(at) < askRefTTL {
		sha := c.by[k]
		c.mu.Unlock()
		return sha
	}
	c.mu.Unlock()
	sha, err := provenance.GitOutput(ctx, repoTop(worktree), nil, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		sha = ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.at == nil {
		c.at, c.by = map[string]time.Time{}, map[string]string{}
	}
	now := time.Now()
	for old, at := range c.at {
		if now.Sub(at) >= askRefTTL {
			delete(c.at, old)
			delete(c.by, old)
		}
	}
	c.at[k], c.by[k] = now, sha
	return sha
}

func askNodeID(session, request string) string {
	return askPrefix + session + "/" + request
}

func parseAskNode(node string) (session, request string, ok bool) {
	rest, ok := strings.CutPrefix(node, askPrefix)
	if !ok {
		return "", "", false
	}
	session, request, ok = strings.Cut(rest, "/")
	return session, request, ok && session != "" && request != ""
}

func (a *app) askDocCommand(ctx context.Context, cmd pluginsdk.CommandRun, args askDocArgs) (any, error) {
	if args.Session != "" {
		return a.askReadCommand(ctx, cmd, args)
	}
	if cmd.Caller == "" {
		return nil, errNeedsSession
	}
	s, err := a.lookup(cmd.WorkspaceID, cmd.Caller)
	if err != nil {
		return nil, err
	}
	if args.Withdraw != "" {
		if err := s.askWithdraw(args.Withdraw); err != nil {
			return nil, err
		}
		return askDocResult{Request: args.Withdraw, Status: askStatusWithdrawn, Next: askWithdrawText}, nil
	}
	rec := s.snapshot()
	if next := a.askDeclined(rec); next != "" {
		return askDocResult{Status: askStatusDeclined, Next: next}, nil
	}
	w, err := a.host.GetWorkspace(ctx, cmd.WorkspaceID)
	if err != nil {
		return nil, err
	}
	file := args.Path
	if !filepath.IsAbs(file) {
		file = filepath.Join(rec.Worktree, file)
	}
	var read docReadResult
	if err := a.host.RunCommand(ctx, cmdid.DocsRead, cmd.WorkspaceID, map[string]string{"path": file}, &read); err != nil {
		return nil, err
	}
	if read.Kind != "artifact" {
		return nil, errAskNotHTML
	}
	roots := askRealRoots(w.Paths(), rec.Worktree)
	doc, err := docrender.ParseAsk([]byte(read.HTML), docrender.AskOptions{Path: read.Path, Allowed: askAllowed(roots), Excerpt: askExcerptReader(ctx, rec.Worktree), Board: a.askBoardReader(ctx, cmd.WorkspaceID, roots)})
	if err != nil {
		return nil, err
	}
	request, replaced := a.askNew(s, askdoc.Payload{Title: cmp.Or(strings.TrimSpace(args.Title), doc.Title, filepath.Base(read.Path)), Path: read.Path, Source: read.HTML, Doc: doc})
	return askDocResult{Request: request, Status: askStatusPending, Next: askNextText, Warnings: doc.Warnings, Replaced: replaced}, nil
}

func (a *app) askDeclined(rec record) string {
	switch {
	case rec.Night != "":
		return askDeclineNight
	case rec.ParentSession != "":
		return askDeclineChild
	case a.effectiveAFK(rec):
		return askDeclineAway
	}
	return ""
}

func (a *app) askNew(s *session, p askdoc.Payload) (string, []string) {
	s.mu.Lock()
	s.loadLocked()
	p.Request = s.askDocs.NextRequest()
	pressed := s.pendingPressLocked()
	olds := s.askDocs.Waiting()
	if same := s.askDocs.WaitingAt(p.Path); len(same) > 0 {
		p.Carry = askdoc.CarryOf(same, p.Doc)
	}
	s.recordLocked(s.actor(), kindAskDoc, p)
	var replaced []string
	for _, d := range olds {
		s.recordLocked(s.actor(), kindAskClosed, askdoc.Closed{Request: d.Request, State: askdoc.Cancelled, By: p.Request, Other: d.Path != p.Path})
		replaced = append(replaced, d.Request)
	}
	if pressed != nil {
		s.prefillAskDocLocked(p.Request, pressed.Picks)
	}
	s.mu.Unlock()
	s.changed(changeStatus, true)
	return p.Request, replaced
}

func askRealRoots(folders []string, worktree string) []string {
	var roots []string
	for _, r := range append(slices.Clone(folders), worktree) {
		if real, err := filepath.EvalSymlinks(r); err == nil {
			roots = append(roots, real)
		}
	}
	return roots
}

func askRealIn(abs string, roots []string) (string, string, bool) {
	real, ok := askRealPath(filepath.Clean(abs))
	if !ok {
		return "", "", false
	}
	root := askBoardRoot(real, roots)
	return real, root, root != ""
}

func askRealPath(p string) (string, bool) {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real, true
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", false
	}
	if _, err := os.Lstat(p); err == nil {
		return "", false
	}
	dir := filepath.Dir(p)
	if dir == p {
		return "", false
	}
	real, ok := askRealPath(dir)
	return filepath.Join(real, filepath.Base(p)), ok
}

func askAllowed(roots []string) func(string) bool {
	return func(abs string) bool {
		_, _, ok := askRealIn(abs, roots)
		return ok
	}
}

type boardRenderResult struct {
	PNG    []byte `json:"png"`
	Broken int    `json:"broken"`
}

func (a *app) askBoardReader(ctx context.Context, workspaceID string, roots []string) func(abs string, width, height, maxBytes int) (docrender.Board, error) {
	return func(abs string, width, height, maxBytes int) (docrender.Board, error) {
		real, root, ok := askRealIn(abs, roots)
		if !ok {
			return docrender.Board{}, errAskBoardScope
		}
		var out boardRenderResult
		args := contract.RenderBoardParams{WorkspaceID: workspaceID, Path: real, Root: root, Width: width, Height: height, MaxBytes: maxBytes}
		if err := a.host.Call(ctx, boardRenderMethod, args, &out); err != nil {
			return docrender.Board{}, err
		}
		return docrender.Board{PNG: out.PNG, Broken: out.Broken}, nil
	}
}

func askBoardRoot(abs string, roots []string) string {
	best := ""
	for _, r := range roots {
		if rel, err := filepath.Rel(r, abs); err == nil && filepath.IsLocal(rel) && len(r) > len(best) {
			best = r
		}
	}
	return best
}

func askGitMissing(err, missing error) error {
	if ee, ok := errors.AsType[*exec.ExitError](err); ok && ee.ExitCode() == askGitNotFound {
		return missing
	}
	return err
}

func askExcerptReader(ctx context.Context, worktree string) func(src, ref string, from, to int) (docrender.Excerpt, error) {
	type resolved struct {
		sha string
		err error
	}
	commits := map[string]resolved{}
	return func(src, ref string, from, to int) (docrender.Excerpt, error) {
		if !filepath.IsLocal(src) {
			return docrender.Excerpt{}, fmt.Errorf("%w: %s", errAskPath, src)
		}
		ctx, cancel := context.WithTimeout(ctx, callTimeout)
		defer cancel()
		top := repoTop(worktree)
		prefix, err := filepath.Rel(top, worktree)
		if err != nil {
			return docrender.Excerpt{}, err
		}
		ref = cmp.Or(ref, askHeadRef)
		c, ok := commits[ref]
		if !ok {
			c.sha, c.err = provenance.GitOutput(ctx, top, nil, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
			c.err = askGitMissing(c.err, errAskNoCommit)
			if c.err == nil || errors.Is(c.err, errAskNoCommit) {
				commits[ref] = c
			}
		}
		if c.err != nil {
			return docrender.Excerpt{}, c.err
		}
		sha := c.sha
		out, err := gitrepo.RunEnv(ctx, top, nil, "show", sha+":"+path.Join(filepath.ToSlash(prefix), filepath.ToSlash(src)))
		if err != nil {
			return docrender.Excerpt{}, askGitMissing(err, errAskNoFile)
		}
		lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
		if from < 1 || to < from || to > len(lines) {
			return docrender.Excerpt{}, fmt.Errorf("the file has %d lines at this commit", len(lines))
		}
		for i := range lines {
			lines[i] = strings.TrimRight(lines[i], "\r")
		}
		return docrender.Excerpt{Path: filepath.ToSlash(src), Abs: filepath.Join(worktree, src), Commit: sha, From: from, Lines: lines[from-1 : to]}, nil
	}
}

func (a *app) askReadCommand(ctx context.Context, cmd pluginsdk.CommandRun, args askDocArgs) (any, error) {
	s, err := a.askedByUser(cmd, args.Session)
	if err != nil {
		return nil, err
	}
	d, err := s.askSnapshot(args.Request)
	if err != nil {
		return nil, err
	}
	st := a.askStateOf(ctx, s, d, nil)
	if cmd.Via == factoryPlugin {
		ui := s.askUIView()
		st.Toast, _ = ui.notice(args.Request)
		st.Bar = true
	}
	return askDocRead{Title: d.Title, Path: d.Path, HTML: d.Doc.Body, Rev: st.Rev, State: st}, nil
}

func (a *app) askEventCommand(ctx context.Context, cmd pluginsdk.CommandRun, args askEventArgs) (any, error) {
	s, err := a.askedByUser(cmd, args.Session)
	if err != nil {
		return nil, err
	}
	var opened any
	if args.Event.Op == askdoc.OpOpenFile {
		d, err := s.askSnapshot(args.Request)
		if err != nil {
			return nil, err
		}
		file, err := excerptFile(d, args.Event.X)
		if err != nil {
			return nil, err
		}
		file.Focus = true
		if opened, err = editorcall.Open(ctx, a.host, pressOf(cmd, args.From), file); err != nil {
			return nil, err
		}
	}
	args.Event.Key, args.Event.Device = cmd.RequestID, cmd.By.Device
	if cmd.Via == factoryPlugin && args.RequestID != "" {
		args.Event.Key = "factory/" + args.RequestID
	}
	res, err := a.askHandle(ctx, cmd.WorkspaceID, args.Session, args.Request, askdoc.Event(args.Event))
	res.Opened = opened
	if err == nil && cmd.Via == factoryPlugin && (args.Event.Op == askdoc.OpAside || args.Event.Op == askdoc.OpAsideOpen) {
		logError("show the side question of a card's doc", a.focusCardAside(ctx, cmd.WorkspaceID, args.Session))
	}
	return res, err
}

func (a *app) askedByUser(cmd pluginsdk.CommandRun, session string) (*session, error) {
	s, err := a.lookup(cmd.WorkspaceID, session)
	switch {
	case a.userWord(cmd):
		return s, err
	case err != nil || !a.factoryUser(cmd, s):
		return nil, errAskUser
	}
	return s, nil
}

func (a *app) askAct(ctx context.Context, ev pluginsdk.UIEvent) error {
	session, request, ok := parseAskNode(ev.NodeID)
	if !ok {
		return errAskNoDoc
	}
	var ae askEventText
	if err := json.Unmarshal(ev.Value, &ae); err != nil {
		return err
	}
	ae.Key, ae.Device = ev.RequestID, ev.By.Device
	if _, err := a.askHandle(ctx, ev.WorkspaceID, session, request, askdoc.Event(ae)); err != nil {
		return err
	}
	switch ae.Op {
	case askdoc.OpAside, askdoc.OpAsideOpen:
		aside := a.besideOf(ev.WorkspaceID, session)
		if _, _, view := parseViewSlot(ev.Slot); !view || aside == "" {
			return nil
		}
		if err := a.render(ctx, ev.WorkspaceID); err != nil {
			return err
		}
		return a.host.FocusNode(ctx, ev.WorkspaceID, sectionID, asideSlot, aside+"/composer")
	case askdoc.OpSend, askdoc.OpReject, askdoc.OpCancelChange:
		return a.reveal(ctx, ev.WorkspaceID, session, a.selectSession)
	case askdoc.OpBack, askdoc.OpNext:
		if _, _, view := parseViewSlot(ev.Slot); !view {
			return nil
		}
		p := a.workspaceState(ev.WorkspaceID)
		a.uiMu.Lock()
		selected := p.selected
		a.uiMu.Unlock()
		if err := a.render(ctx, ev.WorkspaceID); err != nil {
			return err
		}
		return a.focusChat(ctx, ev.WorkspaceID, selected, composerNode)
	}
	return nil
}

func (a *app) askHandle(ctx context.Context, workspaceID, session, request string, ev askdoc.Event) (askEventResult, error) {
	s, err := a.lookup(workspaceID, session)
	if err != nil {
		return askEventResult{}, err
	}
	moved := ""
	if ev.Op == askdoc.OpChange {
		moved, err = a.askChange(ctx, s, request)
	} else {
		err = a.askDispatch(ctx, s, request, ev)
	}
	if err != nil {
		return askEventResult{}, err
	}
	d, err := s.askSnapshot(request)
	if err != nil {
		return askEventResult{}, err
	}
	return askEventResult{State: a.askStateOf(ctx, s, d, nil), Request: moved}, nil
}

func (a *app) askDispatch(ctx context.Context, s *session, request string, ev askdoc.Event) error {
	switch ev.Op {
	case askdoc.OpSend:
		return a.holdAnswers(ctx, s, request, ev.Key)
	case askdoc.OpSendNow:
		return a.askRelease(s, request, ev.Key, nil)
	case askdoc.OpUndo:
		return a.askUndo(ctx, s, request, ev.Device, ev.Key)
	case askdoc.OpReject:
		return a.askReject(s, request)
	case askdoc.OpReopen:
		return a.askReopen(s, request)
	case askdoc.OpChange:
		_, err := a.askChange(ctx, s, request)
		return err
	case askdoc.OpCancelChange:
		return a.askCancelChange(s, request)
	case askdoc.OpSentSeen:
		s.askSentSeen(request)
		return nil
	case askdoc.OpDismiss:
		return a.askDismiss(ctx, s, request, ev.Reason)
	case askdoc.OpAside:
		return a.askStartAside(ctx, s, request, ev)
	case askdoc.OpAsideOpen:
		return a.askShowAside(ctx, s, request, ev.Session)
	case askdoc.OpNext:
		return a.askNext(ctx, s, request)
	case askdoc.OpBack:
		return a.selectSession(ctx, s.snapshot().Workspace, s.snapshot().ID)
	case askdoc.OpCopy, askdoc.OpOpenFile:
		return nil
	}
	return s.askLog(request, ev)
}

func (s *session) askLog(request string, ev askdoc.Event) error {
	s.mu.Lock()
	s.loadLocked()
	_, d := s.askDocs.Find(request)
	if d == nil {
		s.mu.Unlock()
		return errAskNoDoc
	}
	if d.Applied[ev.Key] {
		s.mu.Unlock()
		return nil
	}
	if ev.Key != "" || ev.Previous != "" {
		if err := d.PrepareEdit(&ev); err != nil {
			s.mu.Unlock()
			return err
		}
	}
	if err := d.Check(ev); err != nil {
		s.mu.Unlock()
		return err
	}
	kind, before := changeUpdate, askDocCount(d)
	s.recordLocked(actorUser, kindAskPicked, askdoc.Picked{ID: ev.Key, Request: request, Event: ev})
	if s.rec.Card != nil && askDocCount(d) != before {
		kind = changeStatus
	}
	s.mu.Unlock()
	s.changed(kind, false)
	return nil
}

func (s *session) askSnapshot(request string) (*askDocState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	_, d := s.askDocs.Find(request)
	if d == nil {
		return nil, errAskNoDoc
	}
	return d.Clone(), nil
}

func (s *session) askRejected() *askDocState {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	for _, d := range s.askDocs {
		if d.State == askdoc.Rejected {
			return d.Clone()
		}
	}
	return nil
}

func (s *session) askWaiting() []*askDocState {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	var out []*askDocState
	for _, d := range s.askDocs {
		if d.Waits() {
			out = append(out, d.Clone())
		}
	}
	return out
}

func (a *app) askDismiss(ctx context.Context, s *session, request, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return errAskReason
	}
	s.mu.Lock()
	s.loadLocked()
	_, d := s.askDocs.Find(request)
	switch {
	case d == nil:
		s.mu.Unlock()
		return errAskNoDoc
	case !d.Waits():
		s.mu.Unlock()
		return askdoc.ErrClosed
	}
	if s.rec.closed() {
		s.mu.Unlock()
		return errClosed
	}
	if d.ChangeOf != "" {
		if err := pluginsdk.NeedsKey(pluginsdk.AskedBy(ctx), doingChange); err != nil {
			s.mu.Unlock()
			return err
		}
	}
	prompt := askDismissPrompt(d, reason)
	s.recordLocked(actorUser, kindAskClosed, askdoc.Closed{Request: request, State: askdoc.Dismissed, Prompt: prompt, Reason: reason})
	s.mu.Unlock()
	s.changed(changeStatus, true)
	return a.askDeliver(ctx, s, request, prompt)
}

func (s *session) askWithdraw(request string) error {
	s.mu.Lock()
	s.loadLocked()
	switch _, d := s.askDocs.Find(request); {
	case d == nil:
		s.mu.Unlock()
		return errAskNoDoc
	case !d.Waits():
		s.mu.Unlock()
		return askdoc.ErrClosed
	}
	s.recordLocked(s.actor(), kindAskClosed, askdoc.Closed{Request: request, State: askdoc.Cancelled, Withdrawn: true})
	s.mu.Unlock()
	s.changed(changeStatus, true)
	return nil
}

func (a *app) askDeliver(ctx context.Context, s *session, request, prompt string) error {
	answer := promptArgs{Text: prompt, Queued: true, User: true, Keyless: true}
	if err := answer.sign(ctx); err != nil {
		return err
	}
	err := a.submit(s, &answer)
	if err == nil {
		return nil
	}
	closed := askdoc.Closed{Request: request, State: askdoc.Waiting}
	s.mu.Lock()
	switch _, d := s.askDocs.Find(request); {
	case errors.Is(err, errClosed):
		closed.State = askdoc.Cancelled
	case d != nil:
		if by := s.handOverLocked(d); by != "" {
			closed.State, closed.By = askdoc.Cancelled, by
		}
	}
	s.recordLocked(actorUser, kindAskClosed, closed)
	s.mu.Unlock()
	s.changed(changeStatus, true)
	return err
}

func (a *app) askNext(ctx context.Context, s *session, request string) error {
	d, err := s.askSnapshot(request)
	if err != nil {
		return err
	}
	rec := s.snapshot()
	next := askNextOf(rec, a.infos(rec.Workspace, false))
	if next == nil || d.State != askdoc.Answered {
		return errAskNoNext
	}
	return a.selectSession(ctx, rec.Workspace, next.Session)
}

func askNextOf(rec record, infos []sessionInfo) *askNextDoc {
	for _, i := range needsOrder(infos) {
		info := infos[i]
		// Everyone with the session reads this, so it names no card and no run that waits for the owner.
		if info.ID == rec.ID || info.Kind != "" {
			continue
		}
		line := info.AskDocLine
		if line == "" && info.PendingSummary != nil {
			line = clipRunes(cardWords(info.PendingSummary.Text), askQuoteRunes)
		}
		title := cmp.Or(texts.FirstLine(info.Title), "New session")
		label := "→ " + title
		if line != "" {
			label += " · " + line
		}
		return &askNextDoc{Label: label, Session: info.ID, Title: title}
	}
	return nil
}

func pressOf(cmd pluginsdk.CommandRun, from string) pluginsdk.UIEvent {
	ev := pluginsdk.UIEvent{WorkspaceID: cmd.WorkspaceID, Caller: cmd.Caller, Via: cmd.Via, By: cmd.By, Through: cmd.Through}
	switch {
	case cmd.Via != factoryPlugin:
	case from == editorapi.FromMac:
		ev.Via, ev.Through = "", ""
	case from == editorapi.FromPhone:
		ev.Via, ev.Through = pluginsdk.ViaRemote, pluginsdk.ViaRemote
	}
	return ev
}

func excerptFile(d *askDocState, x string) (editorapi.OpenArgs, error) {
	i := slices.IndexFunc(d.Doc.Excerpts, func(e docrender.AskExcerpt) bool { return e.ID == x })
	if i < 0 || d.Doc.Excerpts[i].Missing != "" {
		return editorapi.OpenArgs{}, fmt.Errorf("%w: %s", errAskExcerpt, x)
	}
	e := d.Doc.Excerpts[i]
	return editorapi.OpenArgs{Path: e.Abs, Line: e.From}, nil
}

func (a *app) askStateOf(ctx context.Context, s *session, d *askDocState, infos []sessionInfo) askState {
	rec := s.snapshot()
	c := askViewCtx{Asides: a.askAsides(rec.ID, d.Request), MidTurn: turnActive(rec), Editors: a.editors.State()}
	if d.Base != "" && d.Waits() {
		c.Base, _ = s.askSnapshot(d.Base)
	}
	if d.Waits() {
		c.Stale = map[string]string{}
		for _, x := range d.Doc.Excerpts {
			if x.Commit != "" {
				c.Stale[x.ID] = a.askRefs.resolve(ctx, rec.Worktree, cmp.Or(x.Ref, askHeadRef))
			}
		}
	}
	if d.State == askdoc.Answered {
		if infos == nil {
			infos = a.infos(rec.Workspace, false)
		}
		c.Next = askNextOf(rec, infos)
	}
	return askStateOf(d, c)
}

func (a *app) askAsides(session, request string) []askAside {
	var out []askAside
	for _, c := range a.asides(session) {
		rec := c.snapshot()
		if rec.isAside() && !rec.closed() && rec.Aside.Anchor.AskDoc == request {
			out = append(out, askAside{ID: rec.ID, State: asideState(rec), Anchor: rec.Aside.Anchor})
		}
	}
	return out
}

func askDocSummary(rejected *askDocState, waiting []*askDocState) *pendingSummary {
	if rejected != nil {
		return &pendingSummary{Kind: pendingAskDoc, Text: askWriteWhy, Lead: askWhyLead, Subject: askWriteWhy, At: rejected.ClosedAt, OnMac: true}
	}
	waiting = slices.DeleteFunc(waiting, func(d *askDocState) bool { return d.ChangeOf != "" })
	if len(waiting) == 0 {
		return nil
	}
	questions := 0
	at := waiting[0].At
	for _, d := range waiting {
		questions += len(d.Doc.Questions)
		if d.At.Before(at) {
			at = d.At
		}
	}
	text := counted(questions, "question")
	if len(waiting) == 1 {
		text += " · " + waiting[0].Title
	}
	return &pendingSummary{Kind: pendingAskDoc, Text: text, Lead: askSummaryLead, Subject: counted(questions, "question"), At: at, OnMac: true}
}

func (s *session) cardChain() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	var now, before int
	for _, en := range s.entries {
		if en.Kind != entryElicitation || en.Elicitation == nil {
			continue
		}
		switch en.Turn {
		case s.turn:
			now++
		case s.turn - 1:
			before++
		}
	}
	if now == 0 || now < 2 && before == 0 || s.chainTurn == s.turn {
		return false
	}
	s.chainTurn = s.turn
	return true
}

func (s *session) cancelAskDocsLocked() {
	for _, d := range slices.Clone(s.askDocs) {
		if d.Waits() {
			s.recordLocked(actorUser, kindAskClosed, askdoc.Closed{Request: d.Request, State: askdoc.Cancelled})
		}
	}
}

func (a *app) askShowAside(ctx context.Context, s *session, request, aside string) error {
	rec := s.snapshot()
	i := slices.IndexFunc(a.askAsides(rec.ID, request), func(x askAside) bool { return x.ID == aside })
	if i < 0 {
		return errAskAnchor
	}
	if goesTo(ctx, routeAside, sdui.Params{paramSession: rec.ID, "aside": aside}) {
		return nil
	}
	a.setBeside(rec.Workspace, rec.ID, aside)
	return nil
}
