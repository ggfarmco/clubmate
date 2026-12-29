package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/backlogapi"
	"clubmate/plugins/internal/delta"
)

type storage interface {
	StorageList(ctx context.Context, prefix string) ([]string, error)
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageDelete(ctx context.Context, key string) error
	StorageDeletePrefix(ctx context.Context, prefix string) error
}

type store struct {
	h        storage
	mus      sync.Map
	held     sync.Map
	free     sync.Map
	cached   sync.Map
	trackers sync.Map
	sight    func(ctx context.Context, workspaceID string) sight
}

type taskPage struct {
	Tasks   []Task `json:"tasks"`
	Removed []int  `json:"removed"`
	Order   []int  `json:"order,omitempty"`
	Cursor  string `json:"cursor"`
	Delta   bool   `json:"delta"`
	Boards  bool   `json:"boards,omitempty"`
}

var (
	errTaskChanged = errors.New("the task changed since you saw it")
	errUnchanged   = errors.New("task unchanged")
	errRepeated    = errors.New("this request is done already")
	errReplaced    = errors.New("another start took the place of this one: open the task again")
)

func taskPrefix(workspaceID string) string {
	return "task/" + workspaceID + "/"
}

func taskKey(workspaceID string, id int) string {
	return fmt.Sprintf("%s%d", taskPrefix(workspaceID), id)
}

const orderKey = "order"

func trackerName(workspaceID string) string {
	return "tasks/" + workspaceID
}

func seqKey(workspaceID string) string {
	return "seq/" + workspaceID
}

// madeKey holds the requests that made tasks which are deleted: a late repeat makes no second task.
func madeKey(workspaceID string) string {
	return "made/" + workspaceID
}

type madeTask struct {
	Request pluginsdk.Applied `json:"request"`
	Task    int               `json:"task"`
	Title   string            `json:"title"`
}

func (s *store) made(ctx context.Context, workspaceID string) ([]madeTask, error) {
	var made []madeTask
	_, err := s.h.StorageGet(ctx, madeKey(workspaceID), &made)
	return made, err
}

func (s *store) keepMade(ctx context.Context, workspaceID string, t Task) error {
	i := slices.IndexFunc(t.applied, func(a pluginsdk.Applied) bool { return a.At.Equal(t.CreatedAt) })
	if i < 0 {
		return nil
	}
	made, err := s.made(ctx, workspaceID)
	if err != nil {
		return err
	}
	now := time.Now()
	made = slices.DeleteFunc(made, func(m madeTask) bool {
		return m.Task == t.ID || len(pluginsdk.PruneApplied([]pluginsdk.Applied{m.Request}, now)) == 0
	})
	return s.h.StorageSet(ctx, madeKey(workspaceID), append(made, madeTask{Request: t.applied[i], Task: t.ID, Title: t.Title}))
}

func endPrefix(workspaceID string) string {
	return "end/" + workspaceID + "/"
}

func (s *store) lock(workspaceID string) func() {
	mu, _ := s.mus.LoadOrStore(workspaceID, &sync.Mutex{})
	m := mu.(*sync.Mutex)
	m.Lock()
	return m.Unlock
}

func (s *store) recache(workspaceID string, err error, edit func([]Task) []Task) {
	old, ok := s.cached.Load(workspaceID)
	switch {
	case !ok:
	case err != nil:
		s.cached.Delete(workspaceID)
	default:
		tasks := edit(slices.Clone(old.([]Task)))
		sortTasks(tasks)
		s.cached.Store(workspaceID, tasks)
	}
}

func (s *store) load(ctx context.Context, workspaceID string, id int) (Task, error) {
	var t storedTask
	ok, err := s.h.StorageGet(ctx, taskKey(workspaceID, id), &t)
	if err != nil {
		return Task{}, err
	}
	if !ok {
		return Task{}, fmt.Errorf("%w: #%d", errTaskNotFound, id)
	}
	return t.task(), nil
}

func (s *store) get(ctx context.Context, workspaceID string, id int) (Task, error) {
	defer s.lock(workspaceID)()
	return s.load(ctx, workspaceID, id)
}

