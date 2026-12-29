package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

var ErrResponsesNotSupported = errors.New("provider does not support Responses API")

// ResponsesProvider is implemented by providers with a native /responses upstream.
type ResponsesProvider interface {
	Respond(ctx context.Context, req ResponseRequest) (*ResponseResult, error)
	RespondStream(ctx context.Context, req ResponseRequest) (*StreamResponse, error)
}

// ResponseRequest is the provider-layer Responses execution envelope.
type ResponseRequest struct {
	RequestID string
	TenantID  string
	RouteID   string

	Model      string
	Stream     bool
	APIKey     string
	BaseURL    string
	APIVersion string

	Instructions       string
	Input              json.RawMessage
	Tools              []ResponseTool
	ToolChoice         json.RawMessage
	Store              *bool
	PreviousResponseID string

	Params ResponseValidatedParams
}

type ResponseValidatedParams struct {
	MaxOutputTokens  *int
	Temperature      *float64
	TopP             *float64
	TopK             *int
	PresencePenalty  *float64
	FrequencyPenalty *float64
	Stop             []string
	ReasoningEffort  string
}

type ResponseTool struct {
	Type        string
	Name        string
	Description string
	Parameters  json.RawMessage
	Strict      *bool
}

type ResponseResult struct {
	RequestID    string
	ID           string
	Status       string
	Model        string
	Output       []ResponseOutputItem
	UsagePresent bool
	Usage        Usage
	CreatedAt    int64
}

type ResponseOutputItem struct {
	Type      string
	Role      string
	Content   []ResponseContentPart
	CallID    string
	Name      string
	Arguments string
}

type ResponseContentPart struct {
	Type string
	Text string
}

type ResponsesNotSupportedError struct {
	Provider string
}

func (e *ResponsesNotSupportedError) Error() string {
	return fmt.Sprintf("provider %q does not support Responses API; use POST /v1/chat/completions", e.Provider)
}

// ResponseLifecycleRequest carries credentials and IDs for response retrieve/delete.
type ResponseLifecycleRequest struct {
	RequestID  string
	ResponseID string
	APIKey     string
	BaseURL    string
	APIVersion string
}

// ResponseLifecycleProvider supports GET/DELETE on stored responses.
type ResponseLifecycleProvider interface {
	GetResponse(ctx context.Context, req ResponseLifecycleRequest) (*ResponseResult, error)
	DeleteResponse(ctx context.Context, req ResponseLifecycleRequest) error
}
