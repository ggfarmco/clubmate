package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
)

const (
	actionSeatOpen   = "seatOpen"
	actionSeatAct    = "seatAct"
	actionVoteDecide = "decideMyself"
	actionWithout    = "without"

	seatActSession = "session"
	seatActWithout = "without"
	seatActLess    = "less"

	formWithout = "without"

	opinionsSuffix = "/opinions"
	votesSuffix    = "/votes"
	openSeatKey    = "/seat"
	saidKey        = "/said"
	saidPrefix     = "said:"

	iconExperts = "person.2"

	seatHints   = "J K expert · ↩ open or fold the opinion · X continue without the expert · O its session · V decide the vote yourself · "
	withoutLine = "⌘↩ continue · Esc cancel"

	voterHint = "J K voter · ↩ open or fold the vote · "
)

var errNoSeat = errors.New("this expert is not on the card any more")

type opinionsView struct {
	nodes []sdui.Node
	k     *council
	all   []*council
	at    string
	asks  string
	send  string
	picks []string
	row   seat
	retry bool
}

func (c Card) shownCouncils() []*council {
	return slices.DeleteFunc(c.councils(), func(k *council) bool {
		return k.Step != c.Step || closed(c.State) || k.Over && c.State != stateBlocked
	})
}

func (c Card) noOpinions() bool {
	return c.council != nil && c.council.Over && c.council.Step == c.Step && c.State == stateBlocked
}

func (v opinionsView) shown() []string {
	ids := make([]string, 0, len(v.all))
	for _, k := range v.all {
		ids = append(ids, k.ID)
	}
	return ids
}

func (v opinionsView) of(node string) *council {
	for _, k := range v.all {
		if k.Kind == councilOpinions && strings.HasSuffix(node, opinionsSuffix) || k.Kind == councilVotes && strings.HasSuffix(node, votesSuffix) {
			return k
		}
	}
	return v.k
}

func (v opinionsView) live() bool { return v.k != nil && !v.k.Closed && !v.k.Over }

func (a *app) opinionsOf(ws, id string, b Board, c Card, mac bool) opinionsView {
	var v opinionsView
	shown := c.shownCouncils()
	if a.watches() || len(shown) == 0 {
		return v
	}
	entries := a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID))
	reqs := a.store.requestsOf(ws, c.ID)
	v.k, v.all = shown[0], shown
	kind, _ := pageOf(id)
	own := mac && c.State != stateWaitsForApproval
	if kind == kindGate {
		own = mac && len(a.gateCards(ws, b, c.Step)) == 1
	}
	if own {
		for _, s := range v.k.inOrder() {
			v.picks = append(v.picks, s.Role)
		}
		if q, ok := seatQuestion(c, reqs); ok {
			v.asks = v.k.seatOf(q.Run).Role
		}
		if w, _, ok := a.docOnCard(ws, c); ok {
			v.send = docKeys(w.State)
		} else if q, ok := a.cardQuestion(ws, c.ID); ok && a.asksNow(ws, c) {
			v.send = questionKeys(q)
		}
		if a.form(ws, id).Kind == formReview {
			v.picks = nil
		}
		if at := a.cursor(ws, cursorPage(id)); !blockStop(at) {
			v.at = partStop(v.picks, cmp.Or(at, v.asks), nil)
		}
		if s := v.k.seat(v.at); s != nil {
			v.row = *s
		}
	}
	v.retry = v.k.Kind == councilOpinions && c.noOpinions()
	busy := v.k.busySeats(waitsWords)
	open := a.form(ws, openSeatPage(id, mac)).Step
	free := a.form(ws, id).Kind == ""
	for i, k := range shown {
		p := sdui.PartsProps{Title: k.panelTitle(), Summary: k.panelLine(reqs), StateRight: true, Open: actionSeatOpen, Act: actionSeatAct, Folded: i > 0}
		if kind == kindGate && k.Kind == councilOpinions {
			p.Title, p.Folded = "Opinions before the result", true
		}
		if i == 0 {
			p.Selected = v.at
		}
		for _, s := range k.inOrder() {
			r := seatRow(b, c, k, s, a.saidBy(ws, c.ID, k, s, entries), seatNow{Reqs: reqs, Busy: busy[s.Role], Now: a.now(), Mac: mac, Open: open == seatPick(k.ID, s.Role)})
			if r.Opened || i == 0 && s.Role == v.at {
				r.Acts = a.seatActs(ws, b, c, k, s, own && free && i == 0 && s.Role == v.at, r.Opened)
			}
			p.Rows = append(p.Rows, r)
		}
		suffix := opinionsSuffix
		if k.Kind == councilVotes {
			suffix = votesSuffix
		}
		v.nodes = append(v.nodes, sdui.Parts(id+suffix, p))
	}
	return v
}

