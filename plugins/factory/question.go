package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	questionChoice = "choice"
	questionMulti  = "multi"
	questionText   = "text"
	sendKey        = "cmd+return"
	maxOptionKeys  = 9
	otherSuffix    = "_custom"

	actionAnswerPick = "answerPick"
	actionDecide     = "decide"
	actionAskInDoc   = "askInDoc"
	askDocSuffix     = "/askdoc"

	messageLines = 24
	nextKey      = "n"
	answerGap    = 10
	answerLines  = 8
	headingLines = 3
	longHeading  = 80
	askGap       = 12

	multiNote = "pick any"
	savedNote = "your answer"
)

var errAnswerFields = errors.New("invalid_params: answers must name fields of the open question, each with a value")

type Question struct {
	Text      string          `json:"text"`
	Fields    []QuestionField `json:"fields,omitempty"`
	Elsewhere bool            `json:"elsewhere,omitempty"`
	AskDoc    *AskDocButton   `json:"askDoc,omitempty"`
}

type AskDocButton struct {
	Glyph string `json:"glyph,omitempty"`
	Key   string `json:"key,omitempty"`
	// Help names the agent that asks. Empty in a question that was kept before this field.
	Help string `json:"help,omitempty"`
}

type QuestionField struct {
	Key     string           `json:"key"`
	Kind    string           `json:"kind"`
	Title   string           `json:"title,omitempty"`
	Text    string           `json:"text,omitempty"`
	Options []QuestionOption `json:"options,omitempty"`
	Other   string           `json:"other,omitempty"`
	Picked  []string         `json:"picked,omitempty"`
	Note    string           `json:"note,omitempty"`
}

type QuestionOption struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type FieldAnswer struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type Reply struct {
	Text   string
	Fields []FieldAnswer
}

type transcriptEntry struct {
	Kind        string           `json:"kind"`
	ID          string           `json:"id"`
	Text        string           `json:"text"`
	Elicitation *elicitationForm `json:"elicitation"`
}

type cardPrefill struct {
	Elicitation string   `json:"elicitation"`
	Field       string   `json:"field"`
	Value       string   `json:"value"`
	Values      []string `json:"values"`
	Note        string   `json:"note"`
}

type elicitationForm struct {
	Message string        `json:"message"`
	URL     string        `json:"url"`
	AskDoc  *AskDocButton `json:"askDoc"`
	Fields  []struct {
		Key         string           `json:"key"`
		Type        string           `json:"type"`
		Title       string           `json:"title"`
		Description string           `json:"description"`
		Options     []QuestionOption `json:"options"`
	} `json:"fields"`
}

func (f elicitationForm) question() *Question {
	q := &Question{Text: f.Message, Elsewhere: f.URL != ""}
	index := map[string]int{}
	for _, field := range f.Fields {
		if base, ok := strings.CutSuffix(field.Key, otherSuffix); ok && field.Type == questionText {
			if i, ok := index[base]; ok && q.Fields[i].Kind != questionText {
				q.Fields[i].Other = field.Key
				continue
			}
		}
		switch field.Type {
		case questionChoice, questionMulti, questionText:
		default:
			q.Elsewhere = true
		}
		index[field.Key] = len(q.Fields)
		q.Fields = append(q.Fields, QuestionField{Key: field.Key, Kind: field.Type, Title: field.Title, Text: field.Description, Options: field.Options})
	}
	if !q.Elsewhere && f.AskDoc != nil {
		q.AskDoc = f.AskDoc
	}
	return q
}

func (q *Question) prefill(request string, saved []cardPrefill) *Question {
	for i := range q.Fields {
		f := &q.Fields[i]
		for _, p := range saved {
			if p.Elicitation != request || p.Field != f.Key {
				continue
			}
			f.Picked, f.Note = p.Values, p.Note
			if len(f.Picked) == 0 && p.Value != "" {
				f.Picked = []string{p.Value}
			}
		}
	}
	return q
}

