package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io/fs"
	"maps"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/docext"
	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/imaging"
	"clubmate/plugins/internal/docsapi"
	"clubmate/plugins/internal/gitrepo"
)

type docsArgs struct {
	Session string `json:"session"`
}

type docRef struct {
	Path    string    `json:"path"`
	Session string    `json:"session"`
	At      time.Time `json:"at"`
}

type docsResult struct {
	Docs []docRef `json:"docs"`
}

type docIndex struct {
	Log      int64        `json:"log"`
	Worktree string       `json:"worktree,omitempty"`
	Docs     []indexedDoc `json:"docs,omitempty"`
}

type indexedDoc struct {
	Path string    `json:"path"`
	At   time.Time `json:"at"`
}

func (a *app) docsCommand(_ context.Context, cmd pluginsdk.CommandRun, args docsArgs) (any, error) {
	var sessions []*session
	if args.Session != "" {
		s, err := a.lookup(cmd.WorkspaceID, args.Session)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, s)
	} else {
		for _, rec := range a.list(cmd.WorkspaceID) {
			if s := a.session(rec.ID); s != nil {
				sessions = append(sessions, s)
			}
		}
	}
	latest := map[string]docRef{}
	for _, s := range sessions {
		for _, d := range s.docs() {
			if cur, ok := latest[d.Path]; !ok || d.At.After(cur.At) {
				latest[d.Path] = d
			}
		}
	}
	docs := slices.SortedFunc(maps.Values(latest), func(x, y docRef) int {
		return cmp.Or(y.At.Compare(x.At), cmp.Compare(x.Path, y.Path))
	})
	return docsResult{Docs: append([]docRef{}, docs...)}, nil
}

func (s *session) docs() []docRef {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loaded {
		s.loadLocked()
		return s.docsLocked()
	}
	if s.rec.DocIndex.fresh(s.log.Size(), s.rec.Worktree) {
		return s.rec.DocIndex.refs(s.rec.ID)
	}
	var docs []docRef
	s.readColdLocked(func() { docs = s.docsLocked() })
	return docs
}

func (s *session) docsLocked() []docRef {
	var out []docRef
	for _, en := range s.entries {
		if en.Doc != "" {
			out = append(out, docRef{Path: en.Doc, Session: s.rec.ID, At: en.At})
		}
	}
	for _, sub := range s.subagents {
		for _, en := range sub.entries {
			if path := s.docOf(en.Tool); path != "" {
				out = append(out, docRef{Path: path, Session: s.rec.ID, At: en.At})
			}
		}
	}
	return out
}

func (s *session) indexDocsLocked() bool {
	latest := map[string]time.Time{}
	for _, d := range s.docsLocked() {
		if at, ok := latest[d.Path]; !ok || d.At.After(at) {
			latest[d.Path] = d.At
		}
	}
	idx := &docIndex{Log: s.log.Size(), Worktree: s.rec.Worktree}
	for _, path := range slices.Sorted(maps.Keys(latest)) {
		idx.Docs = append(idx.Docs, indexedDoc{Path: path, At: latest[path]})
	}
	if s.rec.DocIndex.equal(idx) {
		return false
	}
	s.rec.DocIndex = idx
	return true
}

func (x *docIndex) fresh(log int64, worktree string) bool {
	return x != nil && log >= 0 && x.Log == log && x.Worktree == worktree
}

func (x *docIndex) refs(session string) []docRef {
	out := make([]docRef, 0, len(x.Docs))
	for _, d := range x.Docs {
		out = append(out, docRef{Path: d.Path, Session: session, At: d.At})
	}
	return out
}

func (x *docIndex) equal(y *docIndex) bool {
	if x == nil || y == nil {
		return x == y
	}
	return x.Log == y.Log && x.Worktree == y.Worktree && slices.EqualFunc(x.Docs, y.Docs, func(a, b indexedDoc) bool {
		return a.Path == b.Path && a.At.Equal(b.At)
	})
}

const (
	maxDocCards     = 8
	maxQuestionDocs = 3
	maxDocStats     = 32
	docsOpenedTopic = "docs.opened"
	docsReadyTopic  = "docs.ready"
	maxDocMisses    = 5
	docRetryDelay   = 2 * time.Second
	laterDocSep     = "|"
)

