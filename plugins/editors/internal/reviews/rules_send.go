package reviews

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/lists"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/factoryapi"
)

const (
	sendStorePrefix = "review-send/"
	sendKeyBytes    = 16
	sendSettles     = time.Minute
	sendKept        = 30 * 24 * time.Hour

	statusOpen      = "open"
	statusClosed    = "closed"
	sideOld         = "old"
	newRecipient    = "new"
	newSessionTitle = "a new session"
	recipientAgent  = "Claude"
	workingTree     = "Working tree"
	shortSHA        = 7
)

const (
	sendUnknown sendState = iota
	sendArrived
	sendMissed
)

var shaPattern = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

type sendState int

type heldComments map[int64]string

type sentComment struct {
	ID        int64  `json:"id"`
	UpdatedAt string `json:"updatedAt"`
}

type sendRecord struct {
	Key       string        `json:"key"`
	Workspace string        `json:"workspace,omitempty"`
	Worktree  string        `json:"worktree"`
	Card      string        `json:"card"`
	Name      string        `json:"name"`
	At        time.Time     `json:"at"`
	Comments  []sentComment `json:"comments"`
	Answered  bool          `json:"answered,omitempty"`
	Done      bool          `json:"done,omitempty"`
}

type recipients struct {
	Options []sdui.Option
	Default string
	Titles  map[string]string
}

type commentGroup = editorapi.ViewComments[editorapi.ReviewComment]

func newSendRecord(workspace, worktree string, card editorapi.ReviewCard, comments []editorapi.ReviewComment, now time.Time) sendRecord {
	rec := sendRecord{Workspace: workspace, Worktree: worktree, Card: card.ID, Name: cardName(card), At: now, Key: strconv.FormatInt(now.UnixNano(), 36)}
	for _, c := range comments {
		rec.Comments = append(rec.Comments, sentComment{ID: c.ID, UpdatedAt: c.UpdatedAt})
	}
	return rec
}

func sendStoreKey(worktree string) string {
	sum := sha256.Sum256([]byte(worktree))
	return fmt.Sprintf("%s%x", sendStorePrefix, sum[:sendKeyBytes])
}

func (rec sendRecord) held() heldComments {
	out := heldComments{}
	for _, c := range rec.Comments {
		out[c.ID] = c.UpdatedAt
	}
	return out
}

func (rec sendRecord) unknown() error {
	return fmt.Errorf("Can't tell if the last send reached %s. Try again in a moment.", rec.Name)
}

func (rec sendRecord) state(arrived bool, sent, now time.Time) sendState {
	switch {
	case rec.Done || arrived:
		return sendArrived
	case !rec.Answered && now.Sub(sent) < sendSettles:
		return sendUnknown
	}
	return sendMissed
}

func (rec sendRecord) expired(now time.Time) bool {
	return now.Sub(rec.At) > sendKept
}

func stillOpen(list []editorapi.ReviewComment, held heldComments) []editorapi.ReviewComment {
	var out []editorapi.ReviewComment
	for _, c := range list {
		if at, ok := held[c.ID]; c.Status == statusOpen && (!ok || at != c.UpdatedAt) {
			out = append(out, c)
		}
	}
	return out
}

func inScope(list []editorapi.ReviewComment, scope string) []editorapi.ReviewComment {
	return slices.DeleteFunc(slices.Clone(list), func(c editorapi.ReviewComment) bool { return c.Scope != scope })
}

func sendable(rec Record, list []editorapi.ReviewComment, held heldComments) []editorapi.ReviewComment {
	if rec.Card == nil {
		list = inScope(list, rec.scopeID())
	}
	return stillOpen(list, held)
}

func seenFields(rec Record, open []editorapi.ReviewComment) []any {
	left, right := sides(rec)
	fields := []any{rec.ID, left, right, rec.SentAt}
	if rec.Card != nil {
		fields = append(fields, rec.Card.ID, rec.Card.Step)
	}
	for _, c := range open {
		fields = append(fields, c.ID, c.UpdatedAt, c.Text)
	}
	return fields
}