func (a *app) saidBy(ws, card string, k *council, s seat, entries []Entry) opinion {
	if s.State != seatIn {
		return opinion{}
	}
	if said, ok := a.store.opinion(ws, card, k.ID, s.Role); ok {
		return said
	}
	id := councilEntryID(k.ID, s.Role)
	if i := slices.IndexFunc(entries, func(e Entry) bool { return e.ID == id }); i >= 0 {
		return saidOf(entries[i])
	}
	return opinion{}
}

func saidOf(e Entry) opinion {
	out := opinion{Reason: e.Text, At: e.At}
	if i := strings.LastIndex(e.Text, "\n\n"+changeHead); i >= 0 {
		out.Reason, out.Change = e.Text[:i], e.Text[i+len("\n\n"+changeHead):]
	}
	return out
}

func (a *app) seatActs(ws string, b Board, c Card, k *council, s seat, keys, opened bool) []sdui.PartAct {
	key := func(combo string) string {
		if keys {
			return combo
		}
		return ""
	}
	var acts []sdui.PartAct
	if s.Run != "" {
		if _, linked := a.exec.TranscriptLink(s.Run); linked {
			acts = append(acts, sdui.PartAct{ID: seatActSession, Label: "Show session", Key: key("O")})
		}
	}
	if c.live(k) && s.open() {
		title, message := withoutWords(b, k, s)
		label := "Continue without " + s.name() + "…"
		acts = append(acts, sdui.PartAct{ID: seatActWithout, Label: label, Key: key("X"), Confirm: title, Message: message})
	}
	if opened && s.State == seatIn {
		acts = append(acts, sdui.PartAct{ID: seatActLess, Label: "Show less", Key: key("↩"), Variant: sdui.VariantGhost})
	}
	return acts
}

func (k *council) busySeats(words func([]busyAgent) string) map[string]string {
	busy := map[string]string{}
	for _, s := range k.Seats {
		if s.State == seatWaiting {
			busy[s.Role] = words(s.WaitsFor)
		}
	}
	return busy
}

func (a *app) councilWords(ws string, b Board, c Card) *lineWords {
	shown := c.shownCouncils()
	if len(shown) == 0 || shown[0].Closed || a.asksNow(ws, c) {
		return nil
	}
	w := shown[0].headline(b, c, shown[0].busySeats(waitsWords), a.now())
	return &w
}

