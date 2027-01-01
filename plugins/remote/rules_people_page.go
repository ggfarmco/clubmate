package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/internal/plural"
)

const (
	whoField    = "who"
	nameField   = "name"
	handleField = "handle"
	aboutField  = "about"
	presetField = "preset"
	boardsField = "boards"
	whoNew      = "new"
	whoMember   = "has/"
	allBoards   = "all"
	namedBoards = "these"
)

// right is a right as the page of people shows it. Code is its part of a field id: an expression that reads all fields has 256 bytes.
type right struct {
	id, code, label string
	// does is the right in the sentence about a role, in the words that the invited person reads.
	does []string
}

var (
	spaceRights = []right{
		{contract.RightWorkSee, "see", "Read code and sessions", []string{"read code"}},
		{contract.RightAgentPrompt, "run", "Run agents", []string{"run agents"}},
		{contract.RightLand, "land", "Merge changes", []string{"merge changes"}},
		{contract.RightAdmin, "admin", "Manage people and settings", []string{"manage people and settings"}},
	}
	boardRights = []right{
		{contract.RightBoardWatch, "view", "View cards", []string{"view cards"}},
		{contract.RightBoardAct, "post", "Post and decide", []string{"reply", "make decisions"}},
		{contract.RightBoardBuild, "flow", "Edit the workflow", []string{"edit workflows"}},
	}
)

type boardName struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// accessEdit is the form of the access of one person. The checkboxes stand once for each preset: the client shows those of the chosen
// one, so a preset fills them and each stays a plain field.
type accessEdit struct {
	now contract.Grant
	// gives says whether the core lets the one who edits make this access of the one now. Another right is shown only when the person has it.
	gives  func(next contract.Grant) bool
	boards []boardName
	// hidden means that a board is not in the list: the one who edits can give nothing there and the person has nothing there.
	hidden bool
	// noBoards means that the boards were not read: what the access says of them stays.
	noBoards bool
	// outside are the boards that the one who edits does not see. The form tells only their count.
	outside outsideBoards
}

// outsideBoards are the ids of the boards that are not in the list, for the plugin alone: no screen and no answer has them.
type outsideBoards struct {
	ids    []string
	unread bool
}

// mark says which boards these are without their ids, so a press can tell that they are others now.
func (o outsideBoards) mark() string {
	switch {
	case o.unread:
		return "unread"
	case len(o.ids) == 0:
		return ""
	}
	sum := sha256.Sum256([]byte(strings.Join(slices.Sorted(slices.Values(o.ids)), " ")))
	return hex.EncodeToString(sum[:8])
}

// connectedFirst has the people with a device on the line before the others. The handles keep their order in both groups.
func (pg peoplePage) connectedFirst() []contract.PersonAccess {
	out := slices.Clone(pg.list.People)
	slices.SortStableFunc(out, func(a, b contract.PersonAccess) int {
		return cmp.Compare(offline(pg.devices[a.ID]), offline(pg.devices[b.ID]))
	})
	return out
}

func offline(devices []deviceView) int {
	if anyConnected(devices) {
		return 0
	}
	return 1
}

func anyConnected(devices []deviceView) bool {
	return slices.ContainsFunc(devices, func(d deviceView) bool { return d.Connected })
}

func (d deviceView) label() string { return cmp.Or(d.Name, d.Model, "Unnamed device") }

func (d deviceView) icon() string {
	switch {
	case d.Model == macModel:
		return "laptopcomputer"
	case strings.Contains(strings.ToLower(d.Name+" "+d.Model), "ipad"):
		return "ipad"
	}
	return "iphone"
}

func computerIcon(model string) string {
	switch model {
	case modelLaptop:
		return "laptopcomputer"
	case modelServer:
		return "server.rack"
	}
	return "desktopcomputer"
}

func hostWord(model string) string {
	if model == modelServer {
		return "Host server"
	}
	return "Host Mac"
}

func presetCode(name string) string { return name[:1] }

