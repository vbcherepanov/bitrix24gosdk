// Package optime tracks method operating time to avoid OPERATION_TIME_LIMIT.
package optime

import (
	"sync"
	"time"
)

// Config holds tracker configuration.
type Config struct {
	Limit     float64       // Max operating time in seconds
	Window    time.Duration // Time window for tracking
	Threshold float64       // Throttle threshold in seconds
}

// Tracker tracks method execution time.
type Tracker struct {
	mu sync.Mutex

	limit     float64
	window    time.Duration
	threshold float64

	methodTimes map[string][]execution
}

type execution struct {
	timestamp time.Time
	duration  time.Duration
}

// New creates a new operating time tracker.
func New(cfg Config) *Tracker {
	return &Tracker{
		limit:       cfg.Limit,
		window:      cfg.Window,
		threshold:   cfg.Threshold,
		methodTimes: make(map[string][]execution),
	}
}

// Record records an execution time for a method.
func (t *Tracker) Record(method string, duration time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.cleanup(method)

	t.methodTimes[method] = append(t.methodTimes[method], execution{
		timestamp: time.Now(),
		duration:  duration,
	})
}

// GetUsage returns the total operating time for a method.
func (t *Tracker) GetUsage(method string) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.cleanup(method)

	var total time.Duration
	for _, exec := range t.methodTimes[method] {
		total += exec.duration
	}
	return total
}

// ShouldThrottle returns true if the method is approaching the limit.
func (t *Tracker) ShouldThrottle(method string) bool {
	return t.GetUsage(method).Seconds() >= t.threshold
}

// CanExecute returns true if there's enough operating time budget.
func (t *Tracker) CanExecute(method string, estimatedDuration time.Duration) bool {
	usage := t.GetUsage(method).Seconds()
	return usage+estimatedDuration.Seconds() < t.limit
}

// TimeUntilReset returns the time until the oldest entry expires.
func (t *Tracker) TimeUntilReset(method string) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()

	entries := t.methodTimes[method]
	if len(entries) == 0 {
		return 0
	}

	oldest := entries[0].timestamp
	resetTime := oldest.Add(t.window)
	remaining := time.Until(resetTime)
	if remaining < 0 {
		return 0
	}
	return remaining
}

func (t *Tracker) cleanup(method string) {
	cutoff := time.Now().Add(-t.window)
	entries := t.methodTimes[method]

	validFrom := 0
	for i, entry := range entries {
		if entry.timestamp.After(cutoff) {
			validFrom = i
			break
		}
		validFrom = i + 1
	}

	if validFrom > 0 {
		t.methodTimes[method] = entries[validFrom:]
	}
}

// Clear clears all tracking data.
func (t *Tracker) Clear() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.methodTimes = make(map[string][]execution)
}

// ClearMethod clears tracking data for a specific method.
func (t *Tracker) ClearMethod(method string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.methodTimes, method)
}
