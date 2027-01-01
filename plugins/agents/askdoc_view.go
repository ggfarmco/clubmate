package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/docrender"
	"clubmate/plugins/agents/internal/askdoc"
	"clubmate/plugins/internal/editorapi"
)

const (
	askStateVersion = 1

	askNoneLabel    = "None of these"
	askAgentDecides = "{agent} decides"
	askOtherPrefix  = "Other:"
	askRecommended  = "recommended"
	askReplyLabel   = "reply to {agent}'s note"
	askFigureWord   = "↑ "
	askStaleFormat  = "PR updated since %s"
	askShortSha     = 7
	askQuoteRunes   = 40

	askOutlineHeading  = "heading"
	askOutlineFigure   = "figure"
	askOutlineExcerpt  = "excerpt"
	askOutlineQuestion = "question"
	askOutlineRemark   = "remark"
	askOutlineComments = "comments"
	askOutlineComment  = "comment"

	askBarAnswered = "answered"
	askBarSkipped  = "skipped"
	askBarOpen     = "open"

	askToneWarning = "warning"
	askToneSuccess = "success"
	askToneNeutral = "neutral"

	askRejectLabel  = "Not this approach"
	askRejectKey    = "⌥X"
	askChangeBanner = "Changing your answers. {agent} already has the first ones; only changes are sent."
	askWasWord      = "changed · was "
	askSendChanges  = "Send changes"
	askChangingWord = "changing"
	askHasFirst     = "{agent} already has your first answers"
	askMidTurn      = "{agent} is mid-turn: sends after it"
	askMidTurnShort = "Sends after {agent}'s turn"
)

const (
	askOpenLabel = "openInNvim"
	askOpenHint  = "openInNvimHint"
)

var askLabels = map[string]string{
	"other":           "Other",
	"otherPrefix":     "Other:",
	"none":            "None of these",
	"noneHint":        "clears the others · added by Clubmate",
	"anyThatApply":    "any that apply",
	"recommended":     "recommended",
	"addNote":         "Add a note to your answer",
	"noteHead":        "Note on your answer · sent with it, keeps the pick",
	"notePlaceholder": "Type a note",
	"commentNew":      "You · new comment",
	"remark":          "{agent} · note",
	"save":            "Save",
	"cancel":          "Cancel",
	"comment":         "Comment",
	"askAside":        "Ask aside",
	"askAsideTip":     "Ask {agent} about this; the doc waits.",
	"asideMark":       "aside",
	"copyText":        "Copy text",
	"pick":            "Pick",
	"tick":            "Tick",
	"enlarge":         "Enlarge",
	"typeAnswer":      "Type the sentence",
	"typeOther":       "Type your own answer",
	"comments":        "Comments",
	"copyPath":        "Copy path",
	"couldntDraw":     "Couldn't draw this diagram",
	"hideSource":      "Hide source",
	"showSource":      "Show source",
	"copySource":      "Copy source",
	"typedCode":       "typed in the doc · no line numbers",
	"excerptNotSent":  "the excerpt is not sent with your answers",
	"copyImage":       "Copy image",
	"inThisDoc":       "In this doc",
	"tapToEnlarge":    "Tap to enlarge",
}

type askState struct {
	V        int                        `json:"v"`
	Request  string                     `json:"request"`
	Rev      int                        `json:"rev"`
	State    string                     `json:"state"`
	ReadOnly bool                       `json:"readOnly"`
	Title    string                     `json:"title"`
	Badge    askBadge                   `json:"badge"`
	Meta     string                     `json:"meta"`
	Status   *string                    `json:"status"`
	Labels   map[string]string          `json:"labels"`
	Ask      []askQuestionState         `json:"questions"`
	Blocks   map[string]askBlockState   `json:"blocks"`
	Figures  map[string]askFigureState  `json:"figures"`
	Excerpts map[string]askExcerptState `json:"excerpts"`
	DocNote  askDocNoteState            `json:"docNote"`
	Outline  []askOutlineRow            `json:"outline"`
	Fold     string                     `json:"fold"`
	Footer   *askFooter                 `json:"footer"`
	Menu     []askMenuItem              `json:"menu"`
	Dismiss  askDismissWords            `json:"dismiss"`
	Asides   askAsidesState             `json:"asides"`
	Reject   *askRejectState            `json:"reject,omitempty"`
	Change   *askChangeState            `json:"change,omitempty"`
	Toast    string                     `json:"toast,omitempty"`
	Bar      bool                       `json:"bar,omitempty"`
}

