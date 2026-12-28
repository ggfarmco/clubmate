package main

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/pkg/boardwire"
	"clubmate/pkg/cmdid"
	ids "clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
)

const (
	teamReplyLife      = 10 * time.Minute
	actionInvite       = "invite"
	actionInviteMake   = "inviteMake"
	actionInviteCancel = "inviteCancel"
	actionJoinCode     = "joinCode"
	actionJoinLet      = "joinLet"
	actionJoinRefuse   = "joinRefuse"
	actionPersonRemove = "personRemove"
	actionConnect      = "connect"

	formInvite = "invite"
	formJoin   = "join"
	formPerson = "person"

	queryJoin   = "join"
	queryPerson = "person"
	queryInvite = "invite"

	rowJoin       = "join:"
	rowPerson     = "person:"
	rowInvite     = "invite:"
	rowMorePeople = "people:more"

	peopleShown  = 6
	namesInLine  = 4
	askLimit     = 15 * time.Second
	labelCheck   = "Check"
	iconInvite   = "envelope"
	iconJoin     = "person.badge.plus"
	codeLength   = 12
	endsLayout   = dateLayout + ", " + clockLayout
	urlServerDoc = "https://github.com/ggfarmco/clubmate/blob/main/docs/board-server.md"

	textAsking      = "Asking…"
	textJoinClosed  = "This request is closed"
	textMakeLink    = "The link works for one person, for 24 hours. They open it and send you a code. With the code you let them in."
	textSendLink    = "When they open it, their name comes to your Needs you. They send you a code in your chat. You paste it there and let them in."
	textLinkGone    = "Clubmate keeps the text of a link only until it restarts. If you did not send this one, cancel it and make a new link."
	textLinkEnded   = "This link does not work any more: it was used or cancelled, or its time is over."
	actsInLine      = 24
	textCodeMatches = "The code matches the Mac that opened your link."
	textNoCode      = "This device shows no code, so it cannot join. Refuse, and ask for the link to be opened on a Mac."
	textWatches     = "Watches: only reads."
	textServerIs    = "It is a small Linux program that your team runs. People can open the board there also when this Mac sleeps. Agents work only on this Mac."
)

func joinPage(board, need string) string {
	return teamQuery(board, queryJoin, need)
}

func teamQuery(board, key, value string) string {
	return teamPage(board) + "?" + url.Values{key: {value}}.Encode()
}

func peopleFormOf(q url.Values) pageForm {
	switch {
	case q.Get(queryJoin) != "":
		return pageForm{Kind: formJoin, About: q.Get(queryJoin)}
	case q.Get(queryPerson) != "":
		return pageForm{Kind: formPerson, About: q.Get(queryPerson)}
	case q.Get(queryInvite) != "":
		return pageForm{Kind: formInvite, About: q.Get(queryInvite)}
	case q.Get(queryForm) == formInvite:
		return pageForm{Kind: formInvite}
	}
	return pageForm{}
}

func (f pageForm) page(board string) string {
	switch {
	case f.Kind == formJoin:
		return joinPage(board, f.About)
	case f.Kind == formPerson:
		return teamQuery(board, queryPerson, f.About)
	case f.About != "":
		return teamQuery(board, queryInvite, f.About)
	}
	return teamQuery(board, queryForm, formInvite)
}

func (f pageForm) row() string {
	switch {
	case f.About == "":
		return ""
	case f.Kind == formJoin:
		return rowJoin + f.About
	case f.Kind == formPerson:
		return rowPerson + f.About
	}
	return rowInvite + f.About
}

func isPeopleForm(kind string) bool {
	return kind == formInvite || kind == formJoin || kind == formPerson
}

func avatarOf(name, colour string) *sdui.Avatar {
	first, _ := utf8.DecodeRuneInString(name)
	if name == "" {
		first = '?'
	}
	return &sdui.Avatar{Text: strings.ToUpper(string(first)), Colour: colour}
}

