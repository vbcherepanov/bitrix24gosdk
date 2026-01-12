// Package batch provides batch request functionality for Bitrix24 API.
package batch

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/vbcherepanov/bitrix24gosdk/internal/constants"
)

// Response represents a batch response from Bitrix24.
type Response struct {
	Results      map[string]json.RawMessage `json:"result"`
	ResultErrors map[string]*Error          `json:"result_error,omitempty"`
	ResultTotal  map[string]int             `json:"result_total,omitempty"`
	ResultNext   map[string]int             `json:"result_next,omitempty"`
	ResultTime   map[string]*ResponseTime   `json:"result_time,omitempty"`
	Time         *ResponseTime              `json:"time,omitempty"`
}

// ResponseTime contains timing information.
type ResponseTime struct {
	Start      float64 `json:"start"`
	Finish     float64 `json:"finish"`
	Duration   float64 `json:"duration"`
	Processing float64 `json:"processing"`
	Operating  float64 `json:"operating"`
}

// Error represents an API error in batch response.
type Error struct {
	Code        string `json:"error"`
	Description string `json:"error_description"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Description)
}

// Command represents a single command in a batch request.
type Command struct {
	Method string         `json:"method"`
	Params map[string]any `json:"params,omitempty"`
}

// Request represents a batch request.
type Request struct {
	HaltOnError bool               `json:"halt"`
	Commands    map[string]Command `json:"-"`
}

// Builder helps build batch requests.
type Builder struct {
	commands    map[string]Command
	haltOnError bool
	counter     int
}

// NewBuilder creates a new batch builder.
func NewBuilder() *Builder {
	return &Builder{
		commands:    make(map[string]Command),
		haltOnError: constants.BatchHaltOnError,
	}
}

// SetHaltOnError sets whether to halt on first error.
func (b *Builder) SetHaltOnError(halt bool) *Builder {
	b.haltOnError = halt
	return b
}

// Add adds a command with auto-generated ID.
func (b *Builder) Add(method string, params map[string]any) string {
	id := fmt.Sprintf("cmd%d", b.counter)
	b.counter++
	b.commands[id] = Command{Method: method, Params: params}
	return id
}

// AddWithID adds a command with a specific ID.
func (b *Builder) AddWithID(id, method string, params map[string]any) *Builder {
	b.commands[id] = Command{Method: method, Params: params}
	return b
}

// Count returns the number of commands.
func (b *Builder) Count() int {
	return len(b.commands)
}

// IsFull returns true if at maximum capacity.
func (b *Builder) IsFull() bool {
	return len(b.commands) >= constants.MaxBatchCommands
}

// CanAdd returns true if more commands can be added.
func (b *Builder) CanAdd() bool {
	return len(b.commands) < constants.MaxBatchCommands
}

// Clear removes all commands.
func (b *Builder) Clear() *Builder {
	b.commands = make(map[string]Command)
	b.counter = 0
	return b
}

// Build returns the batch request.
func (b *Builder) Build() *Request {
	return &Request{
		HaltOnError: b.haltOnError,
		Commands:    b.commands,
	}
}

// GetCommands returns a copy of commands.
func (b *Builder) GetCommands() map[string]Command {
	result := make(map[string]Command, len(b.commands))
	for k, v := range b.commands {
		result[k] = v
	}
	return result
}

// Caller is the interface for making API calls.
type Caller interface {
	Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, *ResponseTime, error)
}

// Execute executes a batch request.
func Execute(ctx context.Context, caller Caller, req *Request) (*Response, error) {
	if len(req.Commands) == 0 {
		return &Response{Results: make(map[string]json.RawMessage)}, nil
	}

	if len(req.Commands) > constants.MaxBatchCommands {
		return nil, fmt.Errorf("batch request exceeds maximum commands (%d)", constants.MaxBatchCommands)
	}

	params := make(map[string]any)
	params["halt"] = req.HaltOnError

	cmd := make(map[string]any)
	for id, command := range req.Commands {
		if command.Params != nil {
			cmd[id] = fmt.Sprintf("%s?%s", command.Method, encodeParams(command.Params))
		} else {
			cmd[id] = command.Method
		}
	}
	params["cmd"] = cmd

	result, respTime, err := caller.Call(ctx, "batch", params)
	if err != nil {
		return nil, err
	}

	var batchResp Response
	if err := json.Unmarshal(result, &batchResp); err != nil {
		return nil, fmt.Errorf("failed to parse batch response: %w", err)
	}
	batchResp.Time = respTime

	return &batchResp, nil
}

// ExecuteAll executes commands in batches, handling more than MaxBatchCommands.
func ExecuteAll(ctx context.Context, caller Caller, commands map[string]Command, haltOnError bool) (map[string]json.RawMessage, error) {
	results := make(map[string]json.RawMessage)
	chunks := splitCommands(commands)

	for _, chunk := range chunks {
		req := &Request{HaltOnError: haltOnError, Commands: chunk}
		resp, err := Execute(ctx, caller, req)
		if err != nil {
			return results, err
		}

		for id, result := range resp.Results {
			results[id] = result
		}

		if haltOnError && len(resp.ResultErrors) > 0 {
			for id, apiErr := range resp.ResultErrors {
				return results, fmt.Errorf("batch command %s failed: %w", id, apiErr)
			}
		}
	}

	return results, nil
}

func splitCommands(commands map[string]Command) []map[string]Command {
	if len(commands) <= constants.MaxBatchCommands {
		return []map[string]Command{commands}
	}

	var chunks []map[string]Command
	chunk := make(map[string]Command)
	count := 0

	for id, cmd := range commands {
		chunk[id] = cmd
		count++

		if count >= constants.MaxBatchCommands {
			chunks = append(chunks, chunk)
			chunk = make(map[string]Command)
			count = 0
		}
	}

	if len(chunk) > 0 {
		chunks = append(chunks, chunk)
	}

	return chunks
}

func encodeParams(params map[string]any) string {
	if params == nil {
		return ""
	}

	result := ""
	for key, val := range params {
		if result != "" {
			result += "&"
		}
		result += encodeParam(key, val)
	}
	return result
}

func encodeParam(key string, val any) string {
	switch v := val.(type) {
	case string:
		return url.QueryEscape(key) + "=" + url.QueryEscape(v)
	case int:
		return url.QueryEscape(key) + "=" + fmt.Sprintf("%d", v)
	case int64:
		return url.QueryEscape(key) + "=" + fmt.Sprintf("%d", v)
	case float64:
		return url.QueryEscape(key) + "=" + fmt.Sprintf("%g", v)
	case bool:
		if v {
			return url.QueryEscape(key) + "=1"
		}
		return url.QueryEscape(key) + "=0"
	case map[string]any:
		result := ""
		for k, vv := range v {
			if result != "" {
				result += "&"
			}
			result += encodeParam(fmt.Sprintf("%s[%s]", key, k), vv)
		}
		return result
	case []any:
		result := ""
		for i, vv := range v {
			if result != "" {
				result += "&"
			}
			result += encodeParam(fmt.Sprintf("%s[%d]", key, i), vv)
		}
		return result
	default:
		jsonBytes, _ := json.Marshal(v)
		return url.QueryEscape(key) + "=" + url.QueryEscape(string(jsonBytes))
	}
}

// GetResult extracts and unmarshals a specific result.
func (r *Response) GetResult(id string, dest any) error {
	raw, ok := r.Results[id]
	if !ok {
		return fmt.Errorf("result %s not found", id)
	}

	if err := json.Unmarshal(raw, dest); err != nil {
		return fmt.Errorf("failed to unmarshal result %s: %w", id, err)
	}

	return nil
}

// GetError returns the error for a specific command.
func (r *Response) GetError(id string) *Error {
	if r.ResultErrors == nil {
		return nil
	}
	return r.ResultErrors[id]
}

// HasErrors returns true if any command had an error.
func (r *Response) HasErrors() bool {
	return len(r.ResultErrors) > 0
}

// GetTotal returns the total count for a command's result.
func (r *Response) GetTotal(id string) int {
	if r.ResultTotal == nil {
		return 0
	}
	return r.ResultTotal[id]
}

// GetNext returns the next offset for a command's result.
func (r *Response) GetNext(id string) int {
	if r.ResultNext == nil {
		return 0
	}
	return r.ResultNext[id]
}

// HasMore returns true if the command has more results.
func (r *Response) HasMore(id string) bool {
	return r.GetNext(id) > 0
}