func (s *store) reserve(ctx context.Context, workspaceID string, id int, e edit, check func(*Task) error) (Task, func(), error) {
	return s.hold(ctx, workspaceID, id, e, func(t *Task) error {
		if s.startOpen(t) {
			return errBusy(id)
		}
		if err := s.fresh(ctx, workspaceID, t, e); err != nil {
			return err
		}
		return check(t)
	})
}

func (s *store) hold(ctx context.Context, workspaceID string, id int, e edit, check func(*Task) error) (Task, func(), error) {
	defer s.lock(workspaceID)()
	t, err := s.load(ctx, workspaceID, id)
	if err != nil {
		return Task{}, nil, err
	}
	if err := t.repeated(e.request); err != nil {
		return t, nil, err
	}
	key := taskKey(workspaceID, id)
	if _, held := s.held.Load(key); held {
		return t, nil, errBusy(id)
	}
	if err := check(&t); err != nil {
		return t, nil, err
	}
	s.held.Store(key, struct{}{})
	return t, sync.OnceFunc(func() { s.held.Delete(key) }), nil
}

func (t *Task) repeated(request string) error {
	switch pluginsdk.AppliedState(t.applied, request) {
	case pluginsdk.AppliedDone:
		return errRepeated
	case pluginsdk.AppliedStarted:
		return errReplaced
	}
	return nil
}

func failed(err error) bool {
	return err != nil && !errors.Is(err, errRepeated)
}

func (s *store) isHeld(workspaceID string, id int) bool {
	_, held := s.held.Load(taskKey(workspaceID, id))
	return held
}

func (s *store) startOpen(t *Task) bool {
	if t.starting == nil {
		return false
	}
	_, free := s.free.Load(t.starting.Session)
	return !free
}

func (s *store) busy(workspaceID string, t *Task) bool {
	return s.isHeld(workspaceID, t.ID) || s.startOpen(t)
}

func (s *store) markStart(ctx context.Context, workspaceID string, id int, e edit, old, next *startMark, check func(*Task) error) (Task, error) {
	defer s.lock(workspaceID)()
	t, err := s.load(ctx, workspaceID, id)
	if err != nil {
		return Task{}, err
	}
	if !sameStart(t.starting, old) {
		return Task{}, errBusy(id)
	}
	if next != nil {
		if err := cmp.Or(s.fresh(ctx, workspaceID, &t, e), check(&t)); err != nil {
			return Task{}, err
		}
	}
	if old != nil && next != nil {
		t.applied = pluginsdk.StartApplied(t.applied, old.Request, time.Now().UTC())
	}
	t.starting = next
	return t, s.put(ctx, workspaceID, t)
}

func errBusy(id int) error {
	return fmt.Errorf("task #%d is already getting an agent or a card; try again in a moment", id)
}

func (s *store) ends(ctx context.Context, workspaceID string) (map[string]backlogapi.End, error) {
	keys, err := s.h.StorageList(ctx, endPrefix(workspaceID))
	if err != nil {
		return nil, err
	}
	out := make(map[string]backlogapi.End, len(keys))
	for _, key := range keys {
		var end backlogapi.End
		ok, err := s.h.StorageGet(ctx, key, &end)
		if err != nil {
			return nil, err
		}
		if ok {
			out[end.Card] = end
		}
	}
	return out, nil
}

func (s *store) ended(ctx context.Context, workspaceID string, c backlogapi.Card) (bool, error) {
	var end backlogapi.End
	ok, err := s.h.StorageGet(ctx, endPrefix(workspaceID)+c.Card, &end)
	return ok && holds(end, c), err
}

func holds(end backlogapi.End, c backlogapi.Card) bool {
	return !c.Opened.After(end.At)
}

func (s *store) setEnd(ctx context.Context, workspaceID string, end backlogapi.End) error {
	return s.h.StorageSet(ctx, endPrefix(workspaceID)+end.Card, end)
}