func (a *app) peopleRows(ws string, b Board, page string) []sdui.Item {
	if a.watches() {
		return a.watchedPeople(ws, b)
	}
	sh, ok := a.store.share(ws, b.ID)
	if !ok {
		return nil
	}
	items := []sdui.Item{{ID: "people", Label: "People", Section: true, Cells: []sdui.ItemCell{{Text: "Access"}, {Text: "Current cards"}}, Grid: &sdui.ItemGrid{Label: "People"}}}
	for _, j := range a.waitingJoins(ws, b.ID) {
		item := personRow(rowJoin+j.Need, joinTitle(j), accessWord(j.Level), sdui.GridNow{Text: "Opened the link at " + a.clock(j.At)})
		item.Avatar, item.Tone = avatarOf(j.Name, ""), toneWarning
		items = append(items, item)
	}
	title := serverTitle(sh.Server)
	if owner, ok := sh.person(sh.Owner); ok {
		var now []sdui.GridNow
		if n := a.boardNeedCount(ws, a.store.cards(ws, b.ID), b.ID); n > 0 {
			now = append(now, sdui.GridNow{Text: strconv.Itoa(n) + " in " + nameNeeds, Tone: "neutral"})
		}
		item := personRow(rowPerson+owner.ID, owner.Name+" (you)", accessWord(owner.Level), now...)
		item.Avatar = avatarOf(owner.Name, owner.Colour)
		items = append(items, item)
	}
	var quiet []person
	var people []sdui.Item
	for _, p := range sh.People {
		var now []sdui.GridNow
		switch {
		case p.ID == sh.Owner || p.State == boardwire.MemberRemoved && !p.Unsent:
			continue
		case p.State == boardwire.MemberRemoved:
			now = []sdui.GridNow{{Text: "Can still read the board until " + title + " answers", Icon: iconAlert, Tone: toneWarning}}
		case p.Unsent:
			now = []sdui.GridNow{{Text: "Gets in when " + title + " answers", Tone: "neutral"}}
		default:
			quiet = append(quiet, p)
		}
		item := personRow(rowPerson+p.ID, sh.label(p), accessWord(p.Level), now...)
		item.Avatar = avatarOf(p.Name, p.Colour)
		people = append(people, item)
	}
	if len(people) >= peopleShown {
		open := a.unfolded(ws, page)
		more := personRow(rowMorePeople, someNames(sh, quiet), "Watch")
		more.Icon = "chevron.right"
		if open {
			more.Label, more.Icon = "Show fewer people", "chevron.down"
			more.Grid.Label, more.Grid.Detail = more.Label, ""
		} else {
			people = slices.DeleteFunc(people, func(it sdui.Item) bool {
				return slices.ContainsFunc(quiet, func(p person) bool { return rowPerson+p.ID == it.ID })
			})
		}
		if len(quiet) > 1 {
			people = append(people, more)
		}
	}
	items = append(items, people...)
	for _, i := range a.openInvites(ws, b.ID) {
		item := personRow(rowInvite+i.ID, "Invitation", accessWord(i.Level), sdui.GridNow{Text: "Not opened yet", Detail: "ends " + i.Until.In(time.Local).Format(endsLayout), Tone: "neutral"})
		item.Icon = iconInvite
		items = append(items, item)
	}
	return items
}

func (a *app) openInvites(ws, board string) []invitation {
	return slices.DeleteFunc(slices.Clone(a.people.of(ws, board).Invites), func(i invitation) bool { return !i.Until.After(a.now()) })
}

func personRow(id, name, access string, now ...sdui.GridNow) sdui.Item {
	return sdui.Item{ID: id, Label: name, Detail: access, Caption: nowLine(now), Icon: iconAgent, Grid: &sdui.ItemGrid{Label: name, Detail: access, Apart: true, Now: now}}
}

func someNames(sh boardShare, people []person) string {
	var names []string
	for _, p := range people {
		names = append(names, sh.label(p))
	}
	if more := len(names) - namesInLine; more > 0 {
		return strings.Join(names[:namesInLine], ", ") + " and " + strconv.Itoa(more) + " more"
	}
	return texts.And(names)
}