func (q Question) textAnswers(text string) ([]FieldAnswer, error) {
	var out []FieldAnswer
	for _, f := range q.Fields {
		picked := slices.IndexFunc(f.Options, func(o QuestionOption) bool {
			want := strings.TrimSpace(text)
			return want == o.Value || want == o.Label
		})
		switch {
		case f.Kind == questionText:
			out = append(out, FieldAnswer{Key: f.Key, Value: text})
		case picked >= 0:
			out = append(out, FieldAnswer{Key: f.Key, Value: f.Options[picked].Value})
		case f.Other != "":
			out = append(out, FieldAnswer{Key: f.Other, Value: text})
		default:
			return nil, errNeedsForm
		}
	}
	if q.Elsewhere || len(out) == 0 {
		return nil, errNeedsForm
	}
	return out, nil
}

func (q *Question) accepts(answers []FieldAnswer) error {
	for _, a := range answers {
		known := q != nil && slices.ContainsFunc(q.Fields, func(f QuestionField) bool {
			if a.Key == f.Key && len(f.Options) > 0 {
				return slices.ContainsFunc(f.Options, func(o QuestionOption) bool { return o.Value == a.Value })
			}
			return a.Key == f.Key || a.Key == f.Other
		})
		if !known || strings.TrimSpace(a.Value) == "" || len([]rune(a.Value)) > maxText {
			return errAnswerFields
		}
	}
	return nil
}

func (f QuestionField) heading() string {
	return cmp.Or(f.Text, f.Title)
}

func (q Question) lead() string {
	return agentsapi.AskLead(q.Text, !slices.ContainsFunc(q.Fields, func(f QuestionField) bool { return f.Text == "" }))
}

func (q Question) unanswered() Question {
	q.Fields = slices.Clone(q.Fields)
	for i := range q.Fields {
		q.Fields[i].Picked, q.Fields[i].Note = nil, ""
	}
	return q
}

func (q Question) markdown() string {
	parts := []string{q.lead()}
	for i, f := range q.Fields {
		saved := f.saved()
		switch {
		case len(q.Fields) > 1 && saved != "":
			parts = append(parts, fmt.Sprintf("**%d. %s**\n%s · %s", i+1, cmp.Or(f.Title, f.Text, f.Key), saved, savedNote))
			continue
		case len(q.Fields) > 1 && f.Title != "" && f.Text != "":
			parts = append(parts, fmt.Sprintf("**%d. %s**", i+1, f.Title), f.Text)
		case len(q.Fields) > 1:
			parts = append(parts, fmt.Sprintf("**%d. %s**", i+1, cmp.Or(f.heading(), f.Key)))
		case f.Text != "":
			parts = append(parts, "**"+f.Text+"**")
		}
		lines := make([]string, 0, len(f.Options))
		for _, o := range f.Options {
			line := "- **" + o.Label + "**"
			if o.Description != "" {
				line += ": " + o.Description
			}
			lines = append(lines, line)
		}
		if len(lines) > 0 {
			parts = append(parts, strings.Join(lines, "\n"))
		}
	}
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), "\n\n")
}

func (q Question) choices() int {
	n := 0
	for _, f := range q.Fields {
		if f.Kind == questionChoice || f.Kind == questionMulti {
			n++
		}
	}
	return n
}

func (f QuestionField) saved() string {
	var parts []string
	for _, o := range f.Options {
		if slices.Contains(f.Picked, o.Value) {
			parts = append(parts, o.Label)
		}
	}
	if f.Note != "" {
		parts = append(parts, f.Note)
	}
	return strings.Join(parts, ", ")
}

func (r Request) asksInDoc() bool {
	return r.onCard() && r.Form.AskDoc != nil
}

func (q *Question) onlyChoice() (QuestionField, bool) {
	if q == nil || q.Elsewhere || len(q.Fields) != 1 || q.Fields[0].Kind != questionChoice {
		return QuestionField{}, false
	}
	return q.Fields[0], true
}

func answerForm(page, request string) string {
	return page + "/answer/" + request
}

