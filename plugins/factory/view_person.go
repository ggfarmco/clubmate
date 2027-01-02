package main

import (
	"context"
	"slices"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	actionPersonBack = "personBack"
	personBackNode   = "/personBack/"
	personLines      = 6

	// An expression has at most 256 bytes, and each name takes its handle with the id of the field.
	namesInExpr  = 2
	pairedPeople = 6

	kindPerson = "person"
	kindRole   = "role"

	wordsNextGetsAny = "The next step gets it. Use @ to ask a person or an agent now."
	wordsOnlyAtAny   = "Use @ to ask a person or an agent."
	agentAtWords     = "the agent you @"
	anyAtWords       = "the person or agent you @"
	personAtWords    = "the person you @"
)

// askFoot says how a question to a person stands. Only its author can take it back, and the owner for an agent.
func (a *app) askFoot(id string, r Request) sdui.Node {
	line := sdui.MutedText(r.askLine(a.now()))
	if !r.Person.open() || r.Person.Back != "" || a.watches() || !r.askerIs(a.myAddress()) {
		return line
	}
	back := sdui.WithVariant(sdui.WithAction(sdui.Button(id+personBackNode+r.ID, agentsapi.PersonTakeBack, ""), actionPersonBack), sdui.VariantGhost)
	return sdui.WithGap(sdui.HStack(line, back), buttonGap)
}

// askRows are the questions that the step waits for, one card each. The thread leaves them out while they stand here.
func (a *app) askRows(ws, id string, c Card) []sdui.Node {
	var out []sdui.Node
	for _, r := range a.stepAsks(ws, c) {
		out = append(out, sdui.Card("", "", sdui.StrongText(upperFirst(a.whoName(ws, r.From))), sdui.WithLines(a.prose(ws, c, r.askWords()), personLines), a.askFoot(id, r)))
	}
	return out
}

func (a *app) personBack(ctx context.Context, ws, id, node string, c Card) error {
	request, ok := strings.CutPrefix(node, id+personBackNode)
	if !ok {
		return errNoPersonAsk
	}
	// The page of a guest runs on a copy that writes nothing. takeBackAsk itself checks who may do it.
	return a.origin().takeBackAsk(ctx, ws, c.ID, request)
}

// boardPeople are the people whom the reader can ask on this board. With none the thread names no person.
func (a *app) boardPeople(ws string, b Board) []contract.Member {
	if a.folks == nil || a.watches() {
		return nil
	}
	people, err := a.folks.Of(ws)
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(people, func(m contract.Member) bool {
		return personAddress(m.ID) == a.myAddress() || !m.SeesBoard(liveBoard(b.ID))
	})
}

func (a *app) mentionList(ws string, b Board, people []contract.Member) []sdui.Mention {
	out := make([]sdui.Mention, 0, len(people)+len(b.Roles))
	for _, m := range people {
		out = append(out, sdui.Mention{Name: m.Name, Handle: m.Handle, About: m.About, Kind: kindPerson})
	}
	for _, r := range b.Roles {
		taken := slices.ContainsFunc(people, func(m contract.Member) bool { return strings.EqualFold(m.Handle, r.Title) })
		if r.Title == "" || taken || isHuman(r.Filler) {
			continue
		}
		names := make([]string, 0, 1)
		for _, who := range a.workers(ws, r) {
			names = append(names, a.whoName(ws, who))
		}
		out = append(out, sdui.Mention{Name: r.Title, Handle: r.Title, About: strings.Join(names, ", "), Kind: kindRole})
	}
	return out
}

// postField is the field for a new post with the line that says who gets the text. The client follows the names in the field by itself.
type postField struct {
	Note   string
	List   []sdui.Mention
	People []contract.Member
	Board  string
	// Open shows the field open with the cursor in it.
	Open bool
}

