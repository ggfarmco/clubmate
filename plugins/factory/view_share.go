package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/boardwire"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
)

const (
	kindServer = "server"
	formMoving = "moving"

	actionMoveBoard  = "moveBoard"
	actionMoveStop   = "moveStop"
	actionReplace    = "replaceCopy"
	actionServer     = "server"
	actionOpenTeam   = "openTeam"
	actionOpenBoard  = "openBoard"
	actionTakeBack   = "takeBack"
	actionTakeAlone  = "takeAlone"
	actionFolder     = "folder"
	folderShare      = "/share/"
	folderStop       = "/stop/"
	folderField      = "/form/folder/"
	iconServer       = "server.rack"
	moveKeyLine      = "⌘↩ move · Esc cancel"
	movedKeyLine     = "P invite a person · Esc back"
	backKeyLine      = "Esc back"
	chooseKeyLine    = "j/k board · ↩ pick · Esc cancel"
	textSecrets      = "Folder paths and the keys and passwords that Clubmate knows are cut out. It cannot find every secret."
	textIgnored      = "Git ignores this folder, but agents name these documents when they ask for a decision. Without them, people cannot open what they decide on. You can add them later."
	textStays        = "Agents and their work: sessions, diffs, code, memory"
	textReaders      = "The people you invite, and whoever runs the server"
	textLostMac      = "The server holds what people see. The working state is on this Mac. If this Mac is lost, cards and threads stay, running work does not."
	textBackLater    = "You can take the board back later. People keep what they have read."
	textWhileMoving  = "Agents go on working. Nobody can open the board there before all of it has arrived."
	textSleeps       = "While it sleeps, people can read the board. No card moves until it wakes."
	textOldCopy      = "The server has a copy of this board from before. Moving the board again replaces that copy, and the people of the old one have to be invited again."
	textNobodySees   = "Nobody else can see it yet."
	textCountingDocs = "Clubmate counts the documents…"
)

var movedKeys = []string{"p", sdui.KeyEsc}

func serverPage(board string) string { return kindServer + ":" + board }

func (a *app) hostTeams() []teamServer {
	hosts := slices.DeleteFunc(a.teams.known(), func(t teamServer) bool { return !t.Host })
	slices.SortStableFunc(hosts, func(x, y teamServer) int { return y.Since.Compare(x.Since) })
	return hosts
}

func (a *app) boardsHere(ws string) []Board {
	return slices.DeleteFunc(slices.Clone(a.store.boards(ws)), func(b Board) bool { _, ok := a.store.share(ws, b.ID); return ok })
}

func (a *app) moveView(ws, id, ref string, mac bool) sdui.Node {
	if ref == boardNew {
		return a.chooseView(ws, id, mac)
	}
	b, ok := a.store.board(ws, ref)
	if !ok {
		return sdui.Empty(textGone)
	}
	sh, shared := a.store.share(ws, b.ID)
	switch {
	case !shared:
		return a.moveFormView(ws, id, b)
	case a.stoppedHere(ws, b.ID), sh.Phase == phaseReturning:
		return a.serverView(ws, id, b.ID)
	case sh.Phase == phaseUploading:
		return a.movingView(ws, id, b, sh)
	}
	return a.movedView(ws, id, b, sh)
}

func (a *app) chooseView(ws, id string, mac bool) sdui.Node {
	hosts := a.hostTeams()
	title := "Move a board"
	if len(hosts) == 1 {
		title += " to " + hosts[0].title()
	}
	header := sdui.Header(title, sdui.HeaderProps{Icon: iconServer, Large: true})
	boards := a.boardsHere(ws)
	combos := []string{sdui.KeyEsc}
	if mac && len(boards) > 0 {
		combos = append(combos, "j", "k", "up", "down", "return")
	}
	keys := func(child sdui.Node) sdui.Node {
		return pageKeys(id, combos, chooseKeyLine, sdui.VStack(header, child))
	}
	if len(boards) == 0 {
		return keys(sdui.Empty("Every board of this workspace is on a team server already"))
	}
	rows := make([]sdui.Item, 0, len(boards))
	for _, b := range boards {
		rows = append(rows, sdui.Item{ID: movePage(b.ID), Label: b.Title, Detail: countNoun(len(a.store.cards(ws, b.ID)), "card"), Icon: "square.grid.3x2"})
	}
	list := sdui.WithPickLocal(sdui.WithAction(sdui.List(id+"/boards", rows, ""), actionOpen))
	if mac {
		list = list.WithFocus(stopOr(moveStops(boards), a.cursor(ws, id)))
	}
	return keys(sdui.VStack(sdui.WithInset(sdui.VStack(sdui.StrongText("Which board?"), sdui.MutedText("The next page says what goes to the server. Nothing moves before you confirm it there.")), sdui.InsetPage), list))
}

