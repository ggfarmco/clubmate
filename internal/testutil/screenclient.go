package testutil

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/pkg/sdui"
)

const (
	screenWait   = 10 * time.Second
	earlyFrames  = 256
	screenPage   = 50
	requestScope = "rq"
)

var PhoneEnv = sdui.Env{Idiom: "phone", Width: "compact", Input: "touch"}

type ScreenClient struct {
	*rpc.Client
	Env  sdui.Env
	Caps *sdui.Caps

	mu    sync.Mutex
	open  map[string]*OpenScreen
	early []contract.ScreenFrame
	fresh *sync.Cond
}

type OpenScreen struct {
	Asked  contract.ScreenOpen
	Window *ScreenWindow
	Resets int
	Frames int

	client  *ScreenClient
	sub     string
	epoch   string
	rev     int64
	stale   bool
	asking  int
	late    []contract.ScreenFrame
	trouble error
}

func (h *PluginHarness) ScreenClient(t *testing.T) *ScreenClient {
	t.Helper()
	h.Client(t)
	conn, err := rpc.Dial(t.Context(), h.Dirs.CoreSocket())
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	require.NoError(t, conn.SignIn(t.Context()))
	return NewScreenClient(conn)
}

func NewScreenClient(conn *rpc.Client) *ScreenClient {
	c := &ScreenClient{Client: conn, Env: PhoneEnv, open: map[string]*OpenScreen{}}
	c.fresh = sync.NewCond(&c.mu)
	go c.read()
	return c
}

func (c *ScreenClient) read() {
	for {
		select {
		case <-c.Done():
			c.mu.Lock()
			defer c.mu.Unlock()
			for _, s := range c.open {
				s.stale = true
			}
			c.fresh.Broadcast()
			return
		case n := <-c.Notifications():
			var f contract.ScreenFrame
			if n.Method != "ui.frame" || json.Unmarshal(n.Params, &f) != nil {
				continue
			}
			c.mu.Lock()
			if s := c.open[f.Sub]; s != nil {
				s.take(f)
			} else if len(c.early) < earlyFrames {
				c.early = append(c.early, f)
			}
			c.fresh.Broadcast()
			c.mu.Unlock()
		}
	}
}

func (s *OpenScreen) take(f contract.ScreenFrame) {
	if s.stale || !f.Reset && f.Epoch == s.epoch && f.Rev <= s.rev {
		return
	}
	if f.Reset || f.Epoch != s.epoch || f.Base != s.rev {
		s.stale = true
		return
	}
	if err := s.Window.Apply(f.Ops, f.Marks); err != nil {
		s.trouble, s.stale = err, true
		return
	}
	s.rev = f.Rev
	s.Frames++
	if s.asking > 0 {
		s.late = append(s.late, f)
	}
}

func (c *ScreenClient) Open(ctx context.Context, workspace, route string, params sdui.Params) (*OpenScreen, error) {
	s := &OpenScreen{client: c, Asked: contract.ScreenOpen{Workspace: workspace, Route: route, Params: params, Env: c.Env, Caps: c.Caps, Presence: true}}
	return s, s.Reopen(ctx)
}

func (s *OpenScreen) Reopen(ctx context.Context) error {
	c := s.client
	c.mu.Lock()
	old, ask := s.sub, s.Asked
	if s.Window != nil && s.trouble == nil {
		ask.Have = s.Window.Have()
	}
	delete(c.open, old)
	c.mu.Unlock()
	if old != "" {
		_ = c.Call(ctx, "ui.close", contract.Subscription{Subscription: old}, nil)
	}
	var got contract.ScreenOpened
	if err := c.Call(ctx, "ui.open", ask, &got); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var err error
	if got.Reset != nil {
		s.Window, err = NewScreenWindow(got.Reset, got.Marks)
		s.Resets++
	} else {
		err = s.Window.Apply(got.Ops, got.Marks)
	}
	if err != nil {
		return err
	}
	s.sub, s.epoch, s.rev, s.stale, s.trouble = got.Sub, got.Epoch, got.Rev, false, nil
	c.open[s.sub] = s
	c.early = slices.DeleteFunc(c.early, func(f contract.ScreenFrame) bool {
		if f.Sub != s.sub {
			return false
		}
		s.take(f)
		return true
	})
	c.fresh.Broadcast()
	return nil
}

func (s *OpenScreen) Close(ctx context.Context) error {
	s.client.mu.Lock()
	delete(s.client.open, s.sub)
	s.client.mu.Unlock()
	return s.client.Call(ctx, "ui.close", contract.Subscription{Subscription: s.sub}, nil)
}

func (s *OpenScreen) Look(fn func(w *ScreenWindow)) {
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	fn(s.Window)
}

func (s *OpenScreen) Stale() bool {
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	return s.stale
}

func (s *OpenScreen) Wait(t *testing.T, cond func(w *ScreenWindow) bool) {
	t.Helper()
	c := s.client
	deadline := time.Now().Add(Timeout(screenWait))
	stop := time.AfterFunc(Timeout(screenWait), func() { c.fresh.Broadcast() })
	defer stop.Stop()
	for {
		c.mu.Lock()
		for !s.stale && !cond(s.Window) && time.Now().Before(deadline) {
			c.fresh.Wait()
		}
		stale, trouble, met := s.stale, s.trouble, cond(s.Window)
		c.mu.Unlock()
		require.NoError(t, trouble)
		if met && !stale {
			return
		}
		require.True(t, stale && time.Now().Before(deadline), "the screen did not get there: %s", s.Tree())
		require.NoError(t, s.Reopen(t.Context()))
	}
}