func (v opinionsView) lineActs(id string, c Card, keys bool) []sdui.Node {
	switch {
	case v.retry:
		again := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/again", "Try again", "arrow.clockwise"), actionTryAgain), sdui.VariantPrimary)
		if keys {
			again = sdui.WithShortcut(again, "cmd+return")
		}
		return []sdui.Node{again}
	case v.k != nil && v.k.Kind == councilVotes && c.live(v.k):
		return []sdui.Node{sdui.WithHint(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/decide", "Decide it yourself…", ""), actionVoteDecide), sdui.VariantSecondary), "v")}
	}
	return nil
}

func (a *app) panels(ws string, b Board, c Card, v opinionsView) []sdui.Node {
	votes, opinions := v.split()
	if len(votes) == 0 {
		return opinions
	}
	if n, ok := a.resultNode(ws, b, c, c.Step); ok {
		votes = append(slices.Clone(votes), n)
	}
	return append(slices.Clone(votes), opinions...)
}

func voteLine(b Board, s Step, c Card) string {
	k := c.ballot
	switch {
	case k == nil || k.Step != s.ID:
		if s.Gate == nil || s.Gate.Committee == nil {
			return ""
		}
		who := voters(c, s)
		if len(who) >= leastSeats {
			return ""
		}
		names := make([]string, 0, len(who))
		for _, id := range who {
			if r, ok := roleOf(b, id); ok {
				names = append(names, r.Title)
			}
		}
		if len(names) == 0 {
			return "The Analyst left all the voters out."
		}
		return "Only " + texts.And(names) + " could vote, and a vote needs " + fmt.Sprint(leastSeats) + "."
	case c.live(k):
		return "The experts vote now. Your answer ends the vote."
	case !k.Closed:
		return ""
	}
	return k.verdictLine(c.Loops[s.ID+reviseKey])
}

func (v opinionsView) split() (votes, opinions []sdui.Node) {
	if v.k != nil && v.k.Kind == councilVotes {
		return v.nodes[:1], v.nodes[1:]
	}
	return nil, v.nodes
}

func (a *app) opinionsAct(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, mac bool) (any, error) {
	ws := ev.WorkspaceID
	b, _ := a.store.board(ws, c.Board)
	v := a.opinionsOf(ws, id, b, c, mac)
	if v.k == nil {
		return nil, errNoSeat
	}
	k := v.of(ev.NodeID)
	if ev.Action == actionSeatOpen {
		role, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if mac && k == v.k {
			a.moveCursor(ws, cursorPage(id), func(string) string { return role })
		}
		a.toggleSeat(ws, id, k.ID, role, mac)
		return nil, nil
	}
	var press struct {
		Part string `json:"part"`
		Act  string `json:"act"`
	}
	if err := json.Unmarshal(ev.Value, &press); err != nil {
		return nil, fmt.Errorf("invalid_params: %w", err)
	}
	s := k.seat(press.Part)
	if s == nil {
		return nil, errNoSeat
	}
	switch press.Act {
	case seatActSession:
		return a.openSeat(ctx, ev, *s, mac)
	case seatActLess:
		a.toggleSeat(ws, id, k.ID, s.Role, mac)
		return nil, nil
	case seatActWithout:
		return nil, a.goWithout(ctx, ev, c, k, s.Role)
	}
	return nil, fmt.Errorf("invalid_params: unknown act %q", press.Act)
}

func seatPick(council, role string) string { return council + "/" + role }

func (c Card) pickedSeat(pick string) (*council, *seat) {
	k := c.atWork()
	id, role, _ := strings.Cut(pick, "/")
	if k == nil || k.ID != id {
		return nil, nil
	}
	if s := k.seat(role); s != nil && s.open() {
		return k, s
	}
	return nil, nil
}

func openSeatPage(id string, mac bool) string {
	if mac {
		return id + openSeatKey + "/mac"
	}
	return id + openSeatKey
}

func (a *app) toggleSeat(ws, id, council, role string, mac bool) {
	page := openSeatPage(id, mac)
	f := pageForm{Kind: formPick, Step: seatPick(council, role)}
	if a.form(ws, page).Step == f.Step {
		f = pageForm{}
	}
	a.setForm(ws, page, f)
}

func (a *app) goWithout(ctx context.Context, ev pluginsdk.UIEvent, c Card, k *council, role string) error {
	return discard(a.run(ctx, ev, cmdid.FactoryCouncilSkip, councilSkipArgs{Card: c.ID, Council: k.ID, Role: role}))
}

func (a *app) sessionRun(ws string, c Card) (string, bool) {
	if q, ok := seatQuestion(c, a.store.requestsOf(ws, c.ID)); ok {
		_, linked := a.exec.TranscriptLink(q.Run)
		return q.Run, linked
	}
	return a.currentRun(ws, c)
}

func (a *app) resultNode(ws string, b Board, c Card, step string) (sdui.Node, bool) {
	entries := a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID))
	for _, e := range slices.Backward(entries) {
		if e.teamResult() && e.Step == step && e.Text != "" {
			return section(sdui.WithGap(headingNote("Result", stepName(b, step)+keySeparator+clockOrDate(e.At, a.now())), lineGap), sdui.WithLines(sdui.Markdown(clip(e.Text, threadChars)), postLinesMax)), true
		}
	}
	return sdui.Node{}, false
}

