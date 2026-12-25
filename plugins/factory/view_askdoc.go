package main

import (
	"cmp"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
	"clubmate/plugins/internal/gitrepo"
)

const (
	kindDoc = agentsapi.AskDocPageKind

	actionOpenFile   = "openFile"
	actionDocOpen    = "docOpen"
	actionDocAgain   = "docAgain"
	actionDocHere    = "docHere"
	actionDocUndo    = "docUndo"
	actionDocSendNow = "docSendNow"
	actionDocWhy     = "docWhy"
	actionDocReopen  = "docReopen"

	docPart     = "/doc/"
	docOpenKey  = "opt+q"
	docBackKey  = "cmd+["
	docUndoKey  = "cmd+z"
	docAgainKey = "opt+1"
	docHereKey  = "opt+2"
	docWhyHint  = "cmd+b"
	docIcon     = "doc.text"
	docLines    = 3

	docBackLabel = "Back to the card"
	docCrumb     = "Ask doc"
)

type askDocSeen struct {
	page AskDocPage
	err  string
}

func isDocAction(action string) bool {
	switch action {
	case actionDocOpen, actionDocAgain, actionDocHere, actionDocUndo, actionDocSendNow, actionDocWhy, actionDocReopen:
		return true
	}
	return false
}

func docNode(id, request, action string) string {
	return id + docPart + request + "/" + action
}

func docBlock(id string, w agentsapi.AskWait, mac, keys bool) sdui.Node {
	button := func(label, icon, action, variant, key string) sdui.Node {
		b := sdui.WithVariant(sdui.WithAction(sdui.Button(docNode(id, w.Request, action), label, icon), action), variant)
		if keys && key != "" {
			b = sdui.WithShortcut(b, key)
		}
		return b
	}
	var rows []sdui.Node
	title := func(text string) { rows = append(rows, sdui.WithLines(sdui.TitleText(text), docLines)) }
	row := func(nodes ...sdui.Node) { rows = append(rows, sdui.WithGap(sdui.HStack(nodes...), buttonGap)) }
	stack := func(nodes ...sdui.Node) {
		if mac {
			row(nodes...)
			return
		}
		for i, n := range nodes {
			nodes[i] = sdui.HStack(sdui.WithFill(n))
		}
		rows = append(rows, sdui.WithGap(sdui.VStack(nodes...), buttonGap))
	}
	switch w.State {
	case agentsapi.AskWaitWriting:
		rows = append(rows, sdui.WithLines(sdui.MutedText(w.Words.Line), docLines))
	case agentsapi.AskWaitWaits:
		if w.Notice != "" {
			rows = append(rows, sdui.MutedText(w.Notice))
		}
		title(w.Title)
		rows = append(rows, sdui.Markdown(docCount(w)))
		stack(button(cmp.Or(w.Words.Open, agentsapi.AskDocOpen), "", actionDocOpen, sdui.VariantPrimary, docOpenKey))
	case agentsapi.AskWaitHeld:
		undo := button(agentsapi.AskDocUndo, "", actionDocUndo, sdui.VariantSecondary, docUndoKey)
		if mac {
			undo = sdui.WithYieldsToText(undo)
		}
		now := button(agentsapi.AskDocSendNow, "", actionDocSendNow, sdui.VariantGhost, "")
		if mac {
			row(undo, now, sdui.MutedText(docSending(w)))
			break
		}
		stack(undo, now)
		rows = append(rows, sdui.MutedText(docSending(w)))
	case agentsapi.AskWaitWhy:
		title(w.Title)
		rows = append(rows, sdui.MutedText(docWhyText))
		why := button(agentsapi.AskDocWhy, "", actionDocWhy, sdui.VariantPrimary, "")
		if mac && !strings.HasPrefix(id, pageNeeds) {
			why = sdui.WithClientAction(why, sdui.ClientShowChat)
		}
		stack(why, button(agentsapi.AskDocReopen, "", actionDocReopen, sdui.VariantSecondary, ""))
	case agentsapi.AskWaitNone:
		title(cmp.Or(w.Words.Missing, w.Title))
		if w.Words.Saved != "" {
			rows = append(rows, sdui.MutedText(w.Words.Saved))
		}
		if w.Words.Missing != "" && w.Title != "" {
			rows = append(rows, sdui.WithLines(sdui.MutedText(w.Title), docLines))
		}
		stack(button(cmp.Or(w.Words.AskAgain, agentsapi.AskDocAgain), "", actionDocAgain, sdui.VariantPrimary, docAgainKey), button(cmp.Or(w.Words.AnswerHere, agentsapi.AskDocHere), "", actionDocHere, sdui.VariantSecondary, docHereKey))
	}
	return sdui.WithGap(sdui.VStack(rows...), answerGap)
}

