package main

import (
	"context"
	"path/filepath"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/agents/internal/copyspend"
	"clubmate/plugins/agents/internal/docthreads"
	"clubmate/plugins/agents/internal/hub"
	"clubmate/plugins/agents/internal/runtime"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/editorcall"
)

func (a *app) wire() {
	a.editors = editorcall.New(a.host, func() {
		a.graphs.Redraw(a.host.Own("redraw after a change of the editors"))
		a.kickAll()
	})
	a.envDrop = envDrop{host: a.host, stateDir: a.stateDir}
	a.memory = memoryHooks{core: a, host: a.host, notes: a.notes}
	a.limitWait = limitWaits{core: a, usage: &a.usage, host: a.host, quit: a.quit}
	a.setupChecks = setupChecks{core: a, stateDir: a.stateDir, host: a.host, groups: a.groups, login: runtime.NewLoginWatch(&a.setupChecks, usageLimitPrefixes)}
	a.codexService = runtime.NewService(startCodexService(a), codexServiceQuiet)
	a.readers = runtime.NewReaders(runtime.ReaderPorts{
		Start: readerStart{side: a.sideConn, installing: a.setupChecks.installingFor, host: a.host, stateDir: a.stateDir}.start, Refuse: nightOutcome,
		Meter: quotasPart(a).copyMeter, Quota: a.usage.Observe, Window: threadWindows{a.allSessions}.of,
	})
	a.firstSteps = firstSteps{core: a, host: a.host}
	a.secretAsks = secretAsks{core: a, graphs: a.graphs, host: a.host}
	a.grants = hub.NewGrants(a.host)
	a.hubLog = hub.NewLog(a.host)
	a.hubFeed = hub.NewFeed(a.hubLog)
	a.cardNeeds.people.wire(personPorts{host: a.host, notes: a.notes, questions: func() *asking.Questions { return a.questions }, cards: a.taskLookups.cards.Draw, title: a.titleOf,
		thread: func(q agentsapi.Question, person string) (docthreads.Asked, bool) {
			return a.docThreads.Guest(q.Workspace, person, q.About.Thread, q.About.Message)
		}})
	a.questions = newQuestions(questionPart(a).questionPorts)
	a.chatRoutes = chatRoutes{core: a, ui: &a.uiState, loaded: a.loaded, stateDir: a.stateDir, frames: map[string]*chatFrame{}}
	a.chatRoutes.add(a.host)
	h := a.host
	l := listRoutes{indexes: &listIndexes{}, chat: &a.chatRoutes, inFolders: a.inFolders, refs: a.refs, closedIndex: a.closedIndex, infosOf: a.infosOf, graphState: a.graphState, spaceFolders: a.spaceFolders, rowTools: a.rowTools, sessionRow: a.sessionRow, objectFacts: a.objectFacts, firstScreen: a.firstScreen, search: a.search, pickFirst: a.pickFirst, firstAct: a.firstAct, runSetupFix: a.setupChecks.runShownFix, host: a.host, graphs: a.graphs, news: a.news}
	s := startPart(a)
	i := impactRoutes{lookup: a.lookup, folderImpact: a.folderImpact, proveWorktrees: a.proveWorktrees, dropFolder: a.dropFolder, archivePlan: a.archivePlan, archive: a.archive, cleanupPlan: a.cleanupPlan, proveRows: a.proveRows, reposIn: a.reposIn, kick: a.kick, host: a.host, cleanupOps: cleanupOps{a.pauseJobs, a.resumeJobs, a.removeRows}}

	h.Route(routeList, l.sessionsScreen)
	h.On(routeList, actSearch, l.searchList)
	h.On(routeList, actFirst, l.firstPress)
	h.On(routeList, actSelect, l.menu)
	for _, action := range listMenuActions {
		h.On(routeList, action, l.menu)
	}
	h.Route(routeNew, s.newScreen)
	h.Route(routeOffline, s.offlineScreen)
	h.On(routeNew, "start", s.startScreenSession)
	h.On(routeNew, "continue", s.startScreenSession)
	for _, route := range []string{routeFolders, routeArchive, routeRepos, routeCleanup} {
		h.Route(route, i.impactScreen)
		h.On(route, "submit", i.submitImpact)
	}
	a.copySpend = copyspend.New(h)
	masks := threadMasks{book: &a.masks}
	a.docThreads = docthreads.New(docthreads.Ports{
		Reader:  threadReader{readers: a.readers, lookup: a.lookup, mask: masks.text, logPath: func(id string) string { return logPath(a.stateDir, id) }},
		Authors: threadAuthors{list: a.list, lookup: a.lookup, docs: a.docsCommand, host: h},
		Turns:   threadTurns{a}, Own: h.Own,
		Documents: threadDocs{h}, Store: h, Pictures: threadPictures{h}, Journals: threadJournals{dir: filepath.Dir(logPath(a.stateDir, ""))},
		Invites: threadInvites{questions: a.questions, moved: a.cardNeeds.people.moved}, People: a.cardNeeds.people.people, MaskText: masks.text, GuestChanged: threadRedraw{h}.guest,
		Spend: threadSpend{book: a.copySpend, usage: &a.usage},
		Dir:   filepath.Join(a.stateDir, docThreadsDir), Mask: masks.stream, Changed: threadRedraw{h}.changed,
		After: pluginsdk.After, Log: logError, Now: time.Now, Quit: a.quit, Gone: threadSpaces{h}.gone,
	})
	threadRoutes{threads: a.docThreads, loaded: a.loaded, quit: a.quit, questions: a.questions}.add(h)
	bell := inboxRoutes{app: a, store: a.news.Store, host: h, people: &a.cardNeeds.people}
	h.Route(routeInbox, bell.screen)
	h.On(routeInbox, "opened", bell.opened)
	questionPart(a).routes(&a.cardNeeds.people, a.docThreads).add(h)
	a.nightShift = nightShift{core: a, quit: a.quit, host: a.host, self: a.self, stateDir: a.stateDir, notes: a.notes}
}

func startPart(a *app) startRoutes {
	return startRoutes{pick: a.pick, places: a.places, agentList: a.agentList, lookup: a.lookup, refs: a.refs, session: a.session, saveStart: a.saveStart, newSession: a.newSession, host: a.host, starts: &a.starts, chatRoutes: &a.chatRoutes}
}

func setupPart(a *app) *setupChecks { return &a.setupChecks }

func limitPart(a *app) *limitWaits { return &a.limitWait }

func secretPart(a *app) *secretAsks { return &a.secretAsks }

func nightPart(a *app) *nightShift { return &a.nightShift }

func partCommand[C any](part func(*app) C, fn func(C, context.Context, pluginsdk.CommandRun) (any, error)) commandFunc {
	return func(a *app, ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
		return fn(part(a), ctx, cmd)
	}
}

func partArgs[C, T any](part func(*app) C, fn func(C, context.Context, pluginsdk.CommandRun, T) (any, error)) commandFunc {
	return withArgs(func(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args T) (any, error) {
		return fn(part(a), ctx, cmd, args)
	})
}

func partSession[C any](part func(*app) C, fn func(C, context.Context, pluginsdk.CommandRun, *session) (any, error)) commandFunc {
	return withSession(func(a *app, ctx context.Context, cmd pluginsdk.CommandRun, s *session) (any, error) {
		return fn(part(a), ctx, cmd, s)
	})
}