type presentedDoc struct {
	Path  string    `json:"path"`
	Title string    `json:"title,omitempty"`
	At    time.Time `json:"-"`
}

func (a *app) docPresented(mode string, p docsapi.Presented) {
	if mode == docGateOpen {
		a.dropSeenDoc(p)
	}
	s := a.session(p.Session)
	if s == nil || p.Path == "" {
		return
	}
	s.mu.Lock()
	key := replayKey(mode, p.Path)
	replayed, ok := s.replayTurns[key]
	delete(s.replayTurns, key)
	shown := !s.deleted && s.rec.Workspace == p.Workspace
	if shown {
		s.loadLocked()
		turn := s.turn
		if ok {
			turn = min(replayed, turn)
		}
		s.recordTurnLocked(turn, actorClubmate, kindPresented, presentedDoc{Path: p.Path, Title: p.Title})
	}
	s.mu.Unlock()
	if shown {
		s.changed(changeUpdate, false)
	}
}

func (a *app) dropSeenDoc(p docsapi.Presented) {
	file := docFile(p.Path)
	seen := func(d gatedDoc) bool { return d.Workspace == p.Workspace && docFile(d.Path) == file }
	for _, s := range a.allSessions() {
		if s.dropKeptDocs(seen) {
			s.changed(changeUpdate, true)
		}
	}
}

var (
	errDocSeenUser = errors.New("only the user marks a doc as seen")
	errDocSeenArg  = errors.New("agents.doc-seen needs a session and a path")
)

type docSeenArgs struct {
	Session string `json:"session"`
	Path    string `json:"path"`
}

func (a *app) docSeenCommand(_ context.Context, cmd pluginsdk.CommandRun, args docSeenArgs) (any, error) {
	if !a.userWord(cmd) {
		return nil, errDocSeenUser
	}
	if args.Session == "" || args.Path == "" {
		return nil, errDocSeenArg
	}
	if _, err := a.lookup(cmd.WorkspaceID, args.Session); err != nil {
		return nil, err
	}
	a.dropSeenDoc(docsapi.Presented{Workspace: cmd.WorkspaceID, Path: args.Path})
	return nil, nil
}

func docGone(d gatedDoc) bool {
	file, _, _ := strings.Cut(d.Path, "#")
	_, err := os.Stat(file)
	return errors.Is(err, fs.ErrNotExist)
}

func (a *app) dropGoneKept(rec *record) {
	if len(rec.OpenOnSelect) == 0 || !slices.ContainsFunc(rec.OpenOnSelect, docGone) {
		return
	}
	rec.OpenOnSelect = slices.DeleteFunc(slices.Clone(rec.OpenOnSelect), docGone)
	if s := a.session(rec.ID); s != nil && s.droppingGone.CompareAndSwap(false, true) {
		go func() {
			defer s.droppingGone.Store(false)
			if s.dropKeptDocs(docGone) {
				s.changed(changeUpdate, true)
			}
		}()
	}
}

func (s *session) dropKeptDocs(seen func(gatedDoc) bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := slices.DeleteFunc(slices.Clone(s.rec.OpenOnSelect), seen)
	dropped := len(kept) < len(s.rec.OpenOnSelect)
	if dropped {
		s.rec.OpenOnSelect = kept
	}
	if l := s.rec.DocsLater; l != nil {
		rest := slices.DeleteFunc(slices.Clone(l.Docs), seen)
		if len(rest) < len(l.Docs) {
			dropped = true
			s.rec.DocsLater = nil
			if len(rest) > 0 {
				s.rec.DocsLater = &docsLater{Lead: l.Lead, Docs: rest}
			}
		}
	}
	return dropped
}

func (s *session) present(turn int, p presentedDoc) {
	p.Path = gitrepo.Canonical(p.Path)
	if s.presented == nil {
		s.presented = map[int][]presentedDoc{}
	}
	docs := s.presented[turn]
	if i := slices.IndexFunc(docs, func(d presentedDoc) bool { return d.Path == p.Path }); i >= 0 {
		docs[i].Title, docs[i].At = cmp.Or(p.Title, docs[i].Title), p.At
	} else {
		s.presented[turn] = append(docs, p)
	}
	if s.ended[turn] {
		s.linkDocs(turn)
	}
}