func joinTitle(j joinAsk) string {
	return j.Name + " wants to join"
}

func (a *app) clock(at time.Time) string {
	at, now := at.In(time.Local), a.now().In(time.Local)
	if at.Format(time.DateOnly) == now.Format(time.DateOnly) {
		return at.Format(clockLayout)
	}
	return at.Format(endsLayout)
}

func (a *app) unfolded(ws, page string) bool { return a.visit != nil && a.visit.Folds[page] }
func (a *app) fold(ws, page string) {
	if a.visit != nil {
		a.visit.Folds[page] = !a.visit.Folds[page]
	}
}

type sideForm struct {
	title string
	body  []sdui.Node
	acts  []sdui.Node
}

func (a *app) peopleForm(ws, id string, b Board, f pageForm) sideForm {
	sh, shared := a.store.share(ws, b.ID)
	switch {
	case f.Done != "":
		title := f.Title
		return sideForm{title: title, body: []sdui.Node{sdui.Text(f.Done)}}
	case f.Kind == formJoin:
		return a.joinForm(ws, id, b, f)
	case !shared:
		return localForm(id, b)
	case f.Kind == formPerson:
		return a.personForm(id, sh, f)
	}
	return a.inviteForm(ws, id, b, sh, f)
}

func localForm(id string, b Board) sideForm {
	return sideForm{
		title: "Invite a person",
		body:  []sdui.Node{sdui.Text("First put " + b.Title + " on your team’s server. " + textServerIs), sdui.Markdown("[How to install it](" + urlServerDoc + ")")},
		acts:  []sdui.Node{primary(sdui.WithAction(sdui.Button(id+"/form/connect", "Connect a server…", ""), actionConnect))},
	}
}

func primary(n sdui.Node) sdui.Node {
	return sdui.WithShortcut(sdui.WithVariant(n, sdui.VariantPrimary), "cmd+return")
}

func (f pageForm) asks(n sdui.Node) sdui.Node {
	if f.Busy == n.ID {
		return sdui.WithLoading(n, textAsking)
	}
	if f.Busy != "" {
		return sdui.WithDisabled(n)
	}
	return n
}

func (a *app) inviteForm(ws, id string, b Board, sh boardShare, f pageForm) sideForm {
	switch sh.Phase {
	case phaseUploading:
		return sideForm{title: "Invite a person", body: []sdui.Node{sdui.Text(b.Title + " is on its way to " + serverTitle(sh.Server) + ". You can invite people when it is there.")}}
	case phaseReturning:
		return sideForm{title: "Invite a person", body: []sdui.Node{sdui.Text(b.Title + " goes back to this Mac: nobody can be invited now.")}}
	}
	if f.About == "" {
		return sideForm{
			title: "Invite a person",
			body:  []sdui.Node{sdui.Text(textWatches), sdui.MutedText(textMakeLink)},
			acts: []sdui.Node{
				f.asks(primary(sdui.WithAction(sdui.Button(id+"/form/make", "Make a link", ""), actionInviteMake))),
				sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCloseForm),
			},
		}
	}
	invites := a.openInvites(ws, b.ID)
	i := slices.IndexFunc(invites, func(i invitation) bool { return i.ID == f.About })
	if i < 0 {
		return sideForm{title: "Invitation", body: []sdui.Node{sdui.Text(textLinkEnded)}}
	}
	inv := invites[i]
	until := "It works for one person, until " + inv.Until.In(time.Local).Format(endsLayout) + "."
	cancel := f.asks(sdui.WithAction(sdui.Button(id+"/form/end", "Cancel the invitation", ""), actionInviteCancel))
	if inv.Link == "" {
		return sideForm{title: "Invitation", body: []sdui.Node{sdui.Text(until), sdui.MutedText(textLinkGone)}, acts: []sdui.Node{cancel}}
	}
	return sideForm{
		title: "Send this link",
		body:  []sdui.Node{sdui.MonoText(inv.Link), sdui.Text(until), sdui.MutedText(textSendLink)},
		acts:  []sdui.Node{primary(sdui.WithCopy(sdui.Button(id+"/form/copy", "Copy the link", "doc.on.doc"), inv.Link)), cancel},
	}
}

