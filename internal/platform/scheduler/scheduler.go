// Package scheduler runs a function at a fixed interval, retrying sooner
// after a failure.
package scheduler

import (
	"context"
	"log/slog"
	"time"
)

// Every calls fn immediately and then every interval until ctx is done.
// After a failure the next attempt comes after a backoff that starts at
// one minute and doubles, but never exceeds interval.
func Every(ctx context.Context, name string, interval time.Duration, fn func(context.Context) error) {
	const firstBackoff = time.Minute
	backoff := firstBackoff
	for {
		wait := interval
		if err := fn(ctx); err != nil {
			slog.Warn("scheduled task failed", "task", name, "err", err, "retry_in", min(backoff, interval))
			wait = min(backoff, interval)
			backoff *= 2
		} else {
			backoff = firstBackoff
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