func (s *OpenScreen) Tree() json.RawMessage {
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	return s.Window.Tree()
}

func (s *OpenScreen) Rows(ctx context.Context, p contract.RowsParams) (contract.RowsResult, error) {
	p.Sub = s.sub
	var got contract.RowsResult
	return got, s.client.Call(ctx, "ui.rows", p, &got)
}

func (s *OpenScreen) Older(ctx context.Context, list string) error {
	first := func(w *ScreenWindow) string {
		if ids := w.RowIDs(list); len(ids) > 0 {
			return ids[0]
		}
		return ""
	}
	for {
		var from string
		s.Look(func(w *ScreenWindow) { from = first(w) })
		if from == "" {
			return fmt.Errorf("the screen holds no row of %q", list)
		}
		again := false
		p := contract.RowsParams{List: list, Count: screenPage, Before: from}
		err := s.page(ctx, p, func(page contract.RowsResult, newer []sdui.Op) error {
			if again = first(s.Window) != from || s.Window.Outgrown(list, page, newer); again {
				return nil
			}
			return s.Window.AddPage(list, page, true)
		})
		if err != nil || !again {
			return err
		}
	}
}

func (s *OpenScreen) page(ctx context.Context, p contract.RowsParams, put func(page contract.RowsResult, newer []sdui.Op) error) error {
	c := s.client
	c.mu.Lock()
	s.asking++
	sub := s.sub
	c.mu.Unlock()
	page, err := s.Rows(ctx, p)
	deadline := time.Now().Add(Timeout(screenWait))
	stop := time.AfterFunc(Timeout(screenWait), func() { c.fresh.Broadcast() })
	defer stop.Stop()
	c.mu.Lock()
	defer c.mu.Unlock()
	defer func() {
		if s.asking--; s.asking == 0 {
			s.late = nil
		}
	}()
	if err != nil {
		return err
	}
	for !s.stale && s.sub == sub && s.rev < page.Rev && time.Now().Before(deadline) {
		c.fresh.Wait()
	}
	if s.stale || s.sub != sub || s.rev < page.Rev {
		return fmt.Errorf("the screen is not at the rows it asked for: open it again")
	}
	var frames []contract.ScreenFrame
	var newer []sdui.Op
	for _, f := range s.late {
		if f.Rev > page.Rev {
			frames, newer = append(frames, f), append(newer, f.Ops...)
		}
	}
	if err := put(page, newer); err != nil {
		return err
	}
	if err := s.Window.Replay(p.List, page, newer); err != nil {
		return err
	}
	for _, f := range frames {
		s.Window.learn(f.Marks)
	}
	return nil
}

func (s *OpenScreen) Refresh(ctx context.Context, list string, all bool) error {
	p := contract.RowsParams{List: list, Have: map[string]string{}}
	s.Look(func(w *ScreenWindow) {
		p.IDs = slices.Clone(w.Fetch[list])
		if all {
			p.IDs, p.Have = w.RowIDs(list), w.RowMarks(list)
		}
	})
	for len(p.IDs) > 0 {
		err := s.page(ctx, p, func(page contract.RowsResult, _ []sdui.Op) error {
			p.IDs = slices.DeleteFunc(p.IDs, func(id string) bool {
				return slices.Contains(page.IDs, id) || slices.Contains(page.Gone, id)
			})
			return s.Window.Replace(list, page)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *OpenScreen) Act(ctx context.Context, node, action string, value any) (contract.ScreenActed, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return contract.ScreenActed{}, err
	}
	var got contract.ScreenActed
	return got, s.client.Call(ctx, "ui.act", contract.ScreenAct{
		Workspace: s.Asked.Workspace, Route: s.Asked.Route, Params: s.Asked.Params,
		Node: node, Action: action, Value: raw, RequestID: id.New(requestScope),
	}, &got)
}

func (s *OpenScreen) SameAsNew(t *testing.T) {
	t.Helper()
	other := &OpenScreen{client: s.client, Asked: s.Asked}
	other.Asked.Presence = false
	require.NoError(t, other.Reopen(t.Context()))
	defer other.Close(t.Context())
	whole := s.Tree()
	mine, err := NewScreenWindow(json.RawMessage(`{"tree":`+string(whole)+`}`), nil)
	require.NoError(t, err)
	for _, list := range mine.Lists() {
		ids := mine.RowIDs(list)
		if len(ids) == 0 {
			continue
		}
		page, err := other.Rows(t.Context(), contract.RowsParams{List: list, IDs: ids})
		require.NoError(t, err)
		require.Empty(t, page.Gone)
		for i, id := range page.IDs {
			require.JSONEq(t, string(page.Rows[i]), string(mine.nodes[id].json()))
		}
		if first := other.Window.RowIDs(list); len(first) > 0 {
			mine.Cut(list, max(0, slices.Index(ids, first[0])), len(ids))
		}
	}
	require.JSONEq(t, string(other.Tree()), string(mine.Tree()))
}

func (s *OpenScreen) Blob(ctx context.Context, ref string) ([]byte, error) {
	var out []byte
	for {
		var part contract.BlobResult
		if err := s.client.Call(ctx, "ui.blob", contract.BlobParams{Sub: s.sub, Ref: ref, Offset: int64(len(out))}, &part); err != nil {
			return nil, err
		}
		out = append(out, part.Data...)
		if len(part.Data) == 0 || int64(len(out)) >= part.Size {
			return out, nil
		}
	}
}
