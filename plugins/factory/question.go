package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/sdui"
)

const (
	questionChoice = "choice"
	questionMulti  = "multi"
	questionText   = "text"
	sendKey        = "cmd+return"
	maxOptionKeys  = 9
	otherSuffix    = "_custom"

	actionAnswerPick = "answerPick"

	messageLines     = 6
	answerGap        = 10
	defaultOther     = "Other…"
	defaultAnswer    = "Your answer"
	defaultSend      = "Send"
	threadNoteHolder = "Write to the thread; this does not answer the question"
)

var errAnswerFields = errors.New("invalid_params: answers must name fields of the open question, each with a value")

type Question struct {
	Text      string          `json:"text"`
	Fields    []QuestionField `json:"fields,omitempty"`
	Elsewhere bool            `json:"elsewhere,omitempty"`
	Labels    *QuestionLabels `json:"labels,omitempty"`
}

type QuestionField struct {
	Key     string           `json:"key"`
	Kind    string           `json:"kind"`
	Title   string           `json:"title,omitempty"`
	Text    string           `json:"text,omitempty"`
	Options []QuestionOption `json:"options,omitempty"`
	Other   string           `json:"other,omitempty"`
}

type QuestionOption struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type QuestionLabels struct {
	Other  string `json:"other,omitempty"`
	Answer string `json:"answer,omitempty"`
	Send   string `json:"send,omitempty"`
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

type elicitationForm struct {
	Message string          `json:"message"`
	URL     string          `json:"url"`
	Labels  *QuestionLabels `json:"labels"`
	Fields  []struct {
		Key         string           `json:"key"`
		Type        string           `json:"type"`
		Title       string           `json:"title"`
		Description string           `json:"description"`
		Options     []QuestionOption `json:"options"`
	} `json:"fields"`
}

func (f elicitationForm) question() *Question {
	q := &Question{Text: f.Message, Labels: f.Labels, Elsewhere: f.URL != ""}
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

func (q Question) markdown() string {
	parts := []string{q.Text}
	for _, f := range q.Fields {
		if len(q.Fields) > 1 || f.Text != "" {
			parts = append(parts, "**"+cmp.Or(f.heading(), f.Key)+"**")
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

func (q *Question) labels() QuestionLabels {
	l := QuestionLabels{}
	if q != nil && q.Labels != nil {
		l = *q.Labels
	}
	return QuestionLabels{Other: cmp.Or(l.Other, defaultOther), Answer: cmp.Or(l.Answer, defaultAnswer), Send: cmp.Or(l.Send, defaultSend)}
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
	id     string
	rows   string
	who    string
	clock  string
	ask    string
	form   *Question
	linked bool
	mac    bool
	keys   bool
}

func (v questionView) node() sdui.Node {
	head := sdui.StrongText(v.who + " waits for your answer")
	if v.clock != "" {
		head = sdui.VStack(head, sdui.MutedText(v.clock))
	}
	children := append([]sdui.Node{head}, v.words()...)
	fields, ids := v.fields()
	children = append(children, fields...)
	var buttons []sdui.Node
	if len(ids) > 0 {
		send := sdui.WithVariant(sdui.Button(v.id+"/send", v.form.labels().Send, "paperplane"), sdui.VariantPrimary)
		if v.keys {
			send = sdui.WithShortcut(send, sendKey)
		}
		buttons = append(buttons, send)
	}
	if v.linked {
		variant := sdui.VariantGhost
		if len(ids) == 0 {
			variant = sdui.VariantPrimary
		}
		buttons = append(buttons, sdui.WithVariant(sdui.WithAction(sdui.Button(v.id+"/agents", "Open in Agents", "sparkles"), actionAgents), variant))
	}
	if len(buttons) > 0 {
		children = append(children, sdui.HStack(buttons...))
	}
	node := sdui.WithAction(sdui.Form(v.id, sdui.Card("warning", "questionmark.bubble", children...)), actionAnswer)
	if v.keys {
		node = sdui.WithDock(node)
	}
	if len(ids) > 0 {
		node = sdui.WithNeedsAny(node, ids)
	}
	return node
}

func (v questionView) words() []sdui.Node {
	ask := cmp.Or(v.ask, "The step asks you")
	switch {
	case v.form == nil:
		return []sdui.Node{sdui.Markdown(ask)}
	case len(v.form.Fields) == 0 && !v.form.Elsewhere:
		if strings.TrimSpace(v.form.Text) == strings.TrimSpace(ask) {
			return []sdui.Node{sdui.Markdown(ask)}
		}
		return []sdui.Node{sdui.Markdown("**" + ask + "**"), sdui.WithLines(sdui.Markdown(v.form.Text), messageLines)}
	case v.form.Elsewhere || !v.mac && !v.tapped():
		return []sdui.Node{sdui.Markdown(v.form.markdown())}
	}
	return []sdui.Node{sdui.Markdown(v.form.Text)}
}

func (v questionView) tapped() bool {
	_, ok := v.form.onlyChoice()
	return ok
}

func (v questionView) fields() ([]sdui.Node, []string) {
	l := v.form.labels()
	text := func(node, holder string) sdui.Node { return sdui.WithLines(sdui.TextField(node, "", holder), 3) }
	switch {
	case v.form == nil || len(v.form.Fields) == 0 && !v.form.Elsewhere:
		return []sdui.Node{text(answerText(v.id), l.Answer)}, []string{answerText(v.id)}
	case v.form.Elsewhere || !v.mac && !v.tapped():
		return nil, nil
	case !v.mac:
		return v.tapRows(l, text)
	}
	var nodes []sdui.Node
	var ids []string
	for i, f := range v.form.Fields {
		node := answerField(v.id, i)
		ids = append(ids, node)
		if f.Kind == questionText {
			nodes = append(nodes, sdui.WithGap(sdui.VStack(sdui.Text(cmp.Or(f.heading(), l.Answer)), text(node, l.Answer)), answerGap/2))
			continue
		}
		p := sdui.ChoiceProps{Style: "radio", Title: f.Title, Text: f.Text}
		if p.Text == "" {
			p.Title, p.Text = "", f.Title
		}
		if f.Kind == questionMulti {
			p.Style = "check"
		}
		if len(v.form.Fields) > 1 {
			p.Number, p.Open = i+1, i == 0
		}
		for j, o := range f.Options {
			p.Options = append(p.Options, sdui.ChoiceOption{Value: o.Value, Label: o.Label, Description: o.Description, Shortcut: v.optionKey(j)})
		}
		if f.Other != "" {
			p.Other = &sdui.ChoiceOther{ID: otherField(v.id, i), Label: l.Other, Placeholder: l.Answer, Shortcut: v.optionKey(len(f.Options))}
			ids = append(ids, p.Other.ID)
		}
		nodes = append(nodes, sdui.Choice(node, p))
	}
	return nodes, ids
}

func (v questionView) optionKey(i int) string {
	if !v.keys || !v.tapped() || i >= maxOptionKeys {
		return ""
	}
	return "opt+" + strconv.Itoa(i+1)
}

func (v questionView) tapRows(l QuestionLabels, text func(node, holder string) sdui.Node) ([]sdui.Node, []string) {
	f, _ := v.form.onlyChoice()
	nodes := make([]sdui.Node, 0, len(f.Options)+1)
	for i, o := range f.Options {
		row := []sdui.Node{sdui.WithAction(sdui.List(answerField(v.id, 0)+"/"+strconv.Itoa(i), []sdui.Item{{ID: v.rows + strconv.Itoa(i), Label: o.Label, Icon: "circle"}}, ""), actionAnswerPick)}
		if o.Description != "" {
			row = append(row, sdui.MutedText(o.Description))
		}
		nodes = append(nodes, sdui.WithGap(sdui.VStack(row...), answerGap/2))
	}
	if f.Other == "" {
		return nodes, nil
	}
	other := otherField(v.id, 0)
	return append(nodes, text(other, l.Other)), []string{other}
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

func (r Request) rowPrefix() string {
	return r.ID + "/"
}

func (r Request) pickAnswer(row string) ([]FieldAnswer, error) {
	f, ok := r.Form.onlyChoice()
	i, err := strconv.Atoi(strings.TrimPrefix(row, r.rowPrefix()))
	if !ok || err != nil || i < 0 || i >= len(f.Options) {
		return nil, errNoCardQuestion
	}
	return []FieldAnswer{{Key: f.Key, Value: f.Options[i].Value}}, nil
}
