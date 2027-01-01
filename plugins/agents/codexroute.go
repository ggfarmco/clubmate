package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/agent/codex"
	"clubmate/plugins/agents/agent/npm"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/runtime"
)

const (
	routeDirect = "direct"
	routeACP    = "acp"

	// codexRouteKey is the setting of this computer. It is routeDirect until the user writes routeACP.
	codexRouteKey = "codexRoute"

	codexServiceDir   = "codex-service"
	codexServiceQuiet = 10 * time.Minute
)

var errNoModelList = errors.New("this agent does not list its models")

type codexRouteArgs struct {
	Route string `json:"route"`
}

type codexRouteResult struct {
	Route string `json:"route"`
}

// codexRouteCommand keeps the route. A session takes it when its agent starts the next time, so a turn that runs goes on.
func codexRouteCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args codexRouteArgs) (any, error) {
	if !cmd.IsOwner() {
		return nil, errSettingUser
	}
	if args.Route != routeDirect && args.Route != routeACP {
		return nil, errCodexRoute
	}
	if err := a.host.StorageSet(ctx, codexRouteKey, args.Route); err != nil {
		return nil, err
	}
	startsOn(args.Route)
	a.agentsChanged()
	if args.Route == routeDirect {
		go codexModelsPart(a).fill(a.host.Own("list the models of Codex"))
	}
	return codexRouteResult(args), nil
}

// codexModels lists the models of Codex with no session. A user picks one before the first session on the direct route.
type codexModels struct {
	service *runtime.Service
	catalog *catalog
	moved   func()
}

func codexModelsPart(a *app) codexModels {
	return codexModels{service: a.codexService, catalog: a.catalog, moved: a.agentsChanged}
}

func (m codexModels) fill(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, npm.InstallTimeout)
	defer cancel()
	logError("list the models of Codex", m.service.Use(ctx, func(ctx context.Context, c harness.Conn) error {
		lister, ok := c.(harness.ModelLister)
		if !ok {
			return errNoModelList
		}
		options, err := lister.Models(ctx)
		if err != nil {
			return err
		}
		m.catalog.note(codex.ID, codex.Direct{}.Modes(), options)
		m.moved()
		return nil
	}))
}

// nextRoute is the route of the next process of a session. A session that never left codex-acp keeps an empty route.
func nextRoute(agentID, last, setting string) string {
	switch {
	case agentID != codex.ID:
		return ""
	case setting != routeACP:
		return routeDirect
	case last == "":
		return ""
	}
	return routeACP
}

// startsOn registers the Codex that a new session gets, so each question about Codex has the answer for this route.
func startsOn(route string) {
	if route == routeACP {
		agent.Register(codex.New())
		return
	}
	agent.Register(codex.Direct{})
}

// loadRoute reads the setting before the sessions load.
func loadRoute(stored func(ctx context.Context, key string) string) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		startsOn(stored(ctx, codexRouteKey))
		return nil
	}
}

// routed is the adapter of a route. A session with no route ran on codex-acp.
func routed(ag agent.Agent, route string) agent.Agent {
	if ag.ID() != codex.ID {
		return ag
	}
	switch route {
	case routeDirect:
		return codex.Direct{}
	case routeACP:
		return codex.Returned()
	}
	return codex.New()
}

func (a *app) routeOf(ctx context.Context, rec record) string {
	if rec.Agent != codex.ID {
		return ""
	}
	return nextRoute(rec.Agent, rec.Route, a.stored(ctx, codexRouteKey))
}

// startCodexService starts the App Server for the work with no session. It has no MCP server and no project.
func startCodexService(a *app) func(ctx context.Context) (runtime.ServiceProcess, error) {
	return func(ctx context.Context) (runtime.ServiceProcess, error) {
		root := filepath.Join(a.stateDir, codexServiceDir)
		if err := os.MkdirAll(root, 0o700); err != nil {
			return runtime.ServiceProcess{}, err
		}
		ag := codex.Direct{}
		conn, stop, err := a.sideConn(ctx, ag, root, a.setupChecks.installingFor(ag.ID()), nil)
		if err != nil {
			return runtime.ServiceProcess{}, err
		}
		return runtime.ServiceProcess{Conn: conn, Stop: stop}, nil
	}
}
