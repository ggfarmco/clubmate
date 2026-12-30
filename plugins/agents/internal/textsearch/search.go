package textsearch

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"hash/fnv"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/eventlog"
)

const (
	HitTitle  = "title"
	HitPrompt = "prompt"
	HitReply  = "reply"
	HitAgent  = "agent"

	maxSearchResults = 50
	maxCachedSearch  = 32
	maxSessionHits   = 3
	snippetBefore    = 12
	snippetRunes     = 120
)

var (
	mdLink       = regexp.MustCompile(`!?\[([^\]\n]*)\]\([^)\n]*\)`)
	mdItalic     = regexp.MustCompile(`(^|[\s(])\*([^*\s][^*\n]*)\*`)
	mdHeading    = regexp.MustCompile(`(?m)^#{1,6}\s+`)
	mdMarks      = strings.NewReplacer("**", "", "__", "", "`", "")
	promptMarker = []byte(`"kind":"` + eventlog.KindPrompt + `"`)
	replyMarker  = []byte(`"` + harness.UpdateAgentMessageChunk + `"`)
)

type Hit struct {
	Kind    string `json:"kind"`
	Turn    int    `json:"turn,omitempty"`
	Snippet string `json:"snippet"`
}

type Result struct {
	Session       string    `json:"session"`
	Title         string    `json:"title"`
	Status        string    `json:"status"`
	Worktree      string    `json:"worktree"`
	ParentSession string    `json:"parentSession,omitempty"`
	UpdatedAt     time.Time `json:"updatedAt"`
	Older         bool      `json:"older,omitempty"`
	Hits          []Hit     `json:"hits"`
}

type Session struct {
	ID            string
	Title         string
	Status        string
	Worktree      string
	ParentSession string
	UpdatedAt     time.Time
	AgentWords    func() string
	Log           string
}

type Index struct {
	mu    sync.Mutex
	logs  map[string]*indexedLog
	rev   uint64
	found cache
}

type cacheKey struct {
	query string
	recs  uint64
	rev   uint64
}

type cache struct {
	mu  sync.Mutex
	out map[cacheKey][]Result
}

type indexedLog struct {
	offset int64
	texts  []indexedText
	tail   strings.Builder
	grown  bool
	shared int
}

type indexedText struct {
	kind  string
	turn  int
	id    string
	text  string
	lower string
}

func (x *Index) Search(sessions []Session, query string) []Result {
	query = strings.TrimSpace(query)
	if query == "" {
		return []Result{}
	}
	paths := make([]string, len(sessions))
	for i, rec := range sessions {
		paths[i] = rec.Log
	}
	texts, rev := x.all(paths)
	key := cacheKey{query: query, recs: recsHash(sessions), rev: rev}
	if out, ok := x.found.get(key); ok {
		return out
	}
	needle := strings.ToLower(query)
	out := []Result{}
	for i, rec := range sessions {
		var hits []Hit
		if snippet, ok := match(rec.Title, needle); ok {
			hits = append(hits, Hit{Kind: HitTitle, Snippet: snippet})
		} else if words := rec.AgentWords(); strings.Contains(strings.ToLower(words), needle) {
			hits = append(hits, Hit{Kind: HitAgent, Snippet: words})
		}
		for _, t := range texts[i] {
			if len(hits) == maxSessionHits {
				break
			}
			if snippet, ok := t.match(needle); ok {
				hits = append(hits, Hit{Kind: t.kind, Turn: t.turn, Snippet: snippet})
			}
		}
		if len(hits) == 0 {
			continue
		}
		out = append(out, Result{Session: rec.ID, Title: rec.Title, Status: rec.Status, Worktree: rec.Worktree, ParentSession: rec.ParentSession, UpdatedAt: rec.UpdatedAt, Hits: hits})
	}
	slices.SortStableFunc(out, func(a, b Result) int {
		if titled := a.Hits[0].Kind == HitTitle; titled != (b.Hits[0].Kind == HitTitle) {
			if titled {
				return -1
			}
			return 1
		}
		return b.UpdatedAt.Compare(a.UpdatedAt)
	})
	out = out[:min(len(out), maxSearchResults)]
	x.found.put(key, out)
	return out
}

func recsHash(recs []Session) uint64 {
	h := fnv.New64a()
	var stamp [8]byte
	for _, rec := range recs {
		for _, s := range []string{rec.ID, rec.Title, rec.Status, rec.Worktree, rec.ParentSession} {
			h.Write([]byte(s))
			h.Write([]byte{0})
		}
		binary.LittleEndian.PutUint64(stamp[:], uint64(rec.UpdatedAt.UnixNano()))
		h.Write(stamp[:])
	}
	return h.Sum64()
}

func (c *cache) get(key cacheKey) ([]Result, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out, ok := c.out[key]
	return out, ok
}

func (c *cache) put(key cacheKey, out []Result) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.out == nil || len(c.out) >= maxCachedSearch {
		c.out = map[cacheKey][]Result{}
	}
	c.out[key] = out
}

func (x *Index) Warm(paths []string) {
	for _, path := range paths {
		x.of(path)
	}
}

func (x *Index) of(path string) []indexedText {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.ofLocked(path)
}