func (a *app) joinForm(ws, id string, b Board, f pageForm) sideForm {
	joins := a.waitingJoins(ws, b.ID)
	i := slices.IndexFunc(joins, func(j joinAsk) bool { return j.Need == f.About })
	if i < 0 {
		return sideForm{title: textJoinClosed}
	}
	j := joins[i]
	device := "Mac"
	if j.Kind == boardwire.DevicePhone {
		device = "iPhone"
	}
	if j.Device != "" {
		device += " “" + j.Device + "”"
	}
	refuse := f.asks(sdui.WithAction(sdui.Button(id+"/form/refuse", "Refuse", ""), actionJoinRefuse))
	out := sideForm{
		title: joinTitle(j),
		body: []sdui.Node{
			sdui.Text("Opened your link at " + a.clock(j.At) + " on the " + device + " and typed the name " + j.Name + "."),
			sdui.MutedText(accessWord(j.Level) + ": only reads."),
		},
	}
	if len(j.Key) == 0 {
		out.body, out.acts = append(out.body, sdui.Text(textNoCode)), []sdui.Node{refuse}
		return out
	}
	field := sdui.WithMono(sdui.TextField(id+"/form/code", "", "Paste the code"))
	let := sdui.WithForm(primary(sdui.WithAction(sdui.Button(id+"/form/let", "Let "+j.Name+" in", ""), actionJoinLet)))
	out.body = append(out.body, sdui.WithNeedsAny(sdui.Form(id+"/form", sdui.Text("Code from "+j.Name), field, sdui.MutedText(j.Name+" sees a code on the screen and sends it to you in your chat."), let), []string{field.ID}))
	out.acts = []sdui.Node{refuse}
	return out
}

func typedCode(code string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, strings.TrimSpace(code))
}

func (a *app) personForm(id string, sh boardShare, f pageForm) sideForm {
	p, ok := sh.person(f.About)
	if !ok || p.State == boardwire.MemberRemoved && !p.Unsent {
		return sideForm{title: "This person is not on the board"}
	}
	name, title := sh.label(p), serverTitle(sh.Server)
	if p.State == boardwire.MemberRemoved {
		return sideForm{title: name, body: []sdui.Node{sdui.Text(removedText(name, title))}}
	}
	about := []string{p.Device}
	if !p.Since.IsZero() {
		about = append(about, "joined "+p.Since.In(time.Local).Format(dateLayout))
	}
	line := strings.Join(slices.DeleteFunc(about, func(s string) bool { return s == "" }), keySeparator)
	if p.ID == sh.Owner {
		return sideForm{title: name + " (you)", body: []sdui.Node{sdui.Text("Owner: agents work on this Mac only."), sdui.MutedText(cmp.Or(p.Device, "This Mac"))}}
	}
	out := sideForm{title: name, body: []sdui.Node{sdui.MutedText(line), sdui.Text(textWatches)}}
	if p.Unsent {
		out.body = append(out.body, sdui.Text(name+" gets in when "+title+" answers."))
	}
	remove := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/remove", "Remove "+name+"…", ""), actionPersonRemove), sdui.VariantDanger)
	question := name + " can no longer open the board, on any device. The name stays in the threads. What " + name + " has read stays read."
	out.acts = []sdui.Node{f.asks(sdui.WithConfirmMessage(remove, "Remove "+name+"?", question))}
	return out
}

func removedText(name, server string) string {
	return "This Mac takes nothing more from " + name + ". " + name + " can still read the board; that ends when " + server + " is back."
}

