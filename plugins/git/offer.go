package main

import (
	"context"
	"errors"
	"fmt"

	"clubmate/pkg/contract"
)

const (
	offerLabel     = "Open the scratch screen of %s"
	switchedDetail = "another worktree · starts its nvim"
	createdDetail  = "a new worktree · starts its nvim"
)

var errNoOfferSession = errors.New("an agent never switches a folder, and there is no agent session to offer the worktree in")

type offeredResult struct {
	Offered bool `json:"offered"`
}

func offerSwitch(ctx context.Context, c call) (any, error) {
	if c.caller == "" {
		return nil, errNoOfferSession
	}
	f, err := gitFolder(ctx, c.h, c.workspaceID, c.args.Repo)
	if err != nil {
		return nil, err
	}
	t, err := f.member(c.args.Path)
	if err != nil {
		return nil, err
	}
	return offeredResult{Offered: true}, postOffer(ctx, c, contract.OfferWorktreeSwitch, switchedDetail, f.treeName(ctx, t), t.Path)
}

func postOffer(ctx context.Context, c call, tool, detail, name, root string) error {
	return c.h.RunCommand(ctx, contract.CommandAgentsOffer, c.workspaceID, contract.OfferRequest{
		Session: c.caller, Tool: tool, Label: fmt.Sprintf(offerLabel, name), Detail: detail, Args: contract.OfferArgs{Root: root},
	}, nil)
}
