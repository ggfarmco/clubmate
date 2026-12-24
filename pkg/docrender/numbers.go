package docrender

import (
	"bytes"
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

const (
	TaskPath = "/task/"
	CardPath = "/card/"

	hidden = "\uFFFC"
)

const (
	NoWord Word = iota
	CardWord
	TaskWord
	bothWords
)

const (
	BareText Bare = iota
	BareTask
	BareLoneTask
	BareCard
)

const (
	PickText Kind = iota
	PickCard
	PickTask
)

var (
	plain       = goldmark.New(goldmark.WithExtensions(extension.GFM))
	kindCard    = ast.NewNodeKind("DocCard")
	numberWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])(?:(cards?|карточ\p{L}*)|tasks?|backlog|задач\p{L}*|б[эе]клог\p{L}*)(?:[*_]*:)?[\s*_]+(#\d+(?:[*_]*(?:\s*[,–-]\s*|\s+(?:and|or|и|или)\s+)[*_]*#\d+)*)`)
	numberToken = regexp.MustCompile(`#(\d+)`)
	someNumber  = regexp.MustCompile(`#\d`)
)

type Word int

type Bare int

type Kind int

type Number struct {
	ID   int
	Word Word
}

type Target struct {
	Card  string
	Title string
}

type CardLink struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type Lookup struct {
	Bare       Bare
	Task       func(id int) (title string, ok bool)
	Card       func(number int) (Target, bool)
	CardsKnown bool
}

func TaskHref(id int) string {
	return "clubmate-doc:" + TaskPath + strconv.Itoa(id)
}

func TaskID(target string) (int, bool) {
	rest, ok := strings.CutPrefix(target, TaskPath)
	if !ok {
		return 0, false
	}
	id, err := strconv.Atoi(rest)
	return id, err == nil && id > 0
}

func CardID(target string) (string, bool) {
	id, ok := strings.CutPrefix(target, CardPath)
	return id, ok && id != ""
}

func Pick(word Word, bare Bare, hasTask, hasCard, cardsKnown bool) Kind {
	task := PickText
	if hasTask {
		task = PickTask
	}
	switch word {
	case CardWord:
		switch {
		case !cardsKnown:
			return PickText
		case hasCard:
			return PickCard
		}
		return task
	case TaskWord:
		return task
	}
	switch {
	case bare == BareCard && hasCard:
		return PickCard
	case bare == BareText || bare == BareLoneTask && hasCard:
		return PickText
	}
	return task
}

func Numbers(src []byte) []Number {
	if !someNumber.Match(src) {
		return nil
	}
	var out []Number
	at := map[int]int{}
	words := map[int]Word{}
	for _, b := range numberBlocks(plain.Parser().Parse(text.NewReader(src)), src) {
		for _, n := range b.texts {
			for _, t := range numberTokens(n.Segment.Value(src)) {
				if _, seen := at[t.id]; !seen {
					at[t.id] = len(out)
					out = append(out, Number{ID: t.id})
				}
			}
		}
		addWords(words, b.joined.String())
	}
	for id, i := range at {
		out[i].Word = words[id]
	}
	return out
}

func (l Lookup) Targets(src []byte) map[int]Target {
	return l.Pick(Numbers(src))
}

func (l Lookup) Pick(numbers []Number) map[int]Target {
	var out map[int]Target
	for _, n := range numbers {
		var task string
		var card Target
		var isTask, isCard bool
		if l.Task != nil {
			task, isTask = l.Task(n.ID)
		}
		if l.Card != nil {
			card, isCard = l.Card(n.ID)
		}
		if n.Word == bothWords && l.Task == nil {
			n.Word = CardWord
		}
		target := Target{Title: task}
		switch Pick(n.Word, l.Bare, isTask, isCard, l.CardsKnown || isCard) {
		case PickText:
			continue
		case PickCard:
			target = card
		}
		if out == nil {
			out = map[int]Target{}
		}
		out[n.ID] = target
	}
	return out
}

type numberBlock struct {
	texts  []*ast.Text
	joined bytes.Buffer
}