func (a *app) docView(ws, id string, mac bool) sdui.Node {
	card, _, _, ok := agentsapi.CutAskDocPage(id)
	c, found := a.store.card(ws, card)
	if !ok || !found || !mac {
		return sdui.Empty(textGone)
	}
	b, _ := a.store.board(ws, c.Board)
	crumb := strings.Join([]string{b.Title, cardTitle(c), docCrumb}, " / ")
	back := sdui.WithAltShortcut(sdui.WithShortcut(sdui.WithAction(sdui.Button(id+backSuffix, docBackLabel, "chevron.left"), actionBack), docBackKey), docOpenKey)
	head := sdui.HStack(back, sdui.WithLines(sdui.MutedText(crumb), 1), sdui.Spacer())
	a.ui.mu.Lock()
	seen := a.ui.pages(ws).docs[id]
	a.ui.mu.Unlock()
	if seen.page.HTML == "" {
		return sdui.VStack(head, sdui.Empty(cmp.Or(seen.err, textGone)))
	}
	doc := sdui.Document(id, sdui.DocumentProps{HTML: seen.page.HTML, Path: cmp.Or(seen.page.Path, id), Size: sdui.SizeFill, Kind: sdui.DocumentAsk, Ask: string(seen.page.State), Action: actionAsk})
	return pageKeys(id, docPageActions(), sdui.VStack(head, doc))
}

func (a *app) prepareDoc(ctx context.Context, ws, id string) {
	card, run, request, ok := agentsapi.CutAskDocPage(id)
	if _, here := a.store.card(ws, card); !ok || !here {
		return
	}
	page, err := a.exec.AskDoc(ctx, card, run, request)
	seen := askDocSeen{page: page}
	if err != nil {
		seen = askDocSeen{err: err.Error()}
	}
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	docs := a.ui.pages(ws).docs
	if err != nil && docs[id].page.HTML != "" {
		return
	}
	docs[id] = seen
}

func (a *app) docAct(ctx context.Context, ev pluginsdk.UIEvent, id string, mac bool) (any, error) {
	card, run, request, ok := agentsapi.CutAskDocPage(id)
	if !ok || !mac {
		return nil, errUnknownRun
	}
	if !ev.ByUser(pluginsdk.ViaRemote) {
		return nil, errUserOnlyAnswerCard
	}
	c, found := a.store.card(ev.WorkspaceID, card)
	if !found {
		return nil, errCardNotFound
	}
	value, err := stringValue(ev.Value)
	if err != nil {
		return nil, err
	}
	switch ev.Action {
	case actionOpenFile:
		return a.openCardFile(ctx, ev, card, value)
	case actionAsk:
	default:
		return nil, errAskOp
	}
	var event struct {
		Op string `json:"op"`
	}
	if err := json.Unmarshal([]byte(value), &event); err != nil {
		return nil, errAskOp
	}
	after := afterAskOp(event.Op)
	if after == askThenNeeds {
		return a.show(ctx, ev.WorkspaceID, pageNeeds, mac)
	}
	if event.Op != askOpBack {
		if err := a.stillCard(ctx, ev.WorkspaceID, c.ID); err != nil {
			return nil, err
		}
		reply, err := a.exec.AskEvent(ctx, ev, card, run, request, value)
		if err != nil {
			return nil, err
		}
		if len(reply.Opened) > 0 {
			return reply.Opened, nil
		}
		moved := reply.Request
		if after == askThenMoved && moved != "" && moved != request {
			return nil, a.swapPage(ctx, ev.WorkspaceID, id, agentsapi.AskDocPage(card, run, moved))
		}
	}
	if after == askThenCard {
		return nil, a.toCard(ctx, ev.WorkspaceID, card)
	}
	return nil, nil
}

