package main

import (
	"context"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/transcript"
)

const lateFactsEvery = 30 * time.Second

type transcriptResult struct {
	Turn     int                    `json:"turn"`
	Turns    int                    `json:"turns"`
	Current  bool                   `json:"current,omitempty"`
	Foldable bool                   `json:"foldable,omitempty"`
	Shown    bool                   `json:"shown,omitempty"`
	Node     *sdui.Node             `json:"node,omitempty"`
	Full     *sdui.Node             `json:"full,omitempty"`
	Earlier  *sdui.Node             `json:"earlier,omitempty"`
	Shots    *sdui.Node             `json:"shots,omitempty"`
	Lines    []transcriptResultLine `json:"lines,omitempty"`
}

type transcriptResultLine struct {
	Turn    int        `json:"turn"`
	Caption string     `json:"caption"`
	Subject string     `json:"subject"`
	Node    sdui.Node  `json:"node"`
	Shots   *sdui.Node `json:"shots,omitempty"`
}

func (a *app) withResultContent(v *transcriptView, s *session) {
	rec := s.snapshot()
	if !mayHaveResult(rec) {
		return
	}
	children := ""
	if !rec.closed() {
		children = childStatuses(a.refs(rec.Workspace), a.gateRunOpen)[rec.ID]
	}
	v.Result = s.resultState(children).transcript(rec)
	if v.Result != nil && s.results.Due(time.Now(), lateFactsEvery) {
		go a.refreshResult(context.Background(), s)
	}
}

func (st resultState) transcript(rec record) *transcriptResult {
	ended := st.ended()
	if len(ended) == 0 {
		return nil
	}
	newest := ended[len(ended)-1]
	out := &transcriptResult{Turn: newest.Turn, Turns: st.Turns, Current: st.Last && !st.Running, Foldable: st.Foldable, Shown: rec.ResultFold != nil && rec.ResultFold.Shown == newest.Turn}
	older := ended
	if out.Current {
		older = ended[:len(ended)-1]
		v, _ := st.view(rec.ID)
		v.Phone = true
		out.Node = page(v.nodes())
		if v.More = true; len(newest.Landings) > landingsShown {
			out.Full = page(v.nodes())
		}
		out.Earlier, out.Shots = optional(v.earlier()), optional(v.shots())
	}
	for _, r := range older {
		v := resultView{Session: rec.ID, Result: r, Phone: true}
		subject, place := v.summary()
		line := transcriptResultLine{Turn: r.Turn, Caption: resultTitle, Subject: subject, Node: *page(v.opened()), Shots: optional(v.shots())}
		if place != "" {
			line.Caption += " · " + place
		}
		out.Lines = append(out.Lines, line)
	}
	return out
}

func page(nodes []sdui.Node) *sdui.Node {
	n := sdui.WithGap(sdui.VStack(nodes...), gapPhone)
	return &n
}

func optional(n sdui.Node, ok bool) *sdui.Node {
	if !ok {
		return nil
	}
	return &n
}

func (v resultView) earlierLabel(l transcript.ShownLanding) sdui.Node {
	if v.Phone {
		return sdui.StyledText("In "+l.Into+" "+shortSHA(l.Commit), sdui.StyleCaption)
	}
	return sdui.WithGap(sdui.HStack(sdui.Icon(landedIcon), sdui.MutedText(shortSHA(l.Commit))), gapFact)
}
