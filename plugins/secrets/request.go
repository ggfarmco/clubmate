package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/secretsapi"
)

const (
	requestPrefix = "request/"
	requestAgain  = 10 * time.Minute
	requestKeep   = 30 * 24 * time.Hour
	offerWait     = 10 * time.Second
	maxWhy        = 200

	hiddenWhy = "(reason hidden: the Keychain did not give the values to mask)"
	otherNote = "It is not open to this workspace. Ask the user to add the workspace to it in Settings › Secrets."
)

var (
	errAgentOnly = errors.New("only an agent session may ask for a secret; the user adds one in Settings › Secrets")
	errWhy       = errors.New("why: say in one sentence what the secret is for")

	errRequestGone = pluginsdk.WithReason(contract.ReasonGone, errors.New("the agent asked again later, or the request is too old"))
	errRequestDone = pluginsdk.WithReason(contract.ReasonGone, errors.New("is stored already"))
)

type secretRequest struct {
	ID      string    `json:"id"`
	Session string    `json:"session"`
	Title   string    `json:"title,omitempty"`
	Name    string    `json:"name"`
	Kind    string    `json:"kind"`
	Why     string    `json:"why"`
	At      time.Time `json:"at"`
}

type requestArgs struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Why  string `json:"why"`
}

type requestReply struct {
	Exists  bool   `json:"exists"`
	Offered bool   `json:"offered"`
	Note    string `json:"note,omitempty"`
}

type requests struct {
	mu sync.Mutex
}

func (p *plugin) requestCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if cmd.Caller == "" {
		return nil, errAgentOnly
	}
	var in requestArgs
	if err := decode(cmd.Args, &in); err != nil {
		return nil, err
	}
	switch {
	case !namePattern.MatchString(in.Name):
		return nil, errName
	case !slices.Contains(kindOrder, in.Kind):
		return nil, errKind(in.Kind)
	case strings.TrimSpace(in.Why) == "":
		return nil, errWhy
	}
	s, ok, err := p.secret(ctx, in.Name)
	if err != nil {
		return nil, err
	}
	if ok {
		reply := requestReply{Exists: true}
		if !s.inWorkspace(cmd.WorkspaceID) {
			reply.Note = otherNote
		}
		return reply, nil
	}
	return p.offerSheet(ctx, cmd, in)
}

func (p *plugin) offerSheet(ctx context.Context, cmd pluginsdk.CommandRun, in requestArgs) (any, error) {
	lin, err := p.lineage(ctx, cmd.Caller)
	if err != nil {
		return nil, err
	}
	why := hiddenWhy
	if m, whole := p.masker(ctx); whole {
		why = clipLine(m.String(strings.TrimSpace(in.Why)), maxWhy)
	}
	p.requests.mu.Lock()
	defer p.requests.mu.Unlock()
	waiting, err := p.openRequests(ctx)
	if err != nil {
		return nil, err
	}
	now := p.now()
	for _, r := range waiting {
		switch same := r.Session == cmd.Caller && r.Name == in.Name && r.Kind == in.Kind; {
		case same && now.Sub(r.At) < requestAgain:
			return requestReply{Offered: true}, nil
		case same, now.Sub(r.At) > requestKeep:
			if err := p.h.StorageDelete(ctx, requestPrefix+r.ID); err != nil {
				return nil, fmt.Errorf("drop an old request: %w", err)
			}
		}
	}
	r := secretRequest{ID: newID("req_"), Session: cmd.Caller, Title: lin.Titles[cmd.Caller], Name: in.Name, Kind: in.Kind, Why: why, At: now}
	if err := p.h.StorageSet(ctx, requestPrefix+r.ID, r); err != nil {
		return nil, fmt.Errorf("store the request: %w", err)
	}
	offer := contract.OfferRequest{Session: cmd.Caller, Tool: contract.OfferSecret, Label: "Add " + in.Name + " to Secrets", Detail: why, Args: contract.OfferArgs{Plugin: "secrets", Request: r.ID}}
	octx, cancel := context.WithTimeout(ctx, offerWait)
	defer cancel()
	if err := p.h.RunCommand(octx, contract.CommandAgentsOffer, cmd.WorkspaceID, offer, nil); err != nil {
		logError("drop a request with no card", p.h.StorageDelete(context.WithoutCancel(ctx), requestPrefix+r.ID))
		return nil, fmt.Errorf("the card was not shown: %w", err)
	}
	return requestReply{Offered: true}, nil
}

func (p *plugin) openRequests(ctx context.Context) ([]secretRequest, error) {
	var out []secretRequest
	err := loadEach(ctx, p.h, requestPrefix, func(_ string, r secretRequest) { out = append(out, r) })
	return out, err
}

func (p *plugin) requestOpenCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if err := pluginOnly(cmd, viaAgents); err != nil {
		return nil, err
	}
	var in secretsapi.RequestOpen
	if err := decode(cmd.Args, &in); err != nil {
		return nil, err
	}
	_, err := p.request(ctx, in.Request)
	switch {
	case errors.Is(err, errRequestGone), errors.Is(err, errRequestDone):
		return secretsapi.RequestOpened{Gone: sentence(err)}, nil
	case err != nil:
		return nil, err
	}
	return secretsapi.RequestOpened{}, p.h.ShowPlace(ctx, "", routeEdit, sdui.Params{paramRequest: in.Request})
}

// request stays stored until its secret is, so the form can be closed and opened again.
func (p *plugin) request(ctx context.Context, id string) (secretRequest, error) {
	var r secretRequest
	found, err := p.h.StorageGet(ctx, requestPrefix+id, &r)
	if err != nil {
		return r, fmt.Errorf("read the request: %w", err)
	}
	if !found {
		return r, errRequestGone
	}
	if _, stored, err := p.secret(ctx, r.Name); err != nil || stored {
		return r, cmp.Or(err, fmt.Errorf("%s %w", r.Name, errRequestDone))
	}
	return r, nil
}

func (p *plugin) requestForm(ctx context.Context, id string) (*form, error) {
	r, err := p.request(ctx, id)
	if err != nil {
		return nil, err
	}
	f := &form{request: id, asked: "“" + clipLine(cmp.Or(r.Title, "An agent"), maxNameShown) + "” asks for it: “" + r.Why + "”", draft: newDraft(r.Kind)}
	f.draft.name = r.Name
	return f, nil
}
