package docthreads

import (
	"context"
	"html"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
)

// GuestThread is all that a guest gets of a thread. It is built from fields that are allowed, so a new field of a thread does not reach a guest
// until somebody adds it here. It has no path, no words beside the passage, no author and no state of an answer that runs.
type GuestThread struct {
	ID    string `json:"id"`
	State string `json:"state"`
	// Place is the passage on the page of this guest, and Sum names that page.
	Place    Place          `json:"place"`
	Sum      string         `json:"sum"`
	Messages []GuestMessage `json:"messages"`
	Count    int            `json:"count"`
	Unread   int            `json:"unread"`
	May      GuestMay       `json:"may"`
}

// The authors of the words as a guest knows them.
const (
	byYou      = "you"
	byReviewer = "reviewer"
)

type GuestMessage struct {
	ID string `json:"id"`
	// By is you, reviewer, guest or agent, and Name is the handle of another guest.
	By       string    `json:"by"`
	Name     string    `json:"name,omitempty"`
	Text     string    `json:"text"`
	HTML     string    `json:"html,omitempty"`
	Pictures []Picture `json:"pictures,omitempty"`
	At       time.Time `json:"at"`
	// Digest is only on the guest's own words: their client finds what it sent by it.
	Digest string `json:"digest,omitempty"`
	// To are only places in the text, and only when the text is as it was written.
	To []Mention `json:"to,omitempty"`
}

type GuestMay struct {
	Reply bool `json:"reply"`
	// ReadOnly says why not.
	ReadOnly string `json:"readOnly,omitempty"`
	// Later says that a question waits for this guest here.
	Later bool `json:"later"`
}

// Passage is the page that a guest sees: the passage, or the version that they got whole.
type Passage struct {
	File  string
	HTML  string
	Sum   string
	Whole bool
	// From is who asks, as AuthorOf keeps them.
	From string
}

// GuestScreen is one thread for its guest.
func (s *Service) GuestScreen(ctx context.Context, workspace, by, thread string) (GuestThread, error) {
	l, people, err := s.shared(ctx, workspace, by, thread)
	if err != nil {
		return GuestThread{}, err
	}
	person := pluginsdk.PersonOf(by)
	s.mu.Lock()
	t, texts := l.thread, maps.Clone(l.texts)
	s.mu.Unlock()
	g := t.guest(person)
	if !mayRead(g, people) {
		return GuestThread{}, refuse(RefuseNotShared)
	}
	why := readOnly(&t, pluginsdk.PersonOf(t.By), people)
	waits := slices.ContainsFunc(t.waiting(), func(c Call) bool { return c.Person == person })
	v := GuestThread{ID: t.ID, State: t.State, May: GuestMay{Reply: why == "", ReadOnly: why, Later: why == "" && waits}}
	v.Place, v.Sum = s.placeOfGuest(&t, g)
	said := visible(t.Messages)
	clean := s.cleanOf(&t)
	for _, m := range said {
		v.Messages = append(v.Messages, s.guestMessage(l, m, person, texts[m.ID], clean))
	}
	v.Count = len(said)
	v.Unread = len(unread(said, t.Read[by], func(m Message) bool { return m.By == ByGuest && m.Person == person }))
	return v, nil
}

func (s *Service) guestMessage(l *live, m Message, person, text string, clean func(string) string) GuestMessage {
	v := GuestMessage{ID: m.ID, Text: clean(text), Pictures: m.Pictures, At: m.At}
	switch {
	case m.By == ByAgent:
		v.By, v.HTML = ByAgent, s.guestHTML(l, m.ID, v.Text)
	case m.By == ByPerson:
		v.By = byReviewer
	case m.Person == person:
		v.By, v.Digest = byYou, m.Digest
	default:
		v.By, v.Name = ByGuest, "@"+m.Handle
	}
	if v.Text == text {
		for _, to := range m.To {
			v.To = append(v.To, Mention{Start: to.Start, End: to.End})
		}
	}
	return v
}

// guestHTML keeps the page of an answer for guests. Its words differ from those of the reviewer.
func (s *Service) guestHTML(l *live, message, text string) string {
	s.mu.Lock()
	kept := l.guestHTML[message]
	s.mu.Unlock()
	if kept.text == text {
		return kept.html
	}
	kept = drawnText{text: text, html: docrender.Render([]byte(text), docrender.Options{Closed: true}).HTML}
	s.mu.Lock()
	defer s.mu.Unlock()
	if l.guestHTML == nil {
		l.guestHTML = map[string]drawnText{}
	}
	l.guestHTML[message] = kept
	return kept.html
}

type drawnText struct{ text, html string }

// GuestPage is the page under the thread. A new message changes nothing in it.
func (s *Service) GuestPage(ctx context.Context, workspace, by, thread string) (Passage, error) {
	l, _, err := s.shared(ctx, workspace, by, thread)
	if err != nil {
		return Passage{}, err
	}
	t := s.snapshot(l)
	g := t.guest(pluginsdk.PersonOf(by))
	if g == nil {
		return Passage{}, refuse(RefuseNotShared)
	}
	out := Passage{File: filepath.Base(t.Path), From: t.By, Whole: g.Copy.Sum != ""}
	if !out.Whole {
		out.HTML, _, out.Sum = phrasePage(s.phrase(&t))
		return out, nil
	}
	text, err := s.readFile(&t, versionFile(g.Copy.Sum))
	if err != nil {
		return Passage{}, err
	}
	out.HTML, out.Sum = docrender.Render([]byte(text), docrender.Options{Closed: true}).HTML, g.Copy.Sum
	return out, nil
}

// placeOfGuest is the passage on the page of GuestPage.
func (s *Service) placeOfGuest(t *Thread, g *Guest) (Place, string) {
	if g.Copy.Sum != "" {
		return g.Copy.Place, g.Copy.Sum
	}
	p := s.phrase(t)
	_, blocks, sum := phrasePage(p)
	p.Last = blocks - 1
	return p, sum
}

// phrase is the passage without the words beside it and without its place in the document. The kind of a place is that of its last block, so a
// passage of several blocks is text.
func (s *Service) phrase(t *Thread) Place {
	p := Place{Kind: t.Place.Kind, Quote: s.ports.MaskText(t.Place.Quote), Cut: t.Place.Cut}
	if t.Place.First != t.Place.Last {
		p.Kind = kindText
	}
	return p
}

// phrasePage draws only the passage. The sum names the page and not a version of the document.
func phrasePage(p Place) (page string, blocks int, sum string) {
	quote := strings.Trim(p.Quote, "\n")
	var b strings.Builder
	switch {
	case p.Kind == kindDiagram:
		b.WriteString(`<pre class="mermaid">` + html.EscapeString(quote) + "</pre>")
		blocks = 1
	case p.Kind == kindCode:
		b.WriteString("<pre><code>" + html.EscapeString(quote) + "</code></pre>")
		blocks = 1
	default:
		for line := range strings.SplitSeq(quote, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				b.WriteString("<p>" + html.EscapeString(line) + "</p>\n")
				blocks++
			}
		}
	}
	return b.String(), max(blocks, 1), sumOf(b.String())
}
