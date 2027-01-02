package docthreads

import (
	"context"
	"errors"
	"io"
	"time"

	"clubmate/pkg/contract"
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

// Text is a file of a document as it is now. Path is where it really is: a landing can have moved it.
type Text struct{ Path, Sum, Text string }

type Documents interface {
	// Version reads the text with the rights of the person in ctx.
	Version(ctx context.Context, workspace, path string) (Text, error)
	// Exact reads this very file and follows no landing.
	Exact(ctx context.Context, workspace, path string) (Text, error)
	// Restore writes the text if the file still has the sum from. It gives the sum of the file after the call.
	Restore(ctx context.Context, workspace, path, from, text string) (restored bool, sum string, err error)
}

var (
	// ErrClosed says that the session of the author is closed and that nobody goes on for it.
	ErrClosed = errors.New(whyClosed)
	// ErrNoRight says that the person may not write to an agent any more.
	ErrNoRight = errors.New(whyNoRight)
)

// Request is a prompt for the author. Its text goes out as Giving builds it; Text is only what the queue shows.
type Request struct {
	ID, By, Text string
	Pictures     []string
	// Pressed says that a person pressed a button of this request a moment ago, so a session that stands may start.
	Pressed bool
	// Anew says that the request begins its way now. A session that had it in the queue before, until its passage was gone or the session
	// closed, takes it again under the same id.
	Anew bool
}

// Places of a request at the session of the author.
const (
	PlaceNew       = "new"
	PlaceQueued    = "queued"
	PlaceAfterTool = "afterTool"
	// PlaceGoing says that the agent has it and still works on it, also in a turn that goes on for the first one.
	PlaceGoing   = "going"
	PlaceOver    = "over"
	PlaceUnsure  = "unsure"
	PlaceNoRight = "noRight"
	PlaceRemoved = "removed"
)

// Where is what a session knows about a request. Session goes on after a handoff.
type Where struct {
	Session string
	Closed  bool
	Place   string
	// Over is told apart: Unsent never reached the agent.
	Failed, Stopped, Unsent bool
	Why                     string
	// Waits is why the request or the work on it stands still, with the words for the person.
	Waits, WaitWords string
	// Words is what the agent said last in the turn of the request.
	Words string
	// Activity is what the agent does now.
	Activity string
	// Told are the undone edits that the text of the request named.
	Told []string
}

// Turns is the queue of the session behind a document. The module calls it without its own locks but the one of the document.
type Turns interface {
	// Give puts a request into the queue. The same id is taken once, and a second call only starts a queue that stands.
	Give(ctx context.Context, session string, r Request) error
	// Take removes a request that the agent did not get. It is false when the request is on its way or with the agent.
	Take(ctx context.Context, session, id string) (bool, error)
	Where(ctx context.Context, session, id string) (Where, error)
	// MayWrite is the check of a message to this session, without a message.
	MayWrite(ctx context.Context, session, by string) error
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

// Invite is a question to one person in a thread: a notification and a line in their Needs you. It holds no words of the thread, and its parts
// name it, so a repeat finds the same one. From is who asks.
type Invite struct{ Workspace, Thread, Message, Person, From string }

// ErrNoAccess says that the person has no access to the workspace any more.
var ErrNoAccess = errors.New("this person has no access here any more")

// Invites is called without the locks of this module: it draws Needs you at once, and that asks the module for the words.
type Invites interface {
	Put(ctx context.Context, i Invite) error
	// End takes the line away. hide takes the notification away too, also of a question that ended before. One that was never put is no error.
	End(ctx context.Context, i Invite, hide bool) error
	// Moved says that the words of the lines of a workspace can be read now, or changed.
	Moved(ctx context.Context, workspace string)
}

// People are those with access to a workspace, without the owner.
type People interface {
	// Read is no older than the last change.
	Read(ctx context.Context, workspace string) ([]contract.Member, error)
	// Fresh is the same without a wait, or an error.
	Fresh(workspace string) ([]contract.Member, error)
}

type Ports struct {
	Invites Invites
	People  People
	// MaskText hides secret values in words for a guest.
	MaskText func(text string) string
	// GuestChanged says that a thread looks different to its guests.
	GuestChanged func(ctx context.Context, workspace, thread string)
	Reader       Reader
	Authors      Authors
	Documents    Documents
	Turns        Turns
	Journals     Journals
	Store        Store
	Spend        Spend
	Pictures     Pictures
	// Dir has a folder for each workspace, and in it one for each thread.
	Dir string
	// Mask hides secret values of what is written to it.
	Mask func(w io.Writer) io.WriteCloser
	// Changed says that the threads of a document look different.
	Changed func(ctx context.Context, workspace, path string)
	// Own is the context of work that nobody asked for just now.
	Own func(reason string) context.Context
	// After is the context of work that goes on when the handler returned.
	After func(ctx context.Context) context.Context
	// Gone is true only when the core says that it has no such workspace.
	Gone func(ctx context.Context, workspace string) bool
	// Quit closes when the plugin ends.
	Quit <-chan struct{}
	Log  func(what string, err error)
	Now  func() time.Time
}