func (a *app) peopleFormView(ws, id string, b Board, f pageForm, mac bool) sdui.Node {
	form := a.peopleForm(ws, id, b, f)
	body := form.body
	if f.Error != "" {
		body = append(body, sdui.WithTone(sdui.Text(f.Error), toneDanger))
	}
	if len(form.acts) == 0 && mac {
		form.acts = []sdui.Node{sdui.WithAction(sdui.Button(id+"/form/done", "Close", ""), actionCloseForm)}
	}
	if len(form.acts) > 0 {
		body = append(body, actsNode(form.acts))
	}
	if !mac {
		return sdui.VStack(sdui.Header(form.title, sdui.HeaderProps{Meta: b.Title, Large: true}), sdui.Scroll(sdui.WithInset(sdui.WithGap(sdui.VStack(body...), 2*formGap), sdui.InsetPage)))
	}
	head := sdui.HStack(sdui.WithLines(sdui.StrongText(form.title), 2), sdui.Spacer(), closeFormButton(id))
	return sdui.Scroll(sdui.WithInset(sdui.WithGap(sdui.VStack(append([]sdui.Node{head}, body...)...), 2*formGap), sdui.InsetPage))
}

func actsNode(acts []sdui.Node) sdui.Node {
	long := 0
	for _, n := range acts {
		label, _ := n.Props["label"].(string)
		long += utf8.RuneCountInString(label)
	}
	if len(acts) == 1 || long <= actsInLine {
		return sdui.HStack(acts...)
	}
	rows := make([]sdui.Node, len(acts))
	for i, n := range acts {
		rows[i] = sdui.HStack(n)
	}
	return sdui.WithGap(sdui.VStack(rows...), formGap)
}

func (a *app) joinCardForm(ws, id, need string) (Board, pageForm, bool) {
	f := a.form(ws, id)
	if f.Kind != formJoin {
		f = pageForm{Kind: formJoin, About: need}
	}
	board, _, ok := a.joinByNeed(ws, need)
	if !ok {
		board = f.Board
	}
	b, known := a.store.board(ws, board)
	return b, f, known && (ok || f.Done != "")
}

func (a *app) joinCardView(ws, id string, b Board, f pageForm, mac bool) sdui.Node {
	return pageKeys(id, personActions(f.Kind, f.Done != ""), a.peopleFormView(ws, id, b, f, mac))
}

func (a *app) joinCardAct(ctx context.Context, ev pluginsdk.UIEvent, id string, b Board, f pageForm, mac bool) (any, error) {
	if out, handled, err := a.peopleAct(ctx, ev, id, b, f, mac); handled {
		return out, err
	}
	closes := ev.Action == actionCloseForm
	if ev.Action == actionKey {
		combo, _ := stringValue(ev.Value)
		closes = combo == sdui.KeyEsc
	}
	if !closes {
		return nil, nil
	}
	a.setForm(ev.WorkspaceID, id, pageForm{})
	if !mac {
		return replacePage(pageNeeds), nil
	}
	return a.goBack(ctx, ev.WorkspaceID, id)
}

func (a *app) openPeopleForm(ctx context.Context, ws, id string, b Board, f pageForm, mac bool) (any, error) {
	f.Board = b.ID
	if !mac {
		page := f.page(b.ID)
		a.setForm(ws, page, f)
		return openPage(page), nil
	}
	a.setForm(ws, id, f)
	if f.Kind != formJoin {
		return nil, nil
	}
	return nil, a.focusNode(ctx, ws, id, "form/code")
}

func (a *app) openPeopleStop(ctx context.Context, ws, id string, b Board, target string, mac bool) (out any, handled bool, err error) {
	if target == rowMorePeople {
		a.fold(ws, id)
		return nil, true, nil
	}
	for prefix, kind := range map[string]string{rowJoin: formJoin, rowPerson: formPerson, rowInvite: formInvite} {
		if about, ok := strings.CutPrefix(target, prefix); ok {
			out, err = a.openPeopleForm(ctx, ws, id, b, pageForm{Kind: kind, About: about}, mac)
			return out, true, err
		}
	}
	return nil, false, nil
}

