package links

import (
	"cmp"
	"context"
	"slices"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

const Settled = 10 * time.Second

type Terminals struct {
	Links   []TerminalLink `json:"links"`
	Settled bool           `json:"settled"`
}

type TerminalLink struct {
	Session string `json:"session"`
	Root    string `json:"root"`
}

func (s *Service) Linked(workspace string) Terminals {
	out := Terminals{Links: []TerminalLink{}, Settled: s.Unsettled(time.Now()) <= 0}
	for _, c := range only(s.all(), workspace, Own) {
		if len(c.link.Roots) > 0 {
			out.Links = append(out.Links, TerminalLink{Session: c.link.Session, Root: c.link.Roots[0]})
		}
	}
	slices.SortFunc(out.Links, func(a, b TerminalLink) int { return cmp.Compare(a.Session, b.Session) })
	return out
}

func (s *Service) Unsettled(now time.Time) time.Duration {
	return s.since.Add(Settled).Sub(now)
}

func (s *Service) Settle(ctx context.Context) {
	if pluginsdk.Sleep(ctx, s.Unsettled(time.Now())) {
		s.ports.Changed(ctx)
	}
}

func (s *Service) Nvim(workspace, root, capability string) (Link, bool) {
	return pick(only(s.all(), workspace, Own), dirAt(root), capability, "")
}

func (s *Service) Serving(workspace, root, capability string) (Link, bool) {
	return pick(only(s.all(), workspace, Serves), dirAt(root), capability, "")
}

func (s *Service) LastUsed(workspace string) (Link, bool) {
	return latest(only(s.all(), workspace, Own), workspace, contract.EditorCanOpen)
}
