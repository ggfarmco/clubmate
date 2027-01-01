package codex

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/agent/acpconn"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/internal/agentsapi"
)

const (
	askUser = "item/tool/requestUserInput"
	askMCP  = "mcpServer/elicitation/request"

	// What codex-acp makes of the questions of Codex.
	acpMessage = "Codex needs your input to continue."
	// acpGoesOn is the message of a question that does not stop the turn.
	acpGoesOn  = "Codex keeps working while you answer. Your answer continues the conversation."
	acpNote    = "_note"
	noneOfThem = "None of the above"

	deliveryLater = "async"
	laterTool     = "request_user_input_async"
	laterStart    = "<send_user_message_question_reply>"
	laterEnd      = "</send_user_message_question_reply>"
	laterMax      = 512
	noAnswer      = "The user did not answer this question. Go on without the answer."
)

type question struct {
	ID       string           `json:"id"`
	Header   string           `json:"header"`
	Question string           `json:"question"`
	IsOther  bool             `json:"isOther"`
	Options  []questionOption `json:"options"`
}

type questionOption struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

type userInputParams struct {
	ThreadID  string     `json:"threadId"`
	ItemID    string     `json:"itemId"`
	Questions []question `json:"questions"`
	// Timeout is how long Codex waits for the answer. Without it, it waits for good.
	Timeout int `json:"autoResolutionMs"`
}

type mcpParams struct {
	ThreadID      string          `json:"threadId"`
	Server        string          `json:"serverName"`
	Mode          string          `json:"mode"`
	Message       string          `json:"message"`
	Schema        json.RawMessage `json:"requestedSchema"`
	URL           string          `json:"url"`
	ElicitationID string          `json:"elicitationId"`
	Meta          mcpMeta         `json:"_meta"`
}

// Request gets each question of the process in a goroutine of its own, after the events that came before it.
func (c *server) Request(ctx context.Context, id, method string, raw json.RawMessage) (any, error) {
	switch method {
	case askCommand, askFileChange, askPermissions:
		var p approvalParams
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		c.mu.Lock()
		thread, it := c.journal.name(p.ThreadID), item{}
		if open := c.journal.items[p.ItemID]; open != nil {
			it = open.item
		}
		c.mu.Unlock()
		return c.permit(ctx, id, thread, permissionOf(method, p, it))
	case askUser:
		var p userInputParams
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		if p.Timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, time.Duration(p.Timeout)*time.Millisecond)
			defer cancel()
		}
		q := formOf(p.Questions, harness.Question{ID: id, SessionID: c.named(p.ThreadID), ToolCallID: p.ItemID})
		return userInputReply(p.Questions, c.events.Ask(ctx, q.SessionID, q)), nil
	case askMCP:
		var p mcpParams
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		return c.elicit(ctx, id, p)
	}
	fmt.Fprintf(os.Stderr, "agents: codex: refused the unknown request %s\n", method)
	return nil, acp.MethodNotFound(method)
}

func (c *server) permit(ctx context.Context, id, thread string, p permission) (any, error) {
	r, err := p.request(id, thread)
	if err != nil {
		return nil, err
	}
	return p.reply(c.events.Permission(ctx, thread, r)), nil
}

// elicit takes a request that an MCP server caused. Only the mark of Codex makes it a permission; all else is a question of the server.
func (c *server) elicit(ctx context.Context, id string, p mcpParams) (any, error) {
	c.mu.Lock()
	thread, call := c.journal.name(p.ThreadID), c.journal.runs(p.Server, p.Meta.Tool, p.Meta.Params)
	c.mu.Unlock()
	if p.Meta.Kind == mcpApproval {
		return c.permit(ctx, id, thread, mcpPermission(cmp.Or(call, "mcp-approval-"+id), p.Server, p.Meta))
	}
	q := harness.Question{ID: id, SessionID: thread, ToolCallID: call, Mode: p.Mode, Message: p.Message}
	switch p.Mode {
	case harness.QuestionURL:
		q.URL, q.ElicitationID = p.URL, p.ElicitationID
	case harness.QuestionForm:
		q.RequestedSchema = titled(p.Schema)
	default:
		return mcpReply{Action: harness.AnswerCancel}, nil
	}
	a := c.events.Ask(ctx, thread, q)
	out := mcpReply{Action: a.Action}
	if a.Action == harness.AnswerAccept && p.Mode == harness.QuestionForm {
		out.Content = map[string]any{}
		maps.Copy(out.Content, a.Content)
	}
	return out, nil
}

