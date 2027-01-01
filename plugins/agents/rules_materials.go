package main

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/texts"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/askdoc"
	"clubmate/plugins/internal/agentsapi"
)

const (
	materialDecision = "decision"
	materialDocument = "document"

	messageGone   = "The message is no longer in the history"
	fileGone      = "The file is gone"
	fromOpenItems = "Open items"
	fromMessage   = "Closed from your message"
	offerAnswer   = "Yes"
	folderJoin    = " / "
	materialRunes = 300
)

type material struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"`
	Title   string    `json:"title"`
	Detail  string    `json:"detail,omitempty"`
	Path    string    `json:"path,omitempty"`
	Later   string    `json:"later,omitempty"`
	Ask     string    `json:"ask,omitempty"`
	At      time.Time `json:"at,omitzero"`
	Waits   bool      `json:"waits,omitempty"`
	Gone    string    `json:"gone,omitempty"`
	Message bool      `json:"message,omitempty"`

	entry *entry
}

type materialFacts struct {
	rec     record
	tree    string
	files   map[string]string
	found   map[string]foundDoc
	waits   []gatedDoc
	shown   []shownDoc
	calls   []docCall
	turns   map[int][]*entry
	asked   []*entry
	opens   []*entry
	docs    []*askDocState
	present map[string]bool
}

type foundDoc struct {
	gone  bool
	title string
}

type shownDoc struct {
	presentedDoc
	turn int
}

type docCall struct {
	path  string
	turn  int
	inner bool
	row   *entry
}

func materialsOf(f materialFacts) []material {
	waits, docs := f.documents()
	out := append([]material{}, slices.Concat(waits, f.waitingAsks(), f.decisions(), docs)...)
	for i := range out {
		m := &out[i]
		m.Title, m.Message = clipRunes(oneLine(m.Title), materialRunes), m.entry != nil
		m.Detail = clipRunes(oneLine(m.Detail), materialRunes)
		if m.Kind == materialDecision && m.entry == nil {
			m.Gone = messageGone
		}
	}
	return out
}

func keptDocs(rec record) []gatedDoc {
	return slices.Clone(rec.UnreadDocs)
}

func (f materialFacts) decisions() []material {
	var out []material
	for _, en := range f.asked {
		if !decided(en) {
			continue
		}
		question, _ := en.Elicitation.firstQuestion()
		out = append(out, material{ID: entryKey(en), Title: elicitationOutcome(en), Detail: cmp.Or(question, texts.FirstLine(en.Elicitation.Message)), At: en.AnsweredAt, entry: en})
	}
	for _, en := range f.opens {
		for _, it := range en.Items {
			if it.State != itemAnswered {
				continue
			}
			from := fromOpenItems
			if it.FromMessage {
				from = fromMessage
			}
			out = append(out, material{ID: entryOpenItems + "/" + it.ID, Title: cmp.Or(it.Answer, offerAnswer), Detail: from + " · " + it.taskTitle(), At: it.answered, entry: f.kept(en)})
		}
	}
	for _, d := range f.docs {
		if d.State == askdoc.Answered {
			out = append(out, material{ID: entryAskDoc + "/" + d.Request, Title: askAnswerLine(d), Detail: d.Title + " · " + agentsapi.AskInDoc, At: d.ClosedAt, entry: f.askEntry(d)})
		}
	}
	for i := range out {
		out[i].Kind = materialDecision
	}
	slices.SortStableFunc(out, latestFirst)
	return out
}

// decided says that the user answered this question of the agent.
func decided(en *entry) bool {
	return en.Elicitation != nil && en.Elicitation.Mode != harness.QuestionURL && en.Response != nil && en.Response.Action == harness.AnswerAccept && en.answeredBy == ""
}

// hasMaterials says whether materialsOf would list a row. It reads no file, since each draw of the header asks it. A transcript that is not loaded may hold one.
func hasMaterials(loaded bool, rec record, presented map[int][]presentedDoc, entries, opens []*entry, docs askdoc.List) bool {
	return !loaded || len(rec.UnreadDocs)+len(rec.AskDocs)+len(presented) > 0 ||
		slices.ContainsFunc(docs, func(d *askDocState) bool { return d.State == askdoc.Answered }) ||
		slices.ContainsFunc(opens, func(en *entry) bool {
			return slices.ContainsFunc(en.Items, func(it openItem) bool { return it.State == itemAnswered })
		}) ||
		slices.ContainsFunc(entries, decided)
}

