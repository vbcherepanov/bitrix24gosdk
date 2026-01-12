package bitrix24gosdk

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vbcherepanov/bitrix24gosdk/internal/batch"
	"github.com/vbcherepanov/bitrix24gosdk/internal/circuit"
	"github.com/vbcherepanov/bitrix24gosdk/internal/constants"
	"github.com/vbcherepanov/bitrix24gosdk/internal/optime"
	"github.com/vbcherepanov/bitrix24gosdk/internal/pagination"
	"github.com/vbcherepanov/bitrix24gosdk/internal/throttle"
)

// AuthType defines the authentication type.
type AuthType int

const (
	AuthTypeOAuth   AuthType = iota // OAuth 2.0
	AuthTypeWebhook                 // Webhook URL
)

// Client is the main Bitrix24 API client.
type Client struct {
	mu sync.RWMutex

	// Configuration
	baseURL      string
	authType     AuthType
	accessToken  string
	refreshToken string
	clientID     string
	clientSecret string
	webhookURL   string
	userID       int
	isEnterprise bool
	timeout      time.Duration

	// Components
	httpClient *http.Client
	throttler  *throttle.Limiter
	breaker    *circuit.Breaker
	opTracker  *optime.Tracker
	logger     Logger

	// Token refresh
	onTokenRefresh func(accessToken, refreshToken string, expiresAt time.Time)
	tokenExpiresAt time.Time
}

// Response represents a Bitrix24 API response.
type Response struct {
	Result json.RawMessage `json:"result"`
	Time   *ResponseTime   `json:"time,omitempty"`
	Total  int             `json:"total,omitempty"`
	Next   int             `json:"next,omitempty"`
	Error  string          `json:"error,omitempty"`
	ErrorD string          `json:"error_description,omitempty"`
}

// ResponseTime contains timing information.
type ResponseTime struct {
	Start            float64 `json:"start"`
	Finish           float64 `json:"finish"`
	Duration         float64 `json:"duration"`
	Processing       float64 `json:"processing"`
	DateStart        string  `json:"date_start"`
	DateFinish       string  `json:"date_finish"`
	Operating        float64 `json:"operating"`
	OperatingResetAt int64   `json:"operating_reset_at"`
}

// Call makes an API call to Bitrix24.
func (c *Client) Call(ctx context.Context, method string, params map[string]any) (*Response, error) {
	return c.CallWithRetry(ctx, method, params, constants.MaxRetries)
}

// CallWithRetry makes an API call with custom retry count.
func (c *Client) CallWithRetry(ctx context.Context, method string, params map[string]any, maxRetries int) (*Response, error) {
	var lastErr error

	c.logger.Debug(ctx, "API call started", "method", method, "maxRetries", maxRetries)

	for attempt := 0; attempt <= maxRetries; attempt++ {
		if !c.breaker.Allow() {
			c.logger.Warn(ctx, "circuit breaker open", "method", method)
			return nil, ErrCircuitOpen
		}

		if err := c.throttler.Acquire(ctx); err != nil {
			c.logger.Warn(ctx, "rate limiter rejected", "method", method, "error", err)
			return nil, ErrRateLimitExceeded
		}

		if c.authType == AuthTypeOAuth && c.shouldRefreshToken() {
			c.logger.Debug(ctx, "token refresh needed")
			if err := c.RefreshAccessToken(ctx); err != nil {
				c.logger.Warn(ctx, "token refresh failed", "error", err)
			}
		}

		resp, err := c.doRequest(ctx, method, params)
		if err != nil {
			lastErr = err

			if IsRetryableError(err) && attempt < maxRetries {
				delay := c.calculateRetryDelay(attempt)
				c.logger.Debug(ctx, "retrying", "method", method, "attempt", attempt+1, "delay", delay)
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(delay):
					continue
				}
			}

			c.breaker.Failure()
			c.logger.Error(ctx, "API call failed", "method", method, "error", err)
			return nil, err
		}

		if resp.Time != nil && resp.Time.Operating > 0 {
			c.opTracker.Record(method, time.Duration(resp.Time.Operating*float64(time.Second)))
		}

		c.breaker.Success()
		c.logger.Debug(ctx, "API call succeeded", "method", method)
		return resp, nil
	}

	c.logger.Error(ctx, "max retries exceeded", "method", method)
	return nil, fmt.Errorf("%w: %v", ErrMaxRetriesExceeded, lastErr)
}

