package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
)

type unreadShares struct{ *memKV }

func (k unreadShares) StorageGet(ctx context.Context, key string, out any) (bool, error) {
	if key[:6] == "share/" {
		return false, errors.New("storage is down")
	}
	return k.memKV.StorageGet(ctx, key, out)
}

func TestABoardOfATeamServerStaysAndOnlyItsOwnMacGoesOn(t *testing.T) {
	const mac = "0A1B2C3D-0000-0000-0000-000000000001"
	for name, driver := range map[string]string{"this Mac": mac, "another Mac": "0A1B2C3D-0000-0000-0000-000000000002"} {
		t.Run(name, func(t *testing.T) {
			here := driver == mac
			e := newPullEnv(t)
			b := e.board()
			_, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, Editor{By: userLocal}, func(b *Board) error { b.Automation.On = true; return nil })
			require.NoError(t, err)
			e.a.stopWork()
			e.developer("Dev")
			queued := e.card(b, "dev", "Queued", e.a.now())
			asked, gate := e.a.waitAtGate(t, b)
			landing := e.card(b, "merge", "Landing", e.a.now())
			require.NoError(t, e.a.store.rememberRun(t.Context(), testWS, landing.ID, pastRun{Run: "fs_land", Step: "dev", Agent: devAgent}))
			_, err = e.a.store.mutateCard(t.Context(), testWS, landing.ID, func(c *Card) error { c.Landing = &Landing{Go: true}; return nil })
			require.NoError(t, err)
			woken := e.card(b, "qa", "Woken", e.a.now())
			_, err = e.a.store.mutateCard(t.Context(), testWS, woken.ID, func(c *Card) error { c.State = stateBlocked; return nil })
			require.NoError(t, err)
			require.NoError(t, e.a.store.rememberRun(t.Context(), testWS, woken.ID, pastRun{Run: "fs_wake", Step: "qa", Agent: devAgent}))
			require.NoError(t, e.a.store.putWake(t.Context(), testWS, heldWake{ID: "fw_1", Card: woken.ID, Run: "fs_wake", Agent: devAgent, Text: "look", At: e.a.now()}))
			_, err = e.a.tl.append(t.Context(), testWS, queued.ID, Entry{Kind: entryPost, By: userLocal, Text: "Keep this."})
			require.NoError(t, err)

			sum := sha256.Sum256([]byte(driver + "\n" + pluginsdk.StateDir() + "\n" + b.ID))
			key := "share/" + testWS + "/" + b.ID
			require.NoError(t, e.kv.StorageSet(t.Context(), key, map[string]any{"phase": "live", "identity": hex.EncodeToString(sum[:])}))

			before := len(e.kv.data)
			broken := newStore(unreadShares{e.kv}, e.a.now)
			require.Error(t, broken.ensure(t.Context(), testWS))
			require.Len(t, e.kv.data, before)

			for start := range 2 {
				fx := newFakeExecutor()
				a := &app{appState: &appState{pub: &fakePublisher{}, now: e.a.now}}
				a.store = newStore(e.kv, a.now)
				a.store.machine = func(context.Context) (string, error) { return mac, nil }
				a.tl = newTimeline(e.kv, a.now, a.boardOf)
				a.useStorage(e.kv)
				a.wire(fx, e.host)
				require.NoError(t, a.store.ensure(t.Context(), testWS))
				a.startLoop()
				got, ok := a.store.board(testWS, b.ID)
				require.True(t, ok)
				require.Equal(t, here, got.Live)
				require.Equal(t, here, got.Automation.On)
				for _, c := range []Card{queued, asked, landing, woken} {
					_, ok := a.store.card(testWS, c.ID)
					require.True(t, ok)
				}
				require.NoError(t, a.tl.load(t.Context(), testWS, queued.ID))
				require.Contains(t, mustJSON(t, a.tl.list(testWS, queued.ID, a.tl.count(testWS, queued.ID), 100)), "Keep this.")
				worked := func() bool {
					fx.mu.Lock()
					defer fx.mu.Unlock()
					return len(fx.Starts)+len(fx.Lands)+len(fx.Delivers) > 0
				}
				if here && start == 0 {
					testutil.Eventually(t, worked, waitFor)
				}
				if !here {
					a.tick(t.Context(), testWS)
					a.stopWork()
					require.False(t, worked())
					r, _ := a.store.request(testWS, gate.ID)
					require.Nil(t, r.Fallback)
					c, _ := a.store.card(testWS, landing.ID)
					require.Equal(t, stateBlocked, c.State)
				}
				a.stopWork()
				found, err := e.kv.StorageList(t.Context(), "share/")
				require.NoError(t, err)
				require.Empty(t, found)
			}
		})
	}
}
