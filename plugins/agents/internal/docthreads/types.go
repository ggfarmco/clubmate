// Package docthreads owns the conversations about a passage of a document: threads, messages, the answer that runs, the version of the text
// and the copy of the author that answers. It knows no agent protocol and no session.
package docthreads

import "time"

const (
	StateOpen     = "open"
	StateResolved = "resolved"
	StateDeleted  = "deleted"

	// ByPerson is the one whose thread it is, and ByGuest a person whom they asked in it.
	ByPerson = "person"
	ByAgent  = "agent"
	ByGuest  = "guest"
)

// The kinds of a place.
const (
	kindText    = "text"
	kindTable   = "table"
	kindCode    = "code"
	kindDiagram = "diagram"
)

// Place is where the passage stood in the version that the person saw. The page finds where it is now.
type Place struct {
	Kind   string `json:"kind"`
	First  int    `json:"first"`
	Last   int    `json:"last"`
	Quote  string `json:"quote,omitempty"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	Start  int    `json:"start"`
	End    int    `json:"end"`
	Figure string `json:"figure,omitempty"`
	// Cut says that the quote was longer than the limit.
	Cut bool `json:"cut,omitempty"`
	// Once says that the quote stood only once in the version that the person saw, and Many that it stood more than once. Without both nobody
	// knows: the thread is older than the marks. Twin says with Many that the words beside the quote do not tell which one it is.
	Once bool `json:"once,omitempty"`
	Many bool `json:"many,omitempty"`
	Twin bool `json:"twin,omitempty"`
}

// Version is the text that a question is about. File is empty when the file had already changed after the person read it.
type Version struct {
	Sum  string `json:"sum"`
	File string `json:"file,omitempty"`
}

const (
	HowPresented = "presented"
	HowWrote     = "wrote"
	HowChosen    = "chosen"
)

// AuthorRef is the session whose copy answers. At is when it showed the document, or when a person chose it.
type AuthorRef struct {
	Session string    `json:"session"`
	How     string    `json:"how,omitempty"`
	At      time.Time `json:"at,omitzero"`
}

// CopyRef is the copy of the author that holds this conversation.
type CopyRef struct {
	Agent  string `json:"agent,omitempty"`
	Thread string `json:"thread,omitempty"`
	Source string `json:"source,omitempty"`
	Cwd    string `json:"cwd,omitempty"`
	// Heard is the time of the last thing that this copy knows, in nanoseconds: what came after it goes with the next question. It is a number,
	// so that two copies compare.
	Heard int64 `json:"heardAt,omitempty"`
	// Told says that this copy answered with the passage before it. Until then each question carries the passage.
	Told bool `json:"told,omitempty"`
	// Model is the name of the model that answers when the agent no longer offers the one of the author.
	Model string `json:"model,omitempty"`
}

// Picture is a file of the thread. Its name is the SHA-256 of the bytes.
type Picture struct {
	Sum    string `json:"sum"`
	Name   string `json:"name,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// Message has its text in a file, since one value of the storage is small.
type Message struct {
	ID       string    `json:"id"`
	By       string    `json:"by"`
	File     string    `json:"file"`
	First    string    `json:"first,omitempty"`
	Pictures []Picture `json:"pictures,omitempty"`
	At       time.Time `json:"at"`
	Version  string    `json:"version,omitempty"`
	Digest   string    `json:"digest,omitempty"`
	// Changed says that the file was no longer the version when the question came.
	Changed bool `json:"changed,omitempty"`
	// Answers is the question that this message of the agent answers.
	Answers string `json:"answers,omitempty"`
	// Note marks words that the person wrote for themselves: NotePrivate, or NoteSent when a batch took them to the author.
	Note string `json:"note,omitempty"`
	// Person and Handle name the guest who wrote it.
	Person string `json:"person,omitempty"`
	Handle string `json:"handle,omitempty"`
	// To are the names in the text that the person picked from the list.
	To []Mention `json:"to,omitempty"`
}

// MentionAuthor stands for the author of the document among the ids of people.
const MentionAuthor = "author"

// Mention is a picked name in a text. Start and End count UTF-16 units, as the page does.
type Mention struct {
	Person string `json:"person,omitempty"`
	Start  int    `json:"start"`
	End    int    `json:"end"`
}

// The ends of the access of a guest.
const (
	GuestTaken = "taken"
	GuestLeft  = "left"
)

// Guest is a person who was asked in a thread. They read it until End is set, and after that only a new invitation lets them in.
type Guest struct {
	Person string `json:"person"`
	Handle string `json:"handle"`
	// Joined is the number of their access to the workspace when they were asked. Another number is a later access.
	Joined int64     `json:"joined,omitempty"`
	At     time.Time `json:"at"`
	// Copy is the version that they may read whole. Without it they read the passage.
	Copy  GuestCopy `json:"copy,omitzero"`
	End   string    `json:"end,omitempty"`
	EndAt time.Time `json:"endAt,omitzero"`
}

// GuestCopy is a kept version of the document with the place of the passage in it.
type GuestCopy struct {
	Sum   string `json:"sum"`
	Place Place  `json:"place"`
}

const (
	CallWaiting  = "waiting"
	CallAnswered = "answered"
	// CallReplaced gave way to a later question to the same person.
	CallReplaced = "replaced"
	CallClosed   = "closed"
	// CallEnded went with the access of its person.
	CallEnded = "ended"
)

// Call is one question to one person: a message of the thread that names them.
type Call struct {
	Message string    `json:"message"`
	Person  string    `json:"person"`
	At      time.Time `json:"at"`
	State   string    `json:"state"`
}

const (
	NotePrivate = "private"
	NoteSent    = "sent"
)

// PlaceAt is the passage in a later version of the document. Its quote is short, since one value of the storage is small.
type PlaceAt struct {
	Sum   string `json:"sum"`
	Place Place  `json:"place"`
}

// Lines are a changed place: the lines [A0, A1) of Before became the lines [B0, B1) of After.
type Lines struct {
	A0 int `json:"a0"`
	A1 int `json:"a1"`
	B0 int `json:"b0"`
	B1 int `json:"b1"`
}

// Work is what an edit and a batch of notes have in common: one request on its way to the author and back.
type Work struct {
	ID      string `json:"id"`
	Session string `json:"session"`
	// By is the person who pressed, as the queue of a session names them. It is empty for the owner.
	By    string `json:"by,omitempty"`
	Path  string `json:"path"`
	State string `json:"state"`
	Why   string `json:"why,omitempty"`
	// At gives the order of the requests of one document.
	At      time.Time `json:"at"`
	SentAt  time.Time `json:"sentAt,omitzero"`
	EndedAt time.Time `json:"endedAt,omitzero"`
}

// Edit is one Fix this. Its words are the message of the thread with the id Message.
type Edit struct {
	Work
	Message string `json:"message"`
	// Pictures are the sums of what goes with the request, in this order. They are kept, since the text names them by their numbers and is
	// built later.
	Pictures []string `json:"pictures,omitempty"`
	// Base is the sum of the version where the place of the passage is known.
	Base   string  `json:"base"`
	Before Version `json:"before,omitzero"`
	// Since is the sum of the version where the place is known in Before, when Before is the text before an earlier try. Empty: it is Base.
	Since string  `json:"since,omitempty"`
	After Version `json:"after,omitzero"`
	// Own is the change of this passage, Others counts the changes at other places.
	Own      []Lines   `json:"own,omitempty"`
	Others   int       `json:"others,omitempty"`
	Moved    bool      `json:"moved,omitempty"`
	Accepted time.Time `json:"accepted,omitzero"`
	Undo     *Undo     `json:"undo,omitempty"`
	// UndoTold says that a later request told the author about the undo.
	UndoTold bool `json:"undoTold,omitempty"`
	// Replaces is the try before this one. It has to leave the queue first.
	Replaces string `json:"replaces,omitempty"`
	// Repeat says that the author may have seen the try before this one.
	Repeat bool `json:"repeat,omitempty"`
	// Clash is the file that an undo met when somebody had changed the passage again.
	Clash Version `json:"clash,omitzero"`
	// Rival is the edit that changed the passage before this request went out.
	Rival string `json:"rival,omitempty"`
}

// Undo is a change that a person took back. From and To are the sums of the file before and after that, and Done comes after the write.
type Undo struct {
	From string `json:"from"`
	To   string `json:"to"`
	Done bool   `json:"done,omitempty"`
}

// Batch is the notes that a person sent to the author with one press. It is one value of the storage, and it is written before its notes.
type Batch struct {
	Work
	Workspace string    `json:"workspace"`
	Notes     []NoteRef `json:"notes"`
}

// NoteRef names a note of a thread.
type NoteRef struct {
	Thread  string `json:"thread"`
	Message string `json:"message"`
}

// Reviewed is how far a person read a document. File has the signs of the blocks.
type Reviewed struct {
	Sum  string    `json:"sum"`
	At   time.Time `json:"at"`
	File string    `json:"file"`
}

// Usage is what one answer took. USD is nil while the price is not known.
type Usage struct {
	Input      int      `json:"input"`
	Output     int      `json:"output"`
	CacheRead  int      `json:"cacheRead"`
	CacheWrite int      `json:"cacheWrite"`
	USD        *float64 `json:"usd,omitempty"`
}

// Answer is the state of the last question.
type Answer struct {
	Message string `json:"message"`
	// Try tells a retry from the try before it, which can still end.
	Try      int    `json:"try,omitempty"`
	State    string `json:"state"`
	Activity string `json:"activity,omitempty"`
	Why      string `json:"why,omitempty"`
	// Choose says that only another session can answer.
	Choose    bool      `json:"choose,omitempty"`
	StartedAt time.Time `json:"startedAt,omitzero"`
	FirstAt   time.Time `json:"firstAt,omitzero"`
	ActiveAt  time.Time `json:"activeAt,omitzero"`
	EndedAt   time.Time `json:"endedAt,omitzero"`
	Usage     *Usage    `json:"usage,omitempty"`
}

// Thread is one value of the storage.
type Thread struct {
	ID        string    `json:"id"`
	Workspace string    `json:"workspace"`
	By        string    `json:"by"`
	Path      string    `json:"path"`
	Repo      string    `json:"repo,omitempty"`
	Rel       string    `json:"rel,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	Place     Place     `json:"place"`
	Version   Version   `json:"version"`
	Author    AuthorRef `json:"author"`
	Copy      CopyRef   `json:"copy"`
	// Left are the copies that this thread does not use any more and that the agent still keeps.
	Left     []CopyRef `json:"left,omitempty"`
	State    string    `json:"state"`
	Messages []Message `json:"messages"`
	Answer   Answer    `json:"answer"`
	Edits    []Edit    `json:"edits,omitempty"`
	// Places has the passage in the versions after an edit or a new choice, the newest last.
	Places []PlaceAt `json:"places,omitempty"`
	Guests []Guest   `json:"guests,omitempty"`
	Calls  []Call    `json:"calls,omitempty"`
	// Read is the last message that each person saw.
	Read map[string]string `json:"read,omitempty"`
}

// Question is what a person sends: a question, or with Edit a request for the author. A new thread has a place.
type Question struct {
	Workspace string `json:"-"`
	By        string `json:"-"`
	// Person is By as the queue of a session names it.
	Person   string   `json:"-"`
	Edit     string   `json:"edit,omitempty"`
	Path     string   `json:"-"`
	Thread   string   `json:"thread"`
	Message  string   `json:"message"`
	Place    *Place   `json:"place,omitempty"`
	Text     string   `json:"text"`
	Pictures []string `json:"pictures,omitempty"`
	// Shown is the sum of the text that the person saw.
	Shown string `json:"shown"`
	// Digest is the client's sum of the text and the pictures. The module compares it and never computes it.
	Digest string `json:"digest"`
	// To are the picked names in the text. Whole is the version that the people among them get, the same as Shown, and CopyPlace is the passage in it.
	To        []Mention `json:"to,omitempty"`
	Whole     string    `json:"whole,omitempty"`
	CopyPlace *Place    `json:"copyPlace,omitempty"`
}
