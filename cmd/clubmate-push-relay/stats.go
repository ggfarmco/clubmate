package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"clubmate/pkg/metrics"
)

const day = 24 * time.Hour

type relayStats struct {
	manual     int
	self       int
	live       int
	neverUsed  int
	used       [3]int
	signedUp   [2]int
	devices    int
	withDevice int
}

func statsCommand(args []string, now time.Time, out io.Writer) error {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	tokensPath := fs.String("tokens", env("PUSH_RELAY_TOKENS", ""), "Mac tokens file (PUSH_RELAY_TOKENS)")
	devicesPath := fs.String("devices", env("PUSH_RELAY_DEVICES", ""), "device tokens each Mac registered (PUSH_RELAY_DEVICES)")
	metricsPath := fs.String("metrics", env("PUSH_RELAY_METRICS", ""), "speed days, default metrics/ next to -devices (PUSH_RELAY_METRICS)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return errUsage
	}
	if *tokensPath == "" {
		return errNoTokens
	}
	entries, err := readTokens(*tokensPath)
	if err != nil {
		return err
	}
	b, err := loadBindings(*devicesPath)
	if err != nil {
		return err
	}
	s := countStats(entries, b.macs, now)
	_, err = fmt.Fprintf(out, `self-signed Macs              %d (live %d)
hand-made tokens              %d
live, never used              %d
used in 1 / 7 / 30 days       %d / %d / %d
(re)signed up in 7 / 30 days  %d / %d
devices                       %d on %d Macs
`, s.self, s.live, s.manual, s.neverUsed, s.used[0], s.used[1], s.used[2], s.signedUp[0], s.signedUp[1], s.devices, s.withDevice)
	if err != nil {
		return err
	}
	return metricsStats(metricsDir(*metricsPath, *devicesPath), now, out)
}

func metricsStats(dir string, now time.Time, out io.Writer) error {
	if _, err := os.Stat(dir); err != nil {
		return nil
	}
	s, err := openMetrics(dir, 0)
	if err != nil {
		return err
	}
	var sent [3]int
	for i, days := range []int{1, 7, 30} {
		sent[i] = s.installs(metrics.KindSpeed, metricsDayAgo(now, days))
	}
	_, err = fmt.Fprintf(out, `speed days in 1 / 7 / 30 days %d / %d / %d installs, %.1f MiB
`, sent[0], sent[1], sent[2], float64(s.used)/(1<<20))
	return err
}

func countStats(entries []tokenEntry, devices map[string][]string, now time.Time) relayStats {
	var s relayStats
	for _, e := range entries {
		if len(e.key) == 0 {
			s.manual++
		} else {
			s.self++
			if !e.live(now, 0) {
				continue
			}
			s.live++
			s.countSelf(e, now)
		}
		if n := len(devices[e.name]); n > 0 {
			s.devices += n
			s.withDevice++
		}
	}
	return s
}

func (s *relayStats) countSelf(e tokenEntry, now time.Time) {
	if e.used == 0 {
		s.neverUsed++
	}
	for i, d := range []time.Duration{day, 7 * day, 30 * day} {
		if e.used > 0 && now.Sub(time.Unix(e.used, 0)) <= d {
			s.used[i]++
		}
	}
	for i, d := range []time.Duration{7 * day, 30 * day} {
		if now.Sub(time.Unix(e.at, 0)) <= d {
			s.signedUp[i]++
		}
	}
}