func (a *app) withoutNow(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card) error {
	k, s := c.pickedSeat(a.form(ev.WorkspaceID, id).Step)
	if s == nil {
		return errSeatClosed
	}
	return a.closeAfter(ev.WorkspaceID, id, a.goWithout(ctx, ev, c, k, s.Role))
}

func (a *app) openSeat(ctx context.Context, ev pluginsdk.UIEvent, s seat, mac bool) (any, error) {
	if s.Run == "" {
		return nil, errors.New("this expert has no session yet")
	}
	raw, _ := json.Marshal(s.Run)
	ev.Action, ev.Value = actionRevealSession, raw
	return a.openSession(ctx, ev, mac)
}

func (v opinionsView) keys(form string) []string {
	if len(v.picks) == 0 {
		return nil
	}
	keys := []string{"j", "k", "down", "up"}
	if v.at != "" {
		keys = append(keys, "return")
	}
	if v.row.Run != "" {
		keys = append(keys, "o")
	}
	if form != "" {
		return keys
	}
	if v.live() && v.at != "" && v.row.open() {
		keys = append(keys, "x")
	}
	if v.live() && v.k.Kind == councilVotes {
		keys = append(keys, "v")
	}
	if v.retry {
		keys = append(keys, "cmd+return")
	}
	return keys
}

func (v opinionsView) line() string {
	parts := []string{"j k expert", "↩ open or fold"}
	if v.retry {
		parts = append([]string{"⌘↩ try again"}, parts...)
	}
	if v.send != "" {
		parts = append([]string{v.send}, parts...)
	}
	if v.live() && v.at != "" && v.row.open() {
		parts = append(parts, "X continue without")
	}
	switch {
	case v.live() && v.k.Kind == councilVotes:
		parts = append(parts, "V decide it yourself")
	case v.row.Run != "":
		parts = append(parts, "O session")
	}
	return strings.Join(append(parts, "T thread", "Esc back"), keySeparator)
}

func (a *app) opinionsKey(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, combo string, mac bool) (out any, handled bool, err error) {
	if !mac {
		return nil, false, nil
	}
	ws := ev.WorkspaceID
	b, _ := a.store.board(ws, c.Board)
	v := a.opinionsOf(ws, id, b, c, mac)
	if !slices.Contains(v.keys(a.form(ws, id).Kind), combo) {
		return nil, false, nil
	}
	switch combo {
	case "return":
		a.toggleSeat(ws, id, v.k.ID, v.at, mac)
	case "o":
		out, err = a.openSeat(ctx, ev, v.row, mac)
	case "x":
		a.setForm(ws, id, pageForm{Kind: formWithout, Step: seatPick(v.k.ID, v.at)})
	case "v":
		out, err = a.show(ctx, ws, gatePage(b.ID, c.Step, c.ID), mac)
	case "cmd+return":
		err = a.tryAgain(ctx, ev, c)
	default:
		step := 1
		if combo == "k" || combo == "up" {
			step = -1
		}
		a.moveCursor(ws, cursorPage(id), func(at string) string {
			i := slices.Index(v.picks, partStop(v.picks, cmp.Or(at, v.at), nil))
			return v.picks[min(max(i+step, 0), len(v.picks)-1)]
		})
	}
	return out, true, err
}

func (a *app) withoutForm(id string, b Board, c Card, pick string) sdui.Node {
	cancel := sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCloseForm)
	k, s := c.pickedSeat(pick)
	if s == nil {
		return sdui.Form(id+"/form", sdui.MutedText(capital(errSeatClosed.Error())+"."), sdui.HStack(cancel))
	}
	title, message := withoutWords(b, k, *s)
	yes := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/without", "Continue", ""), actionWithout), sdui.VariantPrimary), "cmd+return"))
	return sdui.Form(id+"/form", sdui.StrongText(title), sdui.MutedText(message), sdui.WithGap(sdui.HStack(yes, cancel), buttonGap))
}

