package bitrix24gosdk

import (
	"net/http"
	"time"

	"github.com/vbcherepanov/bitrix24gosdk/internal/circuit"
	"github.com/vbcherepanov/bitrix24gosdk/internal/constants"
	"github.com/vbcherepanov/bitrix24gosdk/internal/optime"
	"github.com/vbcherepanov/bitrix24gosdk/internal/throttle"
)

// Option configures a Client.
type Option func(*Client)

// =============================================================================
// AUTHENTICATION OPTIONS
// =============================================================================

// WithWebhook configures webhook authentication.
func WithWebhook(webhookURL string) Option {
	return func(c *Client) {
		c.webhookURL = webhookURL
		c.baseURL = webhookURL
		c.authType = AuthTypeWebhook
	}
}

// WithOAuth configures OAuth authentication.
// domain should be the full portal name (e.g., "mycompany" for mycompany.bitrix24.ru)
// For non-.ru domains, use WithOAuthFull instead.
func WithOAuth(domain, accessToken string) Option {
	return func(c *Client) {
		c.baseURL = "https://" + domain + ".bitrix24.ru/rest/"
		c.accessToken = accessToken
		c.authType = AuthTypeOAuth
	}
}

// WithOAuthFull configures OAuth authentication with full domain.
// portalDomain should be the complete domain (e.g., "mycompany.bitrix24.com")
func WithOAuthFull(portalDomain, accessToken string) Option {
	return func(c *Client) {
		c.baseURL = "https://" + portalDomain + "/rest/"
		c.accessToken = accessToken
		c.authType = AuthTypeOAuth
	}
}

// WithOAuthCredentials sets OAuth credentials for token refresh.
func WithOAuthCredentials(clientID, clientSecret, refreshToken string) Option {
	return func(c *Client) {
		c.clientID = clientID
		c.clientSecret = clientSecret
		c.refreshToken = refreshToken
	}
}

// WithOnPremise configures on-premise installation.
func WithOnPremise(baseURL, accessToken string) Option {
	return func(c *Client) {
		c.baseURL = baseURL
		c.accessToken = accessToken
		c.authType = AuthTypeOAuth
	}
}

// =============================================================================
// COMPONENT OPTIONS
// =============================================================================

// WithLogger sets a custom logger.
func WithLogger(logger Logger) Option {
	return func(c *Client) {
		if logger != nil {
			c.logger = logger
		}
	}
}

// WithHTTPClient sets a custom HTTP client.
func WithHTTPClient(httpClient *http.Client) Option {
	return func(c *Client) {
		if httpClient != nil {
			c.httpClient = httpClient
		}
	}
}

// =============================================================================
// BEHAVIOR OPTIONS
// =============================================================================

// WithTimeout sets the HTTP request timeout.
func WithTimeout(timeout time.Duration) Option {
	return func(c *Client) {
		c.timeout = timeout
		if c.httpClient != nil {
			c.httpClient.Timeout = timeout
		}
	}
}

// WithEnterprise marks as enterprise installation (higher rate limits).
func WithEnterprise() Option {
	return func(c *Client) {
		c.isEnterprise = true
		c.throttler = throttle.New(throttle.Config{
			BucketSize:  constants.EnterpriseBucketSize,
			DrainRate:   constants.EnterpriseDrainRate,
			MaxWaitTime: constants.MaxRateLimitWait,
		})
	}
}

// WithTokenRefreshCallback sets callback for token refresh.
func WithTokenRefreshCallback(callback func(accessToken, refreshToken string, expiresAt time.Time)) Option {
	return func(c *Client) {
		c.onTokenRefresh = callback
	}
}

// WithTokenExpiration sets the token expiration time.
func WithTokenExpiration(expiresAt time.Time) Option {
	return func(c *Client) {
		c.tokenExpiresAt = expiresAt
	}
}

// =============================================================================
// CONSTRUCTOR
// =============================================================================

// New creates a new Bitrix24 client.
func New(opts ...Option) (*Client, error) {
	c := &Client{
		timeout: constants.DefaultTimeout,
		logger:  NopLogger{},
		throttler: throttle.New(throttle.Config{
			BucketSize:  constants.CloudBucketSize,
			DrainRate:   constants.CloudDrainRate,
			MaxWaitTime: constants.MaxRateLimitWait,
		}),
		breaker: circuit.New(circuit.Config{
			Threshold:        constants.CircuitBreakerThreshold,
			Timeout:          constants.CircuitBreakerTimeout,
			HalfOpenRequests: constants.CircuitBreakerHalfOpenRequests,
		}),
		opTracker: optime.New(optime.Config{
			Limit:     constants.OperatingTimeLimit,
			Window:    constants.OperatingTimeWindow,
			Threshold: constants.OperatingTimeThreshold,
		}),
		httpClient: &http.Client{
			Timeout: constants.DefaultTimeout,
		},
	}

	for _, opt := range opts {
		opt(c)
	}

	if c.webhookURL == "" && c.accessToken == "" {
		return nil, ErrInvalidCredentials
	}

	return c, nil
}
