package main

import (
	"cmp"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/internal/notify"
	"clubmate/pkg/contract"
	"clubmate/plugins/internal/factoryapi"
)

const (
	kindAsked      = "question"
	askedKeyPrefix = "question/"
	placeSeparator = " · "
)

// personAsk is a question that waits for a person. Asker is the name of who asks, and Place says where, in words that the person may
// read. End is set when the question is over and waits for the one who asked to see it.
type personAsk struct {
	contract.Question
	Asker string
	Place string
	End   *askEnd
}

// askPlace is what a question is about: the card, or the session when there is no card, and the document.
type askPlace struct {
	Card    factoryapi.CardRef
	Session string
	Doc     string
	// Reads says that the person may read the sessions and the documents here.
	Reads bool
}

func (p askPlace) words() string {
	number, doc := "", ""
	if p.Card.Number != 0 {
		number = "#" + strconv.Itoa(p.Card.Number)
	}
	if p.Doc != "" {
		doc = strings.TrimSuffix(factoryapi.KeptName(p.Doc), filepath.Ext(p.Doc))
	}
	return strings.Join(nonEmpty(p.Card.BoardTitle, number, p.Session, doc), placeSeparator)
}

// askEnd is how a question ended: who replied, what they said and when.
type askEnd struct {
	Title string
	Text  string
	At    time.Time
}

// personRows is what waits for one person in a workspace, the oldest first: the questions that the asking module lists for them,
// open or ended, and the gates that name them. The Inbox and the count take it from here.
func personRows(workspace, person string, asks []personAsk, gates []homeNeed) []waitingRow {
	var out []waitingRow
	for _, q := range asks {
		if q.Workspace == workspace {
			out = append(out, askedRow(q))
		}
	}
	for _, h := range gates {
		if h.Entry.Held || !notify.For(h.Entry.To, person) {
			continue
		}
		row := waitingRowOf(cardInfo(workspace, h))
		// A session needs a right that the person may not have.
		row.NeedSession, row.Talk, row.OwnPage = "", nil, true
		out = append(out, row)
	}
	sortWaiting(out)
	return out
}

func sortWaiting(rows []waitingRow) {
	slices.SortStableFunc(rows, func(x, y waitingRow) int {
		return cmp.Or(x.NeedsYouSince.Compare(*y.NeedsYouSince), cmp.Compare(x.ID, y.ID))
	})
}

func askedRow(q personAsk) waitingRow {
	since, who, text := q.At, q.Asker, q.Text
	if q.End != nil {
		since, who, text = q.End.At, q.End.Title, q.End.Text
	}
	target := questionTarget(q.Question)
	return waitingRow{
		ID:             q.ID,
		Kind:           kindAsked,
		Title:          strings.Join(nonEmpty(who, q.Place), placeSeparator),
		Status:         statusWaiting,
		PendingSummary: &pendingSummary{Kind: pendingQuestion, Text: text, At: since},
		NeedsYou:       true,
		NeedsYouSince:  &since,
		NeedsKey:       askedKeyPrefix + q.ID,
		NeedWords:      text,
		NeedCard:       &needCard{Question: text, Icon: flowIconAsk, Since: knownTime(since)},
		OwnPage:        true,
		Place:          &contract.Place{Workspace: q.Workspace, Route: target.Route, Params: target.Params},
		Passage:        q.About.Thread,
	}
}

// splitNeeds parts the entries of the owner from those of other people.
func splitNeeds(entries []needEntry) (owner, others []needEntry) {
	for _, e := range entries {
		if notify.For(e.To, contract.PersonOwner) {
			owner = append(owner, e)
		} else {
			others = append(others, e)
		}
	}
	return owner, others
}

// needsAdded gives the entries that began to wait, and needsGone the ones that ended.
func needsAdded(prev, next []needEntry) []needEntry {
	return slices.DeleteFunc(slices.Clone(next), func(e needEntry) bool { return e.Held || hasNeed(prev, e) })
}

func needsGone(prev, next []needEntry) []needEntry {
	return slices.DeleteFunc(slices.Clone(prev), func(e needEntry) bool { return hasNeed(next, e) })
}

func hasNeed(list []needEntry, e needEntry) bool {
	return slices.ContainsFunc(list, func(o needEntry) bool { return keyOfNeed(o) == keyOfNeed(e) })
}

// withRows adds what waits for a person to the activity of a workspace.
func (w workspaceActivity) withRows(rows []waitingRow) workspaceActivity {
	w.NeedsYou += len(rows)
	w.Waiting = append(slices.Clone(w.Waiting), rows...)
	sortWaiting(w.Waiting)
	return w
}