func (s *session) linkDocs(turn int) {
	type message struct {
		refs
		en *entry
	}
	var messages []message
	mentioned := map[string]bool{}
	for _, en := range s.entries {
		if en.Kind != entryAgent || en.Turn != turn {
			continue
		}
		s.findTasksLocked(en)
		r := docRefs(en.Text, s.rec.Worktree)
		for i, c := range r.cards {
			r.cards[i] = presentCard(c, s.presented[turn])
			mentioned[gitrepo.Canonical(c.Path)] = true
		}
		messages = append(messages, message{refs: r, en: en})
	}
	if len(messages) == 0 {
		return
	}
	root := s.rec.Worktree
	if root != "" {
		root = gitrepo.Canonical(root)
	}
	last := &messages[len(messages)-1]
	for _, p := range s.presented[turn] {
		if !mentioned[p.Path] {
			last.cards = append(last.cards, presentCard(docCard(p.Path, root), []presentedDoc{p}))
		}
	}
	for _, m := range messages {
		slices.SortStableFunc(m.cards, func(x, y sdui.DocCard) int {
			return cmp.Compare(boolInt(y.Presented), boolInt(x.Presented))
		})
		cards := m.cards[:min(len(m.cards), maxDocCards)]
		if len(cards) == 0 {
			cards = nil
		}
		if !maps.Equal(m.links, m.en.DocLinks) || !slices.Equal(cards, m.en.DocCards) || !slices.Equal(m.images, m.en.Images) || !maps.Equal(m.imageLinks, m.en.ImageLinks) || !maps.Equal(m.codeLinks, m.en.CodeLinks) {
			m.en.DocLinks, m.en.DocCards, m.en.Images, m.en.ImageLinks, m.en.CodeLinks = m.links, cards, m.images, m.imageLinks, m.codeLinks
			s.touch(m.en)
		}
	}
}

func (s *session) questionDocsLocked(turn int) []sdui.DocCard {
	root := s.rec.Worktree
	if root != "" {
		root = s.docStatLocked(root).canon
	}
	var cards []sdui.DocCard
	add := func(path, title string) {
		if len(cards) == maxQuestionDocs {
			return
		}
		d := s.docStatLocked(path)
		if slices.ContainsFunc(cards, func(c sdui.DocCard) bool { return c.Path == d.canon }) {
			return
		}
		file, _, _ := strings.Cut(d.canon, "#")
		if title == "" {
			title = s.docTitleLocked(path, d)
		}
		cards = append(cards, sdui.DocCard{Path: d.canon, Kind: docext.Kind(file), Title: title, Rel: relTo(root, file)})
	}
	for _, d := range s.rec.OpenOnSelect {
		if !docGone(d) {
			add(d.Path, d.Title)
		}
	}
	shown := s.presented[turn]
	for i := len(shown) - 1; i >= 0; i-- {
		add(shown[i].Path, shown[i].Title)
	}
	if l := s.rec.DocsLater; l != nil {
		for _, d := range l.Docs {
			add(d.Path, d.Title)
		}
	}
	return cards
}

type docStat struct {
	canon  string
	title  string
	titled bool
	info   os.FileInfo
}

func (s *session) docStatLocked(path string) docStat {
	file, _, _ := strings.Cut(path, "#")
	info, err := os.Stat(file)
	if d, ok := s.docStats[path]; ok && err == nil && os.SameFile(d.info, info) && d.info.ModTime().Equal(info.ModTime()) && d.info.Size() == info.Size() {
		return d
	}
	d := docStat{canon: gitrepo.Canonical(path)}
	if err != nil {
		delete(s.docStats, path)
		return d
	}
	d.info = info
	if s.docStats == nil || len(s.docStats) >= maxDocStats {
		s.docStats = map[string]docStat{}
	}
	s.docStats[path] = d
	return d
}

func (s *session) docTitleLocked(path string, d docStat) string {
	if d.titled {
		return d.title
	}
	file, _, _ := strings.Cut(d.canon, "#")
	d.title, d.titled = docext.Title(file), true
	if _, ok := s.docStats[path]; ok {
		s.docStats[path] = d
	}
	return d.title
}

