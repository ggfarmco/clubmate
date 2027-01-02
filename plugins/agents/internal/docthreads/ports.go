package docthreads

import (
	"context"
	"io"
	"time"
)

// Copy is what the reader needs to open a copy of the author.
type Copy struct {
	Workspace string
	Agent     string
	// Author is the session of Clubmate, Source is its thread at the agent.
	Author string
	Source string
	// Thread is empty before the first question.
	Thread string
	Cwd    string
	// Reads are the folders that the copy may read besides Cwd.
	Reads []string
}

// Prompt is one question in the words for the agent.
type Prompt struct {
	Text     string
	Pictures []string
}

type EventKind int

const (
	// EventText is the next words of the answer.
	EventText EventKind = iota
	// EventActivity is what the agent does now, in words.
	EventActivity
	// EventTotal is the running total of the price.
	EventTotal
)

type Event struct {
	Kind  EventKind
	Text  string
	Total float64
}

// End is how an answer ended. Cut says that the process went away.
type End struct {
	Cut       bool
	Cancelled bool
	Usage     *Usage
}

// Opened is a copy that can be asked. Model is set when another model than the one of the author answers.
type Opened struct {
	Thread string
	Model  string
	// Free says that this question needs the copy no more. Until then the reader keeps it open.
	Free func()
}

type Reader interface {
	// Warm starts the process and makes no copy.
	Warm(ctx context.Context, workspace, agent string) error
	// Open makes a copy or goes on with Copy.Thread. It returns before the first question. Each one that is opened needs its Opened.Free.
	Open(ctx context.Context, c Copy) (Opened, error)
	// Ask runs one answer. Events come in order, and none after the return.
	Ask(ctx context.Context, thread string, p Prompt, on func(Event)) (End, error)
	Stop(ctx context.Context, thread string) error
	// Forget also deletes the history.
	Forget(ctx context.Context, workspace, agent, thread string) error
}

// Author is a session that can answer about its document.
type Author struct {
	Session string
	Title   string
	Agent   string
	Source  string
	Closed  bool
	// Copies says that the agent can make a read-only copy.
	Copies bool
	At     time.Time
}

type Authors interface {
	// Facts knows closed sessions too. ok is false for a session that is gone.
	Facts(ctx context.Context, workspace, session string) (a Author, ok bool, err error)
	// Folder is where a copy of the session runs: its worktree, or the folder of the workspace after a landing removed that.
	Folder(ctx context.Context, workspace, session string) (string, error)
	// Writer is the session that wrote the file last, or nothing.
	Writer(ctx context.Context, workspace, path string) (session string, err error)
	Eligible(ctx context.Context, workspace string) ([]Author, error)
}

type Documents interface {
	// Version reads the text with the rights of the person in ctx.
	Version(ctx context.Context, workspace, path string) (sum, text string, err error)
}

// Shown says that a session showed a document.
type Shown struct {
	Workspace string
	Path      string
	Session   string
	At        time.Time
}

// Journals are the logs of the sessions from before this module kept who showed a document.
type Journals interface {
	// List has the newest log first.
	List() ([]string, error)
	Shown(journal string, each func(Shown)) error
}

type Store interface {
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageDelete(ctx context.Context, key string) error
	StorageDeletePrefix(ctx context.Context, prefix string) error
	StorageList(ctx context.Context, prefix string) ([]string, error)
}

// Spend keeps what the copies spent for their author.
type Spend interface {
	Report(ctx context.Context, workspace, author, thread, message string, from time.Time, total float64) (usd float64, err error)
	// Workspaces are those with a spend.
	Workspaces(ctx context.Context) ([]string, error)
	Forget(ctx context.Context, workspace string) error
}

// Pictures takes the pictures of a question and finds those that an answer names.
type Pictures interface {
	Take(ctx context.Context, dir string, refs []string) ([]Picture, error)
	Collect(ctx context.Context, dir string, c Copy, text string) []Picture
}

type Ports struct {
	Reader    Reader
	Authors   Authors
	Documents Documents
	Journals  Journals
	Store     Store
	Spend     Spend
	Pictures  Pictures
	// Dir has a folder for each workspace, and in it one for each thread.
	Dir string
	// Mask hides secret values of what is written to it.
	Mask func(w io.Writer) io.WriteCloser
	// Changed says that the threads of a document look different.
	Changed func(ctx context.Context, workspace, path string)
	// After is the context of work that goes on when the handler returned.
	After func(ctx context.Context) context.Context
	// Gone is true only when the core says that it has no such workspace.
	Gone func(ctx context.Context, workspace string) bool
	// Quit closes when the plugin ends.
	Quit <-chan struct{}
	Log  func(what string, err error)
	Now  func() time.Time
}
