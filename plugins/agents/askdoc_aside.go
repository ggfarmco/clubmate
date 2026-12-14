package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/docrender"
	"clubmate/pkg/sdui"
)

const (
	sendNote    = "note"
	sendComment = "comment"
	sendReply   = "reply"
	sendDocNote = "docNote"

	askAsideOption   = "option %q of the question %q in the ask doc %q"
	askAsideQuestion = "the question %q in the ask doc %q"
	askAsidePassage  = "this passage of the ask doc %q (%s): %q"
	askAsideBlock    = "this part of the ask doc %q (%s)"

	askSendBackParent  = "the ask doc"
	askSendBackNote    = "Note on question %d's answer"
	askSendBackReply   = "Reply to Claude's note"
	askSendBackComment = "Comment on %s"
	askSendBackDraft   = "Draft in the doc's note"
	askSendBackSaved   = "Saved in the doc at once; Claude gets it with your answers."
)

var errAskAnchor = errors.New("the ask doc has no such question, option or block")

type askTarget struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

func (a *app) askStartAside(ctx context.Context, s *session, request string, ev askEvent) error {
	an := asideAnchor{AskDoc: request, AskQ: ev.Q, Option: ev.Value, Block: ev.B, Quote: ev.Quote}
	an, err := a.askResolveAnchor(s, an)
	if err != nil {
		return err
	}
	aside, _, err := a.newAside(ctx, s, an, "")
	if err != nil {
		return err
	}
	rec := s.snapshot()
	a.setBeside(rec.Workspace, rec.ID, aside.snapshot().ID)
	return nil
}

func (a *app) askResolveAnchor(s *session, an asideAnchor) (asideAnchor, error) {
	d, err := s.askSnapshot(an.AskDoc)
	if err != nil {
		return an, err
	}
	if !d.waits() {
		return an, errAskClosed
	}
	an.Doc = d.Title
	switch {
	case an.AskQ != "":
		q, ok := d.question(an.AskQ)
		if !ok {
			return an, fmt.Errorf("%w: %s", errAskQuestion, an.AskQ)
		}
		an.Question, an.Label = q.Text, strconv.Itoa(q.Number)+" · "+q.Header
		if an.Option == "" {
			return an, nil
		}
		if n, err := strconv.Atoi(an.Option); err == nil && n >= 1 && n <= len(q.Options) {
			an.Option = q.Options[n-1].Label
		}
		if !slices.ContainsFunc(q.Options, func(o docrender.AskOption) bool { return o.Label == an.Option }) {
			return an, fmt.Errorf("%w: %s", errAskOption, an.Option)
		}
	case an.Block != "":
		if b, ok := d.block(an.Block); !ok || b.Kind == askBlockHeading {
			return an, fmt.Errorf("%w: %s", errAskBlock, an.Block)
		}
		label, _ := askBlockLabel(d, an.Block)
		an.Label = strings.Trim(label, "“”")
	default:
		return an, errAskAsideAnch
	}
	return an, nil
}

func askAsideSeed(an asideAnchor) string {
	var subject string
	switch {
	case an.Option != "":
		subject = fmt.Sprintf(askAsideOption, an.Option, an.Question, an.Doc)
	case an.AskQ != "":
		subject = fmt.Sprintf(askAsideQuestion, an.Question, an.Doc)
	case an.Quote != "":
		subject = fmt.Sprintf(askAsidePassage, an.Doc, an.Label, an.Quote)
	default:
		subject = fmt.Sprintf(askAsideBlock, an.Doc, an.Label)
	}
	return fmt.Sprintf(asideSeedText, subject)
}

