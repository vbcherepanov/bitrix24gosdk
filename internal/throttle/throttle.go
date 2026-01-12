// Package throttle implements rate limiting using leaky bucket algorithm.
package throttle

import (
	"context"
	"errors"
	"sync"
	"time"
)

// ErrRateLimitExceeded is returned when rate limit is exceeded.
var ErrRateLimitExceeded = errors.New("rate limit exceeded")

// Config holds rate limiter configuration.
type Config struct {
	BucketSize  int           // Maximum tokens in bucket
	DrainRate   float64       // Tokens restored per second
	MaxWaitTime time.Duration // Maximum wait time
}

// Limiter implements leaky bucket algorithm for API rate limiting.
type Limiter struct {
	mu sync.Mutex

	bucketSize int
	drainRate  float64
	maxWait    time.Duration

	tokens     float64
	lastUpdate time.Time
}

// New creates a new rate limiter with the given config.
func New(cfg Config) *Limiter {
	return &Limiter{
		bucketSize: cfg.BucketSize,
		drainRate:  cfg.DrainRate,
		maxWait:    cfg.MaxWaitTime,
		tokens:     float64(cfg.BucketSize),
		lastUpdate: time.Now(),
	}
}

// Acquire waits until a token is available or context is cancelled.
func (l *Limiter) Acquire(ctx context.Context) error {
	return l.AcquireN(ctx, 1)
}

// AcquireN waits until n tokens are available.
func (l *Limiter) AcquireN(ctx context.Context, n int) error {
	l.mu.Lock()

	l.refill()

	needed := float64(n)
	if l.tokens >= needed {
		l.tokens -= needed
		l.mu.Unlock()
		return nil
	}

	deficit := needed - l.tokens
	waitDuration := time.Duration(deficit/l.drainRate*1000) * time.Millisecond

	if waitDuration > l.maxWait {
		l.mu.Unlock()
		return ErrRateLimitExceeded
	}

	l.mu.Unlock()

	timer := time.NewTimer(waitDuration)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		l.mu.Lock()
		l.refill()
		if l.tokens >= needed {
			l.tokens -= needed
			l.mu.Unlock()
			return nil
		}
		l.mu.Unlock()
		return ErrRateLimitExceeded
	}
}

// TryAcquire attempts to acquire a token without waiting.
func (l *Limiter) TryAcquire() bool {
	return l.TryAcquireN(1)
}

// TryAcquireN attempts to acquire n tokens without waiting.
func (l *Limiter) TryAcquireN(n int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.refill()

	needed := float64(n)
	if l.tokens >= needed {
		l.tokens -= needed
		return true
	}
	return false
}

// Available returns the current number of available tokens.
func (l *Limiter) Available() int {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.refill()
	return int(l.tokens)
}

// WaitTime returns estimated wait time for n tokens.
func (l *Limiter) WaitTime(n int) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.refill()

	needed := float64(n)
	if l.tokens >= needed {
		return 0
	}

	deficit := needed - l.tokens
	return time.Duration(deficit/l.drainRate*1000) * time.Millisecond
}

func (l *Limiter) refill() {
	now := time.Now()
	elapsed := now.Sub(l.lastUpdate).Seconds()
	l.lastUpdate = now

	l.tokens += elapsed * l.drainRate

	if l.tokens > float64(l.bucketSize) {
		l.tokens = float64(l.bucketSize)
	}
}

// Reset resets the limiter to full capacity.
func (l *Limiter) Reset() {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.tokens = float64(l.bucketSize)
	l.lastUpdate = time.Now()
}

// SetTokens sets the current token count.
func (l *Limiter) SetTokens(n int) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.tokens = float64(n)
	if l.tokens > float64(l.bucketSize) {
		l.tokens = float64(l.bucketSize)
	}
	l.lastUpdate = time.Now()
}