func (a *app) peopleAct(ctx context.Context, ev pluginsdk.UIEvent, id string, b Board, f pageForm, mac bool) (out any, handled bool, err error) {
	ws := ev.WorkspaceID
	switch ev.Action {
	case actionConnect:
		out, err = a.show(ctx, ws, movePage(b.ID), mac)
		return out, true, err
	case actionInviteMake, actionInviteCancel, actionJoinLet, actionJoinRefuse, actionPersonRemove:
		if ev.Agent || ev.Caller != "" {
			return nil, true, errUserOnlyTeam
		}
		if f.Kind == formJoin {
			if ev.Action != actionJoinLet && ev.Action != actionJoinRefuse {
				return nil, true, errNoPage
			}
			f.Code = fieldsValue(ev.Value)[id+"/form/code"]
		}
		f.Board = b.ID
		a.peopleAsk(ev, id, b, f, mac)
		if a.visit == nil || a.visit.nav == nil {
			return nil, true, pluginsdk.ErrGone
		}
		return nil, true, nil
	}
	return nil, false, nil
}

func (a *app) peopleAsk(ev pluginsdk.UIEvent, id string, b Board, f pageForm, mac bool) {
	ws := ev.WorkspaceID
	sh, _ := a.store.share(ws, b.ID)
	server := serverTitle(sh.Server)
	switch {
	case ev.Action == actionInviteMake && f.Kind == formInvite && f.About == "":
		a.askTeam(ev, id, f, id+"/form/make", server, mac, cmdid.FactoryInvite, boardArgs{Board: b.ID}, func(f *pageForm, out any) {
			if made, ok := out.(inviteReply); ok {
				f.About = made.Invite
			}
		})
	case ev.Action == actionInviteCancel && f.Kind == formInvite && f.About != "":
		a.askTeam(ev, id, f, id+"/form/end", server, mac, cmdid.FactoryInviteCancel, inviteCancelArgs{Board: b.ID, Invite: f.About}, func(f *pageForm, _ any) {
			f.Title, f.Done = "Invitation", textLinkEnded
		})
	case ev.Action == actionPersonRemove && f.Kind == formPerson:
		p, _ := sh.person(f.About)
		name := sh.label(p)
		a.askTeam(ev, id, f, id+"/form/remove", server, mac, cmdid.FactoryPersonRemove, personArgs{Board: b.ID, Person: f.About}, func(f *pageForm, out any) {
			f.Title, f.Done = name, name+" can no longer open the board."
			if waits(out) {
				f.Done = removedText(name, server)
			}
		})
	case f.Kind == formJoin:
		joins := a.waitingJoins(ws, b.ID)
		i := slices.IndexFunc(joins, func(j joinAsk) bool { return j.Need == f.About })
		if i < 0 {
			return
		}
		j, let, button := joins[i], ev.Action == actionJoinLet, "/form/refuse"
		if let {
			button = "/form/let"
		}
		a.askTeam(ev, id, f, id+button, server, mac, cmdid.FactoryJoinAnswer, joinAnswerArgs{Board: b.ID, Join: j.ID, Code: f.Code, Let: let}, func(f *pageForm, out any) {
			f.Title = j.Name
			switch {
			case !let:
				f.Done = "You refused. The link does not work any more."
			case waits(out):
				f.Done = j.Name + " gets in when " + server + " answers."
			default:
				f.Done = j.Name + " can read the board now."
			}
		})
	}
}

func waits(out any) bool {
	reply, ok := out.(peopleReply)
	return ok && reply.Waiting != ""
}

