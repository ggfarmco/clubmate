package main

import (
	"context"
	"hash/crc32"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/cardcall"
	"clubmate/plugins/internal/factoryapi"
)

func (d *docs) cardsEvent(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.Event) {
	d.cards.Event(ctx, ev, func(ws string, _, _ *factoryapi.Refs) {
		logError("draw the links of "+ws, d.redraw(ctx, h, ws))
	})
}

func (d *docs) redraw(ctx context.Context, h *pluginsdk.Host, workspaceID string) error {
	s := d.lookup(workspaceID)
	if s == nil || !s.showsOwn() {
		return nil
	}
	ws, err := h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	sessions := lazySessions(ctx, h, workspaceID)
	return d.refresh(ctx, h, ws, sessions, s, d.scope(ctx, ws, sessions))
}

func (s *space) showsOwn() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.stack) > 0 && s.root == ""
}

func (d *docs) cardsFor(h *pluginsdk.Host, workspaceID, root string) *factoryapi.Refs {
	if root != "" {
		return nil
	}
	return d.cards.Draw(workspaceID, func() {
		logError("draw the links of "+workspaceID, d.redraw(context.Background(), h, workspaceID))
	})
}

func (d *docs) openCard(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent, card string) error {
	if err := cardcall.MayOpen(ev); err != nil {
		return err
	}
	if err := d.close(ctx, h, ev.WorkspaceID); err != nil {
		return err
	}
	return cardcall.Open(ctx, h, ev, card)
}

func (st *docState) drawn(html string) {
	sum := crc32.ChecksumIEEE([]byte(html))
	if st.shown == st.rev && st.sum != sum {
		st.rev++
	}
	st.shown, st.sum = st.rev, sum
}
