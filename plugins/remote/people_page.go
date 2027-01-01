package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/tunnel"
)

const (
	routePeople = "remote.people"

	actPersonInvite = "invite"
	actInviteRevoke = "revokeInvite"
	actJoinAllow    = "allow"
	actJoinRefuse   = "refuse"
	actPersonSave   = "save"
	actPersonRemove = "remove"

	personParam  = "person"
	requestParam = "invite"
	formParam    = "form"
	formNew      = "new"
	formEdit     = "edit"

	// hostLine is the line of this computer among the devices of the owner.
	hostLine = "host"

	byLink = "copy"
	byQR   = "qr"

	peopleFilterFrom = 8
	runWarning       = "Agents run commands. Through them, this person can read and change everything your account can, including keys and other people’s sessions."
)

var (
	errNamesNobody  = errors.New("the press names no person or request")
	errPersonMoved  = errors.New("this was changed in the meantime. Close the form and look at it again")
	errNotHere      = errors.New("this person has no access to this workspace now")
	errNoBoardsRead = errors.New("The boards could not be loaded. Try again.")

	errOutsideUnread = errors.New("Nothing is saved: Clubmate can’t check the boards outside your list now. Try again, or choose All boards.")
	errOutsideMoved  = errors.New("Nothing is saved: the boards changed while this form was open. Look at the boards again, then save.")
)

// peoplePage is what one person sees of the people of a workspace.
type peoplePage struct {
	by       string
	space    string
	computer string
	model    string
	spaces   map[string]string
	list     contract.InviteList
	boards   []boardName
	noBoards bool
	outside  outsideBoards
	devices  map[string][]deviceView
}

// personPress names what a press is about. Seen is what the page showed when the person began to type.
type personPress struct {
	ID   string `json:"id"`
	Seen string `json:"seen"`
	Way  string `json:"way"`
	// Outside marks the boards outside the list that the form counted.
	Outside string `json:"outside"`
}

func (g *access) addPeople(h *pluginsdk.Host) {
	h.Route(routePeople, func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
		a := g.app()
		if a == nil {
			return sdui.Screen{}, errAdmission
		}
		return a.peopleScreen(ctx, r)
	})
	for action, do := range map[string]peopleAction{
		actPersonInvite: (*app).pressInvite,
		actPersonSave:   (*app).pressSavePerson,
		actInviteRevoke: func(a *app, ctx context.Context, act contract.PeopleAct, _ pluginsdk.UIEvent, to personPress) (sdui.Result, error) {
			return sdui.Result{}, a.revokeInvite(ctx, act, to.ID)
		},
		actPersonRemove: func(a *app, ctx context.Context, act contract.PeopleAct, ev pluginsdk.UIEvent, to personPress) (sdui.Result, error) {
			_, err := askCore[contract.AccessTaken](ctx, a.srv.ask, contract.MethodPeopleRemove, contract.PersonRemove{PeopleAct: act, Person: to.ID, Workspace: ev.WorkspaceID})
			return peoplePop, err
		},
		actJoinAllow:  answerPress(true),
		actJoinRefuse: answerPress(false),
	} {
		g.onPeople(h, action, do)
	}
}

var peoplePop = sdui.Result{Nav: &sdui.Nav{Pop: true}}

type peopleAction func(*app, context.Context, contract.PeopleAct, pluginsdk.UIEvent, personPress) (sdui.Result, error)

func answerPress(allow bool) peopleAction {
	return func(a *app, ctx context.Context, act contract.PeopleAct, _ pluginsdk.UIEvent, to personPress) (sdui.Result, error) {
		return peoplePop, a.answerJoin(ctx, contract.RequestAnswer{PeopleAct: act, ID: to.ID, Allow: allow, Seen: to.Seen})
	}
}

// onPeople runs an action for the person who made it, and draws the page again. The core decides whether they may.
func (g *access) onPeople(h *pluginsdk.Host, action string, do peopleAction) {
	h.On(routePeople, action, func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
		a := g.app()
		if a == nil {
			return sdui.Result{}, errAdmission
		}
		var to personPress
		if err := pluginsdk.DecodeArgs(ev.Value, &to); err != nil {
			return sdui.Result{}, err
		}
		if to.ID == "" && action != actPersonInvite {
			return sdui.Result{}, errNamesNobody
		}
		to.Seen = cmp.Or(ev.Seen, to.Seen)
		out, err := do(a, ctx, contract.PeopleAct{By: &ev.By, Operation: ev.RequestID}, ev, to)
		if err != nil {
			return sdui.Result{}, err
		}
		a.joining(ev.WorkspaceID)
		return out, nil
	})
}

