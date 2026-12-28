package pluginsdk

import (
	"cmp"
	"context"
	"slices"

	"clubmate/pkg/contract"
)

const (
	ViaCore   = "core"
	ViaRemote = "remote"

	kindUnknown = "unknown"
)

type Subject = contract.Subject

type subjectKey struct{}

func WithSubject(ctx context.Context, by Subject) context.Context {
	return context.WithValue(ctx, subjectKey{}, by)
}

func RemoteApp(ctx context.Context) bool {
	by, _ := SubjectFrom(ctx)
	return by.RemoteApp()
}

func SubjectFrom(ctx context.Context) (Subject, bool) {
	by, ok := ctx.Value(subjectKey{}).(Subject)
	return by, ok && by.Kind != "" && by.Kind != kindUnknown
}

func (c CommandRun) IsOwner(plugins ...string) bool {
	return !c.Agent && c.Caller == "" && isOwner(c.By, cmp.Or(c.Through, c.Via), false, plugins)
}

func (c CommandRun) IsOwnerHere(plugins ...string) bool {
	return !c.Agent && c.Caller == "" && isOwner(c.By, cmp.Or(c.Through, c.Via), true, plugins)
}

func (c CommandRun) May(right string) bool {
	return slices.Contains(c.By.Rights, right)
}

func (e UIEvent) IsOwner(plugins ...string) bool {
	return !e.Agent && e.Caller == "" && isOwner(e.By, cmp.Or(e.Through, e.Via), false, plugins)
}

func (e UIEvent) IsOwnerHere(plugins ...string) bool {
	return !e.Agent && e.Caller == "" && isOwner(e.By, cmp.Or(e.Through, e.Via), true, plugins)
}

func (e UIEvent) May(right string) bool {
	return slices.Contains(e.By.Rights, right)
}

func isOwner(by Subject, through string, here bool, plugins []string) bool {
	switch {
	case through == ViaCore || through != "" && slices.Contains(plugins, through):
		return true
	case through == ViaRemote:
		return !here && (by.Person == "" || by.Person == contract.PersonOwner)
	case through != "":
		return false
	case by.Kind == "":
		return true
	case by.Kind != contract.KindApp && by.Kind != contract.KindCLI:
		return false
	}
	return by.Person == contract.PersonOwner && (by.Local || !here)
}

func fromWire(by Subject) Subject {
	if by.Kind == "" {
		by.Kind = kindUnknown
	}
	return by
}
