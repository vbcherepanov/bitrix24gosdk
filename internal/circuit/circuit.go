// Package circuit implements the circuit breaker pattern.
package circuit

import (
	"sync"
	"time"
)

// State represents the circuit breaker state.
type State int

const (
	StateClosed   State = iota // Normal operation
	StateOpen                  // Failing, rejecting requests
	StateHalfOpen              // Testing if service recovered
)

func (s State) String() string {
	switch s {
	case StateClosed:
		return "closed"
	case StateOpen:
		return "open"
	case StateHalfOpen:
		return "half-open"
	default:
		return "unknown"
	}
}

// Stats contains circuit breaker statistics.
type Stats struct {
	State            State
	Failures         int
	LastFailure      time.Time
	HalfOpenAttempts int
	HalfOpenSuccess  int
	TimeUntilRetry   time.Duration
}

// Config holds circuit breaker configuration.
type Config struct {
	Threshold        int           // Failures before opening
	Timeout          time.Duration // Time before half-open
	HalfOpenRequests int           // Test requests in half-open
}

// Breaker implements the circuit breaker pattern.
type Breaker struct {
	mu sync.RWMutex

	threshold        int
	timeout          time.Duration
	halfOpenRequests int

	state            State
	failures         int
	lastFailure      time.Time
	halfOpenAttempts int
	halfOpenSuccess  int
}

// New creates a new circuit breaker.
func New(cfg Config) *Breaker {
	return &Breaker{
		threshold:        cfg.Threshold,
		timeout:          cfg.Timeout,
		halfOpenRequests: cfg.HalfOpenRequests,
		state:            StateClosed,
	}
}

// Allow checks if a request should proceed.
func (b *Breaker) Allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	switch b.state {
	case StateClosed:
		return true

	case StateOpen:
		if time.Since(b.lastFailure) > b.timeout {
			b.state = StateHalfOpen
			b.halfOpenAttempts = 0
			b.halfOpenSuccess = 0
			return true
		}
		return false

	case StateHalfOpen:
		if b.halfOpenAttempts < b.halfOpenRequests {
			b.halfOpenAttempts++
			return true
		}
		return false

	default:
		return true
	}
}

// Success records a successful request.
func (b *Breaker) Success() {
	b.mu.Lock()
	defer b.mu.Unlock()

	switch b.state {
	case StateClosed:
		b.failures = 0

	case StateHalfOpen:
		b.halfOpenSuccess++
		if b.halfOpenSuccess >= b.halfOpenRequests {
			b.state = StateClosed
			b.failures = 0
			b.halfOpenAttempts = 0
			b.halfOpenSuccess = 0
		}

	case StateOpen:
		// No action needed - requests are rejected in Open state
	}
}

// Failure records a failed request.
func (b *Breaker) Failure() {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.failures++
	b.lastFailure = time.Now()

	switch b.state {
	case StateClosed:
		if b.failures >= b.threshold {
			b.state = StateOpen
		}

	case StateHalfOpen:
		b.state = StateOpen
		b.halfOpenAttempts = 0
		b.halfOpenSuccess = 0
	}
}

// State returns the current state.
func (b *Breaker) State() State {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.state
}

// Reset resets the breaker to closed state.
func (b *Breaker) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.state = StateClosed
	b.failures = 0
	b.halfOpenAttempts = 0
	b.halfOpenSuccess = 0
}

// Stats returns current statistics.
func (b *Breaker) Stats() Stats {
	b.mu.RLock()
	defer b.mu.RUnlock()

	var timeUntilRetry time.Duration
	if b.state == StateOpen {
		elapsed := time.Since(b.lastFailure)
		if elapsed < b.timeout {
			timeUntilRetry = b.timeout - elapsed
		}
	}

	return Stats{
		State:            b.state,
		Failures:         b.failures,
		LastFailure:      b.lastFailure,
		HalfOpenAttempts: b.halfOpenAttempts,
		HalfOpenSuccess:  b.halfOpenSuccess,
		TimeUntilRetry:   timeUntilRetry,
	}
}
