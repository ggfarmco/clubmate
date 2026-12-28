package main

import (
	"cmp"
	"context"
	"crypto/ed25519"

	"slices"
	"strings"
	"time"

	"clubmate/pkg/boardwire"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	pageLink = "link"
	formLink = "link"

	actionLinkText  = "linkText"
	actionLinkGo    = "linkGo"
	actionLinkClear = "linkClear"
	actionLeave     = "leave"
	formLeave       = "leave"

	maxLinkText = 2048

	nameLink       = "Open a team link"
	labelFromList  = "Remove it from my list"
	textNotALink   = "This is not a link of a team server. Copy the whole link again, with all that stands after the #."
	textAnyLink    = "An invitation to a board, or the link that your team server printed."
	textAfterHost  = "Nothing of your boards goes to the server now. After this you choose which board to move there."
	textAfterAsk   = "The board’s owner confirms you first. Until then you see nothing of the board."
	textSendCode   = "Send this code to the person who invited you"
	removedShow    = "/again/"
	textSameChat   = "Use the chat where you got the link."
	textStaysHere  = "The board opens here when they let you in. You can close this page: it stays in the list on the left."
	textNoOwnCode  = "This Mac has lost the key for this request. Cancel it, and ask for a new link."
	textNotOnBoard = "You are no longer on this board."
)

func (a *app) teamName(server string) string {
	name := ""
	for _, t := range a.teams.known() {
		if t.URL == server {
			return t.Name
		}
		name = cmp.Or(name, t.Name)
	}
	return name
}

func (a *app) linkView(ctx context.Context, ws, id string, mac bool) sdui.Node {
	f := a.form(ws, id)
	header := sdui.Header(nameLink, sdui.HeaderProps{Icon: "link", Large: true})
	fieldID := id + "/link"
	field := sdui.WithMono(sdui.TextField(fieldID, f.Code, "Paste the link"))
	body := []sdui.Node{}
	cancel := sdui.WithAction(sdui.Button(id+"/cancel", "Cancel", ""), actionCancel)
	shut := sdui.WithAction(sdui.Button(id+"/clear", "Clear", ""), actionLinkClear)
	inv, err := boardwire.ParseInvite(f.Code)
	switch {
	case err != nil:
		open := sdui.WithForm(primary(sdui.WithAction(sdui.Button(id+"/open", "Open", ""), actionLinkText)))
		hint := sdui.MutedText(textAnyLink)
		if f.Code != "" {
			hint = sdui.WithTone(sdui.Text(textNotALink), toneDanger)
		}
		body = append(body, sdui.WithNeedsAny(sdui.Form(id+"/paste", section(sdui.StrongText("Link"), field), hint, sdui.HStack(open, cancel)), []string{fieldID}))
		body = append(body, a.removedBoards(ws, id, f)...)
	default:
		host := serverTitle(inv.Server)
		what, seen, next, press := "An invitation to a board on "+host+".", "The board’s owner and everybody on the board see it.", textAfterAsk, "Ask to join"
		if inv.Host {
			what, seen, next, press = host+" is your team server. With this link you can move your boards there.", "People on your boards see this name.", textAfterHost, "Connect"
		}
		name := id + "/form/name"
		form := []sdui.Node{
			sdui.Text(what),
			section(sdui.StrongText("Your name"), sdui.TextField(name, cmp.Or(f.About, a.teamName(inv.Server)), "Your name"), sdui.MutedText(seen)),
			sdui.MutedText(next),
		}
		if f.Error != "" {
			form = append(form, sdui.WithTone(sdui.Text(f.Error), toneDanger))
		}
		form = append(form, sdui.HStack(f.asks(sdui.WithForm(primary(sdui.WithAction(sdui.Button(id+"/form/go", press, ""), actionLinkGo)))), shut, cancel))
		body = append(body, sdui.WithNeedsAny(sdui.WithAction(pageForms(id, form), actionLinkGo), []string{name}))
	}
	return pageKeys(id, linkActions(), sdui.VStack(header, pageBody(body...)))
}