func presentCard(c sdui.DocCard, presented []presentedDoc) sdui.DocCard {
	path := gitrepo.Canonical(c.Path)
	if i := slices.IndexFunc(presented, func(p presentedDoc) bool { return p.Path == path }); i >= 0 {
		c.Presented, c.Title = true, cmp.Or(presented[i].Title, c.Title)
	}
	return c
}

type refs struct {
	links      map[string]string
	cards      []sdui.DocCard
	images     []sdui.ImageRef
	imageLinks map[string]string
	codeLinks  map[string]codeLink
}

type codeLink struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Col  int    `json:"col,omitempty"`
}

var codeLine = regexp.MustCompile(`^(.+?)(?::(\d+)(?::(\d+))?(?:-\d+)?|#L(\d+)(?:-L\d+)?)$`)

func docRefs(markdown, root string) refs {
	src := []byte(markdown)
	links, imageLinks, codeLinks := map[string]string{}, map[string]string{}, map[string]codeLink{}
	var cards []sdui.DocCard
	var images []sdui.ImageRef
	addCode := func(target string) {
		if c, ok := resolveCode(target, root); ok {
			codeLinks[target] = c
		}
	}
	add := func(target string) {
		if path, ok := resolveImage(target, root); ok {
			named := slices.ContainsFunc(images, func(r sdui.ImageRef) bool { return r.Path == path })
			if !named && len(images) < imaging.Max {
				images, named = append(images, imaging.Ref(path, relTo(root, path))), true
			}
			if named {
				imageLinks[target] = path
			}
			return
		}
		path, ok := resolveDoc(target, root)
		if !ok {
			addCode(target)
			return
		}
		links[target] = path
		file, _, _ := strings.Cut(path, "#")
		if !slices.ContainsFunc(cards, func(c sdui.DocCard) bool { return c.Path == file }) {
			cards = append(cards, docCard(file, root))
		}
	}
	_ = ast.Walk(goldmark.DefaultParser().Parse(text.NewReader(src)), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Link:
			dest := string(n.Destination)
			if u, err := url.Parse(dest); err == nil && u.Scheme == "" {
				add(dest)
			} else if !strings.Contains(dest, "://") {
				addCode(dest)
			}
		case *ast.CodeSpan:
			var code bytes.Buffer
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				switch c := c.(type) {
				case *ast.Text:
					code.Write(c.Value(src))
				case *ast.String:
					code.Write(c.Value)
				}
			}
			if !bytes.ContainsAny(code.Bytes(), " \t\n") {
				add(code.String())
			}
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	r := refs{cards: cards, images: images}
	if len(links) > 0 {
		r.links = links
	}
	if len(imageLinks) > 0 {
		r.imageLinks = imageLinks
	}
	if len(codeLinks) > 0 {
		r.codeLinks = codeLinks
	}
	return r
}

func resolveCode(target, root string) (codeLink, bool) {
	m := codeLine.FindStringSubmatch(target)
	if m == nil {
		return codeLink{}, false
	}
	line, err := strconv.Atoi(m[2] + m[4])
	if err != nil || line < 1 || line > math.MaxInt32 {
		return codeLink{}, false
	}
	col, _ := strconv.Atoi(m[3])
	if col > math.MaxInt32 {
		return codeLink{}, false
	}
	path, anchor, ok := resolveTarget(m[1], root)
	if !ok || anchor != "" || imaging.Is(path) || !files.IsFile(path) {
		return codeLink{}, false
	}
	return codeLink{Path: path, Line: line, Col: col}, true
}

func docCard(path, root string) sdui.DocCard {
	return sdui.DocCard{Path: path, Kind: docext.Kind(path), Title: docext.Title(path), Rel: relTo(root, path)}
}

func relTo(root, path string) string {
	if root != "" {
		if r, err := filepath.Rel(root, path); err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			return r
		}
	}
	return path
}

func resolveDoc(target, root string) (string, bool) {
	path, anchor, ok := resolveTarget(target, root)
	if !ok || !docext.Is(path) && !docext.IsArtifact(path) || !files.IsFile(path) {
		return "", false
	}
	if anchor != "" {
		path += "#" + anchor
	}
	return path, true
}