func (a *app) councilRows(ws, id string, b Board, c Card, mark Entry, shown []string) []sdui.Item {
	row := a.eventRow(ws, b, mark)
	said := slices.DeleteFunc(a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID)), func(e Entry) bool {
		return e.Council != mark.Council || !councilSays(e)
	})
	if !slices.Contains(shown, mark.Council) {
		return append([]sdui.Item{row}, a.saidRows(ws, id, b, said, mark.Council)...)
	}
	if n := len(said); row.Label == headFinished && n > 0 {
		row.Detail = stepName(b, mark.Step) + " has " + countNoun(n, "opinion") + "."
	}
	return []sdui.Item{row}
}

func quietEntry(e Entry) bool {
	return councilSays(e) || e.Kind == entryVerdict && isCommittee(e.By)
}

func councilSays(e Entry) bool { return e.Kind == entryOpinion || e.Kind == entryVote }

func councilMark(e Entry) bool { return e.Kind == entryMark && e.Council != "" }

func (a *app) saidRows(ws, id string, b Board, said []Entry, council string) []sdui.Item {
	if len(said) == 0 {
		return nil
	}
	noun := "opinion"
	if said[0].Kind == entryVote {
		noun = "vote"
	}
	open := a.form(ws, id+saidKey).Step == council
	row := sdui.Item{ID: saidPrefix + council, Label: countNoun(len(said), noun), Icon: "chevron.right"}
	if !open {
		return []sdui.Item{row}
	}
	row.Icon = "chevron.down"
	out := []sdui.Item{row}
	for _, e := range said {
		out = append(out, wholePost(a.eventRow(ws, b, e), e.Text))
	}
	return out
}

func (a *app) toggleSaid(ws, id, council string) {
	f := pageForm{Kind: formPick, Step: council}
	if a.form(ws, id+saidKey).Step == council {
		f = pageForm{}
	}
	a.setForm(ws, id+saidKey, f)
}

type seatNow struct {
	Reqs []Request
	Busy string
	Now  time.Time
	Mac  bool
	Open bool
}

func seatRow(b Board, c Card, k *council, s seat, said opinion, on seatNow) sdui.PartRow {
	r := sdui.PartRow{ID: s.Role, Kind: sdui.PartRowPart, Title: s.name(), Opened: on.Open}
	votes := k.Kind == councilVotes
	r.State, r.Tone, r.Detail = s.words(k, stepLead(b, k.Step), on)
	if s.State != seatIn {
		return r
	}
	r.State, r.Tone = wordText(s.Word, votes), wordTone(s.Word)
	r.Detail, r.Change = said.Reason, said.Change
	if votes && s.Word == wordAgree && !on.Open {
		r.Detail = ""
	}
	switch {
	case on.Open:
	case on.Mac:
		r.Cut = 3
	case s.Word == wordAgainst:
		r.Cut = 2
	default:
		r.Cut, r.Change = 1, ""
	}
	return r
}

func stepLead(b Board, step string) string {
	s, _ := stepOf(b, step)
	return cmp.Or(roleTitle(b, s), "The next agent")
}

func voteAsk(b Board, s Step, c Card) string {
	k := c.lastVote()
	if k == nil {
		return ""
	}
	switch _, _, no := k.votes(); no {
	case 0:
		return ""
	case 1:
		return roleTitle(b, s) + " also gets the vote against."
	case 2:
		return roleTitle(b, s) + " also gets both votes against."
	default:
		return fmt.Sprintf("%s also gets the %d votes against.", roleTitle(b, s), no)
	}
}

func namesOf(seats []seat) string {
	names := make([]string, 0, len(seats))
	for _, s := range seats {
		names = append(names, s.name())
	}
	return texts.And(names)
}