func (a *app) moveFormView(ws, id string, b Board) sdui.Node {
	hosts, f := a.hostTeams(), a.form(ws, id)
	cancel := sdui.WithAction(sdui.Button(id+"/cancel", "Cancel", ""), actionCancel)
	if len(hosts) == 0 {
		header := sdui.Header("Move "+b.Title+" to a server", sdui.HeaderProps{Icon: iconServer, Large: true})
		body := pageBody(sdui.Text("First put "+b.Title+" on your team’s server. "+textServerIs), sdui.Markdown("[How to install it]("+urlServerDoc+")"),
			sdui.Text("The server prints a link when it starts for the first time. Open that link here."),
			sdui.HStack(primary(sdui.WithAction(sdui.Button(id+"/link", nameLink+"…", "link"), actionConnect)), cancel))
		return pageKeys(id, []string{sdui.KeyEsc}, "⌘↩ open a link · Esc cancel", sdui.VStack(header, body))
	}
	header := sdui.Header("Move "+b.Title+" to "+hosts[0].title(), sdui.HeaderProps{Icon: iconServer, Large: true})
	cards := len(a.store.cards(ws, b.ID))
	goes := []sdui.Node{sdui.StrongText("Goes to the server")}
	if p, ok := a.papers.of(ws, b.ID); ok {
		goes = append(goes, sdui.Text(cardsWords(cards)+", and "+docsWords(p.count(""))), sdui.MutedText(textSecrets))
		for _, folder := range p.folders {
			goes = append(goes, sdui.Checkbox(id+folderField+folder.Label, "Also "+countNoun(folder.Docs, "document")+" from "+folder.Label, false))
		}
		if len(p.folders) > 0 {
			goes = append(goes, sdui.MutedText(textIgnored))
		}
		if n := p.count(notTooLarge); n > 0 {
			goes = append(goes, sdui.MutedText(tooLargeWords(n)))
		}
	} else {
		goes = append(goes, sdui.Text(cardsWords(cards)), sdui.MutedText(textSecrets), sdui.MutedText(textCountingDocs))
	}
	form := []sdui.Node{
		section(goes...),
		section(sdui.StrongText("Stays on this Mac"), sdui.Text(textStays)),
		section(sdui.StrongText("Who can read it"), sdui.Text(textReaders)),
		section(sdui.StrongText("If this Mac is lost"), sdui.Text(textLostMac)),
	}
	if len(hosts) > 1 {
		options := make([]sdui.Option, 0, len(hosts))
		for _, t := range hosts {
			options = append(options, sdui.Option{Value: t.URL, Label: t.title()})
		}
		form = append(form, section(sdui.StrongText("Server"), sdui.Select(id+"/form/server", options, hosts[0].URL)))
	}
	if f.Error != "" {
		form = append(form, sdui.WithTone(sdui.Text(f.Error), toneDanger))
	}
	form = append(form, sdui.HStack(f.asks(sdui.WithForm(primary(sdui.WithAction(sdui.Button(id+"/form/go", "Move the board", ""), actionMoveBoard)))), cancel), sdui.MutedText(textBackLater))
	return pageKeys(id, []string{sdui.KeyEsc}, moveKeyLine, sdui.VStack(header, pageBody(pageForms(id, form))))
}

func cardsWords(n int) string {
	if n == 1 {
		return "1 card with its thread and history"
	}
	return countNoun(n, "card") + " with their threads and history"
}

func docsWords(n int) string {
	if n == 0 {
		return "no documents"
	}
	return countNoun(n, "document")
}