func (s *store) dropEnd(ctx context.Context, workspaceID, card string) error {
	return s.h.StorageDelete(ctx, endPrefix(workspaceID)+card)
}

func (s *store) list(ctx context.Context, workspaceID string) ([]Task, error) {
	tasks, err := s.snapshot(ctx, workspaceID)
	return slices.Clone(tasks), err
}

func (s *store) snapshot(ctx context.Context, workspaceID string) ([]Task, error) {
	defer s.lock(workspaceID)()
	return s.snapshotLocked(ctx, workspaceID)
}

func (s *store) snapshotLocked(ctx context.Context, workspaceID string) ([]Task, error) {
	if tasks, ok := s.cached.Load(workspaceID); ok {
		return tasks.([]Task), nil
	}
	tasks, err := s.listLocked(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	s.cached.Store(workspaceID, tasks)
	return tasks, nil
}

func (s *store) listLocked(ctx context.Context, workspaceID string) ([]Task, error) {
	keys, err := s.h.StorageList(ctx, taskPrefix(workspaceID))
	if err != nil {
		return nil, err
	}
	tasks := make([]Task, 0, len(keys))
	for _, k := range keys {
		var t storedTask
		ok, err := s.h.StorageGet(ctx, k, &t)
		if err != nil {
			return nil, err
		}
		if ok {
			tasks = append(tasks, t.task())
		}
	}
	sortTasks(tasks)
	return tasks, nil
}

func (s *store) add(ctx context.Context, workspaceID string, t Task, request string) (Task, string, error) {
	defer s.lock(workspaceID)()
	tr := s.tracker(ctx, workspaceID)
	if made, err := s.added(ctx, workspaceID, tr, request); made.ID != 0 || err != nil {
		return made, tr.Cursor(), cmp.Or(err, errRepeated)
	}
	var seq int
	if _, err := s.h.StorageGet(ctx, seqKey(workspaceID), &seq); err != nil {
		return Task{}, "", err
	}
	seq++
	now := time.Now().UTC()
	t.ID = seq
	t.CreatedAt, t.UpdatedAt = now, now
	t.applied = edit{request: request}.finish(nil, now)
	by := userOwner
	if heldByPerson(t.CreatedBy) {
		by = t.CreatedBy
	}
	t.move(OwnerMove{Owner: by, At: now, Why: whyCreated})
	if err := s.checkLinks(ctx, workspaceID, t.ID, t.Links); err != nil {
		return Task{}, "", err
	}
	others, err := s.linkedChanges(ctx, workspaceID, t.ID, nil, t.Links)
	if err != nil {
		return Task{}, "", err
	}
	if err := s.h.StorageSet(ctx, seqKey(workspaceID), seq); err != nil {
		return Task{}, "", err
	}
	err = s.commit(ctx, workspaceID, tr, append([]Task{t}, others...)...)
	return t, tr.Cursor(), err
}

func (s *store) added(ctx context.Context, workspaceID string, tr *delta.Tracker, request string) (Task, error) {
	if request == "" {
		return Task{}, nil
	}
	tasks, err := s.snapshotLocked(ctx, workspaceID)
	if err != nil {
		return Task{}, err
	}
	i := slices.IndexFunc(tasks, func(t Task) bool { return pluginsdk.AppliedState(t.applied, request) != "" })
	if i < 0 {
		made, err := s.made(ctx, workspaceID)
		if j := slices.IndexFunc(made, func(m madeTask) bool { return m.Request.ID == request }); err == nil && j >= 0 {
			return Task{ID: made[j].Task, Title: made[j].Title}, nil
		}
		return Task{}, err
	}
	t := tasks[i].clone()
	missing := slices.DeleteFunc(slices.Clone(t.Links), func(l Link) bool {
		return slices.ContainsFunc(tasks, func(o Task) bool {
			return o.ID == l.Task && slices.Contains(o.Links, Link{Kind: inverse(l.Kind), Task: t.ID})
		})
	})
	others, err := s.linkedChanges(ctx, workspaceID, t.ID, nil, missing)
	if err != nil || len(others) == 0 {
		return t, err
	}
	return t, s.commit(ctx, workspaceID, tr, others...)
}

func (s *store) mutate(ctx context.Context, workspaceID string, id int, e edit, fn func(*Task) error) (Task, string, error) {
	defer s.lock(workspaceID)()
	tr := s.tracker(ctx, workspaceID)
	t, err := s.load(ctx, workspaceID, id)
	if err != nil {
		return Task{}, "", err
	}
	t.found = seenOf(&t, formFields...)
	if err := t.repeated(e.request); err != nil {
		return t, tr.Cursor(), err
	}
	if err := s.fresh(ctx, workspaceID, &t, e); err != nil {
		return Task{}, "", err
	}
	old := slices.Clone(t.Links)
	if err := fn(&t); errors.Is(err, errUnchanged) {
		return t, tr.Cursor(), err
	} else if err != nil {
		return Task{}, "", err
	}
	if err := s.checkLinks(ctx, workspaceID, id, t.Links); err != nil {
		return Task{}, "", err
	}
	t.UpdatedAt = time.Now().UTC()
	if e.request != "" {
		t.applied = e.finish(t.applied, t.UpdatedAt)
	}
	others, err := s.linkedChanges(ctx, workspaceID, id, old, t.Links)
	if err != nil {
		return Task{}, "", err
	}
	err = s.commit(ctx, workspaceID, tr, append(others, t)...)
	return t, tr.Cursor(), err
}

func (s *store) remove(ctx context.Context, workspaceID string, id int) error {
	defer s.lock(workspaceID)()
	tr := s.tracker(ctx, workspaceID)
	t, err := s.load(ctx, workspaceID, id)
	if err != nil {
		return err
	}
	others, err := s.linkedChanges(ctx, workspaceID, id, t.Links, nil)
	if err != nil {
		return err
	}
	if err := s.keepMade(ctx, workspaceID, t); err != nil {
		return err
	}
	if err := s.commit(ctx, workspaceID, tr, others...); err != nil {
		return err
	}
	err = s.h.StorageDelete(ctx, taskKey(workspaceID, id))
	s.recache(workspaceID, err, func(tasks []Task) []Task {
		return slices.DeleteFunc(tasks, func(t Task) bool { return t.ID == id })
	})
	if err != nil {
		return err
	}
	tr.Drop(strconv.Itoa(id))
	logError("save delta of "+workspaceID, tr.Save(ctx, s.h))
	return nil
}

func (s *store) since(ctx context.Context, workspaceID, cursor string) (taskPage, error) {
	defer s.lock(workspaceID)()
	tr := s.tracker(ctx, workspaceID)
	cached, err := s.snapshotLocked(ctx, workspaceID)
	if err != nil {
		return taskPage{}, err
	}
	tasks := slices.Clone(cached)
	order := orderOf(tasks)
	if tr.Touch(orderKey, order) {
		logError("save order of "+workspaceID, tr.Save(ctx, s.h))
	}
	p := taskPage{Tasks: tasks, Removed: []int{}, Order: order, Cursor: tr.Cursor()}
	changed, removed, full := tr.Since(cursor)
	if full {
		return p, nil
	}
	p.Delta = true
	if _, found := slices.BinarySearch(changed, orderKey); !found {
		p.Order = nil
	}
	p.Tasks = slices.DeleteFunc(tasks, func(t Task) bool {
		_, found := slices.BinarySearch(changed, strconv.Itoa(t.ID))
		return !found
	})
	for _, key := range removed {
		if id, err := strconv.Atoi(key); err == nil {
			p.Removed = append(p.Removed, id)
		}
	}
	return p, nil
}

func (s *store) tracker(ctx context.Context, workspaceID string) *delta.Tracker {
	if tr, ok := s.trackers.Load(workspaceID); ok {
		return tr.(*delta.Tracker)
	}
	tr, err := delta.Load(ctx, s.h, trackerName(workspaceID))
	if err != nil {
		logError("load delta of "+workspaceID, err)
		tr = delta.New(trackerName(workspaceID))
	}
	tasks, err := s.snapshotLocked(ctx, workspaceID)
	if err != nil {
		logError("compare delta of "+workspaceID, err)
		return tr
	}
	items := map[string]any{orderKey: orderOf(tasks)}
	for _, t := range tasks {
		items[strconv.Itoa(t.ID)] = t.UpdatedAt
	}
	tr.Adopt(items)
	tr.Observe(items)
	logError("save delta of "+workspaceID, tr.Save(ctx, s.h))
	s.trackers.Store(workspaceID, tr)
	return tr
}

func orderOf(tasks []Task) []int {
	order := make([]int, 0, len(tasks))
	for _, t := range tasks {
		order = append(order, t.ID)
	}
	return order
}

func (s *store) fresh(ctx context.Context, workspaceID string, t *Task, e edit) error {
	if e.seen == "" {
		return nil
	}
	if marks, ok := readSeen(e.seen); ok {
		if err := unmarked(marks, e.writes...); err != nil {
			return err
		}
		if t.unseen(marks, e.writes...) {
			return staleTask(s.sight(ctx, workspaceID).task(*t))
		}
		return nil
	}
	if s.tracker(ctx, workspaceID).Stale(strconv.Itoa(t.ID), e.seen) {
		return staleTask(s.sight(ctx, workspaceID).task(*t))
	}
	return nil
}

func (s *store) commit(ctx context.Context, workspaceID string, tr *delta.Tracker, tasks ...Task) error {
	var err error
	for _, t := range tasks {
		if err = s.put(ctx, workspaceID, t); err != nil {
			break
		}
		tr.Touch(strconv.Itoa(t.ID), t.UpdatedAt)
	}
	logError("save delta of "+workspaceID, tr.Save(ctx, s.h))
	if err != nil {
		s.trackers.Delete(workspaceID)
	}
	return err
}

func (s *store) put(ctx context.Context, workspaceID string, t Task) error {
	err := s.h.StorageSet(ctx, taskKey(workspaceID, t.ID), t.stored())
	s.recache(workspaceID, err, func(cached []Task) []Task {
		t := t.clone()
		if i := slices.IndexFunc(cached, func(c Task) bool { return c.ID == t.ID }); i >= 0 {
			cached[i] = t
			return cached
		}
		return append(cached, t)
	})
	return err
}

func (s *store) checkLinks(ctx context.Context, workspaceID string, id int, links []Link) error {
	for _, l := range links {
		if _, err := s.load(ctx, workspaceID, l.Task); err != nil {
			return err
		}
	}
	return nil
}

func (s *store) linkedChanges(ctx context.Context, workspaceID string, id int, old, cur []Link) ([]Task, error) {
	want := map[int]string{}
	for _, l := range old {
		want[l.Task] = ""
	}
	for _, l := range cur {
		want[l.Task] = inverse(l.Kind)
	}
	var out []Task
	for _, task := range slices.Sorted(maps.Keys(want)) {
		kind := want[task]
		if kind != "" && slices.Contains(old, Link{Kind: inverse(kind), Task: task}) {
			continue
		}
		other, err := s.load(ctx, workspaceID, task)
		if errors.Is(err, errTaskNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		other.Links = slices.DeleteFunc(other.Links, func(l Link) bool { return l.Task == id })
		if kind != "" {
			other.Links = append(other.Links, Link{Kind: kind, Task: id})
		}
		other.UpdatedAt = time.Now().UTC()
		out = append(out, other)
	}
	return out, nil
}

func (s *store) dropWorkspace(ctx context.Context, workspaceID string) error {
	defer s.lock(workspaceID)()
	s.trackers.Delete(workspaceID)
	s.cached.Delete(workspaceID)
	return errors.Join(s.h.StorageDeletePrefix(ctx, taskPrefix(workspaceID)), s.h.StorageDeletePrefix(ctx, endPrefix(workspaceID)), s.h.StorageDelete(ctx, seqKey(workspaceID)), s.h.StorageDelete(ctx, madeKey(workspaceID)), delta.Delete(ctx, s.h, trackerName(workspaceID)))
}
