package proc_test

import (
	"runtime"
	"testing"

	"clubmate/internal/proc"
)

func BenchmarkSnapshot(b *testing.B) {
	b.ReportAllocs()
	var before, after runtime.MemStats
	procs := 0
	runtime.ReadMemStats(&before)
	for b.Loop() {
		snap, err := proc.Snapshot()
		if err != nil {
			b.Fatal(err)
		}
		procs += len(snap)
	}
	runtime.ReadMemStats(&after)
	if procs == 0 {
		return
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(procs), "ns/proc")
	b.ReportMetric(float64(after.Mallocs-before.Mallocs)/float64(procs), "allocs/proc")
}