type askRejectState struct {
	Label string `json:"label"`
	Key   string `json:"key"`
}

type askChangeState struct {
	Badge     string `json:"badge"`
	Banner    string `json:"banner"`
	Cancel    string `json:"cancel"`
	CancelKey string `json:"cancelKey"`
}

type askBadge struct {
	Text string `json:"text"`
	Tone string `json:"tone"`
}

type askQuestionState struct {
	ID       string           `json:"id"`
	Number   int              `json:"number"`
	Header   string           `json:"header"`
	Text     string           `json:"text"`
	Kind     string           `json:"kind"`
	About    *string          `json:"about"`
	Block    string           `json:"block"`
	Options  []askOptionState `json:"options"`
	None     *askNoneState    `json:"none"`
	Other    *askOtherState   `json:"other"`
	Answer   *string          `json:"answer"`
	Answered bool             `json:"answered"`
	Skipped  bool             `json:"skipped"`
	Folded   *askFolded       `json:"folded"`
	Note     string           `json:"note"`
	Aside    *askAsideMark    `json:"aside"`
	Mark     *string          `json:"mark"`
	Changed  string           `json:"changed,omitempty"`
}

type askOptionState struct {
	Value       string        `json:"value"`
	Label       string        `json:"label"`
	Description string        `json:"description"`
	Recommended bool          `json:"recommended"`
	Picked      bool          `json:"picked"`
	Aside       *askAsideMark `json:"aside"`
}

type askNoneState struct {
	Picked bool `json:"picked"`
}

type askOtherState struct {
	Picked bool   `json:"picked"`
	Text   string `json:"text"`
}

type askFolded struct {
	Prefix *string `json:"prefix"`
	Text   string  `json:"text"`
	Tag    *string `json:"tag"`
}

type askAsideMark struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

type askCommentState struct {
	ID   string `json:"id"`
	Head string `json:"head"`
	Text string `json:"text"`
}

type askBlockState struct {
	Comment *askCommentState `json:"comment"`
	Aside   *askAsideMark    `json:"aside"`
}

type askFigureState struct {
	Error *string `json:"error"`
}

type askExcerptState struct {
	Stale *string `json:"stale"`
}

type askDocNoteState struct {
	Label       string `json:"label"`
	Placeholder string `json:"placeholder"`
	Text        string `json:"text"`
}

type askOutlineRow struct {
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	Target string `json:"target,omitempty"`
	State  string `json:"state,omitempty"`
	Number int    `json:"number,omitempty"`
	Note   bool   `json:"note,omitempty"`
	Mark   string `json:"mark,omitempty"`
}

type askFooter struct {
	Bars       []string     `json:"bars"`
	Count      string       `json:"count"`
	Comments   string       `json:"comments"`
	Next       *askNextStep `json:"next"`
	Left       string       `json:"left"`
	LeftUrgent string       `json:"leftUrgent"`
	Short      string       `json:"short,omitempty"`
	Moved      string       `json:"moved"`
	Skip       string       `json:"skip"`
	Send       askSendState `json:"send"`
	All        *string      `json:"all"`
	Skipped    *string      `json:"skipped"`
	Sent       *askSentLine `json:"sent"`
}

type askNextStep struct {
	Label  string `json:"label"`
	Short  string `json:"short"`
	Target string `json:"target"`
}

type askSendState struct {
	Label string `json:"label"`
	Ready bool   `json:"ready"`
	A11y  string `json:"a11y"`
}

type askSentLine struct {
	Line      string      `json:"line"`
	NextLabel string      `json:"nextLabel"`
	Next      *askNextDoc `json:"next"`
	None      string      `json:"none"`
	Back      string      `json:"back"`
}

type askNextDoc struct {
	Label   string `json:"label"`
	Session string `json:"session"`
	Title   string `json:"-"`
}

type askMenuItem struct {
	Op    string `json:"op"`
	Label string `json:"label"`
	Tone  string `json:"tone,omitempty"`
}

type askDismissWords struct {
	Title   string `json:"title"`
	Body    string `json:"body"`
	Field   string `json:"field"`
	Cancel  string `json:"cancel"`
	Confirm string `json:"confirm"`
}

type askAsidesState struct {
	Count int     `json:"count"`
	Label string  `json:"label"`
	Next  *string `json:"next"`
}

