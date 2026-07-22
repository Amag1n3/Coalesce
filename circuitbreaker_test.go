package main

import (
	"testing"
	"time"
)

func TestCircuitBreakerStartsClosed(t *testing.T) {
	cb := newCircuitBreaker(3, time.Second)
	if !cb.Allow() {
		t.Fatal("expected a fresh breaker to allow requests")
	}
}

func TestCircuitBreakerTripsAfterThreshold(t *testing.T) {
	cb := newCircuitBreaker(3, time.Hour)
	for i := 0; i < 3; i++ {
		if !cb.Allow() {
			t.Fatalf("expected Allow() before trip, iteration %d", i)
		}
		cb.RecordFailure()
	}
	if cb.Allow() {
		t.Fatal("expected breaker to be open after reaching the failure threshold")
	}
}

func TestCircuitBreakerHalfOpenAllowsExactlyOneProbe(t *testing.T) {
	cb := newCircuitBreaker(1, 10*time.Millisecond)
	cb.Allow()
	cb.RecordFailure() // trips open

	time.Sleep(20 * time.Millisecond)

	if !cb.Allow() {
		t.Fatal("expected the first request after cooldown to be let through as a probe")
	}
	if cb.Allow() {
		t.Fatal("expected a second concurrent request to be blocked while a probe is in flight")
	}
}

func TestCircuitBreakerRecoversOnSuccessfulProbe(t *testing.T) {
	cb := newCircuitBreaker(1, 10*time.Millisecond)
	cb.Allow()
	cb.RecordFailure()

	time.Sleep(20 * time.Millisecond)
	cb.Allow() // probe
	cb.RecordSuccess()

	if !cb.Allow() {
		t.Fatal("expected breaker to be closed and allowing requests after a successful probe")
	}
}

func TestCircuitBreakerReopensOnFailedProbe(t *testing.T) {
	cb := newCircuitBreaker(1, 10*time.Millisecond)
	cb.Allow()
	cb.RecordFailure()

	time.Sleep(20 * time.Millisecond)
	cb.Allow() // probe
	cb.RecordFailure()

	if cb.Allow() {
		t.Fatal("expected breaker to reopen after a failed probe, before cooldown elapses again")
	}
}
