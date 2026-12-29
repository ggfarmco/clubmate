package asking

import (
	"context"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

type Store interface {
	StorageList(ctx context.Context, prefix string) ([]string, error)
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageDelete(ctx context.Context, key string) error
}

// People reads the people of a workspace, no older than the last change.
type People interface {
	Read(ctx context.Context, workspace string) ([]contract.Member, error)
	Changed(ev pluginsdk.Event) error
}

// Sessions is what a question needs from the session that asked it.
type Sessions interface {
	// Asker follows the handoffs of the session to its last one.
	Asker(session string) Asker
	// Tell gives the session a prompt with the id of the question, once for each id. A closed session is ErrAskerClosed.
	Tell(ctx context.Context, session string, q agentsapi.Question, text string) error
	// StopLeft closes the sessions of this workspace whose person is not here any more. It reports whether one still works:
	// it is closed after its turn.
	StopLeft(ctx context.Context, workspace string, here func(person string) bool) (works bool)
	// Changed draws and publishes the row of the session again.
	Changed(session string)
}

// Outside is who hears of a question besides the session.
type Outside interface {
	Notify(ctx context.Context, n contract.Notification) error
	// Moved publishes the question and draws the lists of people again.
	Moved(ctx context.Context, q agentsapi.Question)
	// AskerName is how a person sees the one who asked.
	AskerName(q agentsapi.Question) string
}
