package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/internal/limits"
	"clubmate/plugins/internal/agentsapi"
)

const (
	actHandoffSubmit = "submit"
	actHandoffRetry  = "retry"

	// paramHandoff names the handoff that one opened form makes, so a second press gives the same session.
	paramHandoff = "id"
)

// handoffForm is the sheet where a person picks the agent that goes on with a session. What they pick stays in the client until
// they send it.
type handoffForm struct {
	app *app
}

func (f handoffForm) add(host *pluginsdk.Host) {
	host.Route(routeHandoffForm, f.screen)
	host.On(routeHandoffForm, actHandoffSubmit, f.submit)
	host.On(routeHandoffForm, actHandoffRetry, f.retry)
}

// open shows the form. It changes nothing: the session goes on until the person sends the form.
func (f handoffForm) open(ctx context.Context, ev pluginsdk.UIEvent, session string) error {
	params := sdui.Params{paramSession: session, paramHandoff: rand.Text()}
	if goesTo(ctx, routeHandoffForm, params) {
		return nil
	}
	return f.app.host.ShowPlace(ctx, ev.WorkspaceID, routeHandoffForm, params)
}

// goOn is the button under the header of a session. A handoff that stopped half way needs no new choice, so the button finishes it.
func (f handoffForm) goOn(ctx context.Context, ev pluginsdk.UIEvent, s *session) error {
	if rec := s.snapshot(); !rec.stuck || !rec.handingOff() {
		return f.open(ctx, ev, rec.ID)
	}
	next, err := f.app.handoff(ctx, s, handoffArgs{}, "")
	if next == nil {
		return err
	}
	logError("start the next session", err)
	return f.app.show(ctx, ev, next.snapshot().ID)
}

// target finds the session of the form. A form without its session is refused before anything changes.
func (f handoffForm) target(workspace string, p sdui.Params) (*session, error) {
	s := f.app.session(p[paramSession])
	if !agentsapi.Valid(p[paramSession]) || s == nil || s.snapshot().Workspace != workspace {
		return nil, fmt.Errorf("%w: %s", errNoSession, p[paramSession])
	}
	return s, nil
}