// doRequest performs the actual HTTP request.
func (c *Client) doRequest(ctx context.Context, method string, params map[string]any) (*Response, error) {
	reqURL := c.buildURL(method)

	body, err := c.buildRequestBody(params)
	if err != nil {
		return nil, fmt.Errorf("failed to build request body: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, body)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	if resp.StatusCode == http.StatusServiceUnavailable {
		apiErr := ParseAPIError(respBody, resp.StatusCode, method)
		return nil, apiErr
	}

	var response Response
	if err := json.Unmarshal(respBody, &response); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	if response.Error != "" {
		return nil, &APIError{
			Code:        ErrorCode(response.Error),
			Description: response.ErrorD,
			StatusCode:  resp.StatusCode,
			Method:      method,
		}
	}

	return &response, nil
}

func (c *Client) buildURL(method string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if c.authType == AuthTypeWebhook {
		return c.baseURL + method
	}

	return c.baseURL + method + "?auth=" + url.QueryEscape(c.accessToken)
}

func (c *Client) buildRequestBody(params map[string]any) (io.Reader, error) {
	if params == nil {
		return nil, nil
	}

	values := url.Values{}
	if err := encodeParams(values, "", params); err != nil {
		return nil, err
	}

	return strings.NewReader(values.Encode()), nil
}

func encodeParams(values url.Values, prefix string, params any) error {
	switch v := params.(type) {
	case map[string]any:
		for key, val := range v {
			newKey := key
			if prefix != "" {
				newKey = prefix + "[" + key + "]"
			}
			if err := encodeParams(values, newKey, val); err != nil {
				return err
			}
		}
	case []any:
		for i, val := range v {
			newKey := prefix + "[" + strconv.Itoa(i) + "]"
			if err := encodeParams(values, newKey, val); err != nil {
				return err
			}
		}
	case string:
		values.Set(prefix, v)
	case int:
		values.Set(prefix, strconv.Itoa(v))
	case int64:
		values.Set(prefix, strconv.FormatInt(v, 10))
	case float64:
		values.Set(prefix, strconv.FormatFloat(v, 'f', -1, 64))
	case bool:
		if v {
			values.Set(prefix, "1")
		} else {
			values.Set(prefix, "0")
		}
	case nil:
		// Skip
	default:
		jsonBytes, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("cannot encode parameter %s: %w", prefix, err)
		}
		values.Set(prefix, string(jsonBytes))
	}
	return nil
}

func (c *Client) shouldRefreshToken() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if c.refreshToken == "" || c.tokenExpiresAt.IsZero() {
		return false
	}

	return time.Until(c.tokenExpiresAt) < time.Duration(constants.TokenExpirationBuffer)*time.Second
}

