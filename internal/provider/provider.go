package provider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
)

type Provider interface {
	Name() string
	SupportedModels() []string
	Complete(ctx context.Context, req CompletionRequest) (*CompletionResponse, error)
	Stream(ctx context.Context, req CompletionRequest) (*StreamResponse, error)
}

type CompletionRequest struct {
	RequestID string
	TenantID  string
	RouteID   string

	Model    string
	Messages []Message

	Tools             []Tool
	ToolChoice        []byte
	ParallelToolCalls *bool

	Params ValidatedParams

	APIKey     string
	BaseURL    string
	APIVersion string
}

type ValidatedParams struct {
	MaxTokens        *int
	Temperature      *float64
	TopP             *float64
	TopK             *int
	PresencePenalty  *float64
	FrequencyPenalty *float64
	Stop             []string
	ReasoningEffort  string
}

type Message struct {
	Role       string
	Content    string
	ToolCalls  []ToolCall
	ToolCallID string
	Name       string
}

type Tool struct {
	Type     string
	Function Function
}

type Function struct {
	Name        string
	Description string
	Parameters  []byte
}

type ToolCall struct {
	ID       string
	Type     string
	Function FunctionCall
}

type FunctionCall struct {
	Name      string
	Arguments string
}

type CompletionResponse struct {
	RequestID    string
	Model        string
	Content      string
	ToolCalls    []ToolCall
	StopReason   string
	Usage        Usage
	UsagePresent bool
}

type Usage struct {
	InputTokens  int
	OutputTokens int
	TotalTokens  int
}

type StreamResponse struct {
	Body     io.ReadCloser
	Header   http.Header
	Provider string
	Model    string
}

var ErrStreamNotImplemented = errors.New("streaming not yet implemented")

type ProviderError struct {
	Provider   string
	StatusCode int
	Message    string
}

func (e *ProviderError) Error() string {
	return fmt.Sprintf("provider %q returned %d: %s", e.Provider, e.StatusCode, e.Message)
}
