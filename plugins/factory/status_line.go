package main

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/boardwire"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/internal/agentsapi"
)

const (
	statusRemoved   = "removed"
	statusTooOld    = "tooOld"
	statusStopped   = "stopped"
	statusNoServer  = "noServer"
	statusOwnerOff  = "ownerOff"
	statusUploading = "uploading"

	actionTake   = "engineTake"
	actionForget = "forget"
	formStatus   = "status"
	statusSuffix = "#status"

	iconOffline = "wifi.slash"
)

type statusFacts struct {
	Removed   bool
	TooOld    bool
	Stopped   bool
	NoServer  bool
	OwnerOff  bool
	Uploading bool
}

func (s statusFacts) worst() string {
	switch {
	case s.Removed:
		return statusRemoved
	case s.TooOld:
		return statusTooOld
	case s.Stopped:
		return statusStopped
	case s.NoServer:
		return statusNoServer
	case s.OwnerOff:
		return statusOwnerOff
	case s.Uploading:
		return statusUploading
	}
	return ""
}

func troubleWords(err error, host string) string {
	if refusal, ok := errors.AsType[*boardwire.Error](err); ok {
		return askWords(refusal, host)
	}
	return titleCase(err.Error()) + "."
}

func withStatus(tree sdui.Node, id string, status *sdui.Node) sdui.Node {
	tree, _ = withHeader(tree, func(children []sdui.Node, i int) []sdui.Node {
		at := i + 1
		if at < len(children) && children[at].Type == "tabs" {
			at++
		}
		for j := at; j < len(children); j++ {
			if children[j].ID == "" {
				children[j].ID = id + "/part" + strconv.Itoa(j-at)
			}
		}
		if status == nil {
			return children
		}
		return slices.Insert(children, at, sdui.WithInset(sdui.VStack(*status), sdui.InsetPage))
	})
	return tree
}

func (a *app) watcherStatus(st linkStatus) (kind string, line sdui.Node) {
	host, owner := hostOf(st.Server), cmp.Or(st.Owner, namelessOwner)
	kind = statusFacts{Removed: st.ended(), TooOld: st.err != nil, NoServer: st.Offline, OwnerOff: st.Away}.worst()
	switch kind {
	case statusTooOld:
		line = sdui.Card(toneWarning, iconAlert, sdui.Text(troubleWords(st.err, host)), sdui.MutedText("This is the board as it was at "+clockOrDate(st.SeenAt, a.now())+"."))
	case statusNoServer:
		line = sdui.Card(toneWarning, iconOffline, sdui.Text("No connection to "+host+". This is the board as it was at "+clockOrDate(st.SeenAt, a.now())+"."))
	case statusOwnerOff:
		line = sdui.Card("", "moon", sdui.Text(owner+"’s Mac is offline since "+a.clock(st.LastSeen)+". Cards move on when it is back."))
	}
	return kind, line
}

func (a *app) ownerStatus(ws, page string, b Board) (kind string, line sdui.Node) {
	sh, ok := a.store.share(ws, b.ID)
	if !ok {
		return "", line
	}
	st, host := a.feedStatus(ws, b.ID), serverTitle(sh.Server)
	facts := statusFacts{
		TooOld: st.Code == boardwire.CodeTooOldClient || st.Code == boardwire.CodeTooOldServer, Stopped: a.stoppedHere(ws, b.ID),
		NoServer: st.Error != "", Uploading: sh.Phase != phaseLive,
	}
	switch kind = facts.worst(); kind {
	case statusTooOld:
		line = sdui.Card(toneWarning, iconAlert, sdui.Text(feedWords(st, host)), sdui.MutedText("Agents go on working. "+textAsItWas))
	case statusStopped:
		line = a.stoppedNode(ws, page, b, sh)
	case statusNoServer:
		words := "Agents go on working. " + textAsItWas
		if sh.Phase == phaseUploading {
			words = textAsBefore
		}
		line = sdui.Card(toneWarning, iconOffline, sdui.Text(a.sinceWords(st, host)), sdui.MutedText(words))
	case statusUploading:
		text := "This board is on its way to " + host + "."
		if sh.Phase == phaseReturning {
			text = "This board goes back to this Mac."
		} else if st.AllCards > 0 {
			text += " " + uploadedWords(st)
		}
		line = sdui.Card("", "arrow.up.circle", sdui.Text(text))
	}
	return kind, line
}

