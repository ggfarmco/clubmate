package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

const (
	routeMain     = "main"
	routeFallback = "fallback"
	routeInstall  = "install"
	routeLimited  = "limited"
	routeHard     = "hard"
	routeSignIn   = "signIn"
	whyNoRunnable = "no agent of %s can run here: %s"
	whyNoRuntime  = "this Mac does not have it"
	markInstall   = "%s takes this step; Clubmate first installs its own %s adapter (%s)"
	installWord   = "install · "
	markFallback  = "%s takes this step on %s: %s is limited"
)

type route struct {
	Kind    string
	Runtime string
	Model   string
	Effort  string
	Why     string
	Until   *time.Time
	Limit   *agentsapi.Limit
}

type runtimeReader struct {
	a     *app
	ctx   context.Context
	ws    string
	repos map[string][]RuntimeInfo
}

func (a *app) runtimeReader(ctx context.Context, ws string) *runtimeReader {
	return &runtimeReader{a: a, ctx: ctx, ws: ws, repos: map[string][]RuntimeInfo{}}
}

func (r *runtimeReader) of(repo string) []RuntimeInfo {
	infos, ok := r.repos[repo]
	if !ok {
		infos = r.a.exec.Runtimes(r.ctx, r.ws, repo)
		r.repos[repo] = infos
	}
	return infos
}

func (a *app) route(ag Agent, infos []RuntimeInfo) route {
	runtime := cmp.Or(ag.Runtime, legacyRuntime)
	r := route{Kind: routeMain, Runtime: runtime, Model: ag.Model, Effort: ag.Effort}
	switch info := runtimeInfo(infos, runtime); info.State {
	case runtimeHard:
		return route{Kind: routeHard, Runtime: runtime, Why: cmp.Or(info.Why, "it is not usable")}
	case runtimeSignIn:
		return route{Kind: routeSignIn, Runtime: runtime, Why: info.Why}
	case runtimeInstall:
		r.Kind, r.Why = routeInstall, info.Why
	}
	if room := a.exec.Capacity(runtime, ag.Model); !room.Free {
		if fb, ok := a.limitFallback(ag, infos); ok {
			fb.Until = room.LimitUntil
			return fb
		}
		return route{Kind: routeLimited, Runtime: runtime, Until: room.LimitUntil, Limit: cmp.Or(room.Limit, &agentsapi.Limit{Runtime: runtime})}
	}
	return r
}

func (a *app) limitFallback(ag Agent, infos []RuntimeInfo) (route, bool) {
	to, ok := ag.Fallbacks[fallbackLimit]
	if !ok || ag.addr != "" || !limitFallbackOK(ag) {
		return route{}, false
	}
	runtime, model := modelOf(to)
	info := runtimeInfo(infos, runtime)
	if info.State == runtimeHard || info.State == runtimeSignIn || info.State == runtimeInstall {
		return route{}, false
	}
	if limited, _ := a.limitedFor(runtime, model); limited {
		return route{}, false
	}
	r := route{Kind: routeFallback, Runtime: runtime, Model: model}
	if slices.Contains(info.Efforts, ag.Effort) {
		r.Effort = ag.Effort
	}
	return r, true
}

func (a *app) fallbackMark(ag Agent, r route) string {
	text := fmt.Sprintf(markFallback, ag.Name, modelName(Address(addrModel+":"+r.Runtime+"/"+r.Model)), cmp.Or(ag.Runtime, legacyRuntime))
	if r.Until != nil {
		text += " until " + r.Until.In(time.Local).Format(clockLayout)
	}
	return text
}

func (a *app) blockQueued(ctx context.Context, ws, cardID, step string, by Address, why string, stuck *Stuck) error {
	c, err := a.store.mutateCard(ctx, ws, cardID, func(c *Card) error {
		if c.State != stateQueued && c.State != stateWaitsForLimit || c.Step != step || !isCommittee(by) && !a.stillFills(ws, c.Board, step, by) {
			return errNoChange
		}
		if _, held := a.store.claim(ws, c.ID); held {
			return errNoChange
		}
		if c.State == stateWaitsForLimit {
			a.store.standEndLocked(ctx, ws, c.ID, a.now())
		}
		if stuck != nil && c.Branch != "" {
			return errNoChange
		}
		c.State, c.Why, c.Ask, c.LimitBack, c.Stuck = stateBlocked, why, "", nil, stuck
		c.noWait()
		return nil
	})
	if errors.Is(err, errNoChange) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: by, Step: step, Text: why}})
	return err
}

func (a *app) markClaim(ctx context.Context, ws string, cl claim, text string) {
	c, ok := a.store.card(ws, cl.Card)
	if !ok {
		return
	}
	if _, err := a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: cl.Agent, Step: cl.Step, Text: text, Run: cl.Run}}); err != nil {
		fmt.Fprintf(os.Stderr, "factory: mark card %s: %v\n", cl.Card, err)
	}
}

func installSize(why string) string {
	return strings.TrimPrefix(why, installWord)
}

func noRunnableWhy(role Role, hard []string) string {
	return fmt.Sprintf(whyNoRunnable, cmp.Or(role.Title, role.ID), strings.Join(hard, "; "))
}

func runtimeInfo(infos []RuntimeInfo, runtime string) RuntimeInfo {
	if i := slices.IndexFunc(infos, func(r RuntimeInfo) bool { return r.Name == runtime }); i >= 0 {
		return infos[i]
	}
	if len(infos) > 0 {
		return RuntimeInfo{Name: runtime, State: runtimeHard, Why: whyNoRuntime}
	}
	return RuntimeInfo{Name: runtime, State: runtimeReady}
}
