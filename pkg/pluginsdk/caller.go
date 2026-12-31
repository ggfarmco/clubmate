package pluginsdk

import (
	"cmp"
	"context"
	"errors"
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

type (
	ownKey    struct{}
	behalfKey struct{}
)

// Own begins work that nobody asked for: a loop, a timer, a start. The reason names the work in the log of a refusal.
func (h *Host) Own(reason string) context.Context {
	return Own(reason)
}

// Own is Host.Own for a package that has no host.
// Work that goes on after a handler returned is not own: it takes After, which keeps the person.
func Own(reason string) context.Context {
	return context.WithValue(context.Background(), ownKey{}, reason)
}

// After is the context of work that a handler starts and does not wait for: the person stays, the end of the call does not stop it.
func After(ctx context.Context) context.Context {
	return withoutRecorder(context.WithoutCancel(ctx))
}

// AsPlugin goes on with the rights of the plugin in the middle of a request of a person. It is only for two cases:
// the result is due by a role and not by the right of this person, or the plugin reads for its own decision and shows nothing of it.
func AsPlugin(ctx context.Context, reason string) context.Context {
	if by, ok := SubjectFrom(ctx); ok {
		ctx = context.WithValue(ctx, behalfKey{}, by)
	}
	return context.WithValue(WithSubject(ctx, Subject{}), ownKey{}, reason)
}

// OwnReason tells why a plugin acts for itself. A context of a person has none.
func OwnReason(ctx context.Context) (string, bool) {
	if _, asked := SubjectFrom(ctx); asked {
		return "", false
	}
	reason, ok := ctx.Value(ownKey{}).(string)
	return reason, ok
}

// ErrNoAsker refuses a call to another plugin that tells neither the person it is for nor the work of its own.
var ErrNoAsker = errors.New("this call names nobody: pass on the context of the handler, or begin the work with Own")

// onBehalfOf is what the core learns of a call: the person, or the reason of the plugin's own work.
type onBehalfOf struct {
	By  *Subject `json:"by,omitempty"`
	Own string   `json:"own,omitempty"`
}

func askerOf(ctx context.Context) (onBehalfOf, error) {
	if by := passedBy(ctx); by != nil {
		return onBehalfOf{By: by}, nil
	}
	reason, _ := OwnReason(ctx)
	if reason == "" {
		return onBehalfOf{}, ErrNoAsker
	}
	return onBehalfOf{Own: reason}, nil
}

// OnBehalf is who asked for the work that AsPlugin goes on with. A record keeps this name, not the plugin's.
func OnBehalf(ctx context.Context) (Subject, bool) {
	by, ok := ctx.Value(behalfKey{}).(Subject)
	return by, ok
}

// ErrBoardRight refuses a person who acts on an object of a board where they lack the right.
var ErrBoardRight = errors.New("you have no right to change this on its board")

// May reports whether the one who asks holds the right where the call acts. The plugin itself may do all.
// A shared screen is drawn as the plugin, so there May is always true: hide a node with the right on the node.
// A screen that the manifest marks perPerson is drawn as its person, and there May answers for them.
func May(ctx context.Context, right string) bool {
	by, ok := SubjectFrom(ctx)
	return !ok || slices.Contains(by.Rights, right)
}

// MayOn reports whether the one who asks holds the right on this board. An entry of plugin.json with "on": "filter" that
// changes something calls it with the board of the object, since the core knows only that the right counts on some board.
func MayOn(ctx context.Context, board, right string) bool {
	by, ok := SubjectFrom(ctx)
	return !ok || by.MayOn(board, right)
}

// IsPerson reports whether a person pressed or typed this, and not an agent or a plugin.
func IsPerson(ctx context.Context) bool {
	by, ok := SubjectFrom(ctx)
	return ok && (by.Kind == contract.KindApp || by.Kind == contract.KindCLI)
}

// AskedBy is the person that a record keeps as the author of work that runs later. It is empty for the owner, an agent session and a plugin,
// so a record from before the field also means the owner.
func AskedBy(ctx context.Context) string {
	by, ok := SubjectFrom(ctx)
	if !ok {
		by, _ = OnBehalf(ctx)
	}
	if by.Person == contract.PersonOwner || by.Kind != contract.KindApp && by.Kind != contract.KindCLI {
		return ""
	}
	return by.Person
}

// NeedsKey refuses work of an agent whose author may not start agents. Check it before the write to a queue and again when the work begins.
// The action is a gerund, as "doing" in plugin.json.
func NeedsKey(by, action string) error {
	if contract.AuthorMayStart(by) {
		return nil
	}
	return WithReason(contract.ReasonTeamKey, errors.New(contract.TeamKeyRefusal(action)))
}

// IsPerson reports whether a person ran this directly: no agent, no session and no plugin stands between.
func (c CommandRun) IsPerson() bool {
	return !c.Agent && c.Caller == "" && isPerson(c.By, cmp.Or(c.Through, c.Via))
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

// IsPerson reports whether a person pressed this directly. What the person may do is the right of the action in plugin.json.
func (e UIEvent) IsPerson() bool {
	return !e.Agent && e.Caller == "" && isPerson(e.By, cmp.Or(e.Through, e.Via))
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

func isPerson(by Subject, through string) bool {
	switch {
	case by.Person == "":
		return false
	case through == ViaCore, through == ViaRemote:
		return true
	case through != "":
		return false
	}
	return by.Kind == contract.KindApp || by.Kind == contract.KindCLI
}

func isOwner(by Subject, through string, here bool, plugins []string) bool {
	switch {
	case by.Person != contract.PersonOwner:
		return false
	case through == ViaCore || through != "" && slices.Contains(plugins, through):
		return true
	case !isPerson(by, through):
		return false
	case through == ViaRemote:
		return !here
	}
	return by.Local || !here
}

func fromWire(by Subject) Subject {
	if by.Kind == "" {
		by.Kind = kindUnknown
	}
	return by
}
