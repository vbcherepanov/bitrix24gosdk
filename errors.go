package bitrix24gosdk

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Common errors.
var (
	ErrRateLimitExceeded    = errors.New("rate limit exceeded")
	ErrOperationTimeLimit   = errors.New("operation time limit exceeded")
	ErrCircuitOpen          = errors.New("circuit breaker is open")
	ErrTokenExpired         = errors.New("access token expired")
	ErrTokenRefreshFailed   = errors.New("failed to refresh access token")
	ErrInvalidResponse      = errors.New("invalid response from Bitrix24")
	ErrRequestTimeout       = errors.New("request timeout")
	ErrMaxRetriesExceeded   = errors.New("maximum retries exceeded")
	ErrBatchTooLarge        = errors.New("batch request exceeds maximum commands")
	ErrClientNotInitialized = errors.New("client not initialized")
	ErrInvalidCredentials   = errors.New("invalid credentials")
	ErrAccessDenied         = errors.New("access denied")
	ErrNotFound             = errors.New("entity not found")
)

// ErrorCode represents Bitrix24 API error codes.
type ErrorCode string

// Common error codes.
const (
	// Rate limiting
	ErrCodeQueryLimitExceeded ErrorCode = "QUERY_LIMIT_EXCEEDED"
	ErrCodeOperationTimeLimit ErrorCode = "OPERATION_TIME_LIMIT"
	ErrCodeMethodNotAllowed   ErrorCode = "METHOD_NOT_ALLOWED"
	ErrCodeRestAPIDisabled    ErrorCode = "REST_API_DISABLED"

	// Authentication
	ErrCodeExpiredToken       ErrorCode = "expired_token"
	ErrCodeInvalidToken       ErrorCode = "invalid_token"
	ErrCodeInvalidGrant       ErrorCode = "invalid_grant"
	ErrCodeNoAuthToken        ErrorCode = "NO_AUTH_TOKEN"
	ErrCodeInvalidCredentials ErrorCode = "INVALID_CREDENTIALS"
	ErrCodeAccessDenied       ErrorCode = "ACCESS_DENIED"

	// Request errors
	ErrCodeInvalidRequest    ErrorCode = "INVALID_REQUEST"
	ErrCodeRequiredParameter ErrorCode = "REQUIRED_PARAMETER_MISSING"
	ErrCodeInvalidParameter  ErrorCode = "INVALID_PARAMETER"
	ErrCodeNotFound          ErrorCode = "NOT_FOUND"
	ErrCodeEntityNotFound    ErrorCode = "ERROR_NOT_FOUND"
	ErrCodeEntityExists      ErrorCode = "ERROR_ENTITY_EXISTS"

	// Server errors
	ErrCodeInternalError      ErrorCode = "INTERNAL_ERROR"
	ErrCodeServiceUnavailable ErrorCode = "SERVICE_UNAVAILABLE"
	ErrCodeMaintenanceMode    ErrorCode = "MAINTENANCE_MODE"
)

// IsRetryable returns true if the error code indicates a retryable error.
func (c ErrorCode) IsRetryable() bool {
	switch c {
	case ErrCodeQueryLimitExceeded,
		ErrCodeOperationTimeLimit,
		ErrCodeServiceUnavailable,
		ErrCodeMaintenanceMode:
		return true
	default:
		return false
	}
}

// IsAuthError returns true if the error code indicates an authentication error.
func (c ErrorCode) IsAuthError() bool {
	switch c {
	case ErrCodeExpiredToken,
		ErrCodeInvalidToken,
		ErrCodeInvalidGrant,
		ErrCodeNoAuthToken,
		ErrCodeInvalidCredentials,
		ErrCodeAccessDenied:
		return true
	default:
		return false
	}
}

// APIError represents an error returned by Bitrix24 API.
type APIError struct {
	Code        ErrorCode `json:"error"`
	Description string    `json:"error_description"`
	StatusCode  int       `json:"-"`
	Method      string    `json:"-"`
	RequestID   string    `json:"-"`
}

// Error implements the error interface.
func (e *APIError) Error() string {
	if e.Method != "" {
		return fmt.Sprintf("bitrix24 api error [%s] %s: %s", e.Method, e.Code, e.Description)
	}
	return fmt.Sprintf("bitrix24 api error %s: %s", e.Code, e.Description)
}

// Is checks if the error matches the target.
func (e *APIError) Is(target error) bool {
	switch target {
	case ErrRateLimitExceeded:
		return e.Code == ErrCodeQueryLimitExceeded
	case ErrOperationTimeLimit:
		return e.Code == ErrCodeOperationTimeLimit
	case ErrTokenExpired:
		return e.Code == ErrCodeExpiredToken || e.Code == ErrCodeInvalidToken
	case ErrInvalidCredentials:
		return e.Code == ErrCodeInvalidCredentials || e.Code == ErrCodeInvalidGrant
	case ErrAccessDenied:
		return e.Code == ErrCodeAccessDenied
	case ErrNotFound:
		return e.Code == ErrCodeNotFound || e.Code == ErrCodeEntityNotFound
	}
	return false
}

// IsRetryable returns true if the error can be retried.
func (e *APIError) IsRetryable() bool {
	return e.Code.IsRetryable()
}

// IsAuthError returns true if the error is authentication related.
func (e *APIError) IsAuthError() bool {
	return e.Code.IsAuthError()
}

// ParseAPIError parses error from Bitrix24 API response.
func ParseAPIError(body []byte, statusCode int, method string) *APIError {
	var apiErr APIError
	if err := json.Unmarshal(body, &apiErr); err != nil {
		return &APIError{
			Code:        ErrorCode("PARSE_ERROR"),
			Description: string(body),
			StatusCode:  statusCode,
			Method:      method,
		}
	}
	apiErr.StatusCode = statusCode
	apiErr.Method = method
	return &apiErr
}

// NewAPIError creates a new API error.
func NewAPIError(code ErrorCode, description string) *APIError {
	return &APIError{
		Code:        code,
		Description: description,
	}
}

// WrapError wraps an error with additional context.
func WrapError(err error, method string) error {
	if err == nil {
		return nil
	}
	if apiErr, ok := err.(*APIError); ok {
		apiErr.Method = method
		return apiErr
	}
	return fmt.Errorf("%s: %w", method, err)
}

// IsRateLimitError checks if error is rate limit related.
func IsRateLimitError(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Code == ErrCodeQueryLimitExceeded
	}
	return errors.Is(err, ErrRateLimitExceeded)
}

// IsOperationTimeLimitError checks if error is operation time limit related.
func IsOperationTimeLimitError(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Code == ErrCodeOperationTimeLimit
	}
	return errors.Is(err, ErrOperationTimeLimit)
}

// IsTokenExpiredError checks if error is token expiration related.
func IsTokenExpiredError(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.IsAuthError()
	}
	return errors.Is(err, ErrTokenExpired)
}

// IsRetryableError checks if error can be retried.
func IsRetryableError(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.IsRetryable()
	}
	return false
}