func tooLargeWords(n int) string {
	if n == 1 {
		return "1 is larger than 4 MB and stays here."
	}
	return strconv.Itoa(n) + " are larger than 4 MB and stay here."
}

func (a *app) movingView(ws, id string, b Board, sh boardShare) sdui.Node {
	st, host, f := a.feedStatus(ws, b.ID), serverTitle(sh.Server), a.form(ws, id)
	header := sdui.Header("Moving "+b.Title, sdui.HeaderProps{Icon: iconServer, Meta: host, Large: true})
	var body []sdui.Node
	if st.AllCards > 0 {
		body = append(body, sdui.Progress(id+"/progress", st.Cards, st.AllCards, ""), sdui.Text(uploadedWords(st)))
	} else if st.Error == "" {
		body = append(body, sdui.Text("Clubmate prepares the board."))
	}
	body = append(body, sdui.MutedText(textWhileMoving))
	acts := []sdui.Node{f.asks(sdui.WithAction(sdui.Button(id+"/stop", "Cancel the move", ""), actionMoveStop))}
	switch {
	case st.Code == boardwire.CodeNoAccess && sh.Engine == 0:
		body = append(body, sdui.Card(toneWarning, iconAlert, sdui.Text(textOldCopy)))
		replace := sdui.WithAction(sdui.Button(id+"/replace", "Replace the copy on the server…", ""), actionReplace)
		acts = append([]sdui.Node{f.asks(sdui.WithConfirmMessage(replace, "Replace the copy on "+host+"?", "The old copy and the access of its people are deleted."))}, acts...)
	case st.NoAnswer:
		body = append(body, sdui.Card(toneWarning, iconOffline, sdui.Text("Stopped at "+a.clock(st.Since)+": "+host+" does not answer. It goes on by itself when the server is back."), sdui.MutedText(textAsBefore)))
	case st.Error != "":
		body = append(body, sdui.Card(toneWarning, iconAlert, sdui.Text("Stopped at "+a.clock(st.Since)+": "+a.sinceWords(st, host)), sdui.MutedText(textAsBefore)))
	}
	if f.Error != "" {
		body = append(body, sdui.WithTone(sdui.Text(f.Error), toneDanger))
	}
	return pageKeys(id, []string{sdui.KeyEsc}, backKeyLine, sdui.VStack(header, pageBody(append(body, sdui.HStack(acts...))...)))
}

func (a *app) movedView(ws, id string, b Board, sh boardShare) sdui.Node {
	host := serverTitle(sh.Server)
	header := sdui.Header(b.Title+" is on "+host, sdui.HeaderProps{Icon: iconServer, Large: true})
	entries := 0
	cards := a.store.cards(ws, b.ID)
	for _, c := range cards {
		entries += a.tl.count(ws, c.ID)
	}
	counts := []string{countNoun(len(cards), "card")}
	if entries == 1 {
		counts = append(counts, "1 entry")
	} else {
		counts = append(counts, strconv.Itoa(entries)+" entries")
	}
	if p, ok := a.papers.of(ws, b.ID); ok {
		counts = append(counts, docsWords(p.count("")))
	}
	line := strings.Join(counts, ", ") + "."
	if st := a.feedStatus(ws, b.ID); st.Error == "" && st.Cards == len(cards) {
		line += " The same as on this Mac."
	}
	body := []sdui.Node{sdui.Text(line)}
	if len(othersOn(sh)) == 0 {
		body = append(body, sdui.Text(textNobodySees))
	}
	body = append(body, sdui.HStack(
		sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/invite", "Invite a person…", "plus"), actionInvite), sdui.VariantPrimary),
		sdui.WithAction(sdui.Button(id+"/later", "Later", ""), actionOpenBoard),
	))
	return pageKeys(id, movedKeys, movedKeyLine, sdui.VStack(header, pageBody(body...)))
}

func othersOn(sh boardShare) []string {
	var names []string
	for _, p := range sh.People {
		if p.ID != sh.Owner && p.State == boardwire.MemberIn {
			names = append(names, sh.label(p))
		}
	}
	return names
}