func resolveTarget(target, root string) (string, string, bool) {
	path, anchor, _ := strings.Cut(target, "#")
	if unescaped, err := url.PathUnescape(path); err == nil {
		path = unescaped
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", "", false
		}
		path = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(path) {
		if root == "" {
			return "", "", false
		}
		path = filepath.Join(root, path)
	}
	return filepath.Clean(path), anchor, true
}

const (
	docsPlugin     = "docs"
	docGateOpen    = "open"
	docGatePresent = "present"
)

var docModes = map[string]string{docsOpenedTopic: docGateOpen, docsapi.TopicPresented: docGatePresent}

var (
	errDocsOnly   = errors.New("only the docs plugin calls this")
	errDocGateArg = errors.New("doc-gate needs a session, a path and mode open or present")
)

type gatedDoc struct {
	Workspace string    `json:"workspace"`
	For       string    `json:"for"`
	Path      string    `json:"path"`
	Mode      string    `json:"mode"`
	Title     string    `json:"title,omitempty"`
	Turn      int       `json:"turn,omitempty"`
	At        time.Time `json:"at,omitzero"`
	Missed    int       `json:"missed,omitempty"`
}

type docGateResult struct {
	Queued bool `json:"queued"`
	Unseen bool `json:"unseen,omitempty"`
}

func (a *app) docGateCommand(ctx context.Context, cmd pluginsdk.CommandRun, args docsapi.GateArgs) (any, error) {
	if cmd.Via != docsPlugin || cmd.Agent {
		return nil, errDocsOnly
	}
	if args.Session == "" || args.Path == "" || args.Mode != docGateOpen && args.Mode != docGatePresent {
		return nil, errDocGateArg
	}
	s := a.session(args.Session)
	if s == nil || s.snapshot().Workspace != cmd.WorkspaceID {
		return docGateResult{}, nil
	}
	doc := gatedDoc{Workspace: cmd.WorkspaceID, For: cmp.Or(args.For, args.Session), Path: args.Path, Mode: args.Mode, Title: args.Title}
	held, err := a.doneHolds(ctx, s)
	if err != nil {
		return nil, err
	}
	if held && s.queueDoc(doc, a.parentAnswers(s)) {
		return docGateResult{Queued: true}, nil
	}
	if args.Mode != docGateOpen {
		return docGateResult{}, nil
	}
	shown, err := a.docNow(ctx, cmd.WorkspaceID, args.Session)
	if err != nil || shown {
		return docGateResult{}, err
	}
	s.keepUnseen([]gatedDoc{doc})
	if shown, err := a.docNow(ctx, cmd.WorkspaceID, args.Session); err == nil && shown {
		a.openOnSelect(s)
	}
	return docGateResult{Queued: true, Unseen: true}, nil
}

func (a *app) docNow(ctx context.Context, workspaceID, sid string) (bool, error) {
	read := a.host.UIScreen
	if a.screenRead != nil {
		read = a.screenRead
	}
	screen, err := read(ctx, workspaceID)
	return err == nil && screen.KeysIn(sid) && !screen.Typing, err
}

func (a *app) doneHolds(ctx context.Context, s *session) (bool, error) {
	rec := a.afkRec(s.snapshot())
	if !turnRunning(rec) {
		return false, nil
	}
	gates, err := a.gates(ctx)
	if err != nil {
		return false, err
	}
	gates = doneGates(gates, rec)
	return turnGated(gates) && mayHoldDone(ctx, gates, rec), nil
}

func (s *session) keepUnseen(docs []gatedDoc) {
	if len(docs) == 0 {
		return
	}
	s.mu.Lock()
	s.loadLocked()
	for _, doc := range docs {
		if doc.At.IsZero() {
			doc.At = time.Now().UTC()
		}
		if doc.Turn == 0 && doc.For == s.rec.ID {
			doc.Turn = s.turn
		}
		doc.Missed = 0
		kept := slices.DeleteFunc(slices.Clone(s.rec.OpenOnSelect), func(d gatedDoc) bool { return d.For == doc.For && d.Path == doc.Path })
		s.rec.OpenOnSelect = append([]gatedDoc{doc}, kept...)
	}
	s.mu.Unlock()
	s.changed(changeUpdate, true)
}