func answerField(form string, i int) string {
	return form + "/f/" + strconv.Itoa(i)
}

func otherField(form string, i int) string {
	return form + "/o/" + strconv.Itoa(i)
}

func answerText(form string) string {
	return form + "/text"
}

type questionView struct {
	id      string
	rows    string
	heading string
	ask     string
	form    *Question
	linked  bool
	doc     bool
	mac     bool
	keys    bool
	older   bool
}

func (v questionView) node() sdui.Node {
	if v.mac || !v.tapped() {
		v.keys = v.keys && v.mac
		return v.draw(v.fields())
	}
	older := v
	older.older, older.keys = true, false
	return sdui.Ask(v.draw(v.fields()), older.draw(v.tapRows()))
}

func (v questionView) draw(fields []sdui.Node, ids []string) sdui.Node {
	doc := sdui.WithAction(sdui.Button(v.id+askDocSuffix, agentsapi.AskInDoc, docIcon), actionAskInDoc)
	beside := v.tapped() && !v.older
	lines := headingLines
	if len([]rune(v.heading)) > longHeading {
		lines = messageLines
	}
	ask := []sdui.Node{sdui.WithLines(sdui.TitleText(v.heading), lines)}
	if v.doc && !v.mac && !beside {
		ask = append(ask, sdui.HStack(sdui.WithVariant(doc, sdui.VariantSecondary)))
	}
	ask = append(ask, v.words()...)
	if len(fields) > 0 {
		ask = append(ask, sdui.WithGap(sdui.VStack(fields...), v.fieldGap()))
	}
	children := []sdui.Node{sdui.WithGap(sdui.VStack(ask...), askGap)}
	buttons := v.buttons(ids)
	if v.doc && !v.mac && beside {
		buttons = append([]sdui.Node{sdui.WithVariant(doc, sdui.VariantGhost)}, buttons...)
	}
	if len(buttons) > 0 {
		if v.mac {
			buttons = append([]sdui.Node{sdui.Spacer()}, buttons...)
		}
		children = append(children, sdui.WithGap(sdui.HStack(buttons...), buttonGap))
	}
	node := sdui.WithAction(sdui.Form(v.id, children...), actionAnswer)
	if len(ids) > 0 {
		node = sdui.WithNeedsAny(node, ids)
	}
	if !v.mac {
		return node
	}
	if v.several() {
		node = sdui.WithCounter(sdui.WithAccordion(node), sdui.FormCounter{Fields: v.questions(), Send: agentsapi.AskSendSome})
	}
	if v.doc {
		d, w := v.form.AskDoc, agentsapi.AskDocWordsOf("The agent", v.form.choices())
		h := sdui.HeaderAction{ID: v.id + askDocSuffix, Label: w.Label, Glyph: cmp.Or(d.Glyph, docIcon), Help: cmp.Or(d.Help, w.Help), HelpAnswered: w.HelpAnswered, HelpMany: w.HelpMany, Action: actionAskInDoc}
		if v.keys {
			h.Key = d.Key
		}
		node = sdui.WithHeaderAction(node, h)
	}
	return sdui.WithPinned(node)
}

func (v questionView) fieldGap() int {
	if v.mac {
		return 0
	}
	return answerGap
}

func (v questionView) several() bool {
	return v.form != nil && !v.form.Elsewhere && len(v.form.Fields) > 1
}

func (v questionView) typed() bool {
	return v.form == nil || len(v.form.Fields) == 0 && !v.form.Elsewhere
}

func (v questionView) typesFirst() string {
	switch {
	case v.typed():
		return answerText(v.id)
	case !v.form.Elsewhere && v.form.Fields[0].Kind == questionText:
		return answerField(v.id, 0)
	}
	return ""
}

func (v questionView) inFlow() bool {
	return !v.mac && !v.typed() && !v.tapped()
}

func (v questionView) questions() []string {
	ids := make([]string, len(v.form.Fields))
	for i := range ids {
		ids[i] = answerField(v.id, i)
	}
	return ids
}