func (a *app) serverView(ws, id, board string) sdui.Node {
	b, ok := a.store.board(ws, board)
	if !ok {
		return sdui.Empty(textGone)
	}
	sh, shared := a.store.share(ws, b.ID)
	open := sdui.WithAction(sdui.Button(id+"/board", "Open the board", ""), actionOpenBoard)
	if !shared {
		header := sdui.Header(b.Title, sdui.HeaderProps{Icon: "square.grid.3x2", Large: true})
		return pageKeys(id, []string{sdui.KeyEsc}, backKeyLine, sdui.VStack(header, pageBody(sdui.Text(b.Title+" is only on this Mac."), sdui.HStack(open))))
	}
	st, host, f := a.feedStatus(ws, b.ID), serverTitle(sh.Server), a.form(ws, id)
	header := sdui.Header(b.Title+" on "+host, sdui.HeaderProps{Icon: iconServer, Large: true})
	if a.stoppedHere(ws, b.ID) {
		return pageKeys(id, []string{sdui.KeyEsc}, backKeyLine, sdui.VStack(header, pageBody(a.stoppedNode(ws, id, b, sh))))
	}
	sent := "Nothing yet"
	switch {
	case sh.SentAt.IsZero():
	case st.Error != "":
		sent = "Everything until " + a.clock(st.Since) + ". " + a.sinceWords(st, host)
	default:
		sent = "Everything, last at " + a.clock(sh.SentAt)
	}
	mac := "This Mac"
	if sh.Mac != "" {
		mac += " (" + sh.Mac + ")"
	}
	who := texts.And(othersOn(sh))
	if who == "" {
		who = "Nobody else yet"
	}
	if n := len(a.waitingJoins(ws, b.ID)); n == 1 {
		who += ". 1 person waits for you"
	} else if n > 1 {
		who += ". " + strconv.Itoa(n) + " people wait for you"
	}
	body := []sdui.Node{
		section(sdui.StrongText("Sent"), sdui.Text(sent)),
		section(sdui.StrongText("Agents work on"), sdui.Text(mac), sdui.MutedText(textSleeps)),
		section(sdui.StrongText("People"), sdui.HStack(sdui.Text(who), sdui.WithAction(sdui.Button(id+"/team", "Open Team", ""), actionOpenTeam))),
		section(append([]sdui.Node{sdui.StrongText("Documents")}, a.serverDocs(ws, id, b, sh)...)...),
		section(a.takeBackNodes(id, b, sh, st, f)...),
	}
	if f.Error != "" {
		body = append(body, sdui.WithTone(sdui.Text(f.Error), toneDanger))
	}
	return pageKeys(id, []string{sdui.KeyEsc}, backKeyLine, sdui.VStack(header, pageBody(body...)))
}

func (a *app) serverDocs(ws, id string, b Board, sh boardShare) []sdui.Node {
	p, ok := a.papers.of(ws, b.ID)
	if !ok {
		return []sdui.Node{sdui.MutedText(textCountingDocs)}
	}
	nodes := []sdui.Node{sdui.Text(titleCase(docsWords(p.count(""))) + " on the board")}
	if n := p.count(notTooLarge); n > 0 {
		nodes = append(nodes, sdui.MutedText(tooLargeWords(n)))
	}
	var acts []sdui.Node
	for _, folder := range groupFolders(sh.Folders) {
		acts = append(acts, sdui.HStack(sdui.WithAction(sdui.Button(id+folderStop+b.ID+"/"+folder.Label, "Stop sharing "+folder.Label, ""), actionFolder)))
	}
	for _, folder := range p.folders {
		acts = append(acts, sdui.HStack(shareFolderButton(id, b.ID, folder)))
	}
	return append(nodes, acts...)
}

func shareFolderButton(id, board string, folder paperFolder) sdui.Node {
	button := sdui.WithAction(sdui.Button(id+folderShare+board+"/"+folder.Label, "Share "+folder.Label+" with the board…", ""), actionFolder)
	there, them := countNoun(folder.Docs, "document")+" there are only on this Mac.", "them"
	if folder.Docs == 1 {
		there, them = "1 document there is only on this Mac.", "it"
	}
	return sdui.WithConfirmMessage(button, "Share "+folder.Label+" with the board?", there+" Everybody on the board will be able to read "+them+", and new ones too.")
}

