package people

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"clubmate/pkg/contract"
)

const (
	maxName   = 60
	maxAbout  = 200
	maxColour = 32
)

var (
	boardRights     = []string{contract.RightBoardWatch, contract.RightBoardAct, contract.RightBoardBuild}
	workspaceRights = []string{contract.RightWorkSee, contract.RightAgentPrompt, contract.RightLand, contract.RightAdmin}

	handlePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{2,24}$`)
)

// Why a change of people is refused, beside the reasons of an invitation in contract.
const (
	ReasonForbidden = "forbidden"
	ReasonHandle    = "handle"
	ReasonInvalid   = "invalid"
	ReasonLimit     = "limit"
)

// Refusal is an answer that the person who asked may read.
type Refusal struct {
	Reason string
	Text   string
}

func (r Refusal) Error() string { return r.Text }

func refuse(reason, text string, args ...any) error {
	return Refusal{Reason: reason, Text: fmt.Sprintf(text, args...)}
}

// BoardRights are the rights that a grant holds for boards.
func BoardRights() []string { return slices.Clone(boardRights) }

// WorkspaceRights are the rights that a grant holds across a workspace.
func WorkspaceRights() []string { return slices.Clone(workspaceRights) }

// Access says what a person may do in a workspace and on its boards. The check of a right and the list of people both ask it.
// With no workspace it only says whether the person has access to something here. The owner has no grant and never comes here.
func Access(grants []contract.Grant, person, workspace string) (contract.Grant, bool) {
	for _, g := range grants {
		if person == "" || g.Person != person || workspace != "" && g.Workspace != workspace {
			continue
		}
		if workspace == "" {
			return contract.Grant{Person: person}, true
		}
		g.Rights = slices.DeleteFunc(slices.Clone(g.Rights), func(right string) bool { return !slices.Contains(workspaceRights, right) })
		return g, true
	}
	return contract.Grant{}, false
}

// mayChange checks a change of the access in one workspace from now to next. What the person has already is not given again.
func mayChange(by string, mine []contract.Grant, now, next contract.Grant) error {
	if by == contract.PersonOwner {
		return nil
	}
	own, _ := Access(mine, by, next.Workspace)
	switch {
	case !slices.Contains(own.Rights, contract.RightAdmin):
		return refuse(ReasonForbidden, "Only an admin of the workspace changes who has access to it.")
	case by == next.Person:
		return refuse(ReasonForbidden, "You cannot change your own access.")
	case slices.Contains(now.Rights, contract.RightAdmin):
		return refuse(ReasonForbidden, "Only the owner changes an admin.")
	case slices.Contains(next.Rights, contract.RightAdmin):
		return refuse(ReasonForbidden, "Only the owner makes somebody an admin.")
	case !within(added(now.Rights, next.Rights), own.Rights), !boardsWithin(own.Boards, now.Boards, next.Boards):
		return refuse(ReasonForbidden, "You can give only the rights that you have.")
	}
	return nil
}

// mayInvite says who sees the invitations and requests of a workspace, takes them back and refuses them.
func mayInvite(by string, mine []contract.Grant, workspace string) error {
	return mayChange(by, mine, contract.Grant{}, contract.Grant{Workspace: workspace})
}

// mayActFor checks what counts in each workspace of a person: their name and their handle.
func mayActFor(by string, mine, theirs []contract.Grant) error {
	if by != contract.PersonOwner && len(theirs) == 0 {
		return refuse(ReasonForbidden, "Only the owner changes this person.")
	}
	for _, g := range theirs {
		if err := mayChange(by, mine, g, g); err != nil {
			return err
		}
	}
	return nil
}

// mayAddDevice keeps a person who is known here from an admin: whoever holds a new device of theirs acts and answers as them.
func mayAddDevice(by string, who record) error {
	if by != contract.PersonOwner && who.ID != "" {
		return refuse(ReasonForbidden, "Only the owner adds a device of a person who is known here.")
	}
	return nil
}

func added(now, next []string) []string {
	return slices.DeleteFunc(slices.Clone(next), func(right string) bool { return slices.Contains(now, right) })
}

func within(rights, own []string) bool {
	return !slices.ContainsFunc(rights, func(right string) bool { return !slices.Contains(own, right) })
}

// A board that none of the three names has the rights of All, so All is compared too.
func boardsWithin(own, now, next contract.Boards) bool {
	if !within(added(now.All, next.All), own.All) {
		return false
	}
	for _, named := range []contract.Boards{own, now, next} {
		for board := range named.Of {
			if !within(added(now.On(board), next.On(board)), own.On(board)) {
				return false
			}
		}
	}
	return true
}

func cleanPerson(p contract.Person) (contract.Person, error) {
	p.Name, p.About, p.Colour = strings.TrimSpace(p.Name), strings.TrimSpace(p.About), strings.TrimSpace(p.Colour)
	p.Handle = strings.TrimPrefix(strings.TrimSpace(p.Handle), "@")
	switch {
	case p.Name == "" || !oneLine(p.Name, maxName):
		return p, refuse(ReasonInvalid, "A name is one line of 1 to %d characters.", maxName)
	case !handlePattern.MatchString(p.Handle):
		return p, refuse(ReasonInvalid, "A handle has 2 to 24 Latin letters, digits, - or _.")
	case !oneLine(p.About, maxAbout):
		return p, refuse(ReasonInvalid, "Ask about is one line of at most %d characters.", maxAbout)
	case !oneLine(p.Colour, maxColour):
		return p, refuse(ReasonInvalid, "The colour is not known.")
	}
	return p, nil
}

// Agents read these texts in a prompt, so a line break in one could pass for another line of the prompt.
func oneLine(s string, most int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= most &&
		!strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' })
}

// A person who was removed keeps no hold on the handle.
func handleFree(people map[string]record, id, handle string) error {
	for _, other := range people {
		if other.ID != id && other.State == contract.PersonActive && strings.EqualFold(other.Handle, handle) {
			return refuse(ReasonHandle, "@%s is already in use.", other.Handle)
		}
	}
	return nil
}

func cleanGrant(g contract.Grant) (contract.Grant, error) {
	if !validID(g.Workspace) {
		return g, refuse(ReasonInvalid, "Access needs a workspace.")
	}
	if g.Preset != "" && !slices.ContainsFunc(contract.Presets(), func(p contract.Preset) bool { return p.Name == g.Preset }) {
		return g, refuse(ReasonInvalid, "The set of rights %q is not known.", g.Preset)
	}
	var err error
	if g.Rights, err = cleanRights(g.Rights, workspaceRights); err != nil {
		return g, err
	}
	boards := contract.Boards{Of: map[string][]string{}}
	if boards.All, err = cleanBoard(g.Boards.All); err != nil {
		return g, err
	}
	for board, rights := range g.Boards.Of {
		if !validID(board) {
			return g, refuse(ReasonInvalid, "Access names a board that has no id.")
		}
		if boards.Of[board], err = cleanBoard(rights); err != nil {
			return g, err
		}
	}
	g.Boards = boards
	return g, nil
}

func cleanBoard(rights []string) ([]string, error) {
	out, err := cleanRights(rights, boardRights)
	if err == nil && len(out) > 0 && !slices.Contains(out, contract.RightBoardWatch) {
		return nil, refuse(ReasonInvalid, "To work on a board, a person must see it.")
	}
	return out, err
}

func cleanRights(rights, known []string) ([]string, error) {
	if i := slices.IndexFunc(rights, func(right string) bool { return !slices.Contains(known, right) }); i >= 0 {
		return nil, refuse(ReasonInvalid, "The right %q cannot be given here.", rights[i])
	}
	return slices.DeleteFunc(slices.Clone(known), func(right string) bool { return !slices.Contains(rights, right) }), nil
}

func members(f *facts, workspace string) []contract.Member {
	out := []contract.Member{}
	for _, r := range f.people {
		m := contract.Member{Person: r.Person, Rights: []string{}}
		if g, ok := Access(f.grants[r.ID], r.ID, workspace); ok && workspace != "" {
			m.Rights, m.Boards = g.Rights, g.Boards
		} else if m.Gone = slices.Contains(r.Left, workspace); !m.Gone {
			continue
		}
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b contract.Member) int { return byHandle(a.Person, b.Person) })
	return out
}

func byHandle(a, b contract.Person) int {
	return cmp.Or(strings.Compare(strings.ToLower(a.Handle), strings.ToLower(b.Handle)), strings.Compare(a.ID, b.ID))
}

// accessTo gives the people who have access to a workspace, and those without it whom this person may invite by name: the owner knows
// everybody, and an admin those who had access here before and still have a device. A person who was removed can't come back while
// somebody else has their handle.
func (f *facts) accessTo(by, workspace string) (with []contract.PersonAccess, known []contract.Person) {
	with = []contract.PersonAccess{}
	for _, r := range f.people {
		g, ok := Access(f.grants[r.ID], r.ID, workspace)
		if !ok {
			active := r.State == contract.PersonActive
			if by == contract.PersonOwner && (active || handleFree(f.people, r.ID, r.Handle) == nil) || active && slices.Contains(r.Left, workspace) {
				known = append(known, r.Person)
			}
			continue
		}
		p := contract.PersonAccess{Person: r.Person, Access: g}
		for _, other := range f.grants[r.ID] {
			// The id of a workspace that this admin may not see stays here.
			_, sees := Access(f.grants[by], by, other.Workspace)
			if other.Workspace != workspace && (sees || by == contract.PersonOwner) {
				p.Elsewhere = append(p.Elsewhere, other.Workspace)
			}
		}
		slices.Sort(p.Elsewhere)
		if err := mayChange(by, f.grants[by], g, contract.Grant{Person: r.ID, Workspace: workspace}); err != nil {
			p.Fixed = err.Error()
		}
		with = append(with, p)
	}
	slices.SortFunc(with, func(a, b contract.PersonAccess) int { return byHandle(a.Person, b.Person) })
	slices.SortFunc(known, byHandle)
	return with, known
}