func (a *app) openOnSelect(s *session) {
	s.mu.Lock()
	docs := s.rec.OpenOnSelect
	s.openAgain = s.openingDocs
	if len(docs) == 0 || s.openingDocs {
		s.mu.Unlock()
		return
	}
	s.openingDocs = true
	s.mu.Unlock()
	go func() {
		did := a.replayDocs(docs[:1])
		settled, missed := did.settled, did.missed
		s.mu.Lock()
		again := s.openAgain
		s.openingDocs, s.openAgain = false, false
		left := slices.DeleteFunc(slices.Clone(s.rec.OpenOnSelect), func(d gatedDoc) bool { return slices.Contains(settled, d) })
		for i, d := range left {
			if slices.Contains(missed, d) {
				left[i].Missed++
			}
		}
		rest := docs[1:]
		if (len(rest) > 0 || s.rec.DocsLater != nil) && slices.Contains(settled, docs[0]) {
			later := slices.DeleteFunc(slices.Clone(left), func(d gatedDoc) bool { return !slices.Contains(rest, d) })
			left = slices.DeleteFunc(left, func(d gatedDoc) bool { return slices.Contains(rest, d) })
			s.rec.DocsLater = s.rec.DocsLater.with(docs[0], later)
		}
		s.rec.OpenOnSelect = left
		s.mu.Unlock()
		if len(settled) > 0 || len(missed) > 0 {
			s.changed(changeUpdate, true)
		}
		if again {
			a.openOnSelect(s)
		}
	}()
}

type docsLater struct {
	Lead string     `json:"lead"`
	Docs []gatedDoc `json:"docs"`
}

func sameDoc(a, b gatedDoc) bool {
	return a.For == b.For && a.Path == b.Path
}

func (l *docsLater) with(lead gatedDoc, docs []gatedDoc) *docsLater {
	out := &docsLater{Lead: docName(lead)}
	if l != nil {
		out.Docs = slices.DeleteFunc(slices.Clone(l.Docs), func(d gatedDoc) bool {
			return sameDoc(d, lead) || slices.ContainsFunc(docs, func(n gatedDoc) bool { return sameDoc(d, n) })
		})
	}
	out.Docs = append(out.Docs, docs...)
	return out
}

var (
	errLaterDocDown    = errors.New("the docs plugin is not running; the doc stays in Materials")
	errLaterDocUnshown = errors.New("Clubmate is not open here, so the doc was not shown; it stays in Materials")
	errDocUnshown      = errors.New("no client showed the doc")
)

func laterDocValue(d gatedDoc) string {
	return d.For + laterDocSep + d.Path
}

func (a *app) openLaterDoc(s *session, value string) error {
	forID, path, _ := strings.Cut(value, laterDocSep)
	doc, found := laterDoc(keptDocs(s.snapshot()), forID, path)
	if !found {
		return nil
	}
	did := a.replayDocs([]gatedDoc{doc})
	settled, missed := did.settled, did.missed
	if len(settled) > 0 {
		s.dropKeptDocs(func(d gatedDoc) bool { return sameDoc(d, doc) })
	}
	if len(missed) > 0 {
		s.mu.Lock()
		s.rec.OpenOnSelect = missedAgain(s.rec.OpenOnSelect, doc)
		if l := s.rec.DocsLater; l != nil {
			s.rec.DocsLater = &docsLater{Lead: l.Lead, Docs: missedAgain(l.Docs, doc)}
		}
		s.mu.Unlock()
	}
	if len(settled) > 0 || len(missed) > 0 {
		s.changed(changeUpdate, true)
	}
	switch {
	case len(did.unshown) > 0:
		return errLaterDocUnshown
	case len(settled) == 0:
		return errLaterDocDown
	}
	return nil
}

func missedAgain(docs []gatedDoc, doc gatedDoc) []gatedDoc {
	out := slices.Clone(docs)
	for i, d := range out {
		if sameDoc(d, doc) {
			out[i].Missed++
		}
	}
	return out
}

func laterDoc(docs []gatedDoc, forID, path string) (gatedDoc, bool) {
	i := slices.IndexFunc(docs, func(d gatedDoc) bool { return d.For == forID && d.Path == path })
	if i < 0 {
		return gatedDoc{}, false
	}
	return docs[i], true
}