func (c *server) named(thread string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.journal.name(thread)
}

type field struct {
	Type        string        `json:"type"`
	Title       string        `json:"title,omitempty"`
	Description string        `json:"description,omitempty"`
	OneOf       []titledValue `json:"oneOf,omitempty"`
}

type titledValue struct {
	Const       string `json:"const"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

// formOf fills in the form of a question. The message says what is asked, since the list and the record of the answer show only the message.
func formOf(questions []question, q harness.Question) harness.Question {
	q.Mode, q.Message, q.RequestedSchema = harness.QuestionForm, agentsapi.AskSeveral, questionSchema(questions)
	if len(questions) == 1 {
		q.Message = questions[0].text()
	}
	return q
}

func (q question) text() string { return cmp.Or(q.Question, q.Header) }

// ownAnswer is true for a choice that also takes the user's own words.
func (q question) ownAnswer() bool { return q.IsOther && len(q.Options) > 0 }

// questionSchema makes one field for each question, in their order, and a text field after a choice that takes other answers.
func questionSchema(questions []question) json.RawMessage {
	var props bytes.Buffer
	required := []string{}
	add := func(name string, f field) {
		if props.Len() > 0 {
			props.WriteByte(',')
		}
		raw, _ := json.Marshal(f)
		props.Write(quoted(name))
		props.WriteByte(':')
		props.Write(raw)
	}
	for _, q := range questions {
		f := field{Type: "string", Title: q.Header, Description: q.text()}
		if len(q.Options) == 0 {
			// The description of a text field is only its placeholder.
			f = field{Type: "string", Title: q.text()}
			if len(questions) == 1 {
				f.Title = cmp.Or(q.Header, agentsapi.AskAnswer)
			}
		}
		for _, o := range q.Options {
			f.OneOf = append(f.OneOf, titledValue{o.Label, o.Label, o.Description})
		}
		add(q.ID, f)
		if q.ownAnswer() {
			add(q.ID+harness.OwnAnswerSuffix, field{Type: "string", Title: agentsapi.AskAnswer})
			continue
		}
		required = append(required, q.ID)
	}
	raw, _ := json.Marshal(struct {
		Type       string          `json:"type"`
		Properties json.RawMessage `json:"properties"`
		Required   []string        `json:"required"`
	}{"object", json.RawMessage("{" + props.String() + "}"), required})
	return raw
}

type userAnswers struct {
	Answers map[string]userAnswer `json:"answers"`
}

type userAnswer struct {
	Answers []string `json:"answers"`
}

func userInputReply(questions []question, a harness.Answer) userAnswers {
	out := userAnswers{Answers: map[string]userAnswer{}}
	if a.Action != harness.AnswerAccept {
		return out
	}
	for _, q := range questions {
		value, note := words(a, q.ID), words(a, q.ID+harness.OwnAnswerSuffix)
		if value == "" && note == "" {
			continue
		}
		answers := []string{cmp.Or(value, noneOfThem)}
		if note != "" {
			answers = append(answers, "user_note: "+note)
		}
		out.Answers[q.ID] = userAnswer{answers}
	}
	return out
}

func words(a harness.Answer, key string) string {
	s, _ := a.Content[key].(string)
	return strings.TrimSpace(s)
}

// titled turns the old enumNames of a form into the choices with titles that the plugin knows. The order of the fields stays.
func titled(schema json.RawMessage) json.RawMessage {
	var outer map[string]json.RawMessage
	if !bytes.Contains(schema, []byte(`"enumNames"`)) || json.Unmarshal(schema, &outer) != nil {
		return schema
	}
	props := []byte{'{'}
	if !eachField(outer["properties"], func(name string, prop json.RawMessage) {
		if len(props) > 1 {
			props = append(props, ',')
		}
		props = append(append(append(props, quoted(name)...), ':'), titledField(prop)...)
	}) {
		return schema
	}
	outer["properties"] = append(props, '}')
	out, err := json.Marshal(outer)
	if err != nil {
		return schema
	}
	return out
}

// eachField goes through the fields of a form in their order. It reports false for a form that it cannot read.
func eachField(props json.RawMessage, visit func(name string, prop json.RawMessage)) bool {
	dec := json.NewDecoder(bytes.NewReader(props))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return false
	}
	for dec.More() {
		name, err := dec.Token()
		var prop json.RawMessage
		if err != nil || dec.Decode(&prop) != nil {
			return false
		}
		key, _ := name.(string)
		visit(key, prop)
	}
	return true
}

func titledField(raw json.RawMessage) json.RawMessage {
	var f map[string]json.RawMessage
	var values, names []string
	if json.Unmarshal(raw, &f) != nil || json.Unmarshal(f["enum"], &values) != nil || json.Unmarshal(f["enumNames"], &names) != nil {
		return raw
	}
	choices := make([]titledValue, 0, len(values))
	for i, v := range values {
		name := v
		if i < len(names) {
			name = names[i]
		}
		choices = append(choices, titledValue{Const: v, Title: name})
	}
	delete(f, "enum")
	delete(f, "enumNames")
	f["oneOf"], _ = json.Marshal(choices)
	out, err := json.Marshal(f)
	if err != nil {
		return raw
	}
	return out
}

func connectACP(s harness.Stream, ev harness.Events) harness.Conn {
	return acpconn.New(s, acpEvents{ev})
}

// acpEvents gives a question that came through codex-acp the same form as on the direct route. codex-acp puts the question in the title, where the user does not see it.
type acpEvents struct{ harness.Events }

func (e acpEvents) Ask(ctx context.Context, thread string, q harness.Question) harness.Answer {
	questions := acpQuestions(q)
	if len(questions) == 0 {
		return e.Events.Ask(ctx, thread, q)
	}
	q.Record = nil
	a := e.Events.Ask(ctx, thread, formOf(questions, q))
	content := map[string]any{}
	for _, q := range questions {
		value, note := words(a, q.ID), words(a, q.ID+harness.OwnAnswerSuffix)
		if note != "" {
			content[q.ID+acpNote], value = note, cmp.Or(value, noneOfThem)
		}
		if value != "" {
			content[q.ID] = value
		}
	}
	a.Content = content
	return a
}

// acpQuestions reads the questions back from the form of codex-acp. The form of an MCP server gives none.
func acpQuestions(q harness.Question) []question {
	var schema struct {
		Properties json.RawMessage `json:"properties"`
	}
	if q.Mode != harness.QuestionForm || q.Message != acpMessage && q.Message != acpGoesOn || json.Unmarshal(q.RequestedSchema, &schema) != nil {
		return nil
	}
	var out []question
	if !eachField(schema.Properties, func(name string, prop json.RawMessage) {
		if n := len(out); n > 0 && name == out[n-1].ID+acpNote {
			out[n-1].IsOther = true
			return
		}
		var f field
		_ = json.Unmarshal(prop, &f)
		next := question{ID: name, Header: f.Description, Question: f.Title}
		for _, o := range f.OneOf {
			if o.Const != noneOfThem {
				next.Options = append(next.Options, questionOption{Label: o.Const, Description: o.Description})
			}
		}
		out = append(out, next)
	}) {
		return nil
	}
	return out
}

// laterQuestion is what a new model asks with a message: Codex sends no request and waits for a prompt with the answer.
type laterQuestion struct {
	Title   string   `json:"title"`
	Options []string `json:"options"`
}

func laterQuestions(list []laterQuestion) []question {
	out := make([]question, 0, len(list))
	for i, q := range list {
		next := question{ID: "question_" + strconv.Itoa(i), Question: q.Title, IsOther: true}
		for _, o := range q.Options {
			next.Options = append(next.Options, questionOption{Label: o})
		}
		out = append(out, next)
	}
	return out
}

type laterReply struct {
	Answer   string `json:"answer"`
	Question string `json:"question"`
	ItemID   string `json:"questionItemId"`
}

// laterPrompt is the prompt in which Codex finds the answers to the questions of a message.
func laterPrompt(message string, questions []question, a harness.Answer) string {
	replies := make([]laterReply, 0, len(questions))
	for i, q := range questions {
		value, note := words(a, q.ID), words(a, q.ID+harness.OwnAnswerSuffix)
		switch {
		case a.Action != harness.AnswerAccept || value == "" && note == "":
			value = noAnswer
		case value == "":
			value = note
		case note != "":
			value += "\n" + note
		}
		title := []rune(strings.NewReplacer("\r", " ", "\n", " ").Replace(q.Question))
		id, _ := json.Marshal([]any{laterTool, message, i})
		replies = append(replies, laterReply{Answer: value, Question: string(title[:min(len(title), laterMax)]), ItemID: string(id)})
	}
	raw, _ := json.Marshal(replies)
	return laterStart + "\n" + string(raw) + "\n" + laterEnd
}

// later is the open questions of one thread that Codex does not wait for with a request.
type later struct {
	ctx    context.Context
	cancel context.CancelFunc
	open   int
	// prompts are the answers that came after the end of the turn.
	prompts []userInput
	// moved closes when an answer arrives.
	moved chan struct{}
}

func (l *later) waits() bool { return l != nil && (l.open > 0 || len(l.prompts) > 0) }

// askLater asks the user while the turn goes on.
func (c *server) askLater(thread string, it item) {
	questions := laterQuestions(it.Questions)
	c.mu.Lock()
	l := c.later[thread]
	if l == nil {
		l = &later{moved: make(chan struct{})}
		l.ctx, l.cancel = context.WithCancel(c.ctx)
		c.later[thread] = l
	}
	l.open++
	name := c.journal.name(thread)
	c.mu.Unlock()
	go func() {
		q := formOf(questions, harness.Question{ID: laterTool + ":" + it.ID, SessionID: name})
		a := c.events.Ask(l.ctx, name, q)
		text := ""
		if l.ctx.Err() == nil {
			text = laterPrompt(it.ID, questions, a)
			if end, _ := c.Steer(l.ctx, thread, harness.Prompt{Blocks: []harness.ContentBlock{{Type: "text", Text: text}}}); end != harness.SteerRefused {
				text = ""
			}
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		l.open--
		// A question that nobody took does not start the agent again.
		if text != "" && a.Action != harness.AnswerCancel {
			l.prompts = append(l.prompts, textInput(text))
		}
		close(l.moved)
		l.moved = make(chan struct{})
	}()
}

// answersOf waits for the open questions of a thread whose turn has ended. With no answers the agent has nothing to go on with, and stopped says that the user stopped it.
func (c *server) answersOf(ctx context.Context, thread string) (answers []userInput, stopped bool) {
	for {
		c.mu.Lock()
		l := c.later[thread]
		if l == nil {
			c.mu.Unlock()
			return nil, false
		}
		if l.ctx.Err() != nil {
			c.mu.Unlock()
			return nil, c.ctx.Err() == nil
		}
		if l.open == 0 {
			answers, l.prompts = l.prompts, nil
			c.mu.Unlock()
			return answers, false
		}
		moved := l.moved
		c.mu.Unlock()
		select {
		case <-moved:
		case <-l.ctx.Done():
		case <-ctx.Done():
			return nil, true
		}
	}
}

// dropQuestions takes the open questions of a thread back. A prompt that waits for them ends.
func (c *server) dropQuestions(thread string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if l := c.later[thread]; l != nil {
		l.cancel()
	}
}

func (c *server) forgetQuestions(thread string) {
	c.dropQuestions(thread)
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.later, thread)
}

func isLater(it item) bool {
	return it.Type == "agentMessage" && it.Delivery == deliveryLater && slices.ContainsFunc(it.Questions, func(q laterQuestion) bool { return q.Title != "" })
}