const (
	textAsItWas  = "Other people see the board as it was then."
	textAsBefore = "The board works on this Mac as before."
)

func feedWords(st feedStatus, host string) string {
	if st.Code == "" {
		return host + " does not answer."
	}
	return askWords(&boardwire.Error{Code: st.Code, Message: st.Error}, host)
}

func (a *app) sinceWords(st feedStatus, host string) string {
	switch {
	case st.NoAnswer:
		return host + " does not answer since " + a.clock(st.Since) + "."
	case st.Code != "":
		return feedWords(st, host)
	}
	return "Changes do not reach " + host + " since " + a.clock(st.Since) + ": " + st.Error + "."
}

func uploadedWords(st feedStatus) string {
	verb := " are"
	if st.AllCards == 1 {
		verb = " is"
	}
	return strconv.Itoa(st.Cards) + " of " + countNoun(st.AllCards, "card") + verb + " on the server."
}

func (a *app) stoppedNode(ws, page string, b Board, sh boardShare) sdui.Node {
	id := page + "/status"
	f := a.form(ws, page+statusSuffix)
	copyOf := "The board goes on from the copy on this Mac."
	if !sh.SentAt.IsZero() {
		copyOf = "The board goes on from the copy on this Mac, sent last " + a.dayClock(sh.SentAt) + ". What is newer on the server is lost."
	}
	title := "This board runs on " + sh.elsewhere()
	text := "Agents work on one Mac at a time. Here the board is only for reading."
	warn := "The " + sh.elsewhere() + " stops working on it as soon as it is online. Quit Clubmate there first. "
	_, why := a.engineState(ws, b.ID)
	switch {
	case errors.Is(why, errNoMac):
		return sdui.Card(toneWarning, iconAlert, sdui.Text(titleCase(errNoMac.Error())+"."), sdui.MutedText("Restart Clubmate to try again."))
	case sh.StopReason == stopMoved:
		title = b.Title + " runs on another Mac now"
		text = "It moved there " + a.dayClock(sh.StoppedAt) + ". Agents do not work on it here any more."
		warn = "The other Mac stops working on it as soon as it is online. Quit Clubmate there first. "
	case sh.StopReason == stopOld:
		title = "This copy of the board is old"
		text = "The server has a newer one. Agents do not start here, so nothing newer is lost."
		if !sh.SentAt.IsZero() {
			text = "This Mac has the board as it was " + a.dayClock(sh.SentAt) + ". " + text
		}
		warn = ""
	}
	take := f.asks(sdui.WithConfirmMessage(sdui.WithAction(sdui.Button(id+"/take", "Run it here instead…", ""), actionTake), "Run it here?", warn+copyOf))
	list := sdui.WithConfirmMessage(sdui.WithAction(sdui.Button(id+"/forget", "Remove it from this Mac…", ""), actionForget), "Remove "+b.Title+" from the list?", "The board stays on the server and on the other Mac.")
	if sh.Forgotten {
		list = sdui.WithAction(sdui.Button(id+"/forget", "Show it in the list again", ""), actionForget)
	}
	body := []sdui.Node{sdui.StrongText(title), sdui.Text(text)}
	if open := a.openHere(ws, b.ID); open != "" {
		body = append(body, sdui.MutedText(open))
	}
	if f.Error != "" {
		body = append(body, sdui.WithTone(sdui.Text(f.Error), toneDanger))
	}
	return sdui.Card(toneWarning, "desktopcomputer", append(body, sdui.HStack(take, f.asks(list)))...)
}

