package people

import (
	"context"
	"crypto/rand"
	"maps"
	"slices"

	"clubmate/pkg/contract"
)

// Grants gives the access of one living person, from memory. While the records cannot be read nobody but the owner has access.
func (p *People) Grants(person string) []contract.Grant {
	f := p.facts.Load()
	if f == nil {
		return nil
	}
	return slices.Clone(f.grants[person])
}

// Others reports whether somebody beside the owner has access here. When that cannot be read, the answer is yes: it closes doors.
func (p *People) Others() bool {
	f := p.facts.Load()
	return f == nil || f.others()
}

// List gives the people of a workspace as its plugins may know them, also those who lost the access.
func (p *People) List(ctx context.Context, workspace string) (contract.PeopleList, error) {
	if err := p.reload(ctx); err != nil {
		return contract.PeopleList{}, err
	}
	return contract.PeopleList{People: members(p.facts.Load(), workspace)}, nil
}

// Set changes the name, the handle and the other words about a living person. Only Answer makes a new one.
func (p *People) Set(ctx context.Context, act Act, in contract.Person) (contract.Person, error) {
	return change(ctx, p, act, "set", in, func(w *work) (contract.Person, error) {
		return w.describe(in)
	})
}

// Grant gives a living person access to a workspace, or changes it. Rev is the one that the page showed, 0 for new access.
// Words, when given, are written with it: both or neither.
func (p *People) Grant(ctx context.Context, act Act, in contract.Grant, words *contract.Person) (contract.Grant, error) {
	asked := struct {
		contract.Grant
		Words *contract.Person `json:"words,omitempty"`
	}{in, words}
	return change(ctx, p, act, "grant", asked, func(w *work) (contract.Grant, error) {
		if words != nil {
			if words.ID != in.Person {
				return in, refuse(ReasonInvalid, "The words and the access are of two people.")
			}
			if _, err := w.describe(*words); err != nil {
				return in, err
			}
		}
		r, err := w.living(in.Person)
		if err != nil {
			return in, err
		}
		next, err := cleanGrant(in)
		if err != nil {
			return in, err
		}
		return w.give(r, next)
	})
}

func (w *work) living(id string) (record, error) {
	r, ok := w.people[id]
	if !ok || r.State != contract.PersonActive {
		return record{}, errNoPerson
	}
	return r, nil
}

// describe writes the words about a living person.
func (w *work) describe(in contract.Person) (contract.Person, error) {
	r, err := w.living(in.ID)
	if err != nil {
		return in, err
	}
	if err := mayActFor(w.by, w.grants[w.by], w.grants[r.ID]); err != nil {
		return in, err
	}
	if in.Rev != r.Rev {
		return in, errStale
	}
	next, err := cleanPerson(in)
	if err != nil {
		return in, err
	}
	if err := handleFree(w.people, r.ID, next.Handle); err != nil {
		return in, err
	}
	next.State = r.State
	r.Person = next
	r, err = w.putPerson(r)
	return r.Person, err
}

// give writes checked access of a stored person.
func (w *work) give(r record, next contract.Grant) (contract.Grant, error) {
	now, has := Access(w.grants[r.ID], r.ID, next.Workspace)
	if err := mayChange(w.by, w.grants[w.by], now, next); err != nil {
		return next, err
	}
	if next.Rev != now.Rev {
		return next, errStale
	}
	if !has && slices.Contains(r.Left, next.Workspace) {
		r.Left = slices.DeleteFunc(slices.Clone(r.Left), func(ws string) bool { return ws == next.Workspace })
		if _, err := w.putPerson(r); err != nil {
			return next, err
		}
	}
	// What the client sent as Joined counts for nothing.
	next.Joined = now.Joined
	return w.putGrant(next, !has)
}

// Withdraw takes the access to one workspace, or to all when none is named, with the invitations and requests there.
// Who has no access left loses the devices too and stays as a name for the history.
func (p *People) Withdraw(ctx context.Context, act Act, person, workspace string) (contract.AccessTaken, error) {
	asked := [2]string{person, workspace}
	return change(ctx, p, act, "remove", asked, func(w *work) (contract.AccessTaken, error) {
		r, err := w.living(person)
		if err != nil {
			return contract.AccessTaken{}, err
		}
		var taken []contract.Grant
		for _, g := range w.grants[person] {
			if workspace != "" && g.Workspace != workspace {
				continue
			}
			if err := mayChange(w.by, w.grants[w.by], g, contract.Grant{Person: person, Workspace: g.Workspace}); err != nil {
				return contract.AccessTaken{}, err
			}
			taken = append(taken, g)
		}
		if len(taken) == 0 {
			return contract.AccessTaken{}, refuse(contract.ReasonGone, "This person has no access here.")
		}
		out, err := w.leave(r, taken)
		if err != nil {
			return out, err
		}
		// Only the owner may close what waits in a workspace where the person has no access yet.
		all := workspace == "" && w.by == contract.PersonOwner
		return out, w.closeInvites(func(i contract.Invite) bool {
			return (i.For.ID == person || i.By == person) && (all || slices.Contains(out.Workspaces, i.Access.Workspace))
		})
	})
}

// EndWorkspace takes the access of everybody to a workspace that was deleted, and gives the people who had it.
// The core calls it for itself, so no right is asked.
func (p *People) EndWorkspace(ctx context.Context, workspace string) ([]string, error) {
	act := Act{Person: contract.PersonOwner, Operation: rand.Text()}
	return change(ctx, p, act, "end", workspace, func(w *work) ([]string, error) {
		var out []string
		for id, grants := range maps.Clone(w.grants) {
			g, ok := Access(grants, id, workspace)
			if !ok || workspace == "" {
				continue
			}
			if _, err := w.leave(w.people[id], []contract.Grant{g}); err != nil {
				return nil, err
			}
			out = append(out, id)
		}
		slices.Sort(out)
		return out, w.closeInvites(func(i contract.Invite) bool { return i.Access.Workspace == workspace })
	})
}

// Workspaces are those that somebody beside the owner has access to.
func (p *People) Workspaces() []string {
	f := p.facts.Load()
	if f == nil {
		return nil
	}
	var out []string
	for _, grants := range f.grants {
		for _, g := range grants {
			out = append(out, g.Workspace)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// leave ends this access of a person. Who has none left loses the devices too.
func (w *work) leave(r record, taken []contract.Grant) (contract.AccessTaken, error) {
	var out contract.AccessTaken
	for _, g := range taken {
		out.Workspaces = append(out.Workspaces, g.Workspace)
		if err := w.dropGrant(g); err != nil {
			return out, err
		}
	}
	r.Left = append(slices.Clone(r.Left), out.Workspaces...)
	if out.Removed = len(w.grants[r.ID]) == 0; out.Removed {
		r.State = contract.PersonRemoved
		var err error
		if out.Devices, err = w.dropDevices(r.ID); err != nil {
			return out, err
		}
	}
	_, err := w.putPerson(r)
	return out, err
}

func (w *work) dropDevices(person string) ([]string, error) {
	var out []string
	err := each(w.tx, devicePrefix, func(_ string, d contract.DeviceBinding) error {
		if d.Person == person {
			out = append(out, d.Device)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, id := range out {
		if err := drop(w.tx, devicePrefix+id); err != nil {
			return nil, err
		}
	}
	return out, nil
}
