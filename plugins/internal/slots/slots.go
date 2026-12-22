package slots

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

type Host interface {
	Presence(ctx context.Context) ([]string, error)
	UIScreen(ctx context.Context, workspaceID string) (contract.UIScreen, error)
	Render(ctx context.Context, workspaceID, slot string, n sdui.Node) (int64, error)
	DropSlot(ctx context.Context, workspaceID, slot string) error
}

type Painter struct {
	mu     sync.Mutex
	prefix string
	local  func(activities []string) []string
	spaces map[string]*space
}

type Views struct {
	Front  []string
	Behind []string
}

type space struct {
	present bool
	sent    map[string][sha256.Size]byte
	views   Views
}

func NewPainter(viewPrefix string, local func(activities []string) []string) *Painter {
	return &Painter{prefix: viewPrefix, local: local, spaces: map[string]*space{}}
}

func LocalViews(activities []string, section, kind string) []string {
	var out []string
	for _, local := range contract.LocalIDs(activities, section) {
		if id, ok := strings.CutPrefix(local, kind); ok && id != "" {
			out = append(out, id)
		}
	}
	return out
}

func (p *Painter) Load(ctx context.Context, h Host) ([]string, error) {
	present, err := h.Presence(ctx)
	if err != nil {
		return nil, err
	}
	for _, id := range present {
		p.SetPresent(id, true)
		if screen, err := h.UIScreen(ctx, id); err == nil {
			p.setScreen(id, screen)
		}
	}
	return present, nil
}

func (p *Painter) Event(ev contract.Event) (workspaceID string, redraw bool, err error) {
	switch ev.Topic {
	case contract.TopicUIScreen:
		var screen contract.UIScreen
		if err := json.Unmarshal(ev.Payload, &screen); err != nil || screen.Workspace == "" {
			return "", false, err
		}
		return screen.Workspace, p.setScreen(screen.Workspace, screen), nil
	case contract.TopicUIOpened, contract.TopicUIIdle:
		var ui contract.UIPresence
		if err := json.Unmarshal(ev.Payload, &ui); err != nil {
			return "", false, err
		}
		opened := ev.Topic == contract.TopicUIOpened
		p.SetPresent(ui.Workspace, opened)
		return ui.Workspace, opened, nil
	}
	return "", false, nil
}

func (p *Painter) Slot(local string) string {
	return p.prefix + local
}

func (p *Painter) SetPresent(workspaceID string, on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.space(workspaceID)
	s.present = on
	if !on {
		s.sent = map[string][sha256.Size]byte{}
	}
}

func (p *Painter) Present(workspaceID string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.spaces[workspaceID]
	return ok && s.present
}

func (p *Painter) PresentIDs() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var ids []string
	for id, s := range p.spaces {
		if s.present {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

func (p *Painter) Forget(workspaceID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.spaces, workspaceID)
}

func (p *Painter) Views(workspaceID string) Views {
	p.mu.Lock()
	defer p.mu.Unlock()
	v := p.space(workspaceID).views
	return Views{Front: slices.Clone(v.Front), Behind: slices.Clone(v.Behind)}
}

func (p *Painter) Push(ctx context.Context, h Host, workspaceID, slot string, n sdui.Node) error {
	raw, err := json.Marshal(n)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	p.mu.Lock()
	same := p.space(workspaceID).sent[slot] == sum
	p.mu.Unlock()
	if same {
		return nil
	}
	if _, err := h.Render(ctx, workspaceID, slot, n); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if s, ok := p.spaces[workspaceID]; ok {
		s.sent[slot] = sum
	}
	return nil
}

func (p *Painter) DropGoneViews(ctx context.Context, h Host, workspaceID string, open Views) error {
	keep := map[string]bool{}
	for _, local := range slices.Concat(open.Front, open.Behind) {
		keep[p.Slot(local)] = true
	}
	p.mu.Lock()
	sent := p.space(workspaceID).sent
	var gone []string
	for slot := range sent {
		if strings.HasPrefix(slot, p.prefix) && !keep[slot] {
			gone = append(gone, slot)
			delete(sent, slot)
		}
	}
	p.mu.Unlock()
	slices.Sort(gone)
	var errs []error
	for _, slot := range gone {
		if err := h.DropSlot(ctx, workspaceID, slot); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", slot, err))
		}
	}
	return errors.Join(errs...)
}

func (p *Painter) setScreen(workspaceID string, screen contract.UIScreen) bool {
	v := Views{Front: p.local(screen.Views), Behind: p.local(screen.ViewsBehind)}
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.space(workspaceID)
	if slices.Equal(s.views.Front, v.Front) && slices.Equal(s.views.Behind, v.Behind) {
		return false
	}
	s.views = v
	return true
}

func (p *Painter) space(workspaceID string) *space {
	s, ok := p.spaces[workspaceID]
	if !ok {
		s = &space{sent: map[string][sha256.Size]byte{}}
		p.spaces[workspaceID] = s
	}
	return s
}
