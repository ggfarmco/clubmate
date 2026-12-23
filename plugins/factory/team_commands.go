package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/boardwire"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
)

const (
	deviceKeyAccount = "device"
	maxFolders       = 50
)

var (
	errUserOnlyTeam = errors.New("only the user can change the people and the team server of a board")
	errHostLink     = errors.New("invalid_params: this link invites a person to a board: use Open a team link")
	errNameNeeded   = errors.New("invalid_params: a name is needed")
	errServerNeeded = errors.New("invalid_params: server is not a team server that this Mac is connected to")
	errFolder       = errors.New("invalid_params: give an absolute path in path or folder")

	errTooManyFolders = errors.New("invalid_params: too many folders")
	errParentStopped  = errors.New("sharing of a folder above this is stopped: share that folder again")
)

var teamCommands = map[string]commandFunc{
	cmdid.FactoryTeamLink:     userOnly(teamLinkCommand),
	cmdid.FactoryTeamConnect:  userOnly(teamConnectCommand),
	cmdid.FactoryShare:        userOnly(shareCommand),
	cmdid.FactoryShareCancel:  userOnly(shareCancelCommand),
	cmdid.FactoryShareReturn:  userOnly(shareReturnCommand),
	cmdid.FactoryEngineTake:   userOnly(engineTakeCommand),
	cmdid.FactoryBoardForget:  userOnly(boardForgetCommand),
	cmdid.FactoryInvite:       userOnly(inviteCommand),
	cmdid.FactoryInviteCancel: userOnly(inviteCancelCommand),
	cmdid.FactoryJoinAnswer:   userOnly(joinAnswerCommand),
	cmdid.FactoryPersonRemove: userOnly(personRemoveCommand),
	cmdid.FactoryDocShare:     userOnly(docShareCommand),
	cmdid.FactoryTeamJoin:     userOnly(teamJoinCommand),
	cmdid.FactoryTeamLeave:    userOnly(teamLeaveCommand),
	cmdid.FactoryTeamShow:     userOnly(teamShowCommand),
}

type teamConnectArgs struct {
	Link string `json:"link"`
	Name string `json:"name"`
}

type teamShowArgs struct {
	Board string `json:"board"`
	Into  string `json:"into"`
}

type shareArgs struct {
	Board   string   `json:"board"`
	Server  string   `json:"server"`
	Folders []string `json:"folders,omitempty"`
	Replace bool     `json:"replace,omitempty"`
}

type shareReturnArgs struct {
	Board string `json:"board"`
	Alone bool   `json:"alone,omitempty"`
}

type forgetArgs struct {
	Board string `json:"board"`
	Undo  bool   `json:"undo,omitempty"`
}

type inviteCancelArgs struct {
	Board  string `json:"board"`
	Invite string `json:"invite"`
}

type inviteReply struct {
	Invite string    `json:"invite"`
	Link   string    `json:"link"`
	Until  time.Time `json:"until"`
}

type joinAnswerArgs struct {
	Board string `json:"board"`
	Join  string `json:"join"`
	Code  string `json:"code,omitempty"`
	Let   bool   `json:"let"`
}

type personArgs struct {
	Board  string `json:"board"`
	Person string `json:"person"`
}

type docShareArgs struct {
	Board  string `json:"board"`
	Path   string `json:"path,omitempty"`
	Folder string `json:"folder,omitempty"`
	On     bool   `json:"on"`
}

type peopleReply struct {
	Saved   bool   `json:"saved"`
	Waiting string `json:"waiting,omitempty"`
}

func userOnly[T any](fn func(a *app, ctx context.Context, ws string, args T) (any, error)) commandFunc {
	return withArgs(func(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args T) (any, error) {
		if !isUser(cmd) {
			return nil, errUserOnlyTeam
		}
		return fn(a, ctx, cmd.WorkspaceID, args)
	})
}

func teamConnectCommand(a *app, ctx context.Context, _ string, args teamConnectArgs) (any, error) {
	team, err := a.teamConnect(ctx, args.Link, args.Name)
	if err != nil {
		return nil, err
	}
	return map[string]string{"server": team.URL}, nil
}