func (a *app) postField(ws string, b Board, c Card) postField {
	f := postField{Note: a.postNote(ws, b, c), People: a.boardPeople(ws, b), Board: b.Title}
	if len(f.People) == 0 {
		return a.agentsField(ws, b, c, f)
	}
	f.List = a.mentionList(ws, b, f.People)
	if !a.wakes() {
		key := contract.TeamKeyRefusal(asksAgent)
		f.Note = strings.Replace(f.Note, key, wordsAtPerson+key, 1)
		return f
	}
	agents := a.agentMentions(ws, b, c, f.People)
	f.List = append(slices.DeleteFunc(f.List, func(m sdui.Mention) bool { return m.Kind != kindPerson }), agents...)
	if len(agents) == 0 {
		f.Note = strings.NewReplacer(wordsNextGets, strings.TrimSpace(wordsNextNoKey+wordsAtPerson), wordsOnlyAt, strings.TrimSpace(wordsAtPerson), agentAtWords, personAtWords).Replace(f.Note)
		return f
	}
	f.Note = strings.NewReplacer(wordsNextGets, wordsNextGetsAny, wordsOnlyAt, wordsOnlyAtAny, agentAtWords, anyAtWords).Replace(f.Note)
	return f
}

// agentMentions are the roles whose agent a post on this card wakes. At a gate the one who gets the post anyway is not among them.
func (a *app) agentMentions(ws string, b Board, c Card, people []contract.Member) []sdui.Mention {
	if !a.wakes() || closed(c.State) {
		return nil
	}
	var to wakeTarget
	r, atGate := a.userGate(ws, c)
	if atGate {
		to, _ = a.senderOf(ws, c, r)
	}
	return slices.DeleteFunc(a.mentionList(ws, b, people), func(m sdui.Mention) bool {
		return m.Kind == kindPerson || m.About == "" || !slices.ContainsFunc(a.store.mentions(ws, c, b, "@"+m.Handle, a.myAddress()), func(t wakeTarget) bool {
			return !atGate || t.run != "" && t.run != to.run
		})
	})
}

// agentsField is the field on a board with nobody to ask. With no agent to call it says nothing of @.
func (a *app) agentsField(ws string, b Board, c Card, f postField) postField {
	f.List = a.agentMentions(ws, b, c, nil)
	if len(f.List) == 0 {
		f.Note = strings.TrimSpace(strings.NewReplacer(wordsNextGets, wordsNextNoKey, wordsOnlyAt, "", wordsOrAgent, "").Replace(f.Note))
	}
	return f
}

// notes shows the note, and in its place who is asked while the text has the name of a person. With two names it asks to leave one:
// the plugin refuses such a text, and a refused post leaves the form for the queue.
func (f postField) notes(field string) []sdui.Node {
	named := make([]string, 0, len(f.People))
	for _, m := range f.People {
		named = append(named, "contains(field('"+field+"'), '@"+m.Handle+" ')")
	}
	var out []sdui.Node
	if f.Note != "" {
		out = append(out, unless(sdui.MutedText(f.Note), named))
	}
	pairs := len(f.People) <= pairedPeople
	for i, m := range f.People {
		line := sdui.MutedText("Only " + m.Name + " gets a notification. Everyone on " + f.Board + " can read the question and reply.")
		if pairs && len(named) > 1 {
			line = sdui.VStack(unless(line, slices.Delete(slices.Clone(named), i, i+1)))
		}
		line.ShowIf = sdui.Expr(named[i])
		out = append(out, line)
		for j := range i {
			if !pairs {
				break
			}
			both := sdui.WithTone(sdui.Text("A question goes to one person. Leave @"+f.People[j].Handle+" or @"+m.Handle+"."), toneWarning)
			both.ShowIf = sdui.Expr(named[j] + " && " + named[i])
			out = append(out, both)
		}
	}
	return out
}

// unless hides the node while one of the conditions holds. One expression takes only a few names, so the rest stand around it.
func unless(n sdui.Node, conditions []string) sdui.Node {
	for some := range slices.Chunk(conditions, namesInExpr) {
		n = sdui.VStack(n)
		n.ShowIf = sdui.Expr("!(" + strings.Join(some, " || ") + ")")
	}
	return n
}

// handleOf stands beside the name of a person over their post, so the reader knows what to write after @.
func (a *app) handleOf(ws string, by Address) string {
	ref, isPerson := strings.CutPrefix(string(by), addrPerson+":")
	if !isPerson || a.folks == nil || by == a.myAddress() {
		return ""
	}
	m, err := a.folks.Named(ws, ref)
	if err != nil || m.Handle == "" {
		return ""
	}
	return " @" + m.Handle
}