func (a *app) removedBoards(ws, id string, f pageForm) []sdui.Node {
	var rows []sdui.Node
	for _, b := range a.store.boards(ws) {
		if a.forgotten(ws, b.ID) {
			rows = append(rows, sdui.HStack(sdui.Text(b.Title), f.asks(sdui.WithAction(sdui.Button(id+removedShow+b.ID, "Show it in the list again", ""), actionForget))))
		}
	}
	if len(rows) == 0 {
		return nil
	}
	return []sdui.Node{section(append([]sdui.Node{sdui.StrongText("Removed from this Mac")}, rows...)...)}
}

func pageBody(nodes ...sdui.Node) sdui.Node {
	return sdui.Scroll(sdui.WithInset(sdui.WithGap(sdui.VStack(nodes...), 2*formGap), sdui.InsetPage))
}

func pageForms(id string, nodes []sdui.Node) sdui.Node {
	return sdui.Form(id+"/form", sdui.WithGap(sdui.VStack(nodes...), 2*formGap))
}

func isEsc(ev pluginsdk.UIEvent) bool {
	combo, _ := stringValue(ev.Value)
	return ev.Action == actionKey && combo == sdui.KeyEsc
}

func (a *app) linkAct(ctx context.Context, ev pluginsdk.UIEvent, id string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	f := a.form(ws, id)
	switch {
	case isEsc(ev), ev.Action == actionCancel:
		a.setForm(ws, id, pageForm{})
		return a.show(ctx, ws, pageNeeds, mac)
	case ev.Agent || ev.Caller != "":
		return nil, errUserOnlyTeam
	case f.Busy != "":
		return nil, nil
	}
	switch ev.Action {
	case actionForget:
		board, ok := strings.CutPrefix(ev.NodeID, id+removedShow)
		if !ok || !a.forgotten(ws, board) {
			return nil, nil
		}
		sh, _ := a.store.share(ws, board)
		a.askTeam(ev, id, f, ev.NodeID, serverTitle(sh.Server), mac, cmdid.FactoryBoardForget, forgetArgs{Board: board, Undo: true}, func(*pageForm, any) {})
	case actionLinkText:
		text := strings.TrimSpace(fieldsValue(ev.Value)[id+"/link"])
		if text == "" || len(text) > maxLinkText {
			return nil, boardwire.ErrLink
		}
		a.setForm(ws, id, pageForm{Kind: formLink, Code: text})
	case actionLinkClear:
		a.setForm(ws, id, pageForm{Kind: formLink})
	case actionLinkGo:
		inv, err := boardwire.ParseInvite(f.Code)
		if err != nil {
			return nil, nil
		}
		command := cmdid.FactoryTeamJoin
		if inv.Host {
			command = cmdid.FactoryTeamConnect
		}
		f.About = fieldsValue(ev.Value)[id+"/form/name"]
		a.askTeam(ev, id, f, id+"/form/go", serverTitle(inv.Server), mac, command, teamConnectArgs{Link: f.Code, Name: f.About}, func(f *pageForm, out any) {
			f.Next = movePage(boardNew)
			if made, ok := out.(map[string]string); ok && made["board"] != "" {
				f.Next = boardPage(made["board"])
			}
		})
	}
	return nil, nil
}

type teamLinkArgs struct {
	Link string `json:"link,omitempty"`
}

func teamLinkCommand(a *app, ctx context.Context, ws string, args teamLinkArgs) (any, error) {
	if len(args.Link) > maxLinkText {
		return nil, boardwire.ErrLink
	}
	if a.uiHost == nil {
		return nil, nil
	}
	return nil, a.uiHost.ShowPlace(ctx, ws, screenLink, sdui.Params{"link": args.Link})
}