func numberBlocks(root ast.Node, src []byte) []*numberBlock {
	var blocks []*numberBlock
	open := &numberBlock{}
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if n.Type() != ast.TypeInline {
			if len(open.texts) > 0 {
				blocks = append(blocks, open)
				open = &numberBlock{}
			}
		}
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.CodeBlock, *ast.FencedCodeBlock, *ast.HTMLBlock, *ast.RawHTML:
			return ast.WalkSkipChildren, nil
		case *ast.Link, *ast.AutoLink, *ast.Image, *ast.CodeSpan:
			open.joined.WriteString(hidden)
			return ast.WalkSkipChildren, nil
		case *ast.Text:
			open.texts = append(open.texts, n)
			open.joined.Write(n.Segment.Value(src))
			if n.SoftLineBreak() || n.HardLineBreak() {
				open.joined.WriteByte('\n')
			}
		}
		return ast.WalkContinue, nil
	})
	return blocks
}

func addWords(words map[int]Word, joined string) {
	for _, m := range numberWords.FindAllStringSubmatch(joined, -1) {
		word := TaskWord
		if m[1] != "" {
			word = CardWord
		}
		for _, token := range numberToken.FindAllStringSubmatch(m[2], -1) {
			if id, err := strconv.Atoi(token[1]); err == nil {
				words[id] |= word
			}
		}
	}
}

type numberSpan struct {
	start, end, id int
}

func numberTokens(value []byte) []numberSpan {
	var out []numberSpan
	for i := 0; i < len(value); i++ {
		if value[i] != '#' || i > 0 && wordRune(value[:i], true) {
			continue
		}
		end := i + 1
		for end < len(value) && value[end] >= '0' && value[end] <= '9' {
			end++
		}
		if end == i+1 || end-i > 10 || end < len(value) && wordRune(value[end:], false) {
			continue
		}
		id, err := strconv.Atoi(string(value[i+1 : end]))
		if err != nil {
			continue
		}
		out = append(out, numberSpan{start: i, end: end, id: id})
		i = end - 1
	}
	return out
}

func (s *state) numberLinks(root ast.Node, src []byte) {
	for _, b := range numberBlocks(root, src) {
		for _, n := range b.texts {
			s.splitNumbers(n, src)
		}
	}
}

func (s *state) splitNumbers(n *ast.Text, src []byte) {
	seg := n.Segment
	parent := n.Parent()
	last := 0
	for _, t := range numberTokens(seg.Value(src)) {
		target, ok := s.opts.Numbers[t.id]
		if !ok {
			continue
		}
		if t.start > last {
			parent.InsertBefore(parent, n, ast.NewTextSegment(text.NewSegment(seg.Start+last, seg.Start+t.start)))
		}
		link := numberNode(t.id, target)
		link.AppendChild(link, ast.NewTextSegment(text.NewSegment(seg.Start+t.start, seg.Start+t.end)))
		parent.InsertBefore(parent, n, link)
		last = t.end
	}
	if last > 0 {
		n.Segment = text.NewSegment(seg.Start+last, seg.Stop)
	}
}

func numberNode(id int, t Target) ast.Node {
	if t.Card != "" {
		return &cardNode{target: t}
	}
	link := ast.NewLink()
	link.Destination = []byte(TaskHref(id))
	link.Title = []byte(t.Title)
	return link
}

type cardNode struct {
	ast.BaseInline
	target Target
}

func (n *cardNode) Kind() ast.NodeKind {
	return kindCard
}

func (n *cardNode) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, nil, nil)
}

func renderCard(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	c, ok := n.(*cardNode)
	if !ok {
		return ast.WalkContinue, nil
	}
	if entering {
		_, _ = w.WriteString(`<span data-card="` + html.EscapeString(c.target.Card) + `" title="` + html.EscapeString(c.target.Title) + `">`)
	} else {
		_, _ = w.WriteString("</span>")
	}
	return ast.WalkContinue, nil
}

func Split(targets map[int]Target) (tasks map[string]string, cards map[string]CardLink) {
	for id, t := range targets {
		digits := strconv.Itoa(id)
		if t.Card != "" {
			if cards == nil {
				cards = map[string]CardLink{}
			}
			cards[digits] = CardLink{ID: t.Card, Title: t.Title}
			continue
		}
		if tasks == nil {
			tasks = map[string]string{}
		}
		tasks[digits] = t.Title
	}
	return tasks, cards
}

func wordRune(b []byte, before bool) bool {
	var r rune
	if before {
		r, _ = utf8.DecodeLastRune(b)
	} else {
		r, _ = utf8.DecodeRune(b)
	}
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '&' || r == '#' || r == '/'
}