func (a *app) takeBackNodes(id string, b Board, sh boardShare, st feedStatus, f pageForm) []sdui.Node {
	host := serverTitle(sh.Server)
	lose := "Nobody else is on the board."
	if who := othersOn(sh); len(who) > 0 {
		lose = texts.And(who) + " can no longer open the board. What they have read stays read."
	}
	nodes := []sdui.Node{sdui.StrongText("Take the board back")}
	if sh.Phase == phaseReturning {
		nodes = append(nodes, sdui.Text(b.Title+" goes back to this Mac: the server deletes its copy."))
	} else {
		back := sdui.WithAction(sdui.Button(id+"/return", "Take it back…", ""), actionTakeBack)
		nodes = append(nodes, sdui.Text(b.Title+" will be only on this Mac again. Other people cannot open it, and the server deletes its copy."),
			sdui.HStack(f.asks(sdui.WithConfirmMessage(back, "Take "+b.Title+" back to this Mac?", lose))))
	}
	if st.Error == "" {
		return nodes
	}
	alone := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/alone", "Take it back without the server…", ""), actionTakeAlone), sdui.VariantDanger)
	return append(nodes, sdui.WithTone(sdui.Text(a.sinceWords(st, host)), toneWarning),
		sdui.Text("You can go on without it. The copy on the server is not deleted, and people can read it there when the server is back."),
		sdui.HStack(f.asks(sdui.WithConfirmMessage(alone, "Take "+b.Title+" back without the server?", "The copy on "+host+" stays there: this Mac cannot delete it."))))
}

func (a *app) shareAct(ctx context.Context, ev pluginsdk.UIEvent, id, board string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	if board == boardNew {
		if isEsc(ev) || ev.Action == actionCancel {
			return a.show(ctx, ws, pageNeeds, mac)
		}
		return a.chooseAct(ctx, ev, id, mac)
	}
	b, ok := a.store.board(ws, board)
	if !ok {
		return nil, errBoardNotFound
	}
	combo := ""
	if ev.Action == actionKey {
		combo, _ = stringValue(ev.Value)
	}
	sh, shared := a.store.share(ws, board)
	kind, _ := pageOf(id)
	switch {
	case ev.Action == actionCancel, combo == sdui.KeyEsc:
		if !mac {
			return replacePage(boardPage(board)), nil
		}
		return a.goBack(ctx, ws, id)
	case ev.Action == actionConnect:
		return a.show(ctx, ws, pageLink, mac)
	case ev.Action == actionOpenBoard:
		return a.show(ctx, ws, boardPage(board), mac)
	case ev.Action == actionOpenTeam:
		return a.show(ctx, ws, teamPage(board), mac)
	case ev.Action == actionInvite, combo == "p" && kind == kindMove && shared:
		if mac {
			a.setForm(ws, teamPage(board), pageForm{Kind: formInvite, Board: board})
			return a.show(ctx, ws, teamPage(board), true)
		}
		return a.openPeopleForm(ctx, ws, teamPage(board), b, pageForm{Kind: formInvite}, false)
	}
	return nil, a.shareAsk(ev, id, b, sh, shared, mac)
}

func moveStops(boards []Board) []string {
	stops := make([]string, 0, len(boards))
	for _, b := range boards {
		stops = append(stops, movePage(b.ID))
	}
	return stops
}

func (a *app) chooseAct(ctx context.Context, ev pluginsdk.UIEvent, id string, mac bool) (any, error) {
	if ev.Action != actionKey {
		return nil, nil
	}
	combo, err := stringValue(ev.Value)
	if err != nil {
		return nil, err
	}
	ws, delta := ev.WorkspaceID, 0
	stops := moveStops(a.boardsHere(ws))
	switch combo {
	case "j", "down":
		delta = 1
	case "k", "up":
		delta = -1
	case "return":
		if len(stops) == 0 {
			return nil, nil
		}
		return a.show(ctx, ws, stopOr(stops, a.cursor(ws, id)), mac)
	default:
		return nil, nil
	}
	a.moveCursor(ws, id, func(at string) string { return stepStop(stops, stopOr(stops, at), delta) })
	return nil, nil
}

