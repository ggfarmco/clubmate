package main

import "clubmate/plugins/agents/internal/eventlog"

type envelope = eventlog.Envelope

type eventLog = eventlog.Log

const (
	kindUpdate     = eventlog.KindUpdate
	kindNew        = eventlog.KindNew
	kindResume     = eventlog.KindResume
	kindPrompt     = eventlog.KindPrompt
	kindCancel     = eventlog.KindCancel
	kindClose      = eventlog.KindClose
	kindSetMode    = eventlog.KindSetMode
	kindSetConfig  = eventlog.KindSetConfig
	kindPermission = eventlog.KindPermission
	kindAnswer     = eventlog.KindAnswer
	kindCheckpoint = eventlog.KindCheckpoint
	kindCommits    = eventlog.KindCommits
	kindTurnEnd    = eventlog.KindTurnEnd
	kindPresented  = eventlog.KindPresented
	kindError      = eventlog.KindError
	kindUnsent     = eventlog.KindUnsent

	actorUser     = eventlog.ActorUser
	actorClubmate = eventlog.ActorClubmate
)

func newEventLog(path string) *eventLog {
	return eventlog.New(path)
}

func logPath(stateDir, session string) string {
	return eventlog.Path(stateDir, session)
}
