package main

import (
	"errors"
	"slices"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

var (
	errPersonAway   = errors.New("this person has no access to this workspace now")
	errPersonNoRole = errors.New("this person can't act on the cards of this board: give them View cards and Post and decide on it on the page People first")
	errGiveAccess   = errors.New("only the owner or an admin gives access with a role, in the app")
)

// deciderOf is who the gate of this step asks. A gate that names only the user belongs to the person who has the role of its step. The stored decider stays as it is.
func deciderOf(b Board, s Step) Address {
	if s.Gate == nil {
		return ""
	}
	if s.Gate.Decider != userLocal {
		return s.Gate.Decider
	}
	if r, ok := roleOf(b, s.Role); ok && isPerson(r.Filler) {
		return r.Filler
	}
	return userLocal
}

// gateDecider is deciderOf for a card. Before a pull request only the owner answers. Nobody answers before a landing in the shared branch of an epic: the final gate of Accept and land asks for all of it.
func gateDecider(b Board, c Card, s Step) Address {
	if isFinal(s) && c.landsShared() {
		return ""
	}
	if isFinal(s) && endsOf(b, c) == endsPR {
		return userLocal
	}
	return deciderOf(b, s)
}

// humanDecider is who answers a gate that no agent and no vote decided.
func humanDecider(b Board, c Card, step string) Address {
	s, ok := stepOf(b, step)
	if who := gateDecider(b, c, s); ok && isPerson(who) {
		return who
	}
	return userLocal
}

// movedBy ends the wait of a card that a person brought. A move of a person does not start it: only the owner's team key starts agents.
func (c *Card) movedBy(by Address) {
	c.Unstarted = c.Unstarted && isPerson(by)
}

func isPerson(addr Address) bool {
	return strings.HasPrefix(string(addr), addrPerson+":")
}

func sameHuman(x, y Address) bool { return x == y || isUserAddress(x) && isUserAddress(y) }

func personOf(addr Address) string {
	id, _ := strings.CutPrefix(string(addr), addrPerson+":")
	return id
}

// actsOn says that a role of this board can wait for the person. A new board has no id yet, so it takes the rights on all boards.
func actsOn(m contract.Member, board string) bool {
	on := m.Boards.On(liveBoard(board))
	if board == "" {
		on = m.Boards.All
	}
	return !m.Gone && slices.Contains(on, contract.RightBoardWatch) && slices.Contains(on, contract.RightBoardAct)
}

// givesAccess says that this person changes the access of others: the owner or an admin. Which rights an admin gives the core weighs at the write.
func givesAccess(by contract.Subject) bool {
	return !guestOf(by) || slices.Contains(by.Rights, contract.RightAdmin)
}

// roleAccess says if the access must be written before the role goes to this person, or why they can't have the role.
func roleAccess(m contract.Member, board string, asked, gives bool) (write bool, err error) {
	switch {
	case m.Gone || m.ID == "":
		return false, errPersonAway
	case actsOn(m, board):
		return false, nil
	case !asked:
		return false, errPersonNoRole
	case !gives:
		return false, errGiveAccess
	}
	return true, nil
}

// boardPeople are the people whom a role or a gate of the board names.
func boardPeople(b Board) []Address {
	var out []Address
	add := func(addr Address) {
		if isPerson(addr) && !slices.Contains(out, addr) {
			out = append(out, addr)
		}
	}
	for _, r := range boardRoles(b) {
		add(r.Filler)
	}
	for _, s := range boardSteps(b) {
		if s.Gate != nil {
			add(s.Gate.Decider)
			if s.Gate.Fallback != nil {
				add(s.Gate.Fallback.To)
			}
		}
	}
	return out
}

// checkNewPeople refuses a person whom the board starts to name and who can't act there. One whom it names already stays.
func checkNewPeople(old, next Board, people []contract.Member) error {
	before := boardPeople(old)
	for _, addr := range boardPeople(next) {
		if slices.Contains(before, addr) {
			continue
		}
		if _, err := roleAccess(memberAt(people, addr), next.ID, false, false); err != nil {
			return err
		}
	}
	return nil
}

func memberAt(people []contract.Member, addr Address) contract.Member {
	i := slices.IndexFunc(people, func(m contract.Member) bool { return personAddress(m.ID) == addr })
	if i < 0 {
		return contract.Member{}
	}
	return people[i]
}

// roleNote says what a person can do on the board now, when a role there needs more.
func roleNote(m contract.Member, b Board, gives bool) string {
	switch {
	case m.Gone:
		return "No access here any more"
	case actsOn(m, b.ID):
		return ""
	case m.SeesBoard(liveBoard(b.ID)) && gives:
		return "Can only view " + b.Title + " now"
	case m.SeesBoard(liveBoard(b.ID)):
		return "Can only view " + b.Title + ". The owner can change that"
	case gives:
		return "No access to " + b.Title + " yet"
	}
	return "No access to " + b.Title + ". The owner can give it"
}

func accessWarning(m contract.Member, b Board) []sdui.Node {
	head, gets := "Give "+m.Name+" access to "+b.Title+"?", m.Name+" will see all cards, post replies and make decisions assigned to this role."
	if m.SeesBoard(liveBoard(b.ID)) {
		head, gets = "Let "+m.Name+" act on "+b.Title+"?", m.Name+" sees the cards already. With the role they can post replies and make decisions assigned to it."
	}
	return []sdui.Node{
		sdui.WithWrap(spaced(sdui.WithTone(sdui.Icon("exclamationmark.triangle"), toneWarning), sdui.WithLines(sdui.StrongText(head), 50))),
		sdui.Text(gets + " Other permissions stay the same."),
		sdui.MutedText("Agents can act on what " + m.Name + " posts."),
	}
}