func (a *app) askFirstTarget(parent *session, an asideAnchor) (askTarget, bool) {
	d, err := parent.askSnapshot(an.AskDoc)
	if err != nil || !d.waits() {
		return askTarget{}, false
	}
	switch {
	case an.AskQ != "" && an.Option != "":
		q, _ := d.question(an.AskQ)
		return askTarget{Value: sendAnswer, Label: fmt.Sprintf(sendBackAnswer, q.Number)}, true
	case an.AskQ != "":
		q, _ := d.question(an.AskQ)
		return askTarget{Value: sendNote, Label: fmt.Sprintf(askSendBackNote, q.Number)}, true
	}
	if _, reply := askBlockLabel(d, an.Block); reply {
		return askTarget{Value: sendReply, Label: askSendBackReply}, true
	}
	return askTarget{Value: sendComment, Label: fmt.Sprintf(askSendBackComment, an.Label)}, true
}

func (a *app) askSendBack(parent *session, an asideAnchor, to, text string) error {
	d, err := parent.askSnapshot(an.AskDoc)
	if err != nil {
		return err
	}
	if !d.waits() {
		return errAskClosed
	}
	first, _ := a.askFirstTarget(parent, an)
	switch {
	case to == sendDocNote:
		return parent.askLog(an.AskDoc, askEvent{Op: opDocNote, Text: text, Add: true})
	case to != first.Value:
		return errAskAsideTo
	case to == sendNote:
		return parent.askLog(an.AskDoc, askEvent{Op: opNote, Q: an.AskQ, Text: text, Add: true})
	}
	return parent.askLog(an.AskDoc, askEvent{Op: opComment, B: an.Block, Text: text, Add: true})
}

func (a *app) askPrefill(parent *session, an asideAnchor, label, note string) error {
	d, err := parent.askSnapshot(an.AskDoc)
	if err != nil {
		return err
	}
	if !d.waits() {
		return errAskClosed
	}
	return a.askPickFrom(parent, an, d, label, note)
}

func (a *app) askPickFrom(parent *session, an asideAnchor, d *askDocState, label, note string) error {
	q, ok := d.question(an.AskQ)
	if !ok {
		return errAskQuestion
	}
	i := slices.IndexFunc(q.Options, func(o docrender.AskOption) bool { return o.Label == label })
	if i < 0 {
		return errAskOption
	}
	value := strconv.Itoa(i + 1)
	if !slices.Contains(d.Answers[q.ID].Picks, value) {
		if err := parent.askLog(an.AskDoc, askEvent{Op: opPick, Q: q.ID, Value: value}); err != nil {
			return err
		}
	}
	if strings.TrimSpace(note) == "" {
		return nil
	}
	return parent.askLog(an.AskDoc, askEvent{Op: opNote, Q: q.ID, Text: note, Add: true})
}

func (a *app) askAnswerNumber(parent *session, an asideAnchor) (int, bool) {
	if an.AskQ == "" {
		return 0, false
	}
	d, err := parent.askSnapshot(an.AskDoc)
	if err != nil || !d.waits() {
		return 0, false
	}
	q, ok := d.question(an.AskQ)
	return q.Number, ok
}

func (a *app) askAsidePanel(parent *session, an asideAnchor, p *asidePanel) {
	d, err := parent.askSnapshot(an.AskDoc)
	if err != nil {
		return
	}
	p.Text = cmp.Or(an.Quote, an.Label)
	if first, ok := a.askFirstTarget(parent, an); ok {
		p.Targets, p.SendLine = askTargets(first), askSendBackSaved
	}
	q, ok := d.question(an.AskQ)
	if !ok {
		return
	}
	p.Question, p.Header, p.Text, p.Multi = q.Number, q.Header, q.Text, q.Kind == askMulti
	if i := slices.IndexFunc(q.Options, func(o docrender.AskOption) bool { return o.Label == an.Option }); i >= 0 {
		p.Option, p.Label, p.Description = i+1, q.Options[i].Label, q.Options[i].Description
	}
	p.Answer = d.waits()
}

func askTargets(first askTarget) []askTarget {
	return []askTarget{first, {Value: sendDocNote, Label: askSendBackDraft}}
}

func askSendBackOptions(first *askTarget, d sendBackDraft) []sdui.ChoiceOption {
	var options []sdui.ChoiceOption
	for _, t := range askTargets(*first) {
		options = append(options, sdui.ChoiceOption{Value: t.Value, Label: t.Label, On: d.to == t.Value})
	}
	return options
}
