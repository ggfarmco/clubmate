package pluginsdk

import (
	"context"
	"time"
)

func Every(ctx context.Context, interval time.Duration, run func()) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		run()
	}
}