func (v questionView) words() []sdui.Node {
	switch {
	case v.typed():
		text := v.ask
		if v.form != nil {
			text = cmp.Or(v.form.Text, text)
		}
		return askText(v.heading, text)
	case v.form.Elsewhere || v.inFlow():
		form := *v.form
		if len(form.Fields) == 1 && len(askText(v.heading, form.Fields[0].Text)) == 0 {
			form.Fields = slices.Clone(form.Fields)
			form.Fields[0].Text = ""
		}
		return askText(v.heading, form.markdown())
	case v.several():
		return askText(v.heading, v.form.lead())
	}
	lead, text := v.form.lead(), v.form.Fields[0].Text
	if lead == text {
		lead = ""
	}
	return append(askText(v.heading, lead), askText(v.heading, text)...)
}

func askText(heading, text string) []sdui.Node {
	said := strings.ToLower(strings.Join(strings.Fields(plain(text)), " "))
	if said == "" || strings.HasSuffix(strings.ToLower(heading), said) {
		return nil
	}
	return []sdui.Node{sdui.WithLines(sdui.Markdown(text), messageLines)}
}

func (v questionView) tapped() bool {
	_, ok := v.form.onlyChoice()
	return ok
}

func (v questionView) buttons(ids []string) []sdui.Node {
	if len(ids) == 0 {
		switch {
		case v.tapped() || !v.linked:
			return nil
		case v.mac:
			return []sdui.Node{sdui.WithClientAction(sdui.WithVariant(sdui.WithAction(sdui.Button(v.id+"/agents", lineOpen, ""), actionAgents), sdui.VariantPrimary), sdui.ClientShowChat)}
		}
		return []sdui.Node{sdui.WithVariant(sdui.WithAction(sdui.Button(v.id+"/decide", labelAnswer, ""), actionDecide), sdui.VariantPrimary)}
	}
	send := sdui.WithVariant(sdui.Button(v.id+"/send", agentsapi.AskSend, ""), sdui.VariantPrimary)
	if v.keys {
		send = sdui.WithShortcut(send, sendKey)
	}
	if !v.mac {
		return []sdui.Node{sdui.WithFill(send)}
	}
	if !v.several() {
		return []sdui.Node{send}
	}
	next := sdui.WithNext(sdui.Button(v.id+"/next", agentsapi.AskNext, ""))
	if v.keys {
		next = sdui.WithShortcut(next, nextKey)
	}
	return []sdui.Node{next, send}
}

func answerLine(node, holder string) sdui.Node {
	return sdui.WithLines(sdui.TextField(node, "", holder), answerLines)
}

func (v questionView) fields() ([]sdui.Node, []string) {
	switch {
	case v.typed():
		return []sdui.Node{answerLine(answerText(v.id), agentsapi.AskAnswer)}, []string{answerText(v.id)}
	case v.form.Elsewhere || v.inFlow():
		return nil, nil
	}
	var nodes []sdui.Node
	var ids []string
	for i, f := range v.form.Fields {
		node := answerField(v.id, i)
		if f.Kind == questionText {
			field := answerLine(node, agentsapi.AskAnswer)
			if v.several() {
				field = sdui.WithGap(sdui.VStack(sdui.Text(cmp.Or(f.heading(), agentsapi.AskAnswer)), field), answerGap/2)
			}
			nodes, ids = append(nodes, field), append(ids, node)
			continue
		}
		p := sdui.ChoiceProps{Style: "radio", Title: f.Title, Text: f.Text}
		if p.Text == "" {
			p.Title, p.Text = "", f.Title
		}
		if f.Kind == questionMulti {
			p.Style, p.Note = "check", multiNote
		}
		if v.several() {
			p.Number, p.Open, p.Change = i+1, i == 0, agentsapi.AskChange
		} else {
			p.Title, p.Text, p.Note = "", "", ""
		}
		for j, o := range f.Options {
			p.Options = append(p.Options, sdui.ChoiceOption{Value: o.Value, Label: o.Label, Description: o.Description, Shortcut: v.optionKey(j), On: slices.Contains(f.Picked, o.Value)})
		}
		ids = append(ids, node)
		if f.Other != "" {
			p.Other = &sdui.ChoiceOther{ID: otherField(v.id, i), Label: agentsapi.AskOther, Placeholder: agentsapi.AskAnswer, Shortcut: v.optionKey(len(f.Options)), On: f.Note != "", Value: f.Note}
			ids = append(ids, p.Other.ID)
		}
		nodes = append(nodes, sdui.Choice(node, p))
	}
	return nodes, ids
}