func askAnswerLine(d *askDocState) string {
	var parts []string
	for _, row := range askRecordRows(d) {
		if text := strings.TrimSpace(row.Prefix + " " + row.Text); text != "" {
			parts = append(parts, text)
		}
	}
	return cmp.Or(strings.Join(parts, " · "), d.DocNote, formLabels.Answered)
}

func (f materialFacts) waitingAsks() []material {
	var out []material
	for _, d := range f.docs {
		if !slices.Contains(f.rec.AskDocs, d.Request) {
			continue
		}
		line := counted(len(d.Doc.Questions), "question") + " for you"
		if d.State == askdoc.Rejected {
			line = askWriteWhy
		}
		out = append(out, material{ID: entryAskDoc + "/" + d.Request, Kind: materialDocument, Title: d.Title, Detail: line, Ask: askOpenNode(f.rec.ID, d.Request, askOpenRecord), At: d.At, Waits: true, entry: f.askEntry(d)})
	}
	return out
}

func (f materialFacts) askEntry(d *askDocState) *entry {
	return f.kept(&entry{Kind: entryAskDoc, ID: d.Request, Turn: d.Turn, AskDoc: &askDocEntry{Request: d.Request}})
}

func (f materialFacts) kept(en *entry) *entry {
	if !f.present[entryKey(en)] {
		return nil
	}
	return en
}

func (f materialFacts) documents() (waits, shown []material) {
	rows := map[string]*material{}
	var order []string
	add := func(path, title string, at time.Time, turn int) *material {
		file := f.files[path]
		m := rows[file]
		if m == nil {
			m = &material{ID: "doc/" + file, Kind: materialDocument, Path: path}
			rows[file], order = m, append(order, file)
		}
		m.Title, m.At = cmp.Or(m.Title, title), later(m.At, at)
		if m.entry == nil {
			m.entry = f.shownAt(file, turn)
		}
		return m
	}
	for _, d := range f.waits {
		turn := d.Turn
		if d.For != "" && d.For != f.rec.ID {
			turn = 0
		}
		m := add(d.Path, d.Title, d.At, turn)
		m.Waits, m.Later = true, laterDocValue(d)
	}
	slices.SortStableFunc(f.shown, func(x, y shownDoc) int { return cmp.Or(y.At.Compare(x.At), y.turn-x.turn) })
	for _, d := range f.shown {
		add(d.Path, d.Title, d.At, d.turn)
	}
	for _, file := range order {
		m, found := rows[file], f.found[file]
		if found.gone {
			m.Gone = fileGone
		}
		m.Title, m.Detail = cmp.Or(m.Title, found.title), f.folder(file)
		if m.Waits {
			waits = append(waits, *m)
		} else {
			shown = append(shown, *m)
		}
	}
	slices.SortStableFunc(shown, latestFirst)
	return waits, shown
}

func (f materialFacts) shownAt(file string, turn int) *entry {
	var last, first *entry
	for _, en := range f.turns[turn] {
		if en.Kind == entryReport {
			return en
		}
		says := en.Kind == entryAgent && strings.TrimSpace(en.Text) != ""
		if en.Hidden || !says && en.Kind != entryUser && en.Kind != entryTool {
			continue
		}
		if first == nil {
			first = en
		}
		if !says {
			continue
		}
		last = en
		for _, path := range en.DocLinks {
			if f.files[path] == file {
				return en
			}
		}
	}
	var inner *entry
	for _, c := range slices.Backward(f.calls) {
		if c.row.Hidden || c.turn != turn && !c.inner || f.files[c.path] != file {
			continue
		}
		if c.turn == turn {
			return c.row
		}
		inner = cmp.Or(inner, c.row)
	}
	return cmp.Or(last, first, inner)
}

func (f materialFacts) inTree(file string) (string, bool) {
	if f.tree == "" {
		return "", false
	}
	rel := relTo(f.tree, file)
	return rel, !filepath.IsAbs(rel)
}

func (f materialFacts) folder(file string) string {
	rel, ok := f.inTree(file)
	dir := filepath.Dir(rel)
	if !ok {
		dir = filepath.Dir(file)
		return filepath.Base(filepath.Dir(dir)) + folderJoin + filepath.Base(dir)
	}
	parts := []string{filepath.Base(cmp.Or(f.rec.RepoPath, f.rec.Worktree))}
	if dir != "." {
		parts = append(parts, strings.Split(dir, string(filepath.Separator))...)
	}
	return strings.Join(parts, folderJoin)
}

func latestFirst(x, y material) int { return y.At.Compare(x.At) }
