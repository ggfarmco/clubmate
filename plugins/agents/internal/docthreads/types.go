// Package docthreads owns the conversations about a passage of a document: threads, messages, the answer that runs, the version of the text
// and the copy of the author that answers. It knows no agent protocol and no session.
package docthreads

import "time"

const (
	StateOpen     = "open"
	StateResolved = "resolved"
	StateDeleted  = "deleted"

	ByPerson = "person"
	ByAgent  = "agent"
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
	// Read is the last message that each person saw.
	Read map[string]string `json:"read,omitempty"`
}

// Question is what a person sends. A new thread has a place.
type Question struct {
	Workspace string   `json:"-"`
	By        string   `json:"-"`
	Path      string   `json:"-"`
	Thread    string   `json:"thread"`
	Message   string   `json:"message"`
	Place     *Place   `json:"place,omitempty"`
	Text      string   `json:"text"`
	Pictures  []string `json:"pictures,omitempty"`
	// Shown is the sum of the text that the person saw.
	Shown string `json:"shown"`
	// Digest is the client's sum of the text and the pictures. The module compares it and never computes it.
	Digest string `json:"digest"`
}
