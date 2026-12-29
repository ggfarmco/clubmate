package main

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/contract"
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
type right struct{ id, code, label string }

var (
	spaceRights = []right{
		{contract.RightWorkSee, "see", "Read code and sessions"},
		{contract.RightAgentPrompt, "run", "Run agents"},
		{contract.RightLand, "land", "Merge changes"},
		{contract.RightAdmin, "admin", "Manage people and settings"},
	}
	boardRights = []right{
		{contract.RightBoardWatch, "view", "View cards"},
		{contract.RightBoardAct, "post", "Post and decide"},
		{contract.RightBoardBuild, "flow", "Edit the workflow"},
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
	// may says which rights the one who edits can give. Another right is shown only when the person has it.
	may    func(right string) bool
	boards []boardName
	// noBoards means that the boards were not read: what the access says of them stays.
	noBoards bool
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
	if len(e.now.Boards.Of) > 0 {
		return namedBoards
	}
	return allBoards
}

func (e accessEdit) offers(r right) bool {
	return e.may(r.id) || slices.Contains(e.now.Rights, r.id) || e.now.Boards.Somewhere(r.id)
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
	ticked := func(field string, has []string, r right) bool {
		if on, shown := values[field].(bool); shown {
			return on
		}
		return slices.Contains(has, r.id) && e.offers(r)
	}
	next.Rights = nil
	for _, r := range spaceRights {
		if ticked(presetRight(p, r), space, r) {
			next.Rights = append(next.Rights, r.id)
		}
	}
	mode, _ := values[boardsField].(string)
	switch {
	case e.noBoards && e.known():
	case mode == namedBoards:
		next.Boards = contract.Boards{Of: maps.Clone(e.now.Boards.Of)}
		if next.Boards.Of == nil {
			next.Boards.Of = map[string][]string{}
		} else {
			next.Boards.All = e.now.Boards.All
		}
		for _, b := range e.boards {
			now := e.now.Boards.On(b.ID)
			next.Boards.Of[b.ID] = boardOf(func(r right) bool { return ticked(boardRight(b.ID, r), now, r) })
		}
		if e.sameNamed(next.Boards) {
			next.Boards = e.now.Boards
		}
	default:
		next.Boards = contract.Boards{All: boardOf(func(r right) bool { return ticked(presetRight(p, r), all, r) })}
	}
	return next, next.Preset != e.now.Preset || !sameRights(next.Rights, e.now.Rights) || !sameBoards(next.Boards, e.now.Boards)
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

func rightWords(rights []string, of []right, none string) string {
	var out []string
	for _, r := range of {
		if slices.Contains(rights, r.id) {
			out = append(out, r.label)
		}
	}
	return cmp.Or(strings.Join(out, ", "), none)
}

// boardLines says what a person may do on the boards, one line for each.
func boardLines(b contract.Boards, boards []boardName) []string {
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
	return append(out, "Other boards – "+all)
}

// fieldOn is an expression for a ticked checkbox. The two rights that need View cards count only with it.
func fieldOn(id string, r right, view string) string {
	on := "field('" + id + "') == true"
	if view == "" || r.id == contract.RightBoardWatch {
		return on
	}
	return on + " && field('" + view + "') == true"
}

func isField(id, value string) string { return "field('" + id + "') == '" + value + "'" }

// modifiedExpr is modified for what is ticked now, for one preset.
func (e accessEdit) modifiedExpr(p contract.Preset) string {
	differs := func(rights []right, has []string) string {
		return e.differs(rights, has, func(r right) string { return presetRight(p, r) })
	}
	space, boards := differs(spaceRights, p.Rights), differs(boardRights, p.Board)
	if e.noBoards {
		boards = ""
	} else if boards != "" {
		boards = isField(boardsField, allBoards) + " && (" + boards + ")"
	}
	return strings.Join(slices.DeleteFunc([]string{space, boards}, func(s string) bool { return s == "" }), " || ")
}

// differs is an expression: a field is not as in has.
func (e accessEdit) differs(rights []right, has []string, id func(right) string) string {
	var out []string
	for _, r := range rights {
		if e.offers(r) {
			out = append(out, "field('"+id(r)+"') != "+strconv.FormatBool(slices.Contains(has, r.id)))
		}
	}
	return strings.Join(out, " || ")
}

// boardModifiedExpr is modified for one named board. A board with nothing ticked is not a part of the access.
func (e accessEdit) boardModifiedExpr(board string, p contract.Preset) string {
	id := func(r right) string { return boardRight(board, r) }
	differs := e.differs(boardRights[1:], p.Board, id)
	if differs == "" {
		return ""
	}
	return isField(presetField, presetCode(p.Name)) + " && field('" + id(boardRights[0]) + "') == true && (" + differs + ")"
}

// changeLine is one sentence about a change, and the expression that says whether it is made.
type changeLine struct{ words, when string }

// changes lists each change that the form can make, for the lines above Save.
func (e accessEdit) changes(name, space string) []changeLine {
	var out []changeLine
	turn := func(on bool, r right, where, when string) {
		word := "Turn off "
		if on {
			word = "Turn on "
		}
		out = append(out, changeLine{word + r.label + " for " + name + " " + where + ".", when})
	}
	for _, p := range contract.Presets() {
		this := isField(presetField, presetCode(p.Name))
		for _, r := range spaceRights {
			if e.offers(r) {
				had := slices.Contains(e.now.Rights, r.id)
				turn(!had, r, "in "+space, this+" && field('"+presetRight(p, r)+"') == "+strconv.FormatBool(!had))
			}
		}
		if e.noBoards {
			continue
		}
		this += " && " + isField(boardsField, allBoards)
		for _, r := range boardRights {
			on := fieldOn(presetRight(p, r), r, presetRight(p, boardRights[0]))
			if !e.now.Boards.Everywhere(r.id) {
				turn(true, r, "on every board", this+" && "+on)
			}
			if e.now.Boards.Somewhere(r.id) {
				turn(false, r, "on every board", this+" && !("+on+")")
			}
		}
	}
	if e.noBoards {
		return out
	}
	if e.boardsMode() == allBoards {
		out = append(out, changeLine{name + " will not see boards that are made later.", isField(boardsField, namedBoards)})
	}
	for _, b := range e.boards {
		for _, r := range boardRights {
			on := fieldOn(boardRight(b.ID, r), r, boardRight(b.ID, boardRights[0]))
			if slices.Contains(e.now.Boards.On(b.ID), r.id) {
				on = "!(" + on + ")"
				turn(false, r, "on "+b.Title, isField(boardsField, namedBoards)+" && "+on)
			} else {
				turn(true, r, "on "+b.Title, isField(boardsField, namedBoards)+" && "+on)
			}
		}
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