func teamJoinCommand(a *app, ctx context.Context, ws string, args teamConnectArgs) (any, error) {
	lk, err := a.teamJoin(ctx, ws, args.Link, args.Name)
	if err != nil {
		return nil, err
	}
	return map[string]string{"board": lk.Board, "state": lk.State}, nil
}

func teamLeaveCommand(a *app, ctx context.Context, _ string, args forgetArgs) (any, error) {
	return nil, a.teamLeave(ctx, args.Board)
}

func teamShowCommand(a *app, ctx context.Context, _ string, args teamShowArgs) (any, error) {
	return nil, a.teamShow(ctx, args.Board, args.Into)
}

func shareCommand(a *app, ctx context.Context, ws string, args shareArgs) (any, error) {
	folders, err := cleanFolders(args.Folders)
	if err != nil {
		return nil, err
	}
	url, err := boardwire.ServerURL(args.Server)
	if err != nil {
		return nil, errServerNeeded
	}
	team, err := a.teams.server(ctx, url)
	if err != nil {
		return nil, errors.Join(errServerNeeded, err)
	}
	if args.Replace {
		return nil, a.shareReplace(ctx, ws, args.Board)
	}
	return nil, a.shareStart(ctx, ws, args.Board, team, folders)
}

func shareCancelCommand(a *app, ctx context.Context, ws string, args boardArgs) (any, error) {
	return nil, a.shareCancel(ctx, ws, args.Board)
}

func shareReturnCommand(a *app, ctx context.Context, ws string, args shareReturnArgs) (any, error) {
	if args.Alone {
		return nil, a.shareReturnAlone(ctx, ws, args.Board)
	}
	return nil, a.shareReturn(ctx, ws, args.Board)
}

func engineTakeCommand(a *app, ctx context.Context, ws string, args boardArgs) (any, error) {
	return nil, a.engineTake(ctx, ws, args.Board)
}

func boardForgetCommand(a *app, ctx context.Context, ws string, args forgetArgs) (any, error) {
	return nil, a.boardForget(ctx, ws, args.Board, !args.Undo)
}

func inviteCommand(a *app, ctx context.Context, ws string, args boardArgs) (any, error) {
	made, err := a.invite(ctx, ws, args.Board)
	if err != nil {
		return nil, err
	}
	return inviteReply{Invite: made.ID, Link: made.Link, Until: made.Until}, nil
}

func inviteCancelCommand(a *app, ctx context.Context, ws string, args inviteCancelArgs) (any, error) {
	return nil, a.inviteCancel(ctx, ws, args.Board, args.Invite)
}

func joinAnswerCommand(a *app, ctx context.Context, ws string, args joinAnswerArgs) (any, error) {
	return saved(a.joinAnswer(ctx, ws, args.Board, args.Join, args.Code, args.Let))
}

func personRemoveCommand(a *app, ctx context.Context, ws string, args personArgs) (any, error) {
	return saved(a.personRemove(ctx, ws, args.Board, args.Person))
}

func saved(err error) (any, error) {
	if errors.Is(err, errNoAnswerSaved) {
		return peopleReply{Saved: true, Waiting: err.Error()}, nil
	}
	if err != nil {
		return nil, err
	}
	return peopleReply{Saved: true}, nil
}

func docShareCommand(a *app, ctx context.Context, ws string, args docShareArgs) (any, error) {
	at := args.Path
	if at == "" {
		at = args.Folder
	}
	if (args.Path == "") == (args.Folder == "") || !filepath.IsAbs(at) {
		return nil, errFolder
	}
	return nil, a.docShare(ctx, ws, args.Board, filepath.Clean(at), args.On)
}

