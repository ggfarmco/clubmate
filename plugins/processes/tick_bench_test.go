package main

import (
	"encoding/json"
	"testing"
	"time"

	"clubmate/pkg/sdui"
)

func BenchmarkTickFrame(b *testing.B) {
	before, after := tickTrees(b)
	base, err := sdui.ReadLive(before)
	if err != nil {
		b.Fatal(err)
	}
	shown := base.Show(base.Tree, nil)
	var frame []byte
	b.ReportAllocs()
	for b.Loop() {
		next, err := sdui.ReadLive(after)
		if err != nil {
			b.Fatal(err)
		}
		ops, _ := next.Show(next.Tree, shown).Since(shown)
		if frame, err = json.Marshal(ops); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(len(after)), "screen-B")
	b.ReportMetric(float64(len(frame)), "frame-B")
}

func tickTrees(b *testing.B) ([]byte, []byte) {
	sessions, nodes, _, now := benchFixture()
	for i := range nodes {
		if i%10 != 0 {
			nodes[i].Process.CPU = 0
		}
	}
	hist := newHistory()
	start := now.Add(-historyLen * time.Second)
	for i := range historyLen {
		hist.record(sessions, nodes, nil, nil, start.Add(time.Duration(i)*time.Second))
	}
	render := func(now time.Time) []byte {
		m := benchModel()
		m.nodes, m.hist, m.now = nodes, hist, now
		raw, err := sdui.CompileScreen(m.screen(m.page(m.rows())), sdui.AnyRoute, nil)
		if err != nil {
			b.Fatal(err)
		}
		return raw
	}
	before := render(now)
	for i := range nodes {
		if i%10 == 0 {
			nodes[i].Process.CPU += 1
		}
	}
	hist.record(sessions, nodes, nil, nil, now.Add(time.Second))
	return before, render(now.Add(time.Second))
}
