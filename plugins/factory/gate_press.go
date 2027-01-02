package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

// gatePress is one press on the open gate of a card. gateAct makes it only for the request that is open now.
type gatePress struct {
	*app
	ev  pluginsdk.UIEvent
	ws  string
	id  string
	r   Request
	b   Board
	s   Step
	c   Card
	mac bool
}

type gateHandler func(p gatePress, ctx context.Context) (any, error)

func gateHandlers() map[string]gateHandler {
	return map[string]gateHandler{
		actionApprove:   gatePress.approve,
		actionAsk:       gatePress.ask,
		actionSendBack:  gatePress.sendBack,
		actionCloseEpic: gatePress.closeEpic,
		actionAskOpen:   gatePress.openAsk,
		actionBackOpen:  gatePress.openBack,
		actionStepDoc:   gatePress.stepDoc,
	}
}

// gateAct answers the open gate of the card. The request comes from the store, never from the address of the page.
func (a *app) gateAct(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, do gateHandler, mac bool) (any, error) {
	ws := ev.WorkspaceID
	r, ok := a.acceptOf(ws, c)
	named, names := a.requestOfNode(ws, ev.NodeID)
	if !ok || names && named.ID != r.ID {
		return nil, a.gateMoved(ws, ev.NodeID)
	}
	b, _ := a.store.board(ws, c.Board)
	s, _ := stepOf(b, r.Step)
	return do(gatePress{app: a, ev: ev, ws: ws, id: id, r: r, b: b, s: s, c: c, mac: mac}, ctx)
}

// gateKey takes the keys that only an open gate of the card has. The others go on to the card.
func (a *app) gateKey(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, combo string, mac bool) (out any, handled bool, err error) {
	ws, form := ev.WorkspaceID, a.form(ev.WorkspaceID, id).Kind
	r, ok := a.acceptOf(ws, c)
	if !ok {
		return nil, false, nil
	}
	b, _ := a.store.board(ws, c.Board)
	if do := gateHandlers()[gateKeyOf(combo, form)]; do != nil {
		if a.mayAnswerHere(ws, b, r) != nil && combo != keyOpenDoc {
			return nil, true, nil
		}
		out, err = a.gateAct(ctx, ev, id, c, do, mac)
		return out, true, err
	}
	if combo == reviewKey && form == "" && !a.subject(ws, b, c, r, nil).Code && len(a.stepDocs(ctx, ws, c, r.Step)) > 0 {
		return nil, true, a.openStepDoc(ctx, ev, c, r)
	}
	return nil, false, nil
}

// gateMoved says why a page that is out of date can't answer: the request of its button is decided, or the card asks something else now.
func (a *app) gateMoved(ws, node string) error {
	if r, ok := a.requestOfNode(ws, node); ok && r.Verdict != nil {
		return a.decidedWords(ws, r.Card, r.ID)
	}
	return errGateChanged
}

// stale says that the press does not carry the stamp of the page as it is now, so it can't decide.
func (p gatePress) stale() bool {
	return p.ev.Seen == "" || p.visit == nil || p.ev.Seen != p.visit.seen
}

func (p gatePress) approve(ctx context.Context) (any, error) {
	return p.answer(ctx, gateAnswerArgs{Verdict: verdictApprove})
}

// closeEpic answers the end check of an epic without the cards that it lists.
func (p gatePress) closeEpic(ctx context.Context) (any, error) {
	if !p.r.Cut.closes() {
		return nil, pluginsdk.ErrGone
	}
	return p.answer(ctx, gateAnswerArgs{Verdict: verdictClose})
}

func (p gatePress) ask(ctx context.Context) (any, error) {
	return p.answer(ctx, gateAnswerArgs{Verdict: answerAsk})
}

func (p gatePress) sendBack(ctx context.Context) (any, error) {
	list := p.returnList(p.ws, p.id, p.b, p.c, p.s.ID)
	if !p.r.goesBack(p.b, p.s) {
		return nil, errNoPlace
	}
	if !p.stale() && p.staleNote(p.ws, p.id, p.r.noteRev(), p.visit.rev) {
		return nil, p.r.Discuss.moved()
	}
	if p.mac {
		var state struct {
			Level int `json:"backLevel"`
		}
		if json.Unmarshal(p.ev.State, &state) == nil {
			list.Level = levelShown(list.Level, state.Level)
		}
	}
	to, ok := list.Of(anyValues(p.ev.Value))
	if !ok {
		return nil, errNoPlace
	}
	return p.answer(ctx, gateAnswerArgs{Verdict: verdictSendBack, Step: to.ID})
}

