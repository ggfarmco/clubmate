package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/people"
	"clubmate/internal/workspace"
	"clubmate/pkg/contract"
)

func (s *Server) peopleMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		contract.MethodPeopleList: method(func(ctx context.Context, p contract.WorkspaceParams) (contract.PeopleList, error) {
			if err := onlyPlugins(ctx, "reads the people of a workspace"); err != nil {
				return contract.PeopleList{}, err
			}
			return s.people.List(ctx, p.WorkspaceID)
		}),
		contract.MethodPeopleSet: method(func(ctx context.Context, p contract.PersonSet) (contract.Person, error) {
			return changePeople(ctx, s, "writes down a person", p.PeopleAct, func(act people.Act) (contract.Person, contract.PeopleChanged, error) {
				out, err := s.people.Set(ctx, act, p.Person)
				return out, contract.PeopleChanged{Person: p.Person.ID}, err
			})
		}),
		contract.MethodPeopleGrant: method(func(ctx context.Context, p contract.GrantSet) (contract.Grant, error) {
			out, err := changePeople(ctx, s, "gives access", p.PeopleAct, func(act people.Act) (contract.Grant, contract.PeopleChanged, error) {
				if err := s.takesPeople(ctx, p.Grant.Workspace); err != nil {
					return contract.Grant{}, contract.PeopleChanged{}, err
				}
				out, err := s.people.Grant(ctx, act, p.Grant, p.Words)
				return out, contract.PeopleChanged{Person: p.Grant.Person, Workspaces: []string{p.Grant.Workspace}}, err
			})
			if err == nil && p.Words != nil {
				// The words stand in every workspace of the person.
				s.tellPeople(ctx, contract.PeopleChanged{Person: p.Grant.Person})
			}
			return out, err
		}),
		contract.MethodPeopleRemove: method(func(ctx context.Context, p contract.PersonRemove) (contract.AccessTaken, error) {
			return changePeople(ctx, s, "takes access away", p.PeopleAct, func(act people.Act) (contract.AccessTaken, contract.PeopleChanged, error) {
				out, err := s.people.Withdraw(ctx, act, p.Person, p.Workspace)
				return out, contract.PeopleChanged{Person: p.Person, Workspaces: out.Workspaces}, err
			})
		}),
		contract.MethodAccessRecheck: method(s.accessRecheck),
	}
}

// changePeople runs a change that a person asked the plugin remote for. After the commit it closes the lines of the one whose access
// changed and tells the plugins. The store decides whether this person may do it. A repeat closes and tells again: the first time
// could have stopped after the commit.
func changePeople[T any](ctx context.Context, s *Server, does string, asked contract.PeopleAct, do func(people.Act) (T, contract.PeopleChanged, error)) (T, error) {
	var changed contract.PeopleChanged
	out, err := personAsks(ctx, s, does, asked, func(act people.Act) (out T, err error) {
		out, changed, err = do(act)
		if err == nil && len(changed.Workspaces) > 0 {
			s.stopPerson(changed.Person)
		}
		return out, err
	})
	if err == nil && (changed.Person != "" || len(changed.Workspaces) > 0) {
		s.tellPeople(ctx, changed)
	}
	return out, err
}

// personAsks runs what a person asked the plugin remote for on the page of an app.
func personAsks[T any](ctx context.Context, s *Server, does string, asked contract.PeopleAct, do func(people.Act) (T, error)) (T, error) {
	return ofRemote(ctx, s, does, func() (out T, err error) {
		act, err := personActs(asked)
		if err != nil {
			return out, err
		}
		return do(act)
	})
}

// ofRemote answers the plugin remote alone, with the reason of a refusal.
func ofRemote[T any](ctx context.Context, s *Server, does string, do func() (T, error)) (T, error) {
	var out, none T
	err := s.fromRemote(ctx, does, func() (err error) {
		out, err = do()
		return err
	})
	if err != nil {
		return none, peopleError(err)
	}
	return out, nil
}

// personActs refuses an agent, a plugin for itself and a command line: people are changed only on the page of an app.
func personActs(asked contract.PeopleAct) (people.Act, error) {
	by := asked.By
	if by == nil || by.Kind != contract.KindApp || by.Session != "" || by.Person == "" {
		return people.Act{}, fmt.Errorf("%w: only a person in the app changes who has access", ErrDenied)
	}
	if !requestIDPattern.MatchString(asked.Operation) {
		return people.Act{}, invalidParams("operation is not an id")
	}
	return people.Act{Person: by.Person, Operation: asked.Operation}, nil
}

// endAccess takes everybody's access to a deleted workspace. The workspace is gone already, so a failure is only logged:
// endLostAccess tries again at the next start.
func (s *Server) endAccess(ctx context.Context, id string) {
	if s.people == nil {
		return
	}
	s.remote.Lock()
	who, err := s.people.EndWorkspace(context.WithoutCancel(ctx), id)
	for _, person := range who {
		s.stopPerson(person)
	}
	s.remote.Unlock()
	if err != nil {
		s.logger.Error("end the access to a deleted workspace", "workspace", id, "err", err)
		return
	}
	if len(who) > 0 {
		s.tellPeople(ctx, contract.PeopleChanged{Workspaces: []string{id}})
	}
}

// endLostAccess is for a stop between the deletion of a workspace and the end of the access to it.
func (s *Server) endLostAccess(ctx context.Context) {
	for _, id := range s.people.Workspaces() {
		if _, err := s.svc.GetWorkspace(ctx, id); errors.Is(err, workspace.ErrNotFound) {
			s.endAccess(ctx, id)
		}
	}
}

// takesPeople refuses Home, which reads the other workspaces, and a workspace that is not here. It is called under the lock
// of remote, as endAccess is, so access cannot appear after its workspace was deleted.
func (s *Server) takesPeople(ctx context.Context, id string) error {
	ws, err := s.svc.GetWorkspace(ctx, id)
	if err != nil {
		return err
	}
	if ws.Home {
		return deniedError("Nobody can be invited to Home: it reads the other workspaces.")
	}
	return nil
}

func (s *Server) tellPeople(ctx context.Context, changed contract.PeopleChanged) {
	raw, err := json.Marshal(changed)
	if err == nil && s.bus != nil {
		_, err = s.bus.Publish(context.WithoutCancel(ctx), contract.TopicPeopleChanged, coreSource, raw)
	}
	if err != nil {
		s.logger.Error("tell of the changed people", "err", err)
	}
}

func peopleError(err error) error {
	refused, ok := errors.AsType[people.Refusal](err)
	if !ok {
		return err
	}
	out := &jsonrpc2.Error{Code: codeDenied, Message: refused.Text}
	out.SetError(contract.ErrorReason{Reason: refused.Reason})
	return out
}

func onlyPlugins(ctx context.Context, does string) error {
	if !CallerFrom(ctx).IsPlugin() {
		return fmt.Errorf("%w: only a plugin %s", ErrDenied, does)
	}
	return nil
}

func (s *Server) fromRemote(ctx context.Context, does string, do func() error) error {
	s.remote.Lock()
	defer s.remote.Unlock()
	if err := s.onlyRemote(ctx, does, true); err != nil {
		return err
	}
	return do()
}
