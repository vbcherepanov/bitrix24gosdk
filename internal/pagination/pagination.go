// Package pagination provides pagination helpers for Bitrix24 API.
package pagination

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/vbcherepanov/bitrix24gosdk/internal/constants"
)

// ListParams represents common parameters for list methods.
type ListParams struct {
	Filter map[string]any    `json:"filter,omitempty"`
	Select []string          `json:"select,omitempty"`
	Order  map[string]string `json:"order,omitempty"`
	Start  int               `json:"start,omitempty"`
	Limit  int               `json:"limit,omitempty"`
}

// ToMap converts ListParams to a map for API call.
func (p *ListParams) ToMap() map[string]any {
	result := make(map[string]any)

	if len(p.Filter) > 0 {
		result["filter"] = p.Filter
	}

	if len(p.Select) > 0 {
		result["select"] = p.Select
	}

	if len(p.Order) > 0 {
		result["order"] = p.Order
	}

	if p.Start > 0 {
		result["start"] = p.Start
	}

	if p.Limit > 0 {
		result["limit"] = p.Limit
	}

	return result
}

// PageResult represents a paginated result.
type PageResult[T any] struct {
	Items   []T
	Total   int
	Next    int
	HasMore bool
}

// Caller is the interface for making API calls.
type Caller interface {
	CallList(ctx context.Context, method string, params map[string]any) (json.RawMessage, int, int, error)
}

// Iterator allows iterating through paginated results.
type Iterator[T any] struct {
	caller     Caller
	method     string
	params     *ListParams
	parseFunc  func(json.RawMessage) ([]T, error)
	current    []T
	index      int
	next       int
	total      int
	done       bool
	err        error
	fetchedAll bool
}

// NewIterator creates an iterator for a list method.
func NewIterator[T any](
	caller Caller,
	method string,
	params *ListParams,
	parseFunc func(json.RawMessage) ([]T, error),
) *Iterator[T] {
	if params == nil {
		params = &ListParams{}
	}
	if params.Limit == 0 {
		params.Limit = constants.DefaultPageSize
	}

	return &Iterator[T]{
		caller:    caller,
		method:    method,
		params:    params,
		parseFunc: parseFunc,
	}
}

// Next returns the next item, or false if iteration is complete.
func (it *Iterator[T]) Next(ctx context.Context) bool {
	if it.done || it.err != nil {
		return false
	}

	if it.index < len(it.current) {
		it.index++
		return true
	}

	if it.fetchedAll || (it.next == 0 && len(it.current) > 0) {
		it.done = true
		return false
	}

	it.params.Start = it.next
	params := it.params.ToMap()

	result, total, next, err := it.caller.CallList(ctx, it.method, params)
	if err != nil {
		it.err = err
		return false
	}

	items, err := it.parseFunc(result)
	if err != nil {
		it.err = err
		return false
	}

	it.current = items
	it.index = 0
	it.total = total
	it.next = next

	if len(items) == 0 || next == 0 {
		it.fetchedAll = true
	}

	if len(items) > 0 {
		it.index = 1
		return true
	}

	it.done = true
	return false
}

// Item returns the current item.
func (it *Iterator[T]) Item() T {
	if it.index > 0 && it.index <= len(it.current) {
		return it.current[it.index-1]
	}
	var zero T
	return zero
}

// Err returns any error that occurred.
func (it *Iterator[T]) Err() error {
	return it.err
}

// Total returns the total count.
func (it *Iterator[T]) Total() int {
	return it.total
}

// Collect fetches all items and returns them as a slice.
func (it *Iterator[T]) Collect(ctx context.Context) ([]T, error) {
	var result []T

	for it.Next(ctx) {
		result = append(result, it.Item())
	}

	if it.err != nil {
		return result, it.err
	}

	return result, nil
}

// FetchAll fetches all items from a list method.
func FetchAll[T any](
	ctx context.Context,
	caller Caller,
	method string,
	params *ListParams,
	parseFunc func(json.RawMessage) ([]T, error),
) ([]T, error) {
	it := NewIterator(caller, method, params, parseFunc)
	return it.Collect(ctx)
}

