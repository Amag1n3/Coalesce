package main

import (
	"sync"
	"time"
)

type circuitState int

const (
	stateClosed circuitState = iota
	stateOpen
	stateHalfOpen
)

// circuitBreaker is a per-provider closed/open/half-open state machine: stop
// hammering a provider after repeated failures, fail fast while it's presumed
// down, and self-heal by letting exactly one probe request through after a
// cooldown. Same category of thing as Hystrix/resilience4j.
type circuitBreaker struct {
	mu               sync.Mutex
	state            circuitState
	failureCount     int
	failureThreshold int
	cooldown         time.Duration
	openedAt         time.Time
	probeInFlight    bool
}

// ponytail: fixed threshold/cooldown per breaker, not runtime-configurable —
// add knobs if different providers ever need different tuning.
func newCircuitBreaker(failureThreshold int, cooldown time.Duration) *circuitBreaker {
	return &circuitBreaker{failureThreshold: failureThreshold, cooldown: cooldown}
}

// Allow reports whether a request should be attempted right now.
func (cb *circuitBreaker) Allow() bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	switch cb.state {
	case stateOpen:
		if time.Since(cb.openedAt) < cb.cooldown {
			return false
		}
		if cb.probeInFlight {
			return false // a half-open probe is already out; don't pile on
		}
		cb.state = stateHalfOpen
		cb.probeInFlight = true
		return true
	case stateHalfOpen:
		return false // only the one in-flight probe is allowed through
	default: // closed
		return true
	}
}

func (cb *circuitBreaker) RecordSuccess() {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.state = stateClosed
	cb.failureCount = 0
	cb.probeInFlight = false
}

func (cb *circuitBreaker) RecordFailure() {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	if cb.state == stateHalfOpen {
		cb.state = stateOpen
		cb.openedAt = time.Now()
		cb.probeInFlight = false
		return
	}

	cb.failureCount++
	if cb.failureCount >= cb.failureThreshold {
		cb.state = stateOpen
		cb.openedAt = time.Now()
	}
}