func (a *app) toCard(ctx context.Context, ws, card string) error {
	target := cardPage(card)
	a.push(ws, target, target)
	return a.display(ctx, ws, target)
}

func (a *app) swapPage(ctx context.Context, ws, old, next string) error {
	a.ui.mu.Lock()
	h := &a.ui.pages(ws).hist
	if i := h.index(old); i >= 0 {
		h.pages = append(h.pages[:i], next)
	}
	a.ui.mu.Unlock()
	return a.display(ctx, ws, next)
}

func (a *app) openDocPage(ctx context.Context, ws, card, run, request string) error {
	from, _ := ctx.Value(originKey{}).(string)
	target := agentsapi.AskDocPage(card, run, request)
	if from != cardPage(card) {
		a.push(ws, from, cardPage(card))
	}
	a.push(ws, cardPage(card), target)
	return a.display(ctx, ws, target)
}

func (a *app) openCardFile(ctx context.Context, ev pluginsdk.UIEvent, card, path string) (any, error) {
	root := ""
	if a.reviewTree != nil {
		root, _ = a.reviewTree(card)
	}
	if !filepath.IsAbs(path) || root == "" {
		return nil, errFileOutside
	}
	path = gitrepo.Canonical(filepath.Clean(path))
	if !gitrepo.Within(path, gitrepo.Canonical(root)) {
		return nil, errFileOutside
	}
	ctx, cancel := context.WithTimeout(ctx, docOpenTimeout)
	defer cancel()
	return editorcall.Open(ctx, a.host, ev, editorapi.OpenArgs{Path: path, Focus: true})
}

func (a *app) docCardAct(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, mac bool) (any, error) {
	if !ev.ByUser(pluginsdk.ViaRemote) {
		return nil, errUserOnlyAnswerCard
	}
	rest, ok := strings.CutPrefix(ev.NodeID, id+docPart)
	request, _, cut := strings.Cut(rest, "/")
	w, run, asks := a.askWaitOf(ev.WorkspaceID, c)
	switch {
	case !ok || !cut:
		return nil, errAskOp
	case !asks || w.Request != request:
		return nil, errAskedInDocGone
	}
	press := func(action string) error {
		if err := a.stillCard(ctx, ev.WorkspaceID, c.ID); err != nil {
			return err
		}
		return a.exec.AskPress(ctx, ev, c.ID, AskPress{Run: run, Request: request, Action: action})
	}
	send := func(op string) error {
		if err := a.stillCard(ctx, ev.WorkspaceID, c.ID); err != nil {
			return err
		}
		_, err := a.exec.AskEvent(ctx, ev, c.ID, run, request, `{"op":"`+op+`"}`)
		return err
	}
	switch ev.Action {
	case actionDocAgain:
		return nil, press(askPressAgain)
	case actionDocHere:
		return nil, press(askPressHere)
	case actionDocUndo:
		return nil, send(askOpUndo)
	case actionDocSendNow:
		return nil, send(askOpSendNow)
	case actionDocWhy:
		if !mac {
			return a.openRun(run, map[string]any{"compose": true})
		}
		return a.exec.OpenSession(ctx, run, false)
	case actionDocReopen:
		if err := send(askOpReopen); err != nil {
			return nil, err
		}
	}
	if !mac {
		return a.openRun(run, map[string]any{"askDoc": map[string]string{"request": request}})
	}
	return nil, a.openDocPage(ctx, ev.WorkspaceID, c.ID, run, request)
}

func (a *app) openRun(run string, more map[string]any) (any, error) {
	link, ok := a.exec.TranscriptLink(run)
	if !ok {
		return nil, errUnknownRun
	}
	more["session"] = link.Session
	return map[string]any{"open": more}, nil
}