// RefreshAccessToken refreshes the OAuth access token.
func (c *Client) RefreshAccessToken(ctx context.Context) error {
	c.logger.Info(ctx, "refreshing access token")

	c.mu.Lock()
	refreshToken := c.refreshToken
	clientID := c.clientID
	clientSecret := c.clientSecret
	c.mu.Unlock()

	if refreshToken == "" {
		c.logger.Error(ctx, "no refresh token")
		return ErrTokenRefreshFailed
	}

	values := url.Values{}
	values.Set("grant_type", "refresh_token")
	values.Set("client_id", clientID)
	values.Set("client_secret", clientSecret)
	values.Set("refresh_token", refreshToken)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, constants.TokenRefreshURL, strings.NewReader(values.Encode()))
	if err != nil {
		return fmt.Errorf("failed to create refresh request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{Timeout: constants.TokenRefreshTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("refresh request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read refresh response: %w", err)
	}

	var tokenResp struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		Error        string `json:"error"`
		ErrorDesc    string `json:"error_description"`
	}

	if err := json.Unmarshal(body, &tokenResp); err != nil {
		return fmt.Errorf("failed to parse refresh response: %w", err)
	}

	if tokenResp.Error != "" {
		return &APIError{
			Code:        ErrorCode(tokenResp.Error),
			Description: tokenResp.ErrorDesc,
		}
	}

	expiresAt := time.Now().Add(time.Duration(tokenResp.ExpiresIn) * time.Second)

	c.mu.Lock()
	c.accessToken = tokenResp.AccessToken
	c.refreshToken = tokenResp.RefreshToken
	c.tokenExpiresAt = expiresAt
	callback := c.onTokenRefresh
	c.mu.Unlock()

	if callback != nil {
		callback(tokenResp.AccessToken, tokenResp.RefreshToken, expiresAt)
	}

	c.logger.Info(ctx, "token refreshed", "expiresAt", expiresAt)
	return nil
}

func (c *Client) calculateRetryDelay(attempt int) time.Duration {
	delay := constants.BaseRetryDelay
	for i := 0; i < attempt; i++ {
		delay = time.Duration(float64(delay) * constants.RetryBackoffMultiplier)
		if delay > constants.MaxRetryDelay {
			delay = constants.MaxRetryDelay
			break
		}
	}
	return delay
}

// SetAccessToken updates the access token.
func (c *Client) SetAccessToken(token string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.accessToken = token
}

// SetRefreshToken updates the refresh token.
func (c *Client) SetRefreshToken(token string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refreshToken = token
}

// SetTokenExpiresAt sets the token expiration time.
func (c *Client) SetTokenExpiresAt(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tokenExpiresAt = t
}

// SetLogger sets the logger.
func (c *Client) SetLogger(logger Logger) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if logger == nil {
		logger = NopLogger{}
	}
	c.logger = logger
}

// Stats returns client statistics.
type Stats struct {
	ThrottlerTokens int
	CircuitBreaker  circuit.Stats
}

// GetStats returns current statistics.
func (c *Client) GetStats() Stats {
	return Stats{
		ThrottlerTokens: c.throttler.Available(),
		CircuitBreaker:  c.breaker.Stats(),
	}
}

// CallJSON makes an API call and unmarshals result.
func (c *Client) CallJSON(ctx context.Context, method string, params map[string]any, result any) error {
	resp, err := c.Call(ctx, method, params)
	if err != nil {
		return err
	}

	if result != nil && len(resp.Result) > 0 {
		if err := json.Unmarshal(resp.Result, result); err != nil {
			return fmt.Errorf("failed to unmarshal result: %w", err)
		}
	}

	return nil
}

// CallRaw makes an API call with raw JSON body.
func (c *Client) CallRaw(ctx context.Context, method string, jsonBody []byte) (*Response, error) {
	return c.CallRawWithRetry(ctx, method, jsonBody, constants.MaxRetries)
}

// CallRawWithRetry makes an API call with raw JSON body and custom retry count.
func (c *Client) CallRawWithRetry(ctx context.Context, method string, jsonBody []byte, maxRetries int) (*Response, error) {
	var lastErr error

	for attempt := 0; attempt <= maxRetries; attempt++ {
		if !c.breaker.Allow() {
			return nil, ErrCircuitOpen
		}

		if err := c.throttler.Acquire(ctx); err != nil {
			return nil, ErrRateLimitExceeded
		}

		resp, err := c.doRawRequest(ctx, method, jsonBody)
		if err != nil {
			lastErr = err

			if IsRetryableError(err) && attempt < maxRetries {
				delay := c.calculateRetryDelay(attempt)
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(delay):
					continue
				}
			}

			c.breaker.Failure()
			return nil, err
		}

		c.breaker.Success()
		return resp, nil
	}

	return nil, fmt.Errorf("%w: %v", ErrMaxRetriesExceeded, lastErr)
}