func (a *app) openHere(ws, board string) string {
	var open []string
	for _, c := range a.store.cardsOn(ws, board) {
		cl, ok := a.store.claim(ws, c.ID)
		if k := c.atWork(); ok && cl.Run != "" || k != nil && k.count(seatWorking) > 0 {
			open = append(open, "#"+cardNo(c))
		}
	}
	if len(open) == 0 {
		return ""
	}
	return "Agents still have a session here for " + texts.And(open) + ". Clubmate takes no result from them."
}

func (a *app) statusAct(ev pluginsdk.UIEvent, id, board string, mac bool) error {
	if ev.Agent || ev.Caller != "" {
		return errUserOnlyTeam
	}
	ws := ev.WorkspaceID
	sh, ok := a.store.share(ws, board)
	if !ok {
		return errNotShared
	}
	form, host := id+statusSuffix, serverTitle(sh.Server)
	none := func(*pageForm, any) {}
	if ev.Action == actionTake {
		a.askTeam(ev, form, pageForm{Kind: formStatus}, id+"/status/take", host, mac, cmdid.FactoryEngineTake, boardArgs{Board: board}, none)
		return nil
	}
	a.askTeam(ev, form, pageForm{Kind: formStatus}, id+"/status/forget", host, mac, cmdid.FactoryBoardForget, forgetArgs{Board: board, Undo: sh.Forgotten}, none)
	return nil
}

func statusPage(form string) string { return strings.TrimSuffix(form, statusSuffix) }

func (a *app) withOwnerStatus(ws, id string, tree sdui.Node) sdui.Node {
	b, ok := a.store.board(ws, a.pageBoard(ws, id))
	if !ok || a.watches() {
		return tree
	}
	if _, shared := a.store.share(ws, b.ID); !shared {
		return tree
	}
	reads := a.stoppedHere(ws, b.ID)
	if reads {
		if tree, ok = prune(tree); !ok {
			tree = sdui.Empty(textCannotShow)
		}
	}
	if isDetail(id) {
		if !reads {
			return tree
		}
		where := anotherMac
		if _, why := a.engineState(ws, b.ID); why != nil {
			if gone, ok := errors.AsType[engineElsewhere](why); ok {
				where = gone.mac
			}
		}
		line := sdui.Card(toneWarning, "desktopcomputer", sdui.Text("This board runs on "+where+". Here it is only for reading."))
		return withStatus(tree, id, &line)
	}
	if kind, line := a.ownerStatus(ws, id, b); kind != "" {
		return withStatus(tree, id, &line)
	}
	return withStatus(tree, id, nil)
}

func (a *app) pageBoard(ws, id string) string {
	kind, ref := pageOf(id)
	base, _ := pageQuery(ref)
	switch kind {
	case kindGate:
		base, _, _ = strings.Cut(base, ":")
		return base
	case kindCard:
		board, _ := a.boardOf(ws, base)
		return board
	case kindDoc:
		card, _, _, _ := agentsapi.CutAskDocPage(id)
		board, _ := a.boardOf(ws, card)
		return board
	}
	return viewBoard(id)
}

func (a *app) onlyReads(ws, id string, ev pluginsdk.UIEvent) bool {
	board := a.pageBoard(ws, id)
	if board == "" || !a.stoppedHere(ws, board) {
		return false
	}
	switch ev.Action {
	case actionTake, actionForget:
		return false
	case actionKey:
		combo, _ := stringValue(ev.Value)
		kind, _ := pageOf(id)
		return !watchedKey(kind, combo)
	}
	return !slices.Contains(watchedActions, ev.Action)
}

func (a *app) forgotten(ws, board string) bool {
	sh, ok := a.store.share(ws, board)
	return ok && sh.Forgotten
}

func (a *app) cardsInList(ws string) []Card {
	return slices.DeleteFunc(a.store.cards(ws, ""), func(c Card) bool { return a.forgotten(ws, c.Board) })
}