func (a *app) linkedView(ws, id string, st linkStatus) sdui.Node {
	host, owner := hostOf(st.Server), cmp.Or(st.Owner, namelessOwner)
	leave := func(label string) sdui.Node {
		return sdui.WithAction(sdui.Button(id+"/leave", label, ""), actionLeave)
	}
	title, icon, meta := cmp.Or(st.Title, "New board"), "square.grid.3x2", host
	var body []sdui.Node
	switch {
	case st.State == linkRetired:
		body = []sdui.Node{sdui.StrongText(owner + " took this board back at " + a.clock(st.EndedAt)), sdui.MutedText("It is not on " + host + " any more."), leave(labelFromList)}
	case st.State == linkRefused:
		body = []sdui.Node{sdui.StrongText(textJoinClosed), sdui.MutedText("The owner refused it, or the invitation ended. Ask for a new link."), leave(labelFromList)}
	case st.ended():
		body = []sdui.Node{sdui.StrongText(textNotOnBoard), sdui.MutedText("The copy of the board on this Mac is deleted."), leave(labelFromList)}
	case st.State == boardwire.MemberIn && st.Trouble != "":
		body = []sdui.Node{sdui.WithTone(sdui.Text(troubleWords(st.err, host)), toneWarning), leave("Leave the board")}
	case st.State == boardwire.MemberIn && st.Offline:
		body = []sdui.Node{sdui.WithTone(sdui.Text("No connection to "+host+". The board opens here when the server is back."), toneWarning), leave("Leave the board")}
	case st.State == boardwire.MemberIn:
		body = []sdui.Node{sdui.MutedText(textReading)}
	default:
		title, icon = "Waiting for the owner", "clock"
		body = a.codeNodes(id, st)
		if st.Offline {
			body = append(body, sdui.WithTone(sdui.Text(host+" does not answer. The request stays there."), toneWarning))
		}
		body = append(body, sdui.WithConfirmMessage(leave("Cancel my request…"), "Cancel your request?", "The link is used now. To ask again you need a new link."))
	}
	header := sdui.Header(title, sdui.HeaderProps{Icon: icon, Meta: meta, Large: true})
	return pageKeys(id, linkedActions(st.State == boardwire.MemberWaiting), sdui.VStack(header, pageBody(body...)))
}

func (a *app) codeNodes(id string, st linkStatus) []sdui.Node {
	all := a.teams.known()
	i := slices.IndexFunc(all, func(t teamServer) bool { return t.URL == st.Server })
	if i < 0 || len(all[i].Public) != ed25519.PublicKeySize {
		return []sdui.Node{sdui.Text(textNoOwnCode)}
	}
	code := boardwire.DeviceCode(all[i].Public)
	return []sdui.Node{
		section(sdui.StrongText(textSendCode), sdui.MutedText(textSameChat)),
		sdui.HStack(sdui.TitleText(code), sdui.WithVariant(sdui.WithShortcut(sdui.WithCopy(sdui.Button(id+"/copy", "Copy", "doc.on.doc"), code), "cmd+c"), sdui.VariantPrimary)),
		sdui.Text(textStaysHere),
	}
}

func (a *app) linkedAct(ctx context.Context, ev pluginsdk.UIEvent, id string, w *watched, mac bool) (any, error) {
	if ev.Action != actionLeave {
		return nil, nil
	}
	if _, err := a.leaveBoard(ctx, ev, w.status()); err != nil {
		return nil, err
	}
	if !mac {
		return replacePage(pageNeeds), nil
	}
	return a.show(ctx, ev.WorkspaceID, pageNeeds, true)
}

func (a *app) dayClock(at time.Time) string {
	at = at.In(time.Local)
	if now := a.now().In(time.Local); at.Format(time.DateOnly) == now.Format(time.DateOnly) {
		return "today at " + at.Format(clockLayout)
	}
	return "on " + at.Format(dateLayout) + " at " + at.Format(clockLayout)
}