type askAside struct {
	ID     string
	State  string
	Anchor asideAnchor
}

type askViewCtx struct {
	Base    *askDocState
	Stale   map[string]string
	Asides  []askAside
	Next    *askNextDoc
	MidTurn bool
	Editors editorapi.State
}

func askLabelsFor(d *askDocState, st editorapi.State) map[string]string {
	labels := maps.Clone(askLabels)
	for key, text := range labels {
		labels[key] = d.Named(text)
	}
	if label, ok := st.FileLabel("Open in"); ok {
		labels[askOpenLabel], labels[askOpenHint] = label, st.FileHint("Open in")
	}
	return labels
}

func askStateOf(d *askDocState, c askViewCtx) askState {
	answered, skipped := d.Counts()
	left := d.Open()
	st := askState{
		V: askStateVersion, Request: d.Request, Rev: d.Rev, State: d.State, ReadOnly: !d.Waits(), Title: d.Title,
		Badge: askBadgeOf(d.State), Meta: askMeta(d), Status: askStatus(d), Labels: askLabelsFor(d, c.Editors),
		Ask: askQuestions(d, c), Blocks: askBlocks(d, c), Figures: askFigures(d), Excerpts: askExcerpts(d, c),
		DocNote: askDocNoteState{Label: d.Named("Note for {agent} · sent with your answers, optional"), Placeholder: "A note for the whole doc", Text: d.DocNote},
		Outline: askOutline(d), Fold: askFold(d, answered),
		Footer:  askFooterOf(d, c, answered, skipped, left),
		Dismiss: askDismissWords{Title: "Dismiss the doc?", Body: d.Named("The questions close unanswered. {agent} gets your reason as your reply and goes on from there. This can't be undone."), Field: "Reason · required", Cancel: "Cancel", Confirm: "Dismiss the doc"},
		Asides:  askAsidesOf(c),
	}
	if !d.Waits() {
		return st
	}
	if d.ChangeOf == "" {
		st.Reject = &askRejectState{Label: askRejectLabel, Key: askRejectKey}
		st.Menu = append(st.Menu, askMenuItem{Op: askdoc.OpReject, Label: askRejectLabel})
	}
	if len(left) > 0 {
		st.Menu = append(st.Menu, askMenuItem{Op: askdoc.OpSkipRest, Label: "Skip the rest"})
	}
	if c.Base != nil {
		st.Change = &askChangeState{Badge: askChangingWord, Banner: d.Named(askChangeBanner), Cancel: "Cancel", CancelKey: "⎋"}
		st.Badge = askBadge{Text: askChangingWord, Tone: askToneSuccess}
		for i, q := range d.Doc.Questions {
			was, now := askAnswerText(c.Base, q, c.Base.Answers[q.ID]), askAnswerText(d, q, d.Answers[q.ID])
			if was != now {
				st.Ask[i].Changed = askWasWord + was
			}
		}
		n := askChangeCount(c.Base, d)
		st.Footer.Count, st.Footer.Comments = counted(n, "change"), d.Named(askHasFirst)
		if c.MidTurn && len(left) == 0 {
			st.Footer.Left, st.Footer.Short = d.Named(askMidTurn), d.Named(askMidTurnShort)
		}
		st.Footer.Send.Label, st.Footer.Send.A11y = askSendChanges, askSendChanges
		st.Footer.Send.Ready = st.Footer.Send.Ready && n > 0
	}
	return st
}

func askBadgeOf(state string) askBadge {
	switch state {
	case askdoc.Waiting:
		return askBadge{Text: "needs you", Tone: askToneWarning}
	case askdoc.Answered:
		return askBadge{Text: "answered", Tone: askToneSuccess}
	case askdoc.Held:
		return askBadge{Text: "sending", Tone: askToneSuccess}
	case askdoc.Rejected:
		return askBadge{Text: "not this approach", Tone: askToneNeutral}
	}
	return askBadge{Text: state, Tone: askToneNeutral}
}

func askMeta(d *askDocState) string {
	parts := []string{d.Agent, "asked " + d.At.Local().Format(clockForm)}
	if d.State == askdoc.Answered {
		parts = append(parts, "answered "+d.ClosedAt.Local().Format(clockForm))
	}
	parts = append(parts, askCountParts(d)...)
	return strings.Join(parts, " · ")
}

