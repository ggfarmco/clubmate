package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

// gatePress is one press on the page of an open gate. gateAct makes it only after the page still shows this card and this request.
type gatePress struct {
	*app
	ev      pluginsdk.UIEvent
	ws, id  string
	request string
	b       Board
	s       Step
	c       Card
	mac     bool
}

type gateHandler func(p gatePress, ctx context.Context) (any, error)

func gateHandlers() map[string]gateHandler {
	return map[string]gateHandler{
		actionApprove:     gatePress.approve,
		actionAsk:         gatePress.ask,
		actionSendBack:    gatePress.sendBack,
		actionDiscussOpen: gatePress.discuss,
		actionDiscuss:     gatePress.discuss,
		actionTalkOpen:    gatePress.discuss,
		actionAskAgain:    gatePress.askRun,
		actionAskOther:    gatePress.askRun,
		actionAskRun:      gatePress.askRun,
		actionAllTalk:     gatePress.allTalk,
		actionAskOpen:     gatePress.openAsk,
		actionBackOpen:    gatePress.openBack,
		actionMoreRows:    gatePress.moreRows,
		actionCloseForm:   gatePress.closeForm,
		actionEntry:       gatePress.entry,
		actionGateCard:    gatePress.openCard,
		actionPersonBack:  gatePress.backFromPerson,
		actionStepDoc:     gatePress.stepDoc,
		actionSeatOpen:    gatePress.seat,
		actionSeatAct:     gatePress.seat,
		actionWithout:     gatePress.without,
		actionReview:      gatePress.review,
		actionReviewPick:  gatePress.reviewPick,
	}
}

func gateKeyHandlers() map[gateMove]gateHandler {
	return map[gateMove]gateHandler{
		gateMoveNewCard: gatePress.newCard,
		gateMoveAskPost: gatePress.askPost,
		gateMoveShut:    gatePress.closeForm,
		gateMoveLeave:   gatePress.leave,
		gateMoveRow:     gatePress.moveRow,
	}
}

func (a *app) gateAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	b, s, _, picked, ok := a.gateOf(ws, ref)
	if !ok {
		return nil, errNoOpenGate
	}
	want, request := ev.Params[paramCard], ev.Params["request"]
	if want == "" || request == "" || a.visit == nil {
		return nil, pluginsdk.ErrGone
	}
	current, ok := a.openGateOf(ws, picked)
	if picked.ID != want || !ok || current.ID != request {
		if ev.Action == actionGateCard {
			return a.show(ctx, ws, a.cardTarget(ws, want), mac)
		}
		return nil, pluginsdk.ErrGone
	}
	if named, ok := a.requestOfNode(ws, ev.NodeID); ok && named.ID != request {
		return nil, pluginsdk.ErrGone
	}
	p := gatePress{app: a, ev: ev, ws: ws, id: id, request: request, b: b, s: s, c: picked, mac: mac}
	if ev.Action == actionKey {
		return p.key(ctx)
	}
	return p.act(ctx, ev.Action)
}

func (p gatePress) key(ctx context.Context) (any, error) {
	combo, err := stringValue(p.ev.Value)
	if err != nil {
		return nil, err
	}
	k := gateKeyOf(combo, p.form(p.ws, p.id).Kind, p.mac)
	if k.Action != "" {
		return p.act(ctx, k.Action)
	}
	if do := gateKeyHandlers()[k.Move]; do != nil {
		return do(p, ctx)
	}
	return nil, nil
}

func (p gatePress) act(ctx context.Context, action string) (any, error) {
	if answersGate(action) && (p.ev.Seen == "" || p.ev.Seen != p.visit.seen) {
		return nil, errGateChanged
	}
	do := gateHandlers()[action]
	if do == nil {
		return nil, errors.New("unknown action " + action)
	}
	return do(p, ctx)
}

func (p gatePress) approve(ctx context.Context) (any, error) {
	return p.answer(ctx, gateAnswerArgs{Verdict: verdictApprove})
}

func (p gatePress) ask(ctx context.Context) (any, error) {
	return p.answer(ctx, gateAnswerArgs{Verdict: answerAsk})
}