func (a *app) shareAsk(ev pluginsdk.UIEvent, id string, b Board, sh boardShare, shared, mac bool) error {
	ws, f := ev.WorkspaceID, pageForm{Kind: formMoving}
	ask := func(button, server, command string, args any) {
		a.askTeam(ev, id, f, id+button, serverTitle(server), mac, command, args, func(*pageForm, any) { a.countPapers(ws, b.ID, true) })
	}
	switch ev.Action {
	case actionMoveBoard, actionMoveStop, actionReplace, actionTakeBack, actionTakeAlone:
	default:
		return nil
	}
	if ev.Agent || ev.Caller != "" {
		return errUserOnlyTeam
	}
	switch {
	case ev.Action == actionMoveBoard && !shared:
		var fields map[string]any
		if err := json.Unmarshal(ev.Value, &fields); err != nil {
			return errors.New("invalid_params: the value must be an object")
		}
		hosts := a.hostTeams()
		if len(hosts) == 0 {
			return errServerNeeded
		}
		server := hosts[0].URL
		if picked, ok := fields[id+"/form/server"].(string); ok && picked != "" {
			server = picked
		}
		var dirs []string
		if p, ok := a.papers.of(ws, b.ID); ok {
			for _, folder := range p.folders {
				if on, _ := fields[id+folderField+folder.Label].(bool); on {
					dirs = append(dirs, folder.Dirs...)
				}
			}
		}
		ask("/form/go", server, cmdid.FactoryShare, shareArgs{Board: b.ID, Server: server, Folders: dirs})
	case ev.Action == actionReplace && shared:
		ask("/replace", sh.Server, cmdid.FactoryShare, shareArgs{Board: b.ID, Server: sh.Server, Replace: true})
	case ev.Action == actionMoveStop && shared:
		ask("/stop", sh.Server, cmdid.FactoryShareCancel, boardArgs{Board: b.ID})
	case ev.Action == actionTakeBack && shared:
		ask("/return", sh.Server, cmdid.FactoryShareReturn, shareReturnArgs{Board: b.ID})
	case ev.Action == actionTakeAlone && shared:
		ask("/alone", sh.Server, cmdid.FactoryShareReturn, shareReturnArgs{Board: b.ID, Alone: true})
	}
	return nil
}

func (a *app) folderAct(ctx context.Context, ev pluginsdk.UIEvent) error {
	if ev.Agent || ev.Caller != "" {
		return errUserOnlyTeam
	}
	ws := ev.WorkspaceID
	_, rest, on := strings.Cut(ev.NodeID, folderShare)
	if !on {
		if _, rest, on = strings.Cut(ev.NodeID, folderStop); !on {
			return nil
		}
		on = false
	}
	board, label, _ := strings.Cut(rest, "/")
	sh, ok := a.store.share(ws, board)
	if !ok {
		return errNotShared
	}
	folders := groupFolders(sh.Folders)
	if on {
		p, _ := a.papers.of(ws, board)
		folders = p.folders
	}
	i := slices.IndexFunc(folders, func(f paperFolder) bool { return f.Label == label })
	if i < 0 {
		return nil
	}
	for _, dir := range folders[i].Dirs {
		if _, err := a.run(ctx, ev, cmdid.FactoryDocShare, docShareArgs{Board: board, Folder: dir, On: on}); err != nil {
			return err
		}
	}
	a.countPapers(ws, board, true)
	return nil
}