// FetchPage fetches a single page from a list method.
func FetchPage[T any](
	ctx context.Context,
	caller Caller,
	method string,
	params *ListParams,
	parseFunc func(json.RawMessage) ([]T, error),
) (*PageResult[T], error) {
	if params == nil {
		params = &ListParams{}
	}
	if params.Limit == 0 {
		params.Limit = constants.DefaultPageSize
	}

	result, total, next, err := caller.CallList(ctx, method, params.ToMap())
	if err != nil {
		return nil, err
	}

	items, err := parseFunc(result)
	if err != nil {
		return nil, err
	}

	return &PageResult[T]{
		Items:   items,
		Total:   total,
		Next:    next,
		HasMore: next > 0,
	}, nil
}

// KeysetParams for keyset pagination (>ID filter).
type KeysetParams struct {
	Filter    map[string]any `json:"filter,omitempty"`
	Select    []string       `json:"select,omitempty"`
	SortField string         `json:"sort_field,omitempty"`
	SortDir   string         `json:"sort_dir,omitempty"`
	Limit     int            `json:"limit,omitempty"`
	LastID    int            `json:"last_id,omitempty"`
}

// ToMap converts KeysetParams to a map.
func (p *KeysetParams) ToMap() map[string]any {
	result := make(map[string]any)

	filter := make(map[string]any)
	for k, v := range p.Filter {
		filter[k] = v
	}

	if p.LastID > 0 {
		filter[">ID"] = p.LastID
	}

	if len(filter) > 0 {
		result["filter"] = filter
	}

	if len(p.Select) > 0 {
		result["select"] = p.Select
	}

	sortField := p.SortField
	if sortField == "" {
		sortField = "ID"
	}
	sortDir := p.SortDir
	if sortDir == "" {
		sortDir = "asc"
	}
	result["order"] = map[string]string{sortField: sortDir}

	if p.Limit > 0 {
		result["limit"] = p.Limit
	}

	return result
}

// KeysetIterator for ID-based pagination.
type KeysetIterator[T any] struct {
	caller    Caller
	method    string
	params    *KeysetParams
	parseFunc func(json.RawMessage) ([]T, error)
	getIDFunc func(T) int
	current   []T
	index     int
	done      bool
	err       error
}

// NewKeysetIterator creates an iterator using keyset pagination.
func NewKeysetIterator[T any](
	caller Caller,
	method string,
	params *KeysetParams,
	parseFunc func(json.RawMessage) ([]T, error),
	getIDFunc func(T) int,
) *KeysetIterator[T] {
	if params == nil {
		params = &KeysetParams{}
	}
	if params.Limit == 0 {
		params.Limit = constants.DefaultPageSize
	}

	return &KeysetIterator[T]{
		caller:    caller,
		method:    method,
		params:    params,
		parseFunc: parseFunc,
		getIDFunc: getIDFunc,
	}
}

// Next returns the next item.
func (it *KeysetIterator[T]) Next(ctx context.Context) bool {
	if it.done || it.err != nil {
		return false
	}

	if it.index < len(it.current) {
		it.index++
		return true
	}

	result, _, _, err := it.caller.CallList(ctx, it.method, it.params.ToMap())
	if err != nil {
		it.err = err
		return false
	}

	items, err := it.parseFunc(result)
	if err != nil {
		it.err = err
		return false
	}

	if len(items) == 0 {
		it.done = true
		return false
	}

	it.current = items
	it.index = 0

	lastItem := items[len(items)-1]
	it.params.LastID = it.getIDFunc(lastItem)

	if len(items) < it.params.Limit {
		it.done = true
	}

	it.index = 1
	return true
}

// Item returns the current item.
func (it *KeysetIterator[T]) Item() T {
	if it.index > 0 && it.index <= len(it.current) {
		return it.current[it.index-1]
	}
	var zero T
	return zero
}

// Err returns any error.
func (it *KeysetIterator[T]) Err() error {
	return it.err
}

// Collect fetches all items.
func (it *KeysetIterator[T]) Collect(ctx context.Context) ([]T, error) {
	var result []T

	for it.Next(ctx) {
		result = append(result, it.Item())
	}

	if it.err != nil {
		return result, it.err
	}

	return result, nil
}

// ParseArrayResult parses array result.
func ParseArrayResult[T any](raw json.RawMessage) ([]T, error) {
	var items []T
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("failed to parse array: %w", err)
	}
	return items, nil
}

// ParseTasksResult parses tasks result (nested in "tasks" field).
func ParseTasksResult[T any](raw json.RawMessage) ([]T, error) {
	var wrapper struct {
		Tasks []T `json:"tasks"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return ParseArrayResult[T](raw)
	}
	return wrapper.Tasks, nil
}