func (a *app) askTeam(ev pluginsdk.UIEvent, id string, f pageForm, button, server string, mac bool, command string, args any, done func(*pageForm, any)) {
	if a.visit == nil {
		return
	}
	ws, ticket := ev.WorkspaceID, ids.New("reply")
	params := maps.Clone(ev.Params)
	if params == nil {
		params = sdui.Params{}
	}
	route := ev.Route
	if route == screenCard {
		route = screenPeople
		params = sdui.Params{paramBoard: f.Board, paramForm: formJoin, "subject": f.About}
	}
	params["reply"] = ticket
	a.visit.nav = navInstead(place{route, params})
	key := teamReplyKey{ws, ticket}
	a.teamReplies.Store(key, teamReply{waiting: true})
	a.pl.wg.Add(1)
	go func() {
		defer a.pl.wg.Done()
		ctx, cancel := context.WithTimeout(withAction(a.pl.bg), askLimit)
		defer cancel()
		out, err := a.run(ctx, ev, command, args)
		result := teamReply{}
		if err != nil {
			result.problem = askWords(err, server)
		} else {
			done(&f, out)
			result.title, result.message = f.Title, f.Done
			if f.Next != "" {
				result.target, _ = a.routeOf(ws, f.Next)
			} else if f.Kind == formInvite && f.Done == "" {
				result.target, _ = a.routeOf(ws, f.page(f.Board))
			}
		}
		a.teamReplies.Store(key, result)
		time.AfterFunc(teamReplyLife, func() { a.teamReplies.Delete(key) })
		if a.uiHost != nil {
			logUI("team reply", a.uiHost.Invalidate(a.pl.bg, ws, screenTeamReply, sdui.Params{"reply": ticket}))
		}
	}()
}

type teamReplyKey struct{ ws, ticket string }
type teamReply struct {
	waiting                 bool
	title, message, problem string
	target                  place
}

func (a *app) teamReplyScreen(_ context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	raw, ok := a.teamReplies.Load(teamReplyKey{r.WorkspaceID, r.Params["reply"]})
	if !ok {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	reply := raw.(teamReply)
	var n sdui.Node
	switch {
	case reply.waiting:
		n = sdui.MutedText(textAsking)
	case reply.problem != "":
		n = sdui.WithTone(sdui.Text(reply.problem), toneDanger)
	case reply.target.Route != "":
		n = onTap(sdui.Button("continue", "Open", ""), reply.target.act(sdui.DoReplace))
	default:
		n = sdui.VStack(sdui.StrongText(reply.title), sdui.Text(cmp.Or(reply.message, "Done")))
	}
	return sdui.Screen{Tree: n, Meta: sdui.ScreenMeta{Title: "Team"}}, nil
}

func askWords(err error, server string) string {
	refusal, _ := errors.AsType[*boardwire.Error](err)
	switch {
	case errors.Is(err, errNoServer), errors.Is(err, context.DeadlineExceeded):
		return server + " does not answer. Nothing changed. Try again later."
	case refusal == nil:
		return titleCase(strings.TrimPrefix(err.Error(), "invalid_params: ")) + "."
	}
	switch refusal.Code {
	case boardwire.CodeLinkUsed:
		return "This link was already used. A link works once, for one person. Ask for a new one."
	case boardwire.CodeLinkExpired:
		return "This link has ended: it works for 24 hours. Ask for a new one."
	case boardwire.CodeLinkCancelled:
		return "This link was cancelled. Ask for a new one."
	case boardwire.CodeTooManyTries:
		return server + " got too many tries. Try again in an hour."
	case boardwire.CodeTooOldClient:
		return "Update Clubmate: " + server + " needs a newer version."
	case boardwire.CodeTooOldServer:
		return server + " needs an update. Ask whoever runs it."
	case boardwire.CodeServerFull:
		return server + " has no space left. Ask whoever runs it."
	case boardwire.CodeNoAccess:
		return server + " does not know this Mac any more. Open a link of the server again."
	case boardwire.CodeEngineMoved:
		return "Another Mac runs this board now."
	case boardwire.CodeStaleStorage:
		return "This Mac has an older copy of the board than " + server + "."
	}
	return cmp.Or(refusal.Message, server+" refused it.")
}