func (f handoffForm) screen(ctx context.Context, req pluginsdk.ScreenRequest) (sdui.Screen, error) {
	s, err := f.target(req.WorkspaceID, req.Params)
	if err != nil {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	rec, _, _, subagents := s.handoffState()
	form := formOf{Session: rec.ID, Rec: rec, Now: time.Now(), Owner: req.Person == contract.PersonOwner, Why: handoffReason(rec, subagents)}
	form.Place = f.place(ctx, rec)
	if rec.HandoffTo == "" && !rec.handingOff() {
		if form.Agents, err = f.agents(ctx, rec, s.picked); err != nil {
			return sdui.Screen{}, err
		}
		go f.look(ctx, req.WorkspaceID, form.Agents)
	}
	return form.screen(), nil
}

func (f handoffForm) place(ctx context.Context, rec record) string {
	return strings.Join(nonEmpty(filepath.Base(cmp.Or(rec.RepoPath, rec.Worktree)), f.app.branchOf(ctx, rec)), folderJoin)
}

// asked is the card of a session whose agent wants another one to go on. The page of a session is one for all who look at it, so the
// card itself carries the right: only the owner gets it.
func (f handoffForm) asked(ctx context.Context, rec record, picked func() (model, effort string)) *sdui.Node {
	if !rec.asksOwner() {
		return nil
	}
	agents, err := f.agents(ctx, rec, picked)
	if err != nil {
		logError("read the agents for a handoff", err)
		return nil
	}
	at := slices.IndexFunc(agents, func(c heirChoice) bool { return c.ID == rec.HandoffAsk.Agent })
	if at < 0 {
		return nil
	}
	card := askedHandoff(rec, agents[at], f.place(ctx, rec), time.Now())
	return &card
}

// agentChoice is an agent of a form with the company and the account that get the text.
func agentChoice(usage *limits.Tracker, e catalogEntry) heirChoice {
	c := heirChoice{ID: e.Agent, Label: e.Label, Provider: e.Label, Known: usage.Account(e.Agent), Account: usage.AccountName(e.Agent)}
	if ac, ok := agentByID(e.Agent).(agent.Accounter); ok {
		c.Provider = ac.Provider()
	}
	return c
}

// agents are the choices with what the rules say of each one now.
func (f handoffForm) agents(ctx context.Context, rec record, picked func() (model, effort string)) ([]heirChoice, error) {
	a := f.app
	list, err := a.agentList(ctx, catalogArgs{Root: rec.Worktree})
	if err != nil {
		return nil, err
	}
	model, effort := picked()
	now := time.Now()
	out := make([]heirChoice, 0, len(list.Agents))
	for _, e := range list.Agents {
		if _, ok := agent.Get(e.Agent); !ok {
			continue
		}
		c := agentChoice(&a.usage, e)
		c.Current, c.Warnings = e.Agent == agentOf(rec).ID(), map[string]string{}
		var ownModel, ownEffort string
		if c.Current {
			ownModel, ownEffort = model, effort
		}
		c.Models, c.Model = heirOptions(e.Models, ownModel, e.Default)
		c.Efforts, c.Effort = heirOptions(e.Efforts, ownEffort, "")
		// The list keeps the answer of the gates, so a drawing asks them only when they change. The handoff itself asks them again.
		c.SignedOut = a.knownOut(c.ID)
		base, quotas := receiver{ID: c.ID, Label: c.Label, State: a.factsNow(c.ID).State(), SignedOut: c.SignedOut}, a.usage.Quotas(c.ID)
		if e.Blocked != "" {
			base.Gated = errors.New(e.Blocked)
		}
		for _, m := range c.models() {
			c.Warnings[m], c.Refused = base.under(quotas, c.Known, unpicked(m), now).shortly()
		}
		out = append(out, c)
	}
	return out, nil
}

// look asks the providers who is signed in and how much is left, and draws the form again only when that says something new.
func (f handoffForm) look(ctx context.Context, workspace string, was []heirChoice) {
	a := f.app
	ctx, cancel := context.WithTimeout(pluginsdk.After(ctx), callTimeout)
	defer cancel()
	for _, c := range was {
		if c.SignedOut {
			_, err := a.asksSignIn(ctx, agentByID(c.ID))
			logError("ask "+c.Label+" for its sign-in", err)
		}
	}
	if err := a.usage.Refresh(ctx, quotasPart(a).sources()); err != nil {
		logError("read the accounts for a handoff", err)
		return
	}
	for _, c := range was {
		if c.Known != a.usage.Account(c.ID) || c.Account != a.usage.AccountName(c.ID) || c.SignedOut != a.knownOut(c.ID) {
			logError("draw the handoff form", a.host.Invalidate(ctx, workspace, routeHandoffForm, nil))
			return
		}
	}
}

func (f handoffForm) submit(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	s, err := f.target(ev.WorkspaceID, ev.Params)
	if err != nil {
		return sdui.Result{}, err
	}
	var sent handoffSent
	if err := json.Unmarshal(ev.Value, &sent); err != nil {
		return sdui.Result{}, fmt.Errorf("%s value: %w", ev.Action, err)
	}
	request := cmp.Or(ev.Params[paramHandoff], ev.RequestID)
	rec := s.snapshot()
	if again, err := handedAgain(rec, handoffArgs{Request: request}); err != nil {
		return sdui.Result{}, err
	} else if again != handFirst {
		// The same press came twice: it gets the same session.
		return f.hand(ctx, handoffArgs{Session: rec.ID, Request: request})
	}
	agents, err := f.agents(ctx, rec, s.picked)
	if err != nil {
		return sdui.Result{}, err
	}
	args, err := sent.args(rec.ID, request, agents)
	if err != nil {
		logError("draw the handoff form", f.app.host.Invalidate(ctx, ev.WorkspaceID, routeHandoffForm, ev.Params))
		return sdui.Result{}, err
	}
	if needsOwner(rec, args, composerOwner(ev.By, ev.IsOwner())) {
		if _, err := (openAsk{app: f.app, of: s}).put(ctx, args, ""); err != nil {
			return sdui.Result{}, err
		}
		return sdui.Result{Nav: &sdui.Nav{Pop: true}}, nil
	}
	return f.hand(ctx, args)
}

// retry finishes a handoff that stopped half way. It takes no choice: the first press made it.
func (f handoffForm) retry(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	s, err := f.target(ev.WorkspaceID, ev.Params)
	if err != nil {
		return sdui.Result{}, err
	}
	return f.hand(ctx, handoffArgs{Session: s.snapshot().ID})
}

func (f handoffForm) hand(ctx context.Context, args handoffArgs) (sdui.Result, error) {
	s := f.app.session(args.Session)
	if s == nil {
		return sdui.Result{}, fmt.Errorf("%w: %s", errNoSession, args.Session)
	}
	next, err := f.app.handoff(ctx, s, args, "")
	if next == nil {
		if f.app.knownOut(agentByID(args.Agent).ID()) {
			// The form becomes the one that says so.
			logError("draw the handoff form", f.app.host.Invalidate(ctx, s.snapshot().Workspace, routeHandoffForm, nil))
		}
		if rec := s.snapshot(); rec.stuck && rec.handingOff() {
			// The form becomes the one with Retry.
			logError("draw the handoff form", f.app.host.Invalidate(ctx, rec.Workspace, routeHandoffForm, nil))
			err = errors.New(handoffStopped + cmp.Or(errors.Unwrap(err), err).Error())
		}
		return sdui.Result{}, err
	}
	logError("start the next session", err)
	return sdui.Result{Nav: &sdui.Nav{Replace: &sdui.NavTarget{Route: routeSession, Params: sdui.Params{paramSession: next.snapshot().ID}}}}, nil
}
