package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/agent-smith/internal/httpx"
	"github.com/agent-smith/internal/provider"
)

const (
	providerName   = "openai"
	defaultBaseURL = "https://api.openai.com/v1"
)

type Provider struct {
	http        httpx.Doer
	retryPolicy httpx.RetryPolicy
}

type Option func(*Provider)

func WithRetryPolicy(policy httpx.RetryPolicy) Option {
	return func(provider *Provider) {
		if policy != nil {
			provider.retryPolicy = policy
		}
	}
}

func New(httpClient httpx.Doer, opts ...Option) *Provider {
	if httpClient == nil {
		httpClient = httpx.New()
	}
	p := &Provider{
		http:        httpClient,
		retryPolicy: httpx.NoRetry(),
	}
	for _, opt := range opts {
		opt(p)
	}
	return p
}

func (p *Provider) Name() string { return providerName }

func (p *Provider) SupportedModels() []string {
	return []string{
		"gpt-4o", "gpt-4o-mini",
		"gpt-4-turbo", "gpt-3.5-turbo",
		"o1", "o1-mini", "o3", "o3-mini",
	}
}

func (p *Provider) Stream(ctx context.Context, req provider.CompletionRequest) (*provider.StreamResponse, error) {
	body := buildOpenAIRequest(req, true)
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal openai request: %w", err)
	}

	resp, err := p.http.DoStream(ctx, httpx.Request{
		Method:  http.MethodPost,
		URL:     openAIEndpoint(req.BaseURL),
		Headers: openAIHeaders(req.APIKey),
		Body:    payload,
		Retry:   p.retryPolicy,
		Meta: httpx.Meta{
			Provider:  providerName,
			RequestID: req.RequestID,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("openai request failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		bodyBytes := provider.ReadStreamErrorBody(resp)
		msg := provider.StreamErrorMessage(bodyBytes, provider.JSONErrorMessage)
		return nil, &provider.ProviderError{Provider: providerName, StatusCode: resp.StatusCode, Message: msg}
	}

	return &provider.StreamResponse{
		Body:     resp.Body,
		Header:   resp.Header.Clone(),
		Provider: providerName,
		Model:    req.Model,
	}, nil
}

func (p *Provider) Complete(ctx context.Context, req provider.CompletionRequest) (*provider.CompletionResponse, error) {
	body := buildOpenAIRequest(req, false)
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal openai request: %w", err)
	}

	resp, err := p.http.Do(ctx, httpx.Request{
		Method:  http.MethodPost,
		URL:     openAIEndpoint(req.BaseURL),
		Headers: openAIHeaders(req.APIKey),
		Body:    payload,
		Retry:   p.retryPolicy,
		Meta: httpx.Meta{
			Provider:  providerName,
			RequestID: req.RequestID,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("openai request failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		msg := string(resp.Body)
		var errBody openaiError
		if json.Unmarshal(resp.Body, &errBody) == nil && errBody.Error.Message != "" {
			msg = errBody.Error.Message
		}
		return nil, &provider.ProviderError{Provider: providerName, StatusCode: resp.StatusCode, Message: msg}
	}

	var parsed openaiResponse
	if err := json.Unmarshal(resp.Body, &parsed); err != nil {
		return nil, fmt.Errorf("decode openai response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return nil, fmt.Errorf("openai response has no choices")
	}

	usagePresent := parsed.Usage != nil
	usage := openaiUsage{}
	if usagePresent {
		usage = *parsed.Usage
	}

	choice := parsed.Choices[0]
	content := ""
	if choice.Message.Content != nil {
		content = *choice.Message.Content
	}

	var toolCalls []provider.ToolCall
	for _, tc := range choice.Message.ToolCalls {
		toolCalls = append(toolCalls, provider.ToolCall{
			ID:   tc.ID,
			Type: tc.Type,
			Function: provider.FunctionCall{
				Name:      tc.Function.Name,
				Arguments: tc.Function.Arguments,
			},
		})
	}

	return &provider.CompletionResponse{
		RequestID:    req.RequestID,
		Model:        parsed.Model,
		Content:      content,
		ToolCalls:    toolCalls,
		StopReason:   choice.FinishReason,
		UsagePresent: usagePresent,
		Usage: provider.Usage{
			InputTokens:  usage.PromptTokens,
			OutputTokens: usage.CompletionTokens,
			TotalTokens:  usage.TotalTokens,
		},
	}, nil
}

func buildOpenAIRequest(req provider.CompletionRequest, stream bool) openaiRequest {
	body := openaiRequest{
		Model:    req.Model,
		Messages: make([]openaiMessage, len(req.Messages)),
		Stream:   stream,
	}
	for i, msg := range req.Messages {
		body.Messages[i] = mapOpenAIMessage(msg)
	}
	if len(req.Tools) > 0 {
		body.Tools = make([]openaiTool, len(req.Tools))
		for i, tool := range req.Tools {
			body.Tools[i] = openaiTool{
				Type: tool.Type,
				Function: openaiFunction{
					Name:        tool.Function.Name,
					Description: tool.Function.Description,
					Parameters:  json.RawMessage(tool.Function.Parameters),
				},
			}
		}
	}
	if len(req.ToolChoice) > 0 {
		body.ToolChoice = json.RawMessage(req.ToolChoice)
	}
	if req.ParallelToolCalls != nil {
		body.ParallelToolCalls = req.ParallelToolCalls
	}
	if req.Params.MaxTokens != nil {
		body.MaxTokens = req.Params.MaxTokens
	}
	if req.Params.Temperature != nil {
		body.Temperature = req.Params.Temperature
	}
	if req.Params.TopP != nil {
		body.TopP = req.Params.TopP
	}
	if req.Params.PresencePenalty != nil {
		body.PresencePenalty = req.Params.PresencePenalty
	}
	if req.Params.FrequencyPenalty != nil {
		body.FrequencyPenalty = req.Params.FrequencyPenalty
	}
	if len(req.Params.Stop) > 0 {
		body.Stop = req.Params.Stop
	}
	if req.Params.ReasoningEffort != "" {
		body.ReasoningEffort = req.Params.ReasoningEffort
	}
	if stream {
		body.StreamOptions = &openaiStreamOptions{IncludeUsage: true}
	}
	return body
}

func mapOpenAIMessage(msg provider.Message) openaiMessage {
	out := openaiMessage{
		Role:       msg.Role,
		ToolCallID: msg.ToolCallID,
	}
	if msg.Content != "" || len(msg.ToolCalls) == 0 {
		out.Content = stringPtr(msg.Content)
	}
	if len(msg.ToolCalls) > 0 {
		out.ToolCalls = make([]openaiToolCall, len(msg.ToolCalls))
		for i, tc := range msg.ToolCalls {
			out.ToolCalls[i] = openaiToolCall{
				ID:   tc.ID,
				Type: tc.Type,
				Function: openaiToolCallFunction{
					Name:      tc.Function.Name,
					Arguments: tc.Function.Arguments,
				},
			}
		}
	}
	return out
}

func stringPtr(s string) *string {
	return &s
}

func openAIEndpoint(baseURL string) string {
	baseURL = strings.TrimRight(baseURL, "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return baseURL + "/chat/completions"
}

func openAIHeaders(apiKey string) http.Header {
	return http.Header{
		"Content-Type":  {"application/json"},
		"Authorization": {"Bearer " + apiKey},
	}
}

type openaiRequest struct {
	Model             string               `json:"model"`
	Messages          []openaiMessage      `json:"messages"`
	Tools             []openaiTool         `json:"tools,omitempty"`
	ToolChoice        json.RawMessage      `json:"tool_choice,omitempty"`
	ParallelToolCalls *bool                `json:"parallel_tool_calls,omitempty"`
	MaxTokens         *int                 `json:"max_tokens,omitempty"`
	Temperature       *float64             `json:"temperature,omitempty"`
	TopP              *float64             `json:"top_p,omitempty"`
	PresencePenalty   *float64             `json:"presence_penalty,omitempty"`
	FrequencyPenalty  *float64             `json:"frequency_penalty,omitempty"`
	Stop              []string             `json:"stop,omitempty"`
	ReasoningEffort   string               `json:"reasoning_effort,omitempty"`
	Stream            bool                 `json:"stream"`
	StreamOptions     *openaiStreamOptions `json:"stream_options,omitempty"`
}

type openaiStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type openaiTool struct {
	Type     string         `json:"type"`
	Function openaiFunction `json:"function"`
}

type openaiFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type openaiToolCall struct {
	ID       string                 `json:"id"`
	Type     string                 `json:"type"`
	Function openaiToolCallFunction `json:"function"`
}

type openaiToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type openaiMessage struct {
	Role       string           `json:"role"`
	Content    *string          `json:"content"`
	ToolCalls  []openaiToolCall `json:"tool_calls,omitempty"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
}

type openaiResponse struct {
	ID      string         `json:"id"`
	Model   string         `json:"model"`
	Choices []openaiChoice `json:"choices"`
	Usage   *openaiUsage   `json:"usage"`
}

type openaiChoice struct {
	Index        int           `json:"index"`
	Message      openaiMessage `json:"message"`
	FinishReason string        `json:"finish_reason"`
}

type openaiUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type openaiError struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}