func askCountParts(d *askDocState) []string {
	parts := []string{counted(len(d.Doc.Questions), "question")}
	if n := d.Remarks(); n > 0 {
		parts = append(parts, counted(n, "note"))
	}
	if n := len(d.Doc.Figures); n > 0 {
		parts = append(parts, counted(n, "figure"))
	}
	return parts
}

func askStatus(d *askDocState) *string {
	if d.State != askdoc.Dismissed {
		return nil
	}
	line := d.Named("Dismissed " + d.ClosedAt.Local().Format(clockForm) + " · your reason went to {agent} · read-only")
	return &line
}

func askQuestions(d *askDocState, c askViewCtx) []askQuestionState {
	out := make([]askQuestionState, 0, len(d.Doc.Questions))
	for _, q := range d.Doc.Questions {
		a := d.Answers[q.ID]
		qs := askQuestionState{
			ID: q.ID, Number: q.Number, Header: q.Header, Text: q.Text, Kind: q.Kind, Block: q.Block,
			Options: make([]askOptionState, 0, len(q.Options)), Answered: d.Answered(q), Skipped: d.Skipped(q),
			Note: a.Note, Aside: c.markOf(func(an asideAnchor) bool { return an.AskQ == q.ID && an.Option == "" && an.Block == "" }),
		}
		switch {
		case a.Changed:
			qs.Mark = new(askMarkChanged)
		case a.Card:
			qs.Mark = new(askMarkFromCard)
		}
		if q.About != "" {
			about := askFigureWord + askFigureLabel(d, q.About)
			qs.About = &about
		}
		for i, o := range q.Options {
			value := strconv.Itoa(i + 1)
			qs.Options = append(qs.Options, askOptionState{
				Value: value, Label: o.Label, Description: o.Description, Recommended: o.Recommended, Picked: slices.Contains(a.Picks, value),
				Aside: c.markOf(func(an asideAnchor) bool { return an.AskQ == q.ID && an.Option == o.Label }),
			})
		}
		switch q.Kind {
		case askdoc.Multi:
			qs.None = &askNoneState{Picked: a.None}
			qs.Other = &askOtherState{Picked: a.Other != "", Text: a.Other}
		case askdoc.Free:
			answer := a.Text
			qs.Answer = &answer
		default:
			qs.Other = &askOtherState{Picked: a.Other != "", Text: a.Other}
		}
		qs.Folded = askFoldedOf(d, q, a)
		out = append(out, qs)
	}
	return out
}

func askFoldedOf(d *askDocState, q docrender.AskQuestion, a askdoc.Answer) *askFolded {
	switch {
	case d.Skipped(q):
		return &askFolded{Text: d.Named(askAgentDecides)}
	case !d.Answered(q):
		return nil
	case q.Kind == askdoc.Free:
		return &askFolded{Text: strconv.Quote(a.Text)}
	case q.Kind == askdoc.Single && a.Other != "":
		prefix := askOtherPrefix
		return &askFolded{Prefix: &prefix, Text: a.Other}
	case q.Kind == askdoc.Single:
		o := q.Options[pickIndex(a.Picks[0])]
		if o.Recommended {
			tag := askRecommended
			return &askFolded{Text: o.Label, Tag: &tag}
		}
		return &askFolded{Text: o.Label}
	}
	return &askFolded{Text: askMultiText(q, a)}
}

func askMultiText(q docrender.AskQuestion, a askdoc.Answer) string {
	if a.None {
		return askNoneLabel
	}
	parts := askPickLabels(q, a)
	if a.Other != "" {
		parts = append(parts, askOtherPrefix+" "+strconv.Quote(a.Other))
	}
	return strings.Join(parts, ", ")
}

func askPickLabels(q docrender.AskQuestion, a askdoc.Answer) []string {
	picks := slices.SortedFunc(slices.Values(a.Picks), func(x, y string) int { return cmp.Compare(pickIndex(x), pickIndex(y)) })
	labels := make([]string, 0, len(picks)+1)
	for _, p := range picks {
		labels = append(labels, q.Options[pickIndex(p)].Label)
	}
	return labels
}

func pickIndex(value string) int {
	n, _ := strconv.Atoi(value)
	return n - 1
}

func askFigureLabel(d *askDocState, id string) string {
	if i := slices.IndexFunc(d.Doc.Figures, func(f docrender.AskFigure) bool { return f.ID == id }); i >= 0 {
		return d.Doc.Figures[i].Label
	}
	return id
}