func presetLabel(name string) string {
	if name == "" {
		return "Custom"
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

func presetOf(code string) (contract.Preset, bool) {
	list := contract.Presets()
	i := slices.IndexFunc(list, func(p contract.Preset) bool { return presetCode(p.Name) == code })
	if i < 0 {
		return contract.Preset{}, false
	}
	return list[i], true
}

// preset is the one that the form opens with.
func (e accessEdit) preset() string { return cmp.Or(e.now.Preset, contract.PresetObserver) }

func (e accessEdit) known() bool { return e.now.Rev != 0 }

func (e accessEdit) boardsMode() string {
	if len(e.now.Boards.Of) > 0 || !e.known() && !e.givesAll() {
		return namedBoards
	}
	return allBoards
}

// offers says whether the form has a right across the workspace.
func (e accessEdit) offers(r right) bool {
	return slices.Contains(e.now.Rights, r.id) || e.gives(contract.Grant{Rights: []string{r.id}})
}

// offersAll says whether the form has a right on every board.
func (e accessEdit) offersAll(r right) bool {
	return slices.Contains(e.now.Boards.All, r.id) || e.gives(contract.Grant{Boards: contract.Boards{All: []string{r.id}}})
}

// offersOn says whether the form has a right on one board.
func (e accessEdit) offersOn(board string, r right) bool {
	return slices.Contains(e.now.Boards.On(board), r.id) || e.gives(contract.Grant{Boards: contract.Boards{Of: map[string][]string{board: {r.id}}}})
}

func (e accessEdit) givesAll() bool { return slices.ContainsFunc(boardRights, e.offersAll) }

// withBoards takes the boards where the form has something to show.
func (e accessEdit) withBoards(boards []boardName) accessEdit {
	for _, b := range boards {
		if slices.ContainsFunc(boardRights, func(r right) bool { return e.offersOn(b.ID, r) }) {
			e.boards = append(e.boards, b)
		} else {
			e.hidden = true
		}
	}
	return e
}

// lostBoards says that a press has rights on boards that can not be read back now. A new access on every board needs no list.
func (e accessEdit) lostBoards(values map[string]any) bool {
	mode, shown := values[boardsField]
	return e.noBoards && shown && (e.known() || mode == namedBoards)
}

// starts gives the rights that the checkboxes of a preset open with: what the person has now, or what the preset gives.
func (e accessEdit) starts(p contract.Preset) (space, boards []string) {
	if e.known() && p.Name == e.preset() {
		space, boards = e.now.Rights, e.now.Boards.All
		if e.boardsMode() == namedBoards {
			boards = p.Board
		}
		return space, boards
	}
	return p.Rights, p.Board
}

func presetRight(p contract.Preset, r right) string {
	return presetCode(p.Name) + "/" + r.code
}

func boardRight(board string, r right) string { return "on/" + board + "/" + r.code }

// read gives the access that the fields of the form say, and whether it differs from the one now.
// A field that is not there was not shown: its right stays as it is, or as the preset has it in a new access.
func (e accessEdit) read(values map[string]any) (contract.Grant, bool) {
	next := e.now
	code, _ := values[presetField].(string)
	p, ok := presetOf(code)
	if !ok {
		p, _ = presetOf(presetCode(e.preset()))
	}
	next.Preset = p.Name
	space, all := e.now.Rights, e.now.Boards.All
	if !e.known() {
		space, all = p.Rights, p.Board
	}
	ticked := func(field string, has []string, r right, offered bool) bool {
		if on, shown := values[field].(bool); shown {
			return on
		}
		return slices.Contains(has, r.id) && offered
	}
	next.Rights = nil
	for _, r := range spaceRights {
		if ticked(presetRight(p, r), space, r, e.offers(r)) {
			next.Rights = append(next.Rights, r.id)
		}
	}
	mode, shown := values[boardsField].(string)
	switch {
	case e.known() && !shown:
		// The form had no boards, so it promised to keep them.
	case mode == namedBoards:
		next.Boards = contract.Boards{All: e.otherBoards(), Of: map[string][]string{}}
		maps.Copy(next.Boards.Of, e.now.Boards.Of)
		maps.Copy(next.Boards.Of, e.kept())
		for _, b := range e.boards {
			now := e.now.Boards.On(b.ID)
			if e.fromAll() {
				// A board that the form did not show was made after it was drawn, so nobody selected it.
				now = nil
			}
			next.Boards.Of[b.ID] = boardOf(func(r right) bool { return ticked(boardRight(b.ID, r), now, r, e.offersOn(b.ID, r)) })
		}
		if e.sameNamed(next.Boards) {
			next.Boards = e.now.Boards
		}
	default:
		next.Boards = contract.Boards{All: boardOf(func(r right) bool { return ticked(presetRight(p, r), all, r, e.offersAll(r)) })}
	}
	return next, next.Preset != e.now.Preset || !sameRights(next.Rights, e.now.Rights) || !sameBoards(next.Boards, e.now.Boards)
}

// fromAll says that Selected boards ends an access on every board. Each board that keeps its rights then needs its name in it.
func (e accessEdit) fromAll() bool {
	return e.known() && e.boardsMode() == allBoards && len(e.now.Boards.All) > 0
}

// movedOutside says why Selected boards can not be saved: the form did not tell what stays on the boards outside its list.
func (e accessEdit) movedOutside(values map[string]any, shown string) error {
	switch {
	case values[boardsField] != namedBoards || !e.fromAll():
		return nil
	case e.outside.unread:
		return errOutsideUnread
	case e.outside.mark() != shown:
		return errOutsideMoved
	}
	return nil
}

// otherBoards are the rights on every board that Selected boards does not name.
func (e accessEdit) otherBoards() []string {
	if len(e.now.Boards.Of) == 0 {
		return nil
	}
	return e.now.Boards.All
}

// boardOf gives the rights of a board. Without View cards the others mean nothing.
func boardOf(on func(right) bool) []string {
	var out []string
	for _, r := range boardRights {
		if on(r) {
			out = append(out, r.id)
		} else if r.id == contract.RightBoardWatch {
			return nil
		}
	}
	return out
}

// sameNamed keeps the rights on every other board, which the form does not show, when no board that it shows was changed.
func (e accessEdit) sameNamed(next contract.Boards) bool {
	return e.boardsMode() == namedBoards && !slices.ContainsFunc(e.boards, func(b boardName) bool { return !sameRights(next.On(b.ID), e.now.Boards.On(b.ID)) })
}

func sameRights(a, b []string) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(r string) bool { return !slices.Contains(b, r) })
}