func (a *app) askWaitOf(ws string, c Card) (w agentsapi.AskWait, run string, ok bool) {
	q, open := a.cardQuestion(ws, c.ID)
	run = q.Run
	if open && q.Doc == nil {
		return w, "", false
	}
	if !open {
		run = a.quietRun(ws, c)
	}
	if live := a.exec.AskWait(run); live != nil && (open || onItsWay(live)) {
		return *live, run, true
	}
	if q.Doc == nil {
		return w, "", false
	}
	return q.Doc.wait(q.Created), run, true
}

func onItsWay(w *agentsapi.AskWait) bool {
	return w != nil && (w.State == agentsapi.AskWaitWriting || w.State == agentsapi.AskWaitHeld)
}

func (a *app) quietRun(ws string, c Card) string {
	if k := c.atWork(); k != nil {
		for _, s := range k.Seats {
			if s.State == seatWorking && onItsWay(a.exec.AskWait(s.Run)) {
				return s.Run
			}
		}
		return ""
	}
	s, _ := a.exec.CardSession(c.ID)
	cl, _ := a.store.claim(ws, c.ID)
	return cmp.Or(s.Run, cl.Run)
}

func (a *app) docOnCard(ws string, c Card) (w agentsapi.AskWait, run string, ok bool) {
	if a.watches() || closed(c.State) {
		return w, "", false
	}
	if _, stuck := stuckOf(c); stuck {
		return w, "", false
	}
	if w, run, ok = a.askWaitOf(ws, c); !ok {
		return w, "", false
	}
	now := a.now()
	if !w.NoticeUntil.After(now) {
		w.Notice = ""
	}
	switch {
	case w.State == agentsapi.AskWaitHeld && w.HoldUntil.After(now):
		a.touchAt(ws, c, w.HoldUntil.Add(-time.Duration(agentsapi.AskHoldLeft(w.HoldUntil, now)-1)*time.Second))
	case w.Notice != "":
		a.touchAt(ws, c, w.NoticeUntil)
	}
	return w, run, true
}

func (a *app) askInDoc(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card) error {
	if !ev.ByUser(pluginsdk.ViaRemote) {
		return errUserOnlyAnswerCard
	}
	q, err := a.askedOn(ev.WorkspaceID, id, ev.NodeID, c)
	if err != nil {
		return err
	}
	if q.Run == "" || !q.asksInDoc() {
		return errStaleAnswer
	}
	answers := q.Form.formAnswers(answerForm(id, q.asked()), ev.Value)
	if err := a.stillCard(ctx, ev.WorkspaceID, c.ID); err != nil {
		return err
	}
	return a.exec.AskPress(ctx, ev, c.ID, AskPress{Run: q.Run, Request: q.ExecRequest, Action: askPressDoc, Answers: answers})
}

func (a *app) docInNeeds(ctx context.Context, ev pluginsdk.UIEvent, mac bool) (any, error) {
	rest, _ := strings.CutPrefix(ev.NodeID, pageNeeds+"/")
	card, _, _ := strings.Cut(rest, docPart)
	c, ok := a.store.card(ev.WorkspaceID, card)
	if !ok {
		return nil, errCardNotFound
	}
	return a.docCardAct(ctx, ev, pageNeeds+"/"+card, c, mac)
}

func (a *app) touchAt(ws string, c Card, at time.Time) {
	a.ui.mu.Lock()
	p := a.ui.pages(ws)
	if next, set := p.waking[c.ID]; set && !at.Before(next) {
		a.ui.mu.Unlock()
		return
	}
	p.waking[c.ID] = at
	a.ui.mu.Unlock()
	a.pl.wg.Add(1)
	go func() {
		defer a.pl.wg.Done()
		select {
		case <-a.pl.bg.Done():
			return
		case <-time.After(max(0, at.Sub(a.now()))):
		}
		a.ui.mu.Lock()
		if p.waking[c.ID].Equal(at) {
			delete(p.waking, c.ID)
		}
		a.ui.mu.Unlock()
		a.touch(ws, c.ID, c.Board)
	}()
}
