package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrUnknown = errors.New("unknown agent")

	goneLabels = map[string]string{"qwen": "Qwen (local)"}
)

type gone struct{ id string }

func Gone(id string) Agent {
	return gone{id: id}
}

func Unknown(id string) error {
	return fmt.Errorf("%w %q, use one of %s", ErrUnknown, id, strings.Join(IDs(), ", "))
}

func (g gone) ID() string { return g.id }

func (g gone) Label() string {
	if l, ok := goneLabels[g.id]; ok {
		return l
	}
	return g.id
}

func (gone) Bin() string { return "" }

func (gone) Scope() Scope { return PerSession }

func (g gone) Launch(context.Context, LaunchInput) (Launch, error) {
	return Launch{}, Unknown(g.id)
}

func (gone) Auth() Auth { return Auth{} }

func (gone) Session(SessionInput) SessionParams { return SessionParams{} }