func sameBoards(a, b contract.Boards) bool {
	return sameRights(a.All, b.All) && maps.EqualFunc(a.Of, b.Of, sameRights)
}

// modified says that the access differs from its preset. A named board counts as the preset when it has all of its rights or none.
func modified(g contract.Grant) bool {
	p, ok := presetOf(presetCode(cmp.Or(g.Preset, "-")))
	if !ok || !sameRights(p.Rights, g.Rights) {
		return true
	}
	if len(g.Boards.Of) == 0 {
		return !sameRights(p.Board, g.Boards.All)
	}
	for _, rights := range g.Boards.Of {
		if len(rights) > 0 && !sameRights(rights, p.Board) {
			return true
		}
	}
	return len(g.Boards.All) > 0 && !sameRights(g.Boards.All, p.Board)
}

func presetWords(g contract.Grant) string {
	if g.Preset != "" && modified(g) {
		return presetLabel(g.Preset) + " · Modified"
	}
	return presetLabel(g.Preset)
}

// guestRole says what a guest may do on this computer: the access, when it is the same in each workspace, else how many there are.
func guestRole(access []contract.Grant) string {
	var words []string
	for _, g := range access {
		if w := presetWords(g); !slices.Contains(words, w) {
			words = append(words, w)
		}
	}
	switch len(words) {
	case 0:
		return ""
	case 1:
		return words[0]
	}
	return strconv.Itoa(len(access)) + " workspaces"
}

func rightWords(rights []string, of []right, none string) string {
	var out []string
	for _, r := range of {
		if slices.Contains(rights, r.id) {
			out = append(out, r.label)
		}
	}
	return cmp.Or(strings.Join(out, ", "), none)
}

// boardLines says what a person may do on the boards, one line for each. The boards that the reader does not see have one line for
// the same rights.
func boardLines(b contract.Boards, boards []boardName, unseen map[string][]string) []string {
	all := rightWords(b.All, boardRights, "No access")
	if len(b.Of) == 0 {
		return []string{"All boards – " + all}
	}
	var out []string
	for _, name := range boards {
		if _, named := b.Of[name.ID]; named {
			out = append(out, name.Title+" – "+rightWords(b.On(name.ID), boardRights, "No access"))
		}
	}
	count := countRights(unseen)
	for _, words := range slices.Sorted(maps.Keys(count)) {
		out = append(out, plural.N(count[words], "board")+" outside this list – "+words)
	}
	return append(out, "Other boards – "+all)
}