// pressInvite gives the link in the answer to the press alone: the client copies it or shows its QR code. It is in no screen and no log.
func (a *app) pressInvite(ctx context.Context, act contract.PeopleAct, ev pluginsdk.UIEvent, to personPress) (sdui.Result, error) {
	var values map[string]any
	if err := json.Unmarshal(ev.Value, &values); err != nil {
		return sdui.Result{}, err
	}
	pg, err := a.peopleOf(ctx, *act.By, ev.WorkspaceID, true)
	if err != nil {
		return sdui.Result{}, err
	}
	edit := pg.edit(contract.Grant{Workspace: ev.WorkspaceID})
	if edit.lostBoards(values) {
		return sdui.Result{}, errNoBoardsRead
	}
	access, _ := edit.read(values)
	made, err := a.invitePerson(ctx, act, contract.Invite{For: inviteFor(values), Access: access})
	if err != nil {
		return sdui.Result{}, err
	}
	if to.Way == byQR {
		return sdui.Result{Value: map[string]string{byQR: made.Link}}, nil
	}
	return sdui.Result{Value: map[string]string{byLink: made.Link, "note": "The invitation is copied. It works once, for 24 h."}, Nav: peoplePop.Nav}, nil
}

// pressSavePerson writes what differs, the access and the words in one change, so a refused Save leaves both.
func (a *app) pressSavePerson(ctx context.Context, act contract.PeopleAct, ev pluginsdk.UIEvent, to personPress) (sdui.Result, error) {
	var values map[string]any
	if err := json.Unmarshal(ev.Value, &values); err != nil {
		return sdui.Result{}, err
	}
	pg, err := a.peopleOf(ctx, *act.By, ev.WorkspaceID, true)
	if err != nil {
		return sdui.Result{}, err
	}
	p, ok := pg.person(to.ID)
	if !ok {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	if to.Seen != shownSeen(p) {
		return sdui.Result{}, errPersonMoved
	}
	edit := pg.edit(p.Access)
	if edit.lostBoards(values) {
		return sdui.Result{}, errNoBoardsRead
	}
	if err := edit.movedOutside(values, to.Outside); err != nil {
		// The form stays open with what was typed, and gets the boards of now.
		a.joining(ev.WorkspaceID)
		return sdui.Result{}, err
	}
	access, given := edit.read(values)
	words := profile(values, p.Person)
	switch {
	case given:
		set := contract.GrantSet{PeopleAct: act, Grant: access}
		if words != p.Person {
			set.Words = &words
		}
		_, err = askCore[contract.Grant](ctx, a.srv.ask, contract.MethodPeopleGrant, set)
	case words != p.Person:
		_, err = askCore[contract.Person](ctx, a.srv.ask, contract.MethodPeopleSet, contract.PersonSet{PeopleAct: act, Person: words})
	}
	if err != nil {
		return sdui.Result{}, err
	}
	return peoplePop, nil
}

// giveBoard adds what a role of one board needs to the access of a person, for the one who gives the role. The core decides whether they may.
func (a *app) giveBoard(ctx context.Context, by contract.Subject, workspace string, to contract.BoardAccess) error {
	if to.Person == "" || to.Board == "" {
		return errNamesNobody
	}
	list, err := askCore[contract.InviteList](ctx, a.srv.ask, contract.MethodInviteList, contract.InviteListParams{By: &by, Workspace: workspace})
	if err != nil {
		return err
	}
	p, ok := peoplePage{list: list}.person(to.Person)
	switch {
	case !ok:
		return errNotHere
	case p.Fixed != "":
		return errors.New(p.Fixed)
	}
	next := p.Access.WithRole(to.Board)
	if sameBoards(next.Boards, p.Access.Boards) {
		return nil
	}
	act := contract.PeopleAct{By: &by, Operation: id.New("op")}
	if _, err := askCore[contract.Grant](ctx, a.srv.ask, contract.MethodPeopleGrant, contract.GrantSet{PeopleAct: act, Grant: next}); err != nil {
		return err
	}
	a.joining(workspace)
	return nil
}

func (a *app) peopleScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	a.peoplePages.Store(r.WorkspaceID, true)
	person, request, form := r.Params[personParam], r.Params[requestParam], r.Params[formParam]
	pg, err := a.peopleOf(ctx, contract.Subject{Kind: contract.KindApp, Person: r.Person}, r.WorkspaceID, person != "" || request != "" || form != "")
	if err != nil {
		return sdui.Screen{}, err
	}
	switch {
	case request != "":
		i := slices.IndexFunc(pg.list.Requests, func(w contract.WaitingRequest) bool { return w.Request.ID == request })
		if i < 0 {
			return sdui.Screen{}, pluginsdk.ErrGone
		}
		key, err := a.tun.key(ctx)
		if err != nil {
			return sdui.Screen{}, err
		}
		w := pg.list.Requests[i]
		return peopleOn("Request to join", pg.requestView(w, tunnel.DeviceCode(key.Public(), w.Request.PublicKey))), nil
	case person != "":
		p, ok := pg.person(person)
		switch {
		case !ok:
			return sdui.Screen{}, pluginsdk.ErrGone
		case form == "":
			return peopleOn(p.Name, pg.personView(p)), nil
		case p.Fixed != "":
			return peopleOn(p.Name, sdui.VStack(sdui.MutedText(p.Fixed), dismissButton("Close"))), nil
		}
		return peopleOn("Edit access", pg.editForm(p)), nil
	case form != "":
		return peopleOn("New invitation", pg.inviteForm()), nil
	}
	return peopleOn("People", pg.listView(time.Now())), nil
}

