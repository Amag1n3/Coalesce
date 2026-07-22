package main

import (
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"time"
)

// providerError carries the upstream HTTP status so callers can tell a transient
// failure (worth retrying) from a client-side one (retrying won't help).
type providerError struct {
	statusCode int
	body       string
}

func (e *providerError) Error() string {
	return fmt.Sprintf("status %d: %s", e.statusCode, e.body)
}

func isRetryable(err error) bool {
	var perr *providerError
	if errors.As(err, &perr) {
		return perr.statusCode >= 500 || perr.statusCode == http.StatusTooManyRequests
	}
	// Connection refused, timeout, DNS failure, etc. — transport-level, worth a retry.
	return true
}

// withRetry retries fn on transient errors with exponential backoff + jitter.
// ponytail: fixed 3 attempts / 200ms base, not configurable — add knobs if a
// specific provider ever needs different tuning.
func withRetry(fn func() error) error {
	const maxAttempts = 3
	const baseDelay = 200 * time.Millisecond

	var err error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			backoff := baseDelay * time.Duration(1<<uint(attempt-1))
			time.Sleep(backoff + time.Duration(rand.Int63n(int64(backoff))))
		}
		if err = fn(); err == nil || !isRetryable(err) {
			return err
		}
	}
	return err
}