func (a *app) docShare(ctx context.Context, ws, board, at string, on bool) error {
	if err := a.guard(ctx, ws, board); err != nil {
		return err
	}
	same := func(dir string) bool { return strings.EqualFold(dir, at) }
	if _, err := a.store.mutateShare(ctx, ws, board, func(sh *boardShare) error {
		if on {
			sh.Hidden = slices.DeleteFunc(sh.Hidden, func(dir string) bool { return withinFold(dir, at) })
			if slices.ContainsFunc(sh.Hidden, func(dir string) bool { return withinFold(at, dir) }) {
				return errParentStopped
			}
			if len(sh.Folders) >= maxFolders {
				return errTooManyFolders
			}
			if !slices.ContainsFunc(sh.Folders, same) {
				sh.Folders = append(sh.Folders, at)
			}
			return nil
		}
		sh.Folders = slices.DeleteFunc(sh.Folders, same)
		if !slices.ContainsFunc(sh.Hidden, same) {
			sh.Hidden = append(sh.Hidden, at)
		}
		return nil
	}); err != nil {
		return err
	}
	a.resend(ws, board)
	return nil
}

func (a *app) resend(ws, board string) {
	if f := a.feedOf(ws, board); f != nil {
		f.mu.Lock()
		f.whole = true
		f.mu.Unlock()
		f.poke()
	}
	a.touch(ws, "", "")
}

func cleanFolders(folders []string) ([]string, error) {
	if len(folders) > maxFolders {
		return nil, errTooManyFolders
	}
	out := make([]string, 0, len(folders))
	for _, dir := range folders {
		if !filepath.IsAbs(dir) {
			return nil, errFolder
		}
		out = append(out, filepath.Clean(dir))
	}
	return slices.Compact(slices.Sorted(slices.Values(out))), nil
}

func (a *app) teamConnect(ctx context.Context, link, name string) (teamServer, error) {
	inv, err := boardwire.ParseInvite(link)
	if err != nil {
		return teamServer{}, err
	}
	if !inv.Host {
		return teamServer{}, errHostLink
	}
	team, _, err := a.teamEnter(ctx, inv, name)
	return team, err
}

func (a *app) teamEnter(ctx context.Context, inv boardwire.Invite, name string) (teamServer, boardwire.JoinReply, error) {
	var got boardwire.JoinReply
	if name = boardwire.CleanName(name); name == "" {
		return teamServer{}, got, errNameNeeded
	}
	key, err := a.teams.deviceKey(ctx, inv.Server)
	if err != nil {
		return teamServer{}, got, err
	}
	client, err := a.teams.client(ctx, inv.Server, "")
	if errors.Is(err, errNotConnected) {
		client, err = newBoardClient(inv.Server, nil)
	}
	if err != nil {
		return teamServer{}, got, err
	}
	args := boardwire.JoinArgs{Code: inv.Code, Host: inv.Host, Name: name, Kind: boardwire.DeviceMac, Device: a.engines.macName(ctx), Key: key.Public().(ed25519.PublicKey)}
	got, err = client.join(ctx, args)
	if errors.Is(err, &boardwire.Error{Code: boardwire.CodeNoAccess}) {
		if client, err = newBoardClient(inv.Server, nil); err != nil {
			return teamServer{}, got, err
		}
		got, err = client.join(ctx, args)
	}
	if err != nil {
		return teamServer{}, got, err
	}
	team, err := a.teams.server(ctx, inv.Server)
	if errors.Is(err, errNotConnected) {
		team, err = teamServer{URL: inv.Server, Name: name, Since: a.now()}, nil
	}
	if err != nil {
		return teamServer{}, got, err
	}
	team.Person, team.Device, team.Public = got.Person, got.Device, key.Public().(ed25519.PublicKey)
	team.Host = team.Host || inv.Host
	return team, got, a.teams.connect(context.WithoutCancel(ctx), team, got.Token)
}

func (t *teams) deviceKey(ctx context.Context, url string) (ed25519.PrivateKey, error) {
	account := boardAccount(url, deviceKeyAccount)
	seed, err := t.keys.load(ctx, account)
	if errors.Is(err, errNoTeamKey) {
		_, key, err := ed25519.GenerateKey(nil)
		if err != nil {
			return nil, err
		}
		return key, t.keys.save(ctx, account, key.Seed())
	}
	if err != nil {
		return nil, err
	}
	if len(seed) != ed25519.SeedSize {
		return nil, errors.New("the key of this Mac in the Keychain is damaged")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}