func recipientsOf(list []agentsapi.Session, worktree, opener string) recipients {
	open := slices.DeleteFunc(slices.Clone(list), func(s agentsapi.Session) bool {
		return s.Worktree != worktree || s.Status == statusClosed || s.Service
	})
	slices.SortStableFunc(open, func(x, y agentsapi.Session) int {
		if (x.ID == opener) != (y.ID == opener) {
			if x.ID == opener {
				return -1
			}
			return 1
		}
		return y.UpdatedAt.Compare(x.UpdatedAt)
	})
	out := recipients{Default: newRecipient, Titles: map[string]string{}}
	for _, s := range open {
		title := cmp.Or(s.Title, "New session")
		out.Titles[s.ID] = title
		out.Options = append(out.Options, sdui.Option{Value: s.ID, Label: title + " · " + s.Status})
	}
	if len(open) > 0 {
		out.Default = open[0].ID
	}
	out.Options = append(out.Options, sdui.Option{Value: newRecipient, Label: "New session in " + filepath.Base(worktree)})
	return out
}

func (r recipients) defaultTitle() string {
	return cmp.Or(r.Titles[r.Default], newSessionTitle)
}

func groupsOf(card editorapi.ReviewCard, comments []editorapi.ReviewComment) []commentGroup {
	return editorapi.ByView(card.Views, comments, func(c editorapi.ReviewComment) string { return c.Scope })
}

func cardComments(card editorapi.ReviewCard, comments []editorapi.ReviewComment) []factoryapi.ReviewComment {
	var out []factoryapi.ReviewComment
	for _, g := range groupsOf(card, comments) {
		for _, c := range g.Comments {
			out = append(out, factoryapi.ReviewComment{
				File: c.File, Line: c.LineStart, Text: strings.Join(append([]string{c.Text}, c.Replies...), "\n"),
				View: c.Scope, LineText: c.LineText, Old: oldVersion(g.View, c),
			})
		}
	}
	return out
}

func oldVersion(v editorapi.ReviewView, c editorapi.ReviewComment) bool {
	return c.Side == sideOld && (v.Commit == "" || c.Rev == "" || !strings.HasPrefix(v.Commit, c.Rev))
}

func cardName(card editorapi.ReviewCard) string {
	if card.Number == 0 {
		return "the card"
	}
	return "#" + strconv.Itoa(card.Number)
}

func sides(rec Record) (left, right string) {
	return cmp.Or(rec.Left, shortRev(rec.BaseName)), cmp.Or(rec.Right, shortRev(rec.Head), workingTree)
}

func shortRev(rev string) string {
	if shaPattern.MatchString(rev) {
		return rev[:shortSHA]
	}
	return rev
}

func aboutOf(rec Record, branch, recipient string) About {
	left, right := sides(rec)
	m := About{Base: left, Changes: right, Recipient: recipient, Sent: rec.Sent, About: []string{}}
	if shaPattern.MatchString(rec.Base) && !strings.HasPrefix(rec.Base, left) {
		m.Base = left + " · " + shortRev(rec.Base)
	}
	if rec.Head == "" {
		m.Changes = cmp.Or(branch, filepath.Base(rec.Worktree)) + " · working tree"
	}
	if rec.Card != nil {
		m.Card, m.Recipient = cardName(*rec.Card), cardName(*rec.Card)
	}
	if rec.Scope != nil {
		m.Base, m.Changes = "", ""
		m.Title, m.Tab, m.About = rec.Scope.Title, rec.Scope.Tab, lists.NonNil(rec.Scope.About)
	}
	if rec.OpenerTitle != "" {
		m.Subtitle = recipientAgent + " · " + rec.OpenerTitle
	}
	return m
}
