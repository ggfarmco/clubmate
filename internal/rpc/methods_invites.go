package rpc

import (
	"cmp"
	"context"
	"errors"
	"os/user"

	"clubmate/internal/people"
	"clubmate/internal/workspace"
	"clubmate/pkg/contract"
)

// inviteMethods are the invitations of people and the requests of their devices. Only the plugin remote has an answer.
// Of these, only an Allow changes who has access.
func (s *Server) inviteMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		contract.MethodInviteList: method(func(ctx context.Context, p contract.InviteListParams) (contract.InviteList, error) {
			return ofRemote(ctx, s, "reads the invitations of a workspace", func() (contract.InviteList, error) {
				if p.By == nil || p.By.Kind != contract.KindApp || p.By.Session != "" {
					return contract.InviteList{}, deniedError("only a person in the app sees the invitations")
				}
				return s.people.Pending(ctx, p.By.Person, p.Workspace)
			})
		}),
		contract.MethodInviteMake: method(func(ctx context.Context, p contract.InviteMake) (contract.Invite, error) {
			return personAsks(ctx, s, "invites a person", p.PeopleAct, func(act people.Act) (contract.Invite, error) {
				if err := s.takesPeople(ctx, p.Invite.Access.Workspace); err != nil {
					return contract.Invite{}, err
				}
				return withoutCode(s.people.Invite(ctx, act, p.Invite))
			})
		}),
		contract.MethodInviteRevoke: method(func(ctx context.Context, p contract.InviteRevoke) (contract.Invite, error) {
			return personAsks(ctx, s, "takes an invitation back", p.PeopleAct, func(act people.Act) (contract.Invite, error) {
				return withoutCode(s.people.RevokeInvite(ctx, act, p.ID))
			})
		}),
		contract.MethodPeopleDevices: method(func(ctx context.Context, _ empty) ([]contract.DeviceBinding, error) {
			return ofRemote(ctx, s, "reads the pairings", func() ([]contract.DeviceBinding, error) {
				return s.people.Index(ctx, s.remote.ready.Computer, s.remote.ready.Generation)
			})
		}),
		contract.MethodInviteLook: method(func(ctx context.Context, p contract.InviteLook) (contract.InviteShown, error) {
			return ofRemote(ctx, s, "looks at an invitation", func() (contract.InviteShown, error) { return s.showInvite(ctx, p.CodeHash) })
		}),
		contract.MethodInviteJoin: method(func(ctx context.Context, p contract.InviteJoin) (contract.JoinState, error) {
			return ofRemote(ctx, s, "uses an invitation", func() (contract.JoinState, error) { return s.people.Join(ctx, p.CodeHash, p.Request) })
		}),
		contract.MethodRequestStatus: method(func(ctx context.Context, p contract.RequestStatus) (contract.JoinState, error) {
			return ofRemote(ctx, s, "looks at a request to join", func() (contract.JoinState, error) { return s.people.Status(ctx, p.ID, p.PublicKey) })
		}),
		contract.MethodRequestAnswer: method(func(ctx context.Context, p contract.RequestAnswer) (contract.JoinAnswer, error) {
			return changePeople(ctx, s, "answers a request to join", p.PeopleAct, func(act people.Act) (contract.JoinAnswer, contract.PeopleChanged, error) {
				return s.answerJoin(ctx, act, p)
			})
		}),
	}
}

func withoutCode(i contract.Invite, err error) (contract.Invite, error) {
	i.CodeHash = ""
	return i, err
}

func (s *Server) showInvite(ctx context.Context, codeHash string) (contract.InviteShown, error) {
	shown, err := s.people.Look(ctx, codeHash)
	if err != nil {
		return contract.InviteShown{}, err
	}
	ws, err := s.svc.GetWorkspace(ctx, shown.Workspace)
	if errors.Is(err, workspace.ErrNotFound) {
		return contract.InviteShown{}, people.Refusal{Reason: contract.RefusedRevoked, Text: "The workspace of this invitation is not here any more."}
	}
	if err != nil {
		return contract.InviteShown{}, err
	}
	shown.WorkspaceName = ws.Name
	if shown.From == "" {
		shown.From = "The owner"
		if me, err := user.Current(); err == nil {
			shown.From = cmp.Or(me.Name, shown.From)
		}
	}
	return shown, nil
}

// answerJoin checks the workspace only for an Allow: a request to a deleted workspace can still be refused.
func (s *Server) answerJoin(ctx context.Context, act people.Act, p contract.RequestAnswer) (contract.JoinAnswer, contract.PeopleChanged, error) {
	var changed contract.PeopleChanged
	if p.Allow {
		ws, err := s.people.RequestWorkspace(ctx, p.ID)
		if err == nil {
			err = s.takesPeople(ctx, ws)
		}
		if err != nil {
			return contract.JoinAnswer{}, changed, err
		}
	}
	out, err := s.people.Answer(ctx, act, people.Verdict{Request: p.ID, Allow: p.Allow, Seen: p.Seen, Computer: s.remote.ready.Computer, Generation: s.remote.ready.Generation})
	if err == nil && out.Device != nil {
		changed = contract.PeopleChanged{Person: out.Person.ID, Workspaces: []string{out.Access.Workspace}}
	}
	return out, changed, err
}
