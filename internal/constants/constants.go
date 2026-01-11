// Package constants defines Bitrix24 API limits and configuration constants.
package constants

import "time"

// Rate limiting configuration for Cloud (*.bitrix24.ru)
const (
	CloudBucketSize = 50  // Maximum tokens in bucket
	CloudDrainRate  = 2.0 // Tokens per second
)

// Rate limiting configuration for Enterprise (on-premise)
const (
	EnterpriseBucketSize = 250 // Maximum tokens in bucket
	EnterpriseDrainRate  = 5.0 // Tokens per second
)

// Operating time limits
const (
	OperatingTimeLimit     = 480.0            // Max server time per method per window (seconds)
	OperatingTimeWindow    = 10 * time.Minute // Time window
	OperatingTimeThreshold = 400.0            // Throttle threshold (seconds)
)

// Retry configuration
const (
	MaxRetries             = 3
	BaseRetryDelay         = 1 * time.Second
	MaxRetryDelay          = 30 * time.Second
	RetryBackoffMultiplier = 2.0
)

// Circuit breaker configuration
const (
	CircuitBreakerThreshold        = 5
	CircuitBreakerTimeout          = 30 * time.Second
	CircuitBreakerHalfOpenRequests = 3
)

// HTTP client configuration
const (
	DefaultTimeout       = 30 * time.Second
	LongOperationTimeout = 5 * time.Minute
	BatchTimeout         = 2 * time.Minute
	MaxRateLimitWait     = 60 * time.Second
)

// Pagination
const (
	DefaultPageSize  = 50
	MaxPageSize      = 50
	TasksMaxPageSize = 200
)

// Batch limits
const (
	MaxBatchCommands = 50
	MaxBatchNesting  = 1
	BatchHaltOnError = false
)

// Webhook limits
const (
	WebhookMaxPayloadSize = 1024 * 1024 // 1 MB
	WebhookTimeout        = 10 * time.Second
	WebhookMaxRetries     = 3
)

// File upload limits
const (
	MaxFileSize = 100 * 1024 * 1024 // 100 MB
	ChunkSize   = 5 * 1024 * 1024   // 5 MB
)

// Token refresh
const (
	TokenRefreshURL       = "https://oauth.bitrix.info/oauth/token/"
	TokenExpirationBuffer = 300 // 5 minutes before expiration
	TokenRefreshTimeout   = 10 * time.Second
)

// API endpoints
const (
	CloudAPIBaseURLFormat  = "https://%s.bitrix24.ru/rest/"
	OnPremiseAPIPathFormat = "%d/%s/%s"
	OAuthAPIPathFormat     = "%s"
)
