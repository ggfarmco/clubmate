package limits

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/internal/agentsapi"
)

type store struct {
	mu     sync.Mutex
	saved  map[string]string
	events []string
}

func (s *store) StorageGet(_ context.Context, key string, out any) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, ok := s.saved[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal([]byte(raw), out)
}

func (s *store) StorageSet(_ context.Context, key string, v any) error {
	raw, err := json.Marshal(v)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved[key] = string(raw)
	return err
}

func (s *store) Publish(_ context.Context, _ string, payload any) (pluginsdk.Event, error) {
	raw, err := json.Marshal(payload)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, string(raw))
	return pluginsdk.Event{}, err
}

const codex = "codex"

func window(minutes, used int, in time.Duration) harness.Window {
	return harness.Window{Minutes: minutes, Used: &used, ResetsAt: time.Now().Add(in)}
}

func claudeSays(t *testing.T, five, seven float64) json.RawMessage {
	t.Helper()
	w := func(used float64, in time.Duration) map[string]any {
		return map[string]any{"utilization": used, "resetsAt": time.Now().Add(in).Unix(), "status": "allowed"}
	}
	raw, err := json.Marshal(map[string]any{"_meta": map[string]any{rateLimitMetaKey: map[string]any{"unifiedWindows": map[string]any{FiveHour: w(five, time.Hour), SevenDay: w(seven, 50*time.Hour)}}}})
	require.NoError(t, err)
	return raw
}

// The states of two subscriptions on one computer. A use that nobody knows is never 0, and one quota is there once.
func TestTheQuotasOfEachAccount(t *testing.T) {
	both := []Provider{{ID: claude}, {ID: codex}}
	five := agentsapi.WindowLabel(300)
	type line struct {
		provider, label string
		used            int
		state           string
	}
	for name, tc := range map[string]struct {
		providers []Provider
		do        func(t *testing.T, u *Tracker)
		want      []line
		worst     line
	}{
		"nothing known": {both, func(*testing.T, *Tracker) {}, nil, line{}},
		"signed out": {[]Provider{{ID: claude, SignedOut: true}}, func(_ *testing.T, u *Tracker) {
			u.failed(codex, &harness.Error{Code: harness.CodeAuthRequired})
		}, []line{{claude, "", -1, agentsapi.QuotaSignedOut}}, line{}},
		"both, one exhausted": {both, func(t *testing.T, u *Tracker) {
			u.ObserveClaude("", "", claudeSays(t, 0.2, 0.9))
			u.Observe(codex, []harness.Quota{{Account: "a", Limit: codex, Windows: []harness.Window{window(10080, 100, time.Hour)}}})
		}, []line{{codex, "7d", 100, agentsapi.QuotaOK}, {claude, five, 20, agentsapi.QuotaOK}, {claude, "7d", 90, agentsapi.QuotaOK}}, line{codex, "7d", 100, agentsapi.LevelExhausted}},
		"no warning": {both, func(t *testing.T, u *Tracker) {
			u.ObserveClaude("", "", claudeSays(t, 0.2, 0.1))
		}, []line{{claude, five, 20, agentsapi.QuotaOK}, {claude, "7d", 10, agentsapi.QuotaOK}}, line{claude, five, 20, ""}},
		"a window ended": {both, func(_ *testing.T, u *Tracker) {
			u.Observe(codex, []harness.Quota{{Account: "a", Windows: []harness.Window{window(90, 100, time.Minute)}}})
			time.Sleep(2 * time.Minute)
		}, []line{{codex, "90m", -1, agentsapi.QuotaOK}}, line{}},
		"a failed read keeps what was seen": {both, func(_ *testing.T, u *Tracker) {
			u.Observe(codex, []harness.Quota{{Account: "a", Windows: []harness.Window{window(300, 50, time.Hour)}}})
			u.failed(codex, errors.New("timeout"))
		}, []line{{codex, five, 50, agentsapi.QuotaUnavailable}}, line{codex, five, 50, ""}},
		"two accounts, the former one is not called out": {both, func(_ *testing.T, u *Tracker) {
			u.Observe(codex, []harness.Quota{{Account: "a", Windows: []harness.Window{window(10080, 100, 100*time.Hour)}}})
			u.Observe(codex, []harness.Quota{{Account: "b", Windows: []harness.Window{window(10080, 5, 100*time.Hour)}}})
		}, []line{{codex, "7d", 5, agentsapi.QuotaOK}, {codex, "7d", 100, agentsapi.QuotaOK}}, line{codex, "7d", 5, ""}},
		"a former account goes after 9 days": {both, func(_ *testing.T, u *Tracker) {
			u.Observe(codex, []harness.Quota{{Account: "a", Windows: []harness.Window{window(10080, 100, 100*time.Hour)}}})
			time.Sleep(10 * 24 * time.Hour)
			u.Observe(codex, []harness.Quota{{Account: "b", Windows: []harness.Window{window(10080, 5, 100*time.Hour)}}})
		}, []line{{codex, "7d", 5, agentsapi.QuotaOK}}, line{codex, "7d", 5, ""}},
		"one quota over two connections, the second tells a part": {both, func(_ *testing.T, u *Tracker) {
			u.Observe(codex, []harness.Quota{{Windows: []harness.Window{window(300, 40, time.Hour)}}})
			u.Observe(codex, []harness.Quota{{Account: "a", Limit: codex, Windows: []harness.Window{window(300, 40, time.Hour), window(10080, 60, 90*time.Hour)}}})
			used := 45
			u.Observe(codex, []harness.Quota{{Windows: []harness.Window{{Used: &used}, {}}}})
		}, []line{{codex, five, 45, agentsapi.QuotaOK}, {codex, "7d", 60, agentsapi.QuotaOK}}, line{codex, "7d", 60, ""}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
			synctest.Test(t, func(t *testing.T) {
				s := &store{saved: map[string]string{}}
				u := &Tracker{Providers: func() []Provider { return tc.providers }}
				require.NoError(t, u.Load(t.Context(), s))
				tc.do(t, u)
				synctest.Wait()
				check := func(e Event) {
					var got []line
					for _, q := range e.Quotas {
						if len(q.Windows) == 0 {
							got = append(got, line{q.Provider, "", -1, q.State})
						}
						for _, w := range q.Windows {
							used := -1
							if w.Used != nil {
								used = *w.Used
							}
							got = append(got, line{q.Provider, w.Label, used, q.State})
						}
					}
					assert.Equal(t, tc.want, got)
					worst := line{}
					if w := e.Worst; w != nil {
						worst = line{w.Provider, w.Label, *w.Used, w.Level}
					}
					assert.Equal(t, tc.worst, worst)
				}
				check(u.event())
				if name == "a failed read keeps what was seen" {
					return
				}
				again := &Tracker{Providers: u.Providers}
				require.NoError(t, again.Load(t.Context(), s))
				check(again.event())
			})
		})
	}
}