func (v questionView) optionKey(i int) string {
	if !v.keys || i >= maxOptionKeys {
		return ""
	}
	return "opt+" + strconv.Itoa(i+1)
}

func (v questionView) tapRows() ([]sdui.Node, []string) {
	f, _ := v.form.onlyChoice()
	nodes := make([]sdui.Node, 0, len(f.Options)+1)
	for i, o := range f.Options {
		icon := "circle"
		if slices.Contains(f.Picked, o.Value) {
			icon = "largecircle.fill.circle"
		}
		row := []sdui.Node{sdui.WithAction(sdui.List(answerField(v.id, 0)+"/"+strconv.Itoa(i), []sdui.Item{{ID: v.rows + strconv.Itoa(i), Label: o.Label, Icon: icon}}, ""), actionAnswerPick)}
		if o.Description != "" {
			row = append(row, sdui.MutedText(o.Description))
		}
		nodes = append(nodes, sdui.WithGap(sdui.VStack(row...), answerGap/2))
	}
	if f.Other == "" {
		return nodes, nil
	}
	other := otherField(v.id, 0)
	return append(nodes, answerLine(other, agentsapi.AskOther)), []string{other}
}

func (q *Question) formAnswers(form string, raw json.RawMessage) []FieldAnswer {
	if q == nil {
		return nil
	}
	var values map[string]any
	_ = json.Unmarshal(raw, &values)
	var out []FieldAnswer
	add := func(key string, value any) {
		if s, ok := value.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, FieldAnswer{Key: key, Value: s})
		}
	}
	for i, f := range q.Fields {
		switch v := values[answerField(form, i)].(type) {
		case []any:
			for _, one := range v {
				add(f.Key, one)
			}
		default:
			add(f.Key, v)
		}
		if f.Other != "" {
			add(f.Other, values[otherField(form, i)])
		}
	}
	return out
}

func (r Request) onCard() bool {
	return r.ExecRequest != "" && r.Form != nil && !r.Form.Elsewhere && len(r.Form.Fields) > 0
}

func (r Request) takesKeys() bool { return r.ExecRequest == "" || r.onCard() }

func (r Request) asked() string {
	h := fnv.New32a()
	h.Write([]byte(cmp.Or(r.ExecRequest, r.Ask)))
	return fmt.Sprintf("%s-%08x", r.ID, h.Sum32())
}

func (r Request) rowPrefix() string {
	return r.asked() + "/"
}

func (r Request) pickOne(form string, raw json.RawMessage) ([]FieldAnswer, error) {
	if row, err := stringValue(raw); err == nil {
		return r.pickAnswer(row)
	}
	f, ok := r.Form.onlyChoice()
	i := slices.IndexFunc(r.Form.formAnswers(form, raw), func(a FieldAnswer) bool { return a.Key == f.Key })
	if !ok || i < 0 {
		return nil, errNoCardQuestion
	}
	return r.Form.formAnswers(form, raw)[i : i+1], nil
}

func (r Request) pickAnswer(row string) ([]FieldAnswer, error) {
	f, ok := r.Form.onlyChoice()
	i, err := strconv.Atoi(strings.TrimPrefix(row, r.rowPrefix()))
	if !ok || err != nil || i < 0 || i >= len(f.Options) {
		return nil, errNoCardQuestion
	}
	return []FieldAnswer{{Key: f.Key, Value: f.Options[i].Value}}, nil
}