func (a *app) boardDocs(ws, id, board string, docs []shownDoc) sdui.Node {
	if a.watches() {
		return docsNode(id, docs)
	}
	docs = slices.Clone(docs)
	sh, shared := a.store.share(ws, board)
	p, known := a.papers.of(ws, board)
	if !shared || !known || sh.Phase == phaseReturning {
		return docsNode(id, docs)
	}
	var offers []sdui.Node
	for i, d := range docs {
		why, counted := p.reasons[d.source()]
		if !counted {
			continue
		}
		switch why {
		case "":
			docs[i].Rel += keySeparator + "on the board"
			continue
		case notTooLarge:
			docs[i].Rel = "Only on this Mac: too large for the board, 4 MB at most"
			continue
		}
		docs[i].Rel = "Only on this Mac"
		dir, _ := folderOf(d.source())
		folder, ok := folderNamed(p.folders, dir)
		if !ok {
			continue
		}
		docs[i].Rel += ", in " + folder.Label
		offer := shareFolderButton(id, board, folder)
		if !slices.ContainsFunc(offers, func(n sdui.Node) bool { return n.ID == offer.ID }) {
			offers = append(offers, offer)
		}
	}
	n := docsNode(id, docs)
	for _, offer := range offers {
		n.Children = append(n.Children, sdui.HStack(offer))
	}
	return n
}

func (a *app) moveLine(ws, ref string) string {
	if ref == boardNew {
		return chooseKeyLine
	}
	sh, shared := a.store.share(ws, ref)
	switch {
	case shared && sh.Phase == phaseLive && !a.stoppedHere(ws, ref):
		return movedKeyLine
	case shared:
		return backKeyLine
	case len(a.hostTeams()) == 0:
		return "⌘↩ open a link · Esc cancel"
	}
	return moveKeyLine
}

func (a *app) serverLink(ws, board string) []sdui.Node {
	sh, ok := a.store.share(ws, board)
	if !ok || a.watches() {
		return nil
	}
	return []sdui.Node{sdui.WithAction(sdui.Button(boardPage(board)+"/server", serverTitle(sh.Server), iconServer), actionServer)}
}

func (a *app) boardRows(ws string) []sdui.Item {
	groups := map[string][]sdui.Item{}
	cards := a.store.cards(ws, "")
	rows := []sdui.Item{{ID: "boards", Label: "Boards", Section: true}}
	for _, b := range a.store.boards(ws) {
		n := a.boardNeedCount(ws, cards, b.ID)
		row := sdui.Item{ID: boardPage(b.ID), Label: b.Title, Detail: countText(n), Icon: "square.grid.3x2", Tone: needsTone(n), Activity: pageActivity(boardPage(b.ID))}
		sh, shared := a.store.share(ws, b.ID)
		switch {
		case sh.Forgotten:
			continue
		case !shared || sh.Phase == phaseUploading:
			rows = append(rows, row)
			continue
		case a.stoppedHere(ws, b.ID):
			row.Detail, row.Tone, row.Caption = "", "", "does not run on this Mac"
		}
		groups[sh.Server] = append(groups[sh.Server], row)
	}
	rows = append(rows,
		sdui.Item{ID: newBoardPage, Label: "New board… (talk it through)", Icon: "plus.bubble", Activity: pageActivity(newBoardPage)},
		sdui.Item{ID: pageLink, Label: nameLink + "…", Icon: "link", Activity: pageActivity(pageLink)},
	)
	free := len(a.boardsHere(ws)) > 0
	for _, t := range a.hostTeams() {
		if len(groups[t.URL]) == 0 && free {
			groups[t.URL] = append(groups[t.URL], sdui.Item{ID: movePage(boardNew), Label: "Move a board here…", Icon: "plus", Activity: pageActivity(movePage(boardNew))})
			free = false
		}
	}
	for _, w := range a.links.in(ws) {
		st := w.status()
		row := sdui.Item{ID: boardPage(st.Board), Label: cmp.Or(st.Title, "New board"), Icon: "square.grid.3x2", Activity: pageActivity(boardPage(st.Board))}
		switch {
		case st.State == linkRefused:
			row.Caption = "the request is closed"
		case st.ended():
			row.Caption = "not open for you any more"
		case st.State != boardwire.MemberIn:
			row.Caption, row.Icon = "waits for the owner", "clock"
		case st.Owner != "":
			row.Caption = st.Owner + "’s board"
		}
		groups[st.Server] = append(groups[st.Server], row)
	}
	for _, server := range slices.Sorted(maps.Keys(groups)) {
		rows = append(rows, sdui.Item{ID: "server/" + serverTitle(server), Label: serverTitle(server), Section: true})
		rows = append(rows, groups[server]...)
	}
	return rows
}