// The store builds of the Companion read these fields, and an older build of the plugin these keys.
func TestTheFieldsFromBeforeTheQuotasStayClaudes(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	synctest.Test(t, func(t *testing.T) {
		now := time.Now().Unix()
		old := map[string]any{"account": "acc", "accountEmail": "a@example.com", "updatedAt": now, "windows": map[string]any{
			FiveHour: map[string]any{"used": 42, "resetsAt": now + 3600, "status": "allowed"},
			SevenDay: map[string]any{"used": 81, "resetsAt": now + 7200, "status": "allowed_warning"},
		}, "alert": map[string]any{"window": SevenDay, "status": "allowed_warning", "used": 81, "resetsAt": now + 7200}}
		raw, err := json.Marshal(old)
		require.NoError(t, err)
		shares := `{"windows":{"seven_day":{"from":1,"resetsAt":99999999999,"base":0,"last":0.5,"total":10,"sessions":{"agt_1":10}}},"costs":{"x":{"amount":10,"at":99999999999}},"weeks":[{"from":1,"to":2,"resetsAt":2,"rate":0.1}]}`
		s := &store{saved: map[string]string{usageKey: string(raw), usageShareKey: shares}}
		for range 2 {
			u := &Tracker{}
			require.NoError(t, u.Load(t.Context(), s))
			u.Observe(codex, []harness.Quota{{Account: "b", Windows: []harness.Window{window(300, 100, time.Hour)}}})
			synctest.Wait()
			got, err := json.Marshal(u.Report(nil))
			require.NoError(t, err)
			var fields map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(got, &fields))
			assert.JSONEq(t, `{"agt_1":{"seven_day":50}}`, string(fields["sessions"]))
			assert.Len(t, u.Weeks(time.Now()), 2)
			for _, name := range []string{"quotas", "worst", "accounts", "sessions"} {
				assert.Contains(t, fields, name)
				delete(fields, name)
			}
			rest, err := json.Marshal(fields)
			require.NoError(t, err)
			assert.JSONEq(t, string(raw), string(rest))
			assert.JSONEq(t, string(raw), s.saved[usageKey])
		}
	})
}

func TestTheLimitsAreReadOnceForAll(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	synctest.Test(t, func(t *testing.T) {
		u := &Tracker{}
		require.NoError(t, u.Load(t.Context(), &store{saved: map[string]string{}}))
		reads := 0
		var fails error
		src := []Source{{Provider: codex, Read: func(context.Context) ([]harness.Quota, error) {
			reads++
			time.Sleep(time.Second)
			return []harness.Quota{{Account: "a", Windows: []harness.Window{window(300, 1, time.Hour)}}}, fails
		}}}
		var wg sync.WaitGroup
		for range 5 {
			wg.Go(func() { assert.NoError(t, u.Refresh(t.Context(), src)) })
		}
		wg.Wait()
		assert.Equal(t, 1, reads)
		go u.Follow(t.Context(), codex, src)
		go u.Follow(t.Context(), codex, src)
		time.Sleep(refreshEvery - time.Second/2)
		synctest.Wait()
		assert.Equal(t, 2, reads, "turns that end just after a read cause one more")
		go u.Follow(t.Context(), codex, src)
		time.Sleep(2 * refreshEvery)
		synctest.Wait()
		assert.Equal(t, 3, reads, "a read that began before the end of the turn is too old")
		fails = errors.New("timeout")
		require.NoError(t, u.Refresh(t.Context(), src))
		require.NoError(t, u.Refresh(t.Context(), src))
		assert.Equal(t, 5, reads, "a failed read is tried again")
		synctest.Wait()
	})
}
