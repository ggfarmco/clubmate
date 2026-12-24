package council_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/factory/internal/council"
)

const seatsKey = "kitchen"

type disk struct {
	data map[string][]byte
	full bool
}

func (d *disk) StorageGet(_ context.Context, key string, out any) (bool, error) {
	raw, ok := d.data[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(raw, out)
}

func (d *disk) StorageSet(_ context.Context, key string, v any) error {
	if d.full && key == seatsKey {
		return errors.New("stopped here")
	}
	raw, err := json.Marshal(v)
	d.data[key] = raw
	return err
}

func (d *disk) StorageDeletePrefix(_ context.Context, prefix string) error {
	for key := range d.data {
		if strings.HasPrefix(key, prefix) {
			delete(d.data, key)
		}
	}
	return nil
}

type kitchen struct {
	*disk
	starts  []council.Seat
	reminds int
}

func (k *kitchen) Read(council.Ref) (c council.Council, ok bool) {
	ok, _ = k.StorageGet(context.Background(), seatsKey, &c)
	return c, ok
}

func (k *kitchen) Edit(ctx context.Context, ref council.Ref, fn func(c *council.Council) error) error {
	c, _ := k.Read(ref)
	if err := fn(&c); err != nil {
		return err
	}
	return k.StorageSet(ctx, seatsKey, c)
}

func (k *kitchen) Start(_ context.Context, _ council.Ref, s council.Seat) error {
	k.starts = append(k.starts, s)
	return nil
}

func (k *kitchen) Remind(context.Context, council.Ref, council.Seat, string) error {
	k.reminds++
	return nil
}

func (k *kitchen) Free(_ council.Ref, _ council.Council, s council.Seat) council.Room {
	return council.Room{Free: true, Work: council.Work{Agent: council.Address(s.Role), Runtime: "fake"}}
}

func (k *kitchen) Move(council.Ref, council.Council, council.Seat) bool { return false }

func TestTalkOfAnotherOwnerSurvivesStops(t *testing.T) {
	ctx, ref := t.Context(), council.Ref{Workspace: "ws", ID: "k1", Council: "c1"}
	k := &kitchen{disk: &disk{data: map[string][]byte{}}}
	seat := func(name, role string) council.Seat {
		s := council.NewSeat(name, name)
		s.Roles = []string{role}
		return s
	}
	require.NoError(t, k.StorageSet(ctx, seatsKey, council.Council{
		ID: ref.Council, Seats: []council.Seat{seat("ann", "cook"), seat("bob", "cook"), seat("cid", "waiter")},
		Talk: council.NewTalk([]string{"7"}, []string{"cook", "waiter"}, 100),
	}))
	var r *council.Runner
	restart := func() {
		r = council.New(k, k, time.Now, func(_, _ string, run func(context.Context) error) { _ = run(ctx) })
	}
	tick := func() {
		for range 3 {
			require.NoError(t, r.Tick(ctx, ref, council.LimitRule{After: time.Hour}))
		}
	}
	now := func() council.Council {
		c, _ := k.Read(ref)
		return c
	}
	say := func(name string, round int, a council.Answer) error {
		c := now()
		_, err := r.Answer(ctx, ref, c.Find(name).Run, round, a)
		return err
	}
	speak := func(name string, round int, s council.Say) error {
		s.Topic, s.Fact = "t1", "#7"
		return say(name, round, council.Answer{Turn: round, Says: []council.Say{s}})
	}
	started := func() []string {
		out := make([]string, 0, len(k.starts))
		for _, s := range k.starts {
			out = append(out, s.Role)
		}
		k.starts = nil
		slices.Sort(out)
		return out
	}
	acts := []council.Act{{Role: "cook", Text: "ring the bell"}, {Role: "waiter", Text: "come at the bell"}}

	restart()
	tick()
	assert.Equal(t, []string{"ann", "bob", "cid"}, started())
	require.NoError(t, say("ann", 0, council.Answer{Points: []council.Point{{Title: "Cold soup", Text: "It stood for an hour", Refs: []string{"7"}, Proposal: &council.Suggested{Text: "A bell", Acts: acts}}}}))
	require.NoError(t, say("bob", 0, council.Answer{None: "a calm day"}))
	_, err := r.Answers(ctx, ref, 0)
	require.ErrorIs(t, err, council.ErrHidden)

	k.full = true
	require.Error(t, say("cid", 0, council.Answer{None: "nothing"}))
	k.full = false
	restart()
	c := now()
	require.NoError(t, r.Event(ctx, ref, c.Find("cid").Run, council.SeatEvent{Kind: council.EventTurnEnded}))
	assert.Zero(t, k.reminds)
	assert.Equal(t, council.PhaseTopics, now().Talk.Phase)

	require.NoError(t, r.SetTopics(ctx, ref, []council.Topic{{ID: "t1", Title: "Cold soup", Points: []string{"p1.1"}}}))
	tick()
	assert.Equal(t, []string{"ann", "bob", "cid"}, started())
	require.NoError(t, speak("ann", 1, council.Say{Stand: council.StandPass}))
	require.NoError(t, speak("bob", 1, council.Say{Stand: council.StandAgree, Proposal: 1, Text: "I lost soup too"}))
	require.NoError(t, speak("cid", 1, council.Say{Stand: council.StandObject, Proposal: 1, Text: "I do not hear it"}))
	restart()
	tick()
	assert.Equal(t, []string{"ann"}, started())
	c = now()
	require.NoError(t, r.Event(ctx, ref, c.Find("ann").Run, council.SeatEvent{Kind: council.EventTurnEnded, Turn: 1}))
	require.NoError(t, speak("ann", 2, council.Say{Stand: council.StandPropose, Text: "A lamp", Acts: acts}))
	tick()
	assert.Equal(t, []string{"bob", "cid"}, started())
	require.ErrorContains(t, speak("bob", 3, council.Say{Stand: council.StandPropose, Text: "A horn", Acts: acts}), "last round")
	require.ErrorIs(t, speak("bob", 2, council.Say{Stand: council.StandPass}), council.ErrNotOpen)
	require.NoError(t, speak("bob", 3, council.Say{Stand: council.StandAgree, Proposal: 2, Text: "I see it"}))
	require.NoError(t, speak("cid", 3, council.Say{Stand: council.StandAgree, Proposal: 2, Text: "So do I"}))
	tick()

	c = now()
	assert.True(t, c.Closed)
	assert.Equal(t, council.TopicAgreed, c.Talk.Topics[0].State)
	assert.Equal(t, 2, c.Talk.Topics[0].Chosen)
	assert.Equal(t, []string{"ann", "bob", "cid"}, c.Talk.Topics[0].Agreed)
	assert.Empty(t, started())
	assert.Zero(t, k.reminds)
}