// fieldOn is an expression for a ticked checkbox. The two rights that need View cards count only with it.
func fieldOn(id string, r right, view string) string {
	on := "field('" + id + "')"
	if r.id == contract.RightBoardWatch {
		return on
	}
	return on + " && field('" + view + "')"
}

func isField(id, value string) string { return "field('" + id + "') == '" + value + "'" }

// line is a text of the form, and the expression that says whether it shows.
type line struct{ words, when string }

// differences are the rights that are not as the preset has them, in words. View cards off is one difference: the rights that need it
// count only with it.
func (e accessEdit) differences(p contract.Preset) (space, boards []line) {
	differs := func(r right, has []string, view string) line {
		id := presetRight(p, r)
		if !slices.Contains(has, r.id) {
			return line{r.label + " is on.", "field('" + id + "')" + view}
		}
		return line{r.label + " is off.", "!field('" + id + "')" + view}
	}
	for _, r := range spaceRights {
		if e.offers(r) {
			space = append(space, differs(r, p.Rights, ""))
		}
	}
	if e.noBoards {
		return space, nil
	}
	for _, r := range boardRights {
		if e.offersAll(r) {
			view := ""
			if r.id != contract.RightBoardWatch {
				view = " && field('" + presetRight(p, boardRights[0]) + "')"
			}
			boards = append(boards, differs(r, p.Board, view))
		}
	}
	return space, boards
}

func anyOf(lines []line) string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, l.when)
	}
	return strings.Join(out, " || ")
}

// modifiedExpr is modified for what is ticked now, for one preset.
func (e accessEdit) modifiedExpr(p contract.Preset) string {
	space, boards := e.differences(p)
	all := anyOf(space)
	if len(boards) > 0 {
		if all != "" {
			all += " || "
		}
		all += isField(boardsField, allBoards) + " && (" + anyOf(boards) + ")"
	}
	return all
}

// roleLines are the lines under the role: what it gives while nothing differs, then each difference.
func (e accessEdit) roleLines(p contract.Preset) []line {
	space, boards := e.differences(p)
	var out []line
	if words := e.roleWords(p, !e.noBoards || !e.known()); words != "" {
		when := []string{}
		if !e.noBoards {
			when = append(when, isField(boardsField, allBoards))
		}
		if differs := anyOf(slices.Concat(space, boards)); differs != "" {
			when = append(when, "!("+differs+")")
		}
		out = append(out, line{words, strings.Join(when, " && ")})
	}
	out = append(out, space...)
	for _, l := range boards {
		out = append(out, line{l.words, isField(boardsField, allBoards) + " && " + l.when})
	}
	if !e.noBoards {
		out = append(out, line{"Choose permissions for each board below.", isField(boardsField, namedBoards)})
	}
	return out
}

// roleWords says what a role gives. A right that the one who edits can not give is left out, and so are the boards when the form
// keeps them as they are.
func (e accessEdit) roleWords(p contract.Preset, withBoards bool) string {
	var out []string
	for _, r := range spaceRights {
		if slices.Contains(p.Rights, r.id) && e.offers(r) {
			out = append(out, r.does...)
		}
	}
	if withBoards {
		boards := e.everywhere(p)
		if slices.Contains(boards, contract.RightBoardBuild) {
			// Who edits a workflow does the rest on a board too.
			boards = []string{contract.RightBoardBuild}
		}
		out = append(out, boardDoes(boards)...)
	}
	switch {
	case len(out) == 0 && withBoards:
		return "No access"
	case len(out) == 0:
		return ""
	case len(out) == 1:
		return "Can " + out[0] + " only."
	}
	return "Can " + texts.And(out) + "."
}

// everywhere are the rights that a preset gives on every board here.
func (e accessEdit) everywhere(p contract.Preset) []string {
	return slices.DeleteFunc(slices.Clone(p.Board), func(id string) bool {
		return !slices.ContainsFunc(boardRights, func(r right) bool { return r.id == id && e.offersAll(r) })
	})
}

