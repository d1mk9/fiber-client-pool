package client

import (
	"context"
	"time"
)

func waitBackoff(ctx context.Context, min, max time.Duration, attempt int) error {
	wait := min << attempt
	if wait > max {
		wait = max
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