func (c askViewCtx) markOf(match func(asideAnchor) bool) *askAsideMark {
	for _, a := range c.Asides {
		if match(a.Anchor) {
			return &askAsideMark{ID: a.ID, State: a.State}
		}
	}
	return nil
}

func askBlocks(d *askDocState, c askViewCtx) map[string]askBlockState {
	out := map[string]askBlockState{}
	for _, cm := range d.LiveComments() {
		out[cm.Block] = askBlockState{Comment: &askCommentState{ID: cm.ID, Head: "You · " + askCommentHead(d, cm.Block), Text: cm.Text}}
	}
	for _, b := range d.Doc.Blocks {
		if slices.ContainsFunc(d.Doc.Questions, func(q docrender.AskQuestion) bool { return q.Block == b.ID }) {
			continue
		}
		mark := c.markOf(func(an asideAnchor) bool { return an.Block == b.ID && an.Quote == "" })
		if mark == nil {
			mark = c.markOf(func(an asideAnchor) bool { return an.Block == b.ID })
		}
		if mark == nil {
			continue
		}
		bs := out[b.ID]
		bs.Aside = mark
		out[b.ID] = bs
	}
	return out
}

func askCommentHead(d *askDocState, block string) string {
	label, reply := askBlockLabel(d, block)
	if reply {
		return d.Named(askReplyLabel)
	}
	return "comment on " + label
}

func askBlockLabel(d *askDocState, block string) (string, bool) {
	b, _ := d.Block(block)
	if b.Kind == askdoc.BlockRemark {
		return d.Named("{agent}'s note"), true
	}
	if i := slices.IndexFunc(d.Doc.Figures, func(f docrender.AskFigure) bool { return f.Block == block }); i >= 0 {
		return d.Doc.Figures[i].Label, false
	}
	if i := slices.IndexFunc(d.Doc.Excerpts, func(x docrender.AskExcerpt) bool { return x.Block == block }); i >= 0 {
		return askExcerptName(d.Doc.Excerpts[i]), false
	}
	return "“" + clipRunes(cmp.Or(b.Label, b.Quote), askQuoteRunes) + "”", false
}

func askExcerptName(x docrender.AskExcerpt) string {
	return x.Path + ":" + strconv.Itoa(x.From)
}

func askFigures(d *askDocState) map[string]askFigureState {
	out := make(map[string]askFigureState, len(d.Doc.Figures))
	for _, f := range d.Doc.Figures {
		fs := askFigureState{}
		if msg, ok := d.Mermaid[f.ID]; ok && msg != "" {
			fs.Error = &msg
		}
		out[f.ID] = fs
	}
	return out
}

func askExcerpts(d *askDocState, c askViewCtx) map[string]askExcerptState {
	out := make(map[string]askExcerptState, len(d.Doc.Excerpts))
	for _, x := range d.Doc.Excerpts {
		xs := askExcerptState{}
		if now := c.Stale[x.ID]; d.Waits() && now != "" && x.Commit != "" && now != x.Commit {
			line := fmt.Sprintf(askStaleFormat, x.Commit[:min(askShortSha, len(x.Commit))])
			xs.Stale = &line
		}
		out[x.ID] = xs
	}
	return out
}

func askOutline(d *askDocState) []askOutlineRow {
	var out []askOutlineRow
	for _, b := range d.Doc.Blocks {
		if row, ok := askOutlineRowOf(d, b); ok {
			out = append(out, row)
		}
	}
	comments := d.LiveComments()
	if len(comments) == 0 {
		return out
	}
	out = append(out, askOutlineRow{Kind: askOutlineComments, Text: askLabels["comments"] + " " + strconv.Itoa(len(comments))})
	for _, cm := range comments {
		label, reply := askBlockLabel(d, cm.Block)
		text := "on " + label
		if reply {
			text = d.Named(askReplyLabel)
		}
		out = append(out, askOutlineRow{Kind: askOutlineComment, Text: text, Target: cm.Block})
	}
	return out
}