func (a *app) openAllOnSelect() {
	for _, s := range a.allSessions() {
		rec := s.snapshot()
		if len(rec.OpenOnSelect) == 0 {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
		shown, err := a.macOn(ctx, rec.Workspace, rec.ID)
		cancel()
		if err == nil && shown {
			a.openOnSelect(s)
		}
	}
}

func (a *app) dropUnseenOfClosed(s *session) {
	s.mu.Lock()
	dropped := s.rec.closed() && (len(s.rec.OpenOnSelect) > 0 || s.rec.DocsLater != nil)
	if dropped {
		s.rec.OpenOnSelect, s.rec.DocsLater = nil, nil
	}
	s.mu.Unlock()
	if dropped {
		go s.changed(changeUpdate, true)
	}
}

func (a *app) unseenOpens(s *session, docs []gatedDoc) (shown, unseen []gatedDoc) {
	rec := s.snapshot()
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	on, err := a.docNow(ctx, rec.Workspace, rec.ID)
	cancel()
	if err != nil || on {
		return docs, nil
	}
	for _, d := range docs {
		if d.Mode == docGateOpen {
			unseen = append(unseen, d)
		} else {
			shown = append(shown, d)
		}
	}
	return shown, unseen
}

func mayHoldDone(ctx context.Context, gates []gateConfig, rec record) bool {
	if rec.Worktree == "" {
		return false
	}
	f, err := gitrepo.OpenFolder(ctx, rec.Worktree)
	switch {
	case err == nil && len(f.Trees) > 0:
		return doneGated(gates, f.Trees[0].Real, rec)
	case err == nil || errors.Is(err, gitrepo.ErrNotRepo):
		return false
	}
	return doneHoldable(rec) && unreadGate(ctx, gates, rec, nil) != nil
}

func (s *session) queueDoc(doc gatedDoc, toParent bool) bool {
	s.mu.Lock()
	s.loadLocked()
	queued := turnRunning(s.rec) && !s.asksUserLocked(toParent)
	if queued {
		doc.At = time.Now().UTC()
		if doc.For == s.rec.ID {
			doc.Turn = s.turn
		}
		docs := slices.DeleteFunc(slices.Clone(s.rec.GatedDocs), func(d gatedDoc) bool { return d.For == doc.For && d.Path == doc.Path && d.Mode == doc.Mode })
		s.rec.GatedDocs = append(docs, doc)
	}
	s.mu.Unlock()
	if queued {
		s.changed(changeUpdate, true)
	}
	return queued
}

func (s *session) asksUserLocked(toParent bool) bool {
	if s.rec.Held != nil || toParent && s.parentCanAnswerLocked(false) {
		return false
	}
	for _, p := range s.perms {
		if p.elicit != nil {
			return true
		}
	}
	return false
}

func (a *app) parentAnswers(s *session) bool {
	rec := s.snapshot()
	if rec.ParentSession == "" || rec.isAside() {
		return false
	}
	parent := a.session(rec.ParentSession)
	return parent != nil && !parent.snapshot().closed()
}

func turnRunning(rec record) bool {
	return !rec.closed() && (rec.Status == statusRunning || rec.Status == statusWaiting)
}

func (a *app) settleGatedDocs(s *session) {
	a.dropUnseenOfClosed(s)
	toParent := a.parentAnswers(s)
	s.mu.Lock()
	docs, closed := s.rec.GatedDocs, s.rec.closed()
	s.replayAgain = s.replayingDocs
	if len(docs) == 0 || s.replayingDocs || !closed && !s.asksUserLocked(toParent) && (turnRunning(s.rec) || s.rec.LimitWait != nil) {
		s.mu.Unlock()
		return
	}
	if closed {
		s.rec.GatedDocs = nil
	}
	s.replayingDocs = !closed
	s.mu.Unlock()
	go func() {
		if closed {
			s.changed(changeUpdate, true)
			return
		}
		a.replayGated(s, docs)
	}()
}

func (a *app) replayGated(s *session, docs []gatedDoc) {
	docs, unseen := a.unseenOpens(s, docs)
	did := a.replayDocs(docs)
	unseen = append(unseen, did.unshown...)
	s.keepUnseen(unseen)
	settled, missed, timedOut := append(did.settled, unseen...), did.missed, did.timedOut
	s.mu.Lock()
	again := s.replayAgain
	s.replayingDocs, s.replayAgain = false, false
	left := slices.DeleteFunc(slices.Clone(s.rec.GatedDocs), func(d gatedDoc) bool { return slices.Contains(settled, d) })
	for i, d := range left {
		if slices.Contains(missed, d) {
			left[i].Missed++
		}
	}
	s.rec.GatedDocs = left
	s.mu.Unlock()
	if len(settled) > 0 || len(missed) > 0 {
		s.changed(changeUpdate, true)
	}
	if again {
		a.settleGatedDocs(s)
	}
	if len(timedOut) > 0 {
		delay := a.docRetry
		if delay <= 0 {
			delay = docRetryDelay
		}
		time.AfterFunc(delay, func() { a.retryMissedDocs(s, timedOut) })
	}
}

func (a *app) retryMissedDocs(s *session, docs []gatedDoc) {
	s.mu.Lock()
	if s.replayingDocs || s.rec.closed() {
		s.mu.Unlock()
		return
	}
	kept := slices.DeleteFunc(slices.Clone(s.rec.GatedDocs), func(d gatedDoc) bool {
		return !slices.ContainsFunc(docs, func(t gatedDoc) bool { return sameDoc(d, t) })
	})
	if len(kept) == 0 {
		s.mu.Unlock()
		return
	}
	s.replayingDocs, s.replayAgain = true, false
	s.mu.Unlock()
	a.replayGated(s, kept)
}

type replayedDocs struct {
	settled, missed, timedOut, unshown []gatedDoc
}

func (a *app) replayDocs(docs []gatedDoc) (did replayedDocs) {
	for _, d := range docs {
		args := map[string]any{"path": d.Path, "session": d.For, "gated": false}
		id := cmdid.DocsOpen
		if d.Mode == docGatePresent {
			id = cmdid.DocsPresent
			if d.Title != "" {
				args["title"] = d.Title
			}
		}
		s := a.session(d.For)
		s.expectReplay(d)
		ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
		err := a.runDocs(ctx, id, d.Workspace, args)
		cancel()
		if err != nil {
			s.dropReplay(d)
		}
		if errors.Is(err, errDocUnshown) {
			did.unshown = append(did.unshown, d)
			continue
		}
		if docsMissing(err) && d.Missed+1 < maxDocMisses {
			did.missed = append(did.missed, d)
			continue
		}
		if errors.Is(err, context.DeadlineExceeded) && d.Mode == docGateOpen && d.Missed+1 < maxDocMisses {
			did.missed = append(did.missed, d)
			did.timedOut = append(did.timedOut, d)
			continue
		}
		if pluginsdk.Down(err) && !docsMissing(err) {
			continue
		}
		logError("show a doc after its turn", err)
		did.settled = append(did.settled, d)
	}
	return did
}

func (a *app) runDocs(ctx context.Context, id, workspaceID string, args map[string]any) error {
	if a.docsRun != nil {
		return a.docsRun(ctx, id, workspaceID, args)
	}
	var shown docsapi.OpenReply
	if err := a.host.RunCommand(ctx, id, workspaceID, args, &shown); err != nil {
		return err
	}
	if shown.Delivered != nil && !*shown.Delivered {
		return errDocUnshown
	}
	return nil
}

func replayKey(mode, path string) string {
	return mode + "\x00" + docFile(path)
}

func docFile(path string) string {
	file, _, _ := strings.Cut(path, "#")
	return gitrepo.Canonical(file)
}

func (s *session) expectReplay(d gatedDoc) {
	if s == nil || d.Turn == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.replayTurns == nil {
		s.replayTurns = map[string]int{}
	}
	s.replayTurns[replayKey(d.Mode, d.Path)] = d.Turn
}

func (s *session) dropReplay(d gatedDoc) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.replayTurns, replayKey(d.Mode, d.Path))
}

func docsMissing(err error) bool {
	rpcErr, ok := errors.AsType[*jsonrpc2.Error](err)
	return ok && rpcErr.Code == contract.CodeNotFound && contract.ReasonIn(rpcErr.Data) == ""
}

func (a *app) settleAllGatedDocs() {
	for _, s := range a.allSessions() {
		a.settleGatedDocs(s)
	}
}