// boardDoes says what a person does with these rights on a board.
func boardDoes(rights []string) []string {
	var out []string
	for _, r := range boardRights {
		if slices.Contains(rights, r.id) {
			out = append(out, r.does...)
		}
	}
	return out
}

// unreadWords says what a new access gives on the boards while they can not be read.
func (e accessEdit) unreadWords(p contract.Preset) string {
	const first = "The boards could not be loaded. "
	does := boardDoes(e.everywhere(p))
	if len(does) == 0 {
		return first + "This invitation gives no board access."
	}
	return first + "On every board, including future boards, this person can " + texts.And(does) + "."
}

// futureWords says what Selected boards gives on a board that is made later.
func (e accessEdit) futureWords() string {
	if words := rightWords(e.otherBoards(), boardRights, ""); words != "" {
		return "Other and future boards: " + words + "."
	}
	return "No access to future boards."
}

// kept are the rights that Selected boards leaves on the boards that are not in the list.
func (e accessEdit) kept() map[string][]string {
	if !e.fromAll() {
		return unlisted(e.now.Boards, e.boards)
	}
	out := map[string][]string{}
	for _, board := range e.outside.ids {
		out[board] = e.now.Boards.All
	}
	return out
}

// unlisted are the named boards with rights that are not in the list.
func unlisted(b contract.Boards, list []boardName) map[string][]string {
	out := map[string][]string{}
	for board, rights := range b.Of {
		if len(rights) > 0 && !slices.ContainsFunc(list, func(n boardName) bool { return n.ID == board }) {
			out[board] = rights
		}
	}
	return out
}

// countRights tells the rights on some boards by count, without their titles.
func countRights(boards map[string][]string) map[string]int {
	count := map[string]int{}
	for _, rights := range boards {
		count[rightWords(rights, boardRights, "No access")]++
	}
	return count
}

// keptBoards names the rights that stay on boards that are not in the list, by count: the form does not know their titles.
func (e accessEdit) keptBoards() []string {
	count := countRights(e.kept())
	out := make([]string, 0, len(count))
	for _, words := range slices.Sorted(maps.Keys(count)) {
		verb := " keep "
		if count[words] == 1 {
			verb = " keeps "
		}
		out = append(out, plural.N(count[words], "board")+verb+words+".")
	}
	return out
}

// savedBoards says which rights on the boards stay while they can not be read.
func (e accessEdit) savedBoards() []string {
	where := "All boards"
	kept := e.keptBoards()
	if len(e.now.Boards.Of) > 0 {
		where = "Other boards, including future boards"
	}
	return append(kept, where+" · "+rightWords(e.now.Boards.All, boardRights, "No access"))
}

// boardModifiedExpr is modified for one named board. A board with nothing ticked is not a part of the access.
func (e accessEdit) boardModifiedExpr(board string, p contract.Preset) string {
	var out []string
	for _, r := range boardRights[1:] {
		if e.offersOn(board, r) {
			out = append(out, "field('"+boardRight(board, r)+"') != "+strconv.FormatBool(slices.Contains(p.Board, r.id)))
		}
	}
	if len(out) == 0 {
		return ""
	}
	return isField(presetField, presetCode(p.Name)) + " && field('" + boardRight(board, boardRights[0]) + "') && (" + strings.Join(out, " || ") + ")"
}

// place is where a change is: its title in the list of changes, and the same in a sentence.
type place struct{ title, in string }

// changeLine is one change of a right, and the expression that says whether it is made. With no turn it is about the boards made later.
type changeLine struct {
	place       place
	turn, right string
	when        string
}

func (c changeLine) sentence(name string) string {
	if c.turn == "" {
		return name + " will not see boards that are made later."
	}
	return "Turn " + c.turn + " " + c.right + " for " + name + " " + c.place.in + "."
}

func turned(at place, on bool, r right, when string) changeLine {
	turn := sdui.TurnOff
	if on {
		turn = sdui.TurnOn
	}
	return changeLine{at, turn, r.label, when}
}

