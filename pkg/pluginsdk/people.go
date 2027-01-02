package pluginsdk

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/user"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/contract"
)

const (
	peopleTimeout = 5 * time.Second
	readPeople    = "read the people of a workspace"

	authorPrefix = "person:"
	authorYou    = "you"
	authorOwner  = "Owner"
	authorUnread = "A member"
	authorFormer = "Former member"
)

var (
	ErrPeopleUnread = errors.New("the people of this workspace are not read yet")
	ErrNoPerson     = errors.New("no such person has access here")
)

// People is the only reader of people.list in a plugin. It keeps the list of each workspace, without the owner.
// Who sees a workspace or a board is in the list; a plugin never works that out from grants.
type People struct {
	host    *Host
	changed func(ctx context.Context, workspace string)

	mu   sync.Mutex
	kept map[string]*peopleOf
}

type peopleOf struct {
	list    []contract.Member
	known   bool
	fresh   bool
	reading bool
	// refused says that Fresh gave no list, so its caller waits for changed also when the list stays the same.
	refused bool
	changes int
}

// NewPeople calls changed, which may be nil, after the kept list of a workspace became another one.
func (h *Host) NewPeople(changed func(ctx context.Context, workspace string)) *People {
	return &People{host: h, changed: changed, kept: map[string]*peopleOf{}}
}

// Of never waits, so a render can call it. A list that is not here yet is ErrPeopleUnread, and changed tells when it is.
// After a change it gives the last list until the new one is read; a decision takes Read.
func (p *People) Of(workspace string) ([]contract.Member, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e := p.at(workspace)
	if !e.fresh && !e.reading {
		e.reading = true
		go p.refresh(workspace)
	}
	if !e.known {
		return nil, ErrPeopleUnread
	}
	return slices.Clone(e.list), nil
}

// Fresh never waits, as Of, and gives no list that is older than the last change. That is ErrPeopleUnread, and changed tells when the list is here.
func (p *People) Fresh(workspace string) ([]contract.Member, error) {
	list, err := p.Of(workspace)
	p.mu.Lock()
	defer p.mu.Unlock()
	if e := p.at(workspace); err != nil || !e.fresh {
		e.refused = true
		return nil, ErrPeopleUnread
	}
	return list, nil
}

// HasOthers reports whether this person has somebody to ask here. An empty person is any reader. It never waits.
func (p *People) HasOthers(workspace, person string) bool {
	list, err := p.Of(workspace)
	return err == nil && len(contract.Others(list, person)) > 0
}

// Read waits for a list that is no older than the last change.
func (p *People) Read(ctx context.Context, workspace string) ([]contract.Member, error) {
	p.mu.Lock()
	e := p.at(workspace)
	if e.fresh {
		defer p.mu.Unlock()
		return slices.Clone(e.list), nil
	}
	p.mu.Unlock()
	return p.fetch(AsPlugin(ctx, readPeople), workspace)
}

// Find gives the person with this handle, in any case. ErrPeopleUnread is not ErrNoPerson: the first may still be somebody.
func (p *People) Find(workspace, handle string) (contract.Member, error) {
	list, err := p.Of(workspace)
	if err != nil {
		return contract.Member{}, err
	}
	i := slices.IndexFunc(list, func(m contract.Member) bool { return !m.Gone && strings.EqualFold(m.Handle, handle) })
	if i < 0 {
		return contract.Member{}, ErrNoPerson
	}
	return list[i], nil
}

// Named gives a person by id, also one who lost the access: the name stays in the history.
func (p *People) Named(workspace, id string) (contract.Member, error) {
	list, err := p.Of(workspace)
	if err != nil {
		return contract.Member{}, err
	}
	i := slices.IndexFunc(list, func(m contract.Member) bool { return m.ID == id })
	if i < 0 {
		return contract.Member{}, ErrNoPerson
	}
	return list[i], nil
}

// AuthorOf is what a record keeps as the author when a person other than the owner asked. It is empty for all others, whom each
// record names in its own words, so an old record stays the owner's.
func AuthorOf(ctx context.Context) string {
	if id := AskedBy(ctx); id != "" {
		return authorPrefix + id
	}
	return ""
}

// PersonOf is the id of the person whom AuthorOf wrote down.
func PersonOf(kept string) string {
	return cmp.Or(strings.TrimPrefix(kept, authorPrefix), contract.PersonOwner)
}

// IsAuthor reports whether a record names a person with AuthorOf.
func IsAuthor(kept string) bool {
	return strings.HasPrefix(kept, authorPrefix)
}

// Author names, for the one who asks, a person whom AuthorOf wrote down. An empty kept is the owner. It never waits.
func (p *People) Author(ctx context.Context, workspace, kept string) string {
	id := strings.TrimPrefix(kept, authorPrefix)
	switch {
	case id == AskedBy(ctx):
		return authorYou
	case id == "":
		if me, err := user.Current(); err == nil {
			return cmp.Or(me.Name, authorOwner)
		}
		return authorOwner
	}
	m, err := p.Named(workspace, id)
	switch {
	case errors.Is(err, ErrPeopleUnread):
		return authorUnread
	case err != nil || m.Gone:
		return authorFormer
	}
	return cmp.Or(m.Name, "@"+m.Handle)
}

// Changed takes people.changed, to which the plugin subscribes, and reads the kept lists that it names again.
func (p *People) Changed(ev Event) error {
	var c contract.PeopleChanged
	if err := json.Unmarshal(ev.Payload, &c); err != nil {
		return fmt.Errorf("read %s: %w", contract.TopicPeopleChanged, err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for workspace, e := range p.kept {
		if len(c.Workspaces) > 0 && !slices.Contains(c.Workspaces, workspace) {
			continue
		}
		e.fresh = false
		e.changes++
		if !e.reading {
			e.reading = true
			go p.refresh(workspace)
		}
	}
	return nil
}

func (p *People) at(workspace string) *peopleOf {
	e := p.kept[workspace]
	if e == nil {
		e = &peopleOf{}
		p.kept[workspace] = e
	}
	return e
}

// A failed read is not kept: the next call of Of tries again.
func (p *People) refresh(workspace string) {
	_, _ = p.fetch(p.host.Own(readPeople), workspace)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.at(workspace).reading = false
}

// fetch asks again while a change came in between, so its answer is no older than the last change.
func (p *People) fetch(ctx context.Context, workspace string) ([]contract.Member, error) {
	ctx, cancel := context.WithTimeout(ctx, peopleTimeout)
	defer cancel()
	for {
		p.mu.Lock()
		changes := p.at(workspace).changes
		p.mu.Unlock()
		var out contract.PeopleList
		if err := p.host.Call(ctx, contract.MethodPeopleList, contract.WorkspaceParams{WorkspaceID: workspace}, &out); err != nil {
			return nil, err
		}
		if p.keep(workspace, changes, out.People) {
			return out.People, nil
		}
	}
}

func (p *People) keep(workspace string, changes int, list []contract.Member) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	e := p.at(workspace)
	if e.changes != changes {
		return false
	}
	differs := !e.known || e.refused || !reflect.DeepEqual(e.list, list)
	e.list, e.known, e.fresh, e.refused = slices.Clone(list), true, true, false
	if differs && p.changed != nil {
		go p.changed(p.host.Own("tell of the people of a workspace"), workspace)
	}
	return true
}