func (c *Client) doRawRequest(ctx context.Context, method string, jsonBody []byte) (*Response, error) {
	reqURL := c.buildURL(method)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, bytes.NewReader(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	if resp.StatusCode == http.StatusServiceUnavailable {
		apiErr := ParseAPIError(respBody, resp.StatusCode, method)
		return nil, apiErr
	}

	var response Response
	if err := json.Unmarshal(respBody, &response); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	if response.Error != "" {
		return nil, &APIError{
			Code:        ErrorCode(response.Error),
			Description: response.ErrorD,
			StatusCode:  resp.StatusCode,
			Method:      method,
		}
	}

	return &response, nil
}

// =============================================================================
// BATCH OPERATIONS
// =============================================================================

// BatchBuilder helps build batch requests.
type BatchBuilder = batch.Builder

// NewBatchBuilder creates a new batch builder.
func NewBatchBuilder() *BatchBuilder {
	return batch.NewBuilder()
}

// BatchResponse represents a batch response.
type BatchResponse = batch.Response

// Batch executes a batch request.
func (c *Client) Batch(ctx context.Context, builder *BatchBuilder) (*BatchResponse, error) {
	return batch.Execute(ctx, &batchCaller{c}, builder.Build())
}

// batchCaller adapts Client to batch.Caller interface.
type batchCaller struct{ c *Client }

func (bc *batchCaller) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, *batch.ResponseTime, error) {
	resp, err := bc.c.Call(ctx, method, params)
	if err != nil {
		return nil, nil, err
	}
	var rt *batch.ResponseTime
	if resp.Time != nil {
		rt = &batch.ResponseTime{
			Start:      resp.Time.Start,
			Finish:     resp.Time.Finish,
			Duration:   resp.Time.Duration,
			Processing: resp.Time.Processing,
			Operating:  resp.Time.Operating,
		}
	}
	return resp.Result, rt, nil
}

// =============================================================================
// PAGINATION
// =============================================================================

// ListParams represents common parameters for list methods.
type ListParams = pagination.ListParams

// PageResult represents a paginated result.
type PageResult[T any] = pagination.PageResult[T]

// ListIterator creates an iterator for a list method.
func ListIterator[T any](
	c *Client,
	method string,
	params *ListParams,
	parseFunc func(json.RawMessage) ([]T, error),
) *pagination.Iterator[T] {
	return pagination.NewIterator(&listCaller{c}, method, params, parseFunc)
}

// ListAll fetches all items from a list method.
func ListAll[T any](
	ctx context.Context,
	c *Client,
	method string,
	params *ListParams,
	parseFunc func(json.RawMessage) ([]T, error),
) ([]T, error) {
	return pagination.FetchAll(ctx, &listCaller{c}, method, params, parseFunc)
}

// FetchPage fetches a single page.
func FetchPage[T any](
	ctx context.Context,
	c *Client,
	method string,
	params *ListParams,
	parseFunc func(json.RawMessage) ([]T, error),
) (*PageResult[T], error) {
	return pagination.FetchPage(ctx, &listCaller{c}, method, params, parseFunc)
}

// listCaller adapts Client to pagination.Caller interface.
type listCaller struct{ c *Client }

func (lc *listCaller) CallList(ctx context.Context, method string, params map[string]any) (json.RawMessage, int, int, error) {
	resp, err := lc.c.Call(ctx, method, params)
	if err != nil {
		return nil, 0, 0, err
	}
	return resp.Result, resp.Total, resp.Next, nil
}

// ParseArrayResult parses array result.
func ParseArrayResult[T any](raw json.RawMessage) ([]T, error) {
	return pagination.ParseArrayResult[T](raw)
}

// ParseTasksResult parses tasks result.
func ParseTasksResult[T any](raw json.RawMessage) ([]T, error) {
	return pagination.ParseTasksResult[T](raw)
}