func (p gatePress) sendBack(ctx context.Context) (any, error) {
	list := p.returnList(p.ws, p.id, p.b, p.c, p.s.ID)
	r, _ := p.store.request(p.ws, p.request)
	if p.staleNote(p.ws, p.id, r.noteRev(), p.visit.rev) {
		return nil, r.Discuss.moved()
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
	fields := fieldsValue(p.ev.Value)
	args.Seen, args.Card, args.Request, args.Notes = p.ev.Seen, p.c.ID, p.request, fields[p.id+notesNode]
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
		err = p.decidedWords(p.ws, p.c.ID, p.request)
	}
	if err == nil {
		err = p.closeAnswered(ctx, args.Verdict)
	}
	if err != nil || p.mac {
		return nil, err
	}
	return gateAnswered(p.request, Verdict{Kind: args.Verdict, To: args.Step}.ownStep(p.b, p.s.ID), p.b), nil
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

func (p gatePress) discuss(ctx context.Context) (any, error) {
	action := p.ev.Action
	if action == actionKey {
		action = actionDiscussOpen
	}
	return p.discussAct(ctx, p.ev, p.id, p.c, action, p.mac)
}

func (p gatePress) askRun(ctx context.Context) (any, error) {
	if r, _ := p.store.request(p.ws, p.request); r.Verdict != nil {
		return nil, p.decidedWords(p.ws, p.c.ID, p.request)
	}
	return p.askAct(ctx, p.ev, p.id, p.b, p.c, p.request)
}

func (p gatePress) allTalk(context.Context) (any, error) {
	p.setForm(p.ws, p.id+entryKey+actionAllTalk, pageForm{Kind: formPick, Step: p.request})
	return nil, nil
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
	if !goesBack(p.b, p.s) {
		return nil, nil
	}
	p.setForm(p.ws, p.id, p.backForm(p.ws, p.b, p.c, p.request))
	return nil, p.focusNotes(ctx)
}

func (p gatePress) moreRows(context.Context) (any, error) {
	row, err := stringValue(p.ev.Value)
	if err != nil {
		return nil, err
	}
	if card, _, ok := strings.Cut(row, "/"); ok && card == p.c.ID {
		p.fold(summaryFold(p.id, row, p.mac))
	}
	return nil, nil
}

func (p gatePress) closeForm(context.Context) (any, error) {
	p.setForm(p.ws, p.id, pageForm{})
	return nil, nil
}

func (p gatePress) entry(ctx context.Context) (any, error) {
	entry, err := stringValue(p.ev.Value)
	if err != nil {
		return nil, err
	}
	entries := p.tl.list(p.ws, p.c.ID, 0, p.tl.count(p.ws, p.c.ID))
	i := slices.IndexFunc(entries, func(e Entry) bool { return e.ID == entry })
	if i < 0 {
		return nil, nil
	}
	switch e := entries[i]; {
	case e.Kind == entryPost:
		p.toggleEntry(p.ws, p.id, entry)
	case e.Kind == entryRetro && e.Run != "":
		return p.openEntry(ctx, p.ev, p.c, entry, p.mac)
	}
	return nil, nil
}

func (p gatePress) openCard(ctx context.Context) (any, error) {
	return p.show(ctx, p.ws, cardPage(p.c.ID), p.mac)
}

func (p gatePress) backFromPerson(ctx context.Context) (any, error) {
	return nil, p.personBack(ctx, p.ws, p.id, p.ev.NodeID, p.c)
}

func (p gatePress) stepDoc(ctx context.Context) (any, error) {
	return nil, p.openStepDoc(ctx, p.ev, p.c, p.s.ID)
}

func (p gatePress) seat(ctx context.Context) (any, error) {
	return p.opinionsAct(ctx, p.ev, p.id, p.c, p.mac)
}

func (p gatePress) without(ctx context.Context) (any, error) {
	return nil, p.withoutNow(ctx, p.ev, p.id, p.c)
}

func (p gatePress) review(ctx context.Context) (any, error) {
	return nil, p.toggleReview(ctx, p.ev, p.id, p.c, p.mac)
}

func (p gatePress) reviewPick(ctx context.Context) (any, error) {
	return nil, p.pickReview(ctx, p.ev, p.id, p.c)
}

func (p gatePress) newCard(ctx context.Context) (any, error) {
	return p.show(ctx, p.ws, pageIdea, p.mac)
}

func (p gatePress) askPost(ctx context.Context) (any, error) {
	return p.askKey(ctx, p.ev, p.id, p.b, p.c, p.request)
}

func (p gatePress) leave(ctx context.Context) (any, error) {
	return p.goBack(ctx, p.ws, p.id)
}

// moveRow gives a key to the open list of reviews first, then to the votes of the experts.
func (p gatePress) moveRow(ctx context.Context) (any, error) {
	combo, err := stringValue(p.ev.Value)
	if err != nil {
		return nil, err
	}
	if handled, err := p.reviewListKey(ctx, p.ev, p.id, p.c, combo, p.mac); handled {
		return nil, err
	}
	if p.gateVoters(p.ws, p.id, p.b, p.c, p.mac).k == nil {
		return nil, nil
	}
	out, _, err := p.opinionsKey(ctx, p.ev, p.id, p.c, combo, p.mac)
	return out, err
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

func gateAnswered(request string, v Verdict, b Board) any {
	word := ""
	switch v.Kind {
	case verdictApprove:
		word = "Approved"
	case verdictRevise:
		word = "Sent for another pass"
	case verdictSendBack:
		word = "Sent back to " + titleOfStep(b, v.To)
	default:
		return nil
	}
	return map[string]any{"answered": map[string]string{"key": agentsapi.CardNeedKey(request), "word": word}}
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
	if !ok || r.Verdict == nil || verdictWords[r.Verdict.Kind] == "" {
		return errRequestDecided
	}
	who := a.whoName(ws, r.Verdict.By)
	return fmt.Errorf("#%d is already decided: %s chose %s", c.Number, who, verdictWords[r.Verdict.Kind])
}
