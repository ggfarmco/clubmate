package main

import "clubmate/pkg/pluginsdk"

// The routes of the clients. Params, rights and actions of each are in plugin.json.
const (
	routeList       = "agents.list"
	routeSession    = "agents.session"
	routeContext    = "agents.context"
	routeCode       = "agents.code"
	routeMaterials  = "agents.materials"
	routeAskDoc     = "agents.askdoc"
	routeDecide     = "agents.decide"
	routeOpen       = "agents.open"
	routeAside      = "agents.aside"
	routeDiscuss    = "agents.discuss"
	routeBeside     = "agents.beside"
	routeNew        = "agents.new"
	routeFolders    = "agents.folders"
	routeArchive    = "agents.archive"
	routeCleanup    = "agents.cleanup"
	routeRepos      = "agents.repos"
	routeInbox      = "agents.inbox"
	routeOffline    = "agents.offline"
	routeSettings   = "agents.settings"
	routeGraphsList = "agents.graphs.list"
	routeGraphsPage = "agents.graphs.page"
	routeGatesList  = "agents.gates.list"
	routeGatesPage  = "agents.gates.page"
	routeGatesEdit  = "agents.gates.edit"
	routeTimesPage  = "agents.times.page"
	routeAwayPage   = "agents.away.page"

	routeRoles       = "agents.roles"
	routeHandoffForm = "agents.handoff-form"
)

// addRoutes registers questions and the pages linked from a session.
func addRoutes(h *pluginsdk.Host, a *app) {
	questionRoutes{a}.add(h)
	documentRoutes{a}.add(h)
	handoffAsksPart(a).add(h)
	handoffForm{a}.add(h)
	rolePages{a}.add(h)
}