// answer sends args, which name the verdict and its step, with what this page showed.
func (p gatePress) answer(ctx context.Context, args gateAnswerArgs) (any, error) {
	if p.stale() {
		return nil, errGateChanged
	}
	fields := fieldsValue(p.ev.Value)
	args.Seen, args.Card, args.Request, args.Notes = p.ev.Seen, p.c.ID, p.r.ID, fields[p.id+notesNode]
	if args.Verdict == answerAsk {
		args.Run = fields[p.id+runsNode]
	} else {
		args.NoteRev = p.visit.rev
	}
	if args.Verdict == verdictApprove && isFinal(p.s) {
		args.Shown = p.visit.end
	}
	_, err := p.run(ctx, p.ev, cmdid.FactoryGateAnswer, args)
	if errors.Is(err, errRequestDecided) {
		err = p.decidedWords(p.ws, p.c.ID, p.r.ID)
	}
	if err == nil {
		err = p.closeAnswered(ctx, args.Verdict)
	}
	if err != nil || p.mac {
		return nil, err
	}
	return gateAnswered(p.r, Verdict{Kind: args.Verdict, To: args.Step}.ownStep(p.b, p.s.ID), p.b), nil
}

func (p gatePress) closeAnswered(ctx context.Context, verdict string) error {
	switch verdict {
	case answerAsk:
		return p.endDialog(ctx, p.ws, p.id, formAsk, p.mac)
	case verdictSendBack:
		return p.endDialog(ctx, p.ws, p.id, formBack, p.mac)
	}
	return p.shutForm(ctx)
}

func (p gatePress) openAsk(ctx context.Context) (any, error) {
	if shutsDialog(p.ev) {
		return nil, p.endDialog(ctx, p.ws, p.id, formAsk, p.mac)
	}
	p.setForm(p.ws, p.id, pageForm{Kind: formAsk})
	return nil, p.focusNotes(ctx)
}

func (p gatePress) openBack(ctx context.Context) (any, error) {
	if shutsDialog(p.ev) {
		return nil, p.endDialog(ctx, p.ws, p.id, formBack, p.mac)
	}
	if !p.r.goesBack(p.b, p.s) {
		return nil, nil
	}
	p.setForm(p.ws, p.id, p.backForm(p.ws, p.b, p.c, p.r.ID))
	return nil, p.focusNotes(ctx)
}

func (p gatePress) stepDoc(ctx context.Context) (any, error) {
	return nil, p.openStepDoc(ctx, p.ev, p.c, p.r)
}

func (p gatePress) focusNotes(ctx context.Context) error {
	if !p.mac {
		return nil
	}
	return p.focusNode(ctx, p.ws, p.id, strings.TrimPrefix(notesNode, "/"))
}

func (p gatePress) shutForm(ctx context.Context) error {
	open := p.form(p.ws, p.id).Kind != ""
	p.setForm(p.ws, p.id, pageForm{})
	if !p.mac || !open {
		return nil
	}
	return p.focusKeys(ctx, p.ws, p.id)
}

func gateAnswered(r Request, v Verdict, b Board) any {
	word := ""
	if r.Cut != nil {
		_, word = r.Cut.answered(v.Kind)
	}
	switch v.Kind {
	case verdictApprove:
		word = cmp.Or(word, "Approved")
	case verdictClose:
		if word == "" {
			return nil
		}
	case verdictRevise:
		word = "Sent for another pass"
	case verdictSendBack:
		word = "Sent back to " + titleOfStep(b, v.To)
	default:
		return nil
	}
	return agentsapi.Answered(agentsapi.CardNeedKey(r.ID), word)
}

func titleOfStep(b Board, step string) string {
	s, _ := stepOf(b, step)
	return cmp.Or(s.Title, step)
}

func (a *app) requestOfNode(ws, node string) (Request, bool) {
	r, ok := a.store.request(ws, node[strings.LastIndexByte(node, '/')+1:])
	return r, ok && r.Kind == requestGate
}

func (a *app) decidedWords(ws, card, request string) error {
	r, _ := a.store.request(ws, request)
	c, ok := a.store.card(ws, card)
	if !ok || r.Verdict == nil || r.answerWord() == "" {
		return errRequestDecided
	}
	who := a.whoName(ws, r.Verdict.By)
	return fmt.Errorf("#%d is already decided: %s chose %s", c.Number, who, r.answerWord())
}