// changes lists each change that the form can make, for the lines above Save.
func (e accessEdit) changes(space string) []changeLine {
	var out []changeLine
	for _, p := range contract.Presets() {
		out = append(out, e.spaceChanges(p, place{"Across " + space, "in " + space})...)
	}
	if e.noBoards {
		return out
	}
	for _, p := range contract.Presets() {
		out = append(out, e.allChanges(p)...)
	}
	named := isField(boardsField, namedBoards)
	if e.boardsMode() == allBoards && slices.Contains(e.now.Boards.All, contract.RightBoardWatch) {
		out = append(out, changeLine{place: place{title: "Future boards"}, when: named})
	}
	for _, b := range e.boards {
		out = append(out, e.boardChanges(b, named)...)
	}
	return out
}

func (e accessEdit) spaceChanges(p contract.Preset, at place) []changeLine {
	var out []changeLine
	for _, r := range spaceRights {
		if !e.offers(r) {
			continue
		}
		had, on := slices.Contains(e.now.Rights, r.id), "field('"+presetRight(p, r)+"')"
		if had {
			on = "!" + on
		}
		out = append(out, turned(at, !had, r, isField(presetField, presetCode(p.Name))+" && "+on))
	}
	return out
}

func (e accessEdit) allChanges(p contract.Preset) []changeLine {
	var out []changeLine
	at := place{"All boards", "on every board"}
	this := isField(presetField, presetCode(p.Name)) + " && " + isField(boardsField, allBoards)
	for _, r := range boardRights {
		if !e.offersAll(r) {
			// The form has no checkbox for it, so All boards takes it away.
			if e.now.Boards.Somewhere(r.id) {
				out = append(out, turned(at, false, r, this))
			}
			continue
		}
		on := fieldOn(presetRight(p, r), r, presetRight(p, boardRights[0]))
		if !e.now.Boards.Everywhere(r.id) {
			out = append(out, turned(at, true, r, this+" && "+on))
		}
		if e.now.Boards.Somewhere(r.id) {
			out = append(out, turned(at, false, r, this+" && !("+on+")"))
		}
	}
	return out
}

func (e accessEdit) boardChanges(b boardName, named string) []changeLine {
	var out []changeLine
	at := place{b.Title, "on " + b.Title}
	for _, r := range boardRights {
		if !e.offersOn(b.ID, r) {
			continue
		}
		on := fieldOn(boardRight(b.ID, r), r, boardRight(b.ID, boardRights[0]))
		had := slices.Contains(e.now.Boards.On(b.ID), r.id)
		if had {
			on = "!(" + on + ")"
		}
		out = append(out, turned(at, !had, r, named+" && "+on))
	}
	return out
}

// removeWords is the text of the question before a person is removed.
func removeWords(p contract.PersonAccess, space, computer string, keeps []string, byOwner bool) string {
	first := p.Name + " loses access to " + space + " on every device."
	switch {
	case len(keeps) == 1:
		first += " " + p.Name + " can still use the " + keeps[0] + " workspace on " + computer + "."
	case len(keeps) > 1:
		first += " " + p.Name + " can still use these workspaces on " + computer + ": " + strings.Join(keeps, ", ") + "."
	}
	who := "The owner gets "
	if byOwner {
		who = "You get "
	}
	last := "Clubmate can’t recall copies or stop programs " + p.Name + " started outside Clubmate."
	if p.Access.Preset != "" {
		last = p.Name + " had " + p.Access.Preset + " access. " + last
	}
	return first + "\n\n" + who + p.Name + "’s pending requests in " + space + ". " + p.Name + "’s sessions in " + space + " stop after the current turn. You can take them over.\n\n" + last
}

// shownSeen marks what a page showed of a person.
func shownSeen(p contract.PersonAccess) string {
	return strconv.FormatInt(p.Rev, 10) + "." + strconv.FormatInt(p.Access.Rev, 10)
}

// inviteFor reads for whom an invitation is: a person who is known here, or a new one.
func inviteFor(values map[string]any) contract.Person {
	who, _ := values[whoField].(string)
	if who != "" && who != whoNew {
		return contract.Person{ID: strings.TrimPrefix(who, whoMember)}
	}
	return profile(values, contract.Person{})
}

func profile(values map[string]any, p contract.Person) contract.Person {
	for field, at := range map[string]*string{nameField: &p.Name, handleField: &p.Handle, aboutField: &p.About} {
		if text, ok := values[field].(string); ok {
			*at = strings.TrimSpace(text)
		}
	}
	p.Handle = strings.TrimPrefix(p.Handle, "@")
	return p
}