func askOutlineRowOf(d *askDocState, b docrender.AskBlock) (askOutlineRow, bool) {
	if i := slices.IndexFunc(d.Doc.Questions, func(q docrender.AskQuestion) bool { return q.Block == b.ID }); i >= 0 {
		q := d.Doc.Questions[i]
		state := askBarOpen
		switch {
		case d.Answered(q):
			state = askBarAnswered
		case d.Skipped(q):
			state = askBarSkipped
		}
		return askOutlineRow{Kind: askOutlineQuestion, Number: q.Number, Text: q.Header, State: state, Target: b.ID, Note: d.Answers[q.ID].Note != ""}, true
	}
	if i := slices.IndexFunc(d.Doc.Figures, func(f docrender.AskFigure) bool { return f.Block == b.ID }); i >= 0 {
		f := d.Doc.Figures[i]
		return askOutlineRow{Kind: askOutlineFigure, Text: f.Label + " · " + f.Kind, Target: b.ID}, true
	}
	if i := slices.IndexFunc(d.Doc.Excerpts, func(x docrender.AskExcerpt) bool { return x.Block == b.ID }); i >= 0 {
		return askOutlineRow{Kind: askOutlineExcerpt, Text: askExcerptName(d.Doc.Excerpts[i]), Target: b.ID}, true
	}
	switch b.Kind {
	case askdoc.BlockHeading:
		return askOutlineRow{Kind: askOutlineHeading, Text: cmp.Or(b.Label, b.Quote), Target: b.ID}, true
	case askdoc.BlockRemark:
		return askOutlineRow{Kind: askOutlineRemark, Text: "note: " + clipRunes(cmp.Or(b.Label, b.Quote), askQuoteRunes), Target: b.ID}, true
	}
	return askOutlineRow{}, false
}

func askFold(d *askDocState, answered int) string {
	parts := []string{"In this doc", fmt.Sprintf("%d of %d answered", answered, len(d.Doc.Questions))}
	if n := len(d.Doc.Figures); n > 0 {
		parts = append(parts, counted(n, "figure"))
	}
	if n := len(d.LiveComments()); n > 0 {
		parts = append(parts, counted(n, "comment"))
	}
	return strings.Join(parts, " · ")
}

func askFooterOf(d *askDocState, c askViewCtx, answered, skipped int, left []docrender.AskQuestion) *askFooter {
	if !d.Waits() && d.State != askdoc.Answered {
		return nil
	}
	f := &askFooter{Bars: askFooterBars(d), Skip: "Skip the rest"}
	f.Count = fmt.Sprintf("%d of %d answered", answered, len(d.Doc.Questions))
	if n := len(d.LiveComments()); n > 0 {
		f.Comments = counted(n, "comment")
	}
	f.Send = askSendState{Label: askSendWord, Ready: len(left) == 0, A11y: askSendWord}
	if len(left) > 0 {
		first := left[0]
		f.Next = &askNextStep{Label: fmt.Sprintf("Next: %d %s", first.Number, first.Header), Short: "Next", Target: first.Block}
		f.Left = fmt.Sprintf("%d left", len(left))
		f.LeftUrgent = "↑ " + f.Left
		f.Moved = fmt.Sprintf("⌘↩ moved you to question %d · %d left", first.Number, len(left))
		f.Send.A11y = "Send, " + counted(len(left), "question") + " left"
	}
	if len(left) == 0 && d.Waits() {
		all := fmt.Sprintf("All %d answered", len(d.Doc.Questions))
		if skipped > 0 {
			line := fmt.Sprintf(d.Named("%d skipped · {agent} decides"), skipped)
			f.Skipped = &line
		} else {
			f.All = &all
		}
	}
	if d.State == askdoc.Answered {
		f.Sent = askSentOf(d, c, answered)
	}
	return f
}

func askSentOf(d *askDocState, c askViewCtx, answered int) *askSentLine {
	parts := []string{"Sent", counted(answered, "answer")}
	if n := len(d.LiveComments()); n > 0 {
		parts = append(parts, counted(n, "comment"))
	}
	if n := d.Notes(); n > 0 {
		parts = append(parts, counted(n, "note"))
	}
	return &askSentLine{Line: strings.Join(parts, " · "), NextLabel: "Next waiting:", Next: c.Next, None: "Nothing else waits for you", Back: "Back to the session"}
}

func askAsidesOf(c askViewCtx) askAsidesState {
	st := askAsidesState{Count: len(c.Asides)}
	if st.Count > 0 {
		st.Label = fmt.Sprintf(asidesLabel, st.Count)
	}
	for _, a := range c.Asides {
		if a.State != asideSent {
			id := a.ID
			st.Next = &id
			break
		}
	}
	return st
}