func (x *Index) all(paths []string) ([][]indexedText, uint64) {
	x.mu.Lock()
	defer x.mu.Unlock()
	out := make([][]indexedText, len(paths))
	for i, path := range paths {
		out[i] = x.ofLocked(path)
	}
	return out, x.rev
}

func (x *Index) ofLocked(path string) []indexedText {
	if x.logs == nil {
		x.logs = map[string]*indexedLog{}
	}
	l, existed := x.logs[path]
	if !existed {
		l = &indexedLog{}
		x.logs[path] = l
	}
	changed, err := l.extend(path)
	if err != nil {
		delete(x.logs, path)
		if existed {
			x.rev++
		}
		return nil
	}
	if changed {
		x.rev++
	}
	return l.texts
}

func (x *Index) Forget(path string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if _, ok := x.logs[path]; ok {
		delete(x.logs, path)
		x.rev++
	}
}

func (l *indexedLog) extend(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	if info.Size() == l.offset {
		return false, nil
	}
	if info.Size() < l.offset {
		*l = indexedLog{}
	}
	f, err := os.Open(path)
	if err != nil {
		return true, err
	}
	defer f.Close()
	if _, err := f.Seek(l.offset, io.SeekStart); err != nil {
		return true, err
	}
	r := bufio.NewReader(f)
	l.shared = len(l.texts)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			l.finish()
			return true, nil
		}
		l.offset += int64(len(line))
		l.add(line)
	}
}

func (l *indexedLog) add(line []byte) {
	prompt := bytes.Contains(line, promptMarker)
	if !prompt && !bytes.Contains(line, replyMarker) {
		return
	}
	var e eventlog.Envelope
	if json.Unmarshal(line, &e) != nil {
		return
	}
	switch {
	case e.Kind == eventlog.KindPrompt:
		var p struct {
			Prompt []harness.ContentBlock `json:"prompt"`
		}
		if json.Unmarshal(e.Payload, &p) != nil {
			return
		}
		var parts []string
		for _, block := range p.Prompt {
			if block.Type == "text" && block.Text != "" {
				parts = append(parts, block.Text)
			}
		}
		l.append(HitPrompt, e.Turn, "", strings.Join(parts, "\n"))
	case e.Kind == eventlog.KindUpdate:
		var u struct {
			SessionUpdate string               `json:"sessionUpdate"`
			MessageID     string               `json:"messageId"`
			Content       harness.ContentBlock `json:"content"`
		}
		if json.Unmarshal(e.Payload, &u) != nil || u.SessionUpdate != harness.UpdateAgentMessageChunk {
			return
		}
		if n := len(l.texts); n > 0 {
			last := &l.texts[n-1]
			if last.kind == HitReply && last.turn == e.Turn && last.id == u.MessageID {
				l.tail.WriteString(u.Content.Text)
				l.grown = true
				return
			}
		}
		l.append(HitReply, e.Turn, u.MessageID, u.Content.Text)
	}
}

func (l *indexedLog) append(kind string, turn int, id, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	l.finish()
	l.tail.Reset()
	if kind == HitReply {
		l.tail.WriteString(text)
	}
	plain := plainText(text)
	l.texts = append(l.texts, indexedText{kind: kind, turn: turn, id: id, text: plain, lower: strings.ToLower(plain)})
}

func (l *indexedLog) finish() {
	if !l.grown {
		return
	}
	if len(l.texts) == l.shared {
		l.texts = slices.Clone(l.texts)
	}
	last := &l.texts[len(l.texts)-1]
	last.text = plainText(l.tail.String())
	last.lower = strings.ToLower(last.text)
	l.grown = false
}

func plainText(md string) string {
	md = mdLink.ReplaceAllString(md, "$1")
	md = mdItalic.ReplaceAllString(md, "$1$2")
	md = mdHeading.ReplaceAllString(md, "")
	return mdMarks.Replace(md)
}

func (t indexedText) match(needle string) (string, bool) {
	if len(t.lower) != len(t.text) {
		return match(t.text, needle)
	}
	i := strings.Index(t.lower, needle)
	if i < 0 {
		return "", false
	}
	return snippet(t.text, i), true
}

func match(text, needle string) (string, bool) {
	lower := strings.ToLower(text)
	i := strings.Index(lower, needle)
	if i < 0 {
		return "", false
	}
	if len(lower) != len(text) {
		i = len(string([]rune(text)[:utf8.RuneCountInString(lower[:i])]))
	}
	return snippet(text, i), true
}

func snippet(text string, at int) string {
	start := at
	for n := 0; n < snippetBefore && start > 0; n++ {
		_, size := utf8.DecodeLastRuneInString(text[:start])
		start -= size
	}
	if nl := strings.LastIndexByte(text[start:at], '\n'); nl >= 0 {
		start += nl + 1
	} else if sp := strings.IndexByte(text[start:at], ' '); start > 0 && sp >= 0 {
		start += sp + 1
	}
	rest := []rune(text[start:])
	out := strings.Join(strings.Fields(string(rest[:min(len(rest), snippetRunes)])), " ")
	if start > 0 && text[start-1] != '\n' {
		out = "…" + out
	}
	if len(rest) > snippetRunes {
		out += "…"
	}
	return out
}