func peopleOn(title string, n sdui.Node) sdui.Screen {
	return sdui.Screen{Tree: sdui.Scroll(n), Meta: sdui.ScreenMeta{Title: title}}
}

// peopleOf reads the page as the person who looks, so it names only the workspaces and the boards that they see.
func (a *app) peopleOf(ctx context.Context, by contract.Subject, workspace string, withBoards bool) (peoplePage, error) {
	comp := a.ident.get()
	pg := peoplePage{by: by.Person, computer: cmp.Or(comp.Name, "this computer"), model: comp.Model, spaces: map[string]string{}, devices: map[string][]deviceView{}}
	var err error
	if pg.list, err = askCore[contract.InviteList](ctx, a.srv.ask, contract.MethodInviteList, contract.InviteListParams{By: &by, Workspace: workspace}); err != nil {
		return pg, err
	}
	spaces, err := a.srv.backend.Workspaces(ctx)
	if err != nil {
		return pg, err
	}
	for _, ws := range spaces {
		pg.spaces[ws.ID] = ws.Name
	}
	pg.space = cmp.Or(pg.spaces[workspace], "this workspace")
	for _, d := range a.srv.devices.list() {
		person := contract.PersonOwner
		if d.guest() {
			person = d.Person
		}
		pg.devices[person] = append(pg.devices[person], a.viewOf(d))
	}
	if withBoards {
		if pg.boards, err = a.srv.boardNames(ctx, workspace); err != nil {
			logEvent("people", "step", "boards", "err", err.Error())
			pg.noBoards = true
		} else if !pg.isOwner() {
			pg.outside = a.srv.boardsOutside(ctx, workspace)
		}
	}
	return pg, nil
}

func (s *server) boardNames(ctx context.Context, workspace string) ([]boardName, error) {
	ctx, cancel := context.WithTimeout(ctx, boardTitleWait)
	defer cancel()
	raw, err := s.backend.Run(ctx, cmdid.FactoryBoards, workspace, nil)
	if err != nil {
		return nil, err
	}
	var list []boardName
	return list, json.Unmarshal(raw, &list)
}

// boardsOutside finds the boards that the person of this call does not see. Factory gives their ids to this plugin alone.
func (s *server) boardsOutside(ctx context.Context, workspace string) outsideBoards {
	ctx, cancel := context.WithTimeout(ctx, boardTitleWait)
	defer cancel()
	var out outsideBoards
	raw, err := s.backend.Run(ctx, cmdid.FactoryBoardsOutside, workspace, nil)
	if err == nil {
		err = json.Unmarshal(raw, &out.ids)
	}
	if err != nil {
		logEvent("people", "step", "boards outside", "err", err.Error())
		return outsideBoards{unread: true}
	}
	return out
}

func (pg peoplePage) person(id string) (contract.PersonAccess, bool) {
	i := slices.IndexFunc(pg.list.People, func(p contract.PersonAccess) bool { return p.ID == id })
	if i < 0 {
		return contract.PersonAccess{}, false
	}
	return pg.list.People[i], true
}

func (pg peoplePage) isOwner() bool { return pg.by == contract.PersonOwner }

// edit is the form of an access. It has only what the core lets this person give.
func (pg peoplePage) edit(now contract.Grant) accessEdit {
	me, _ := pg.person(pg.by)
	e := accessEdit{now: now, noBoards: pg.noBoards, outside: pg.outside, gives: func(next contract.Grant) bool {
		return pg.isOwner() || me.Access.Gives(now, next)
	}}
	return e.withBoards(pg.boards)
}

func (pg peoplePage) keeps(p contract.PersonAccess) []string {
	var out []string
	for _, id := range p.Elsewhere {
		if name := pg.spaces[id]; name != "" {
			out = append(out, name)
		}
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return out
}
