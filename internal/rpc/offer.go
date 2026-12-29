package rpc

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"clubmate/internal/sdui"
	"clubmate/pkg/contract"
)

const (
	offerPlaceLabel   = "Go to %s"
	offerPlaceDetail  = "a place in the app"
	offerBrowserLabel = "The browser needs you: %s"
)

var errNoOfferSession = invalidParams("an agent never moves the Mac, and there is no agent session to offer the place in")

func (s *Server) postOffer(ctx context.Context, workspaceID string, req contract.OfferRequest) (string, error) {
	var res contract.OfferResult
	if err := s.pluginCommand(ctx, workspaceID, contract.CommandAgentsOffer, req, &res); err != nil {
		return "", fmt.Errorf("offer: %w", err)
	}
	return res.Offer, nil
}

func (s *Server) pluginCommand(ctx context.Context, workspaceID, id string, args, out any) error {
	u, err := s.uiState()
	if err != nil {
		return err
	}
	c, ok := u.router.Resolve(id)
	if !ok {
		return fmt.Errorf("%w: %q", errUnknownCommand, id)
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	by, _ := s.actor(ctx, asked{Own: corePlugin})
	run, err := json.Marshal(commandRunParams{ID: c.ID, WorkspaceID: workspaceID, Args: raw, Via: corePlugin, passedOn: passedOn{By: &by, Through: corePlugin}})
	if err != nil {
		return err
	}
	res, err := u.router.Command(ctx, c, run)
	if err != nil || out == nil {
		return err
	}
	return json.Unmarshal(res, out)
}

func (s *Server) offerPlace(ctx context.Context, u *uiState, p contract.FocusParams) (deliveredResult, error) {
	caller := originFrom(ctx).caller
	if caller == "" {
		return deliveredResult{}, errNoOfferSession
	}
	_, err := s.postOffer(ctx, p.WorkspaceID, contract.OfferRequest{
		Session: caller, Tool: contract.OfferFocus, Label: fmt.Sprintf(offerPlaceLabel, sectionTitle(u, p.Section)), Detail: offerPlaceDetail,
		Args: contract.OfferArgs{Root: p.Root, Section: p.Section, Slot: p.Slot, Node: p.Node},
	})
	if err != nil {
		return deliveredResult{}, err
	}
	return deliveredResult{Offered: true}, nil
}

func sectionTitle(u *uiState, section string) string {
	list := u.sections.List()
	if i := slices.IndexFunc(list, func(s sdui.Section) bool { return s.ID == section }); i >= 0 && list[i].Title != "" {
		return list[i].Title
	}
	return section
}

func (s *Server) offerHandoff(ctx context.Context, workspaceID string, call BrowserCall) string {
	if call.Owner == "" || originFrom(ctx).caller != call.Owner {
		return ""
	}
	var a struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(call.Args, &a)
	id, err := s.postOffer(ctx, workspaceID, contract.OfferRequest{
		Session: call.Owner, Tool: contract.OfferBrowser, Label: fmt.Sprintf(offerBrowserLabel, a.Reason),
		Args: contract.OfferArgs{Timeout: call.Timeout},
	})
	if err != nil {
		s.logger.Warn("offer the browser handoff", "error", err)
		return ""
	}
	return id
}

func (s *Server) endHandoffOffer(ctx context.Context, workspaceID, session, offer string, out json.RawMessage) {
	var res struct {
		Result string `json:"result"`
	}
	_ = json.Unmarshal(out, &res)
	err := s.pluginCommand(context.WithoutCancel(ctx), workspaceID, contract.CommandAgentsOfferEnd, contract.OfferEnd{Session: session, Offer: offer, Result: res.Result}, nil)
	if err != nil {
		s.logger.Warn("end the browser handoff offer", "error", err)
	}
}
