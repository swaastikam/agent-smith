package azureopenai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/agent-smith/internal/httpx"
	"github.com/agent-smith/internal/provider"
)

const (
	providerName      = "azure_openai"
	defaultAPIVersion = "2024-08-01-preview"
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
	return []string{"gpt-4o"}
}

func (p *Provider) Stream(ctx context.Context, req provider.CompletionRequest) (*provider.StreamResponse, error) {
	body := buildAzureRequest(req, true)
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal azure openai request: %w", err)
	}

	endpoint, err := deploymentURL(req.BaseURL, req.Model, req.APIVersion)
	if err != nil {
		return nil, err
	}

	resp, err := p.http.DoStream(ctx, httpx.Request{
		Method: http.MethodPost,
		URL:    endpoint,
		Headers: http.Header{
			"Content-Type": {"application/json"},
			"api-key":      {req.APIKey},
		},
		Body:  payload,
		Retry: p.retryPolicy,
		Meta: httpx.Meta{
			Provider:  providerName,
			RequestID: req.RequestID,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("azure openai request failed: %w", err)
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
	body := buildAzureRequest(req, false)
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal azure openai request: %w", err)
	}

	endpoint, err := deploymentURL(req.BaseURL, req.Model, req.APIVersion)
	if err != nil {
		return nil, err
	}

	resp, err := p.http.Do(ctx, httpx.Request{
		Method: http.MethodPost,
		URL:    endpoint,
		Headers: http.Header{
			"Content-Type": {"application/json"},
			"api-key":      {req.APIKey},
		},
		Body:  payload,
		Retry: p.retryPolicy,
		Meta: httpx.Meta{
			Provider:  providerName,
			RequestID: req.RequestID,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("azure openai request failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		msg := string(resp.Body)
		var errBody azureError
		if json.Unmarshal(resp.Body, &errBody) == nil && errBody.Error.Message != "" {
			msg = errBody.Error.Message
		}
		return nil, &provider.ProviderError{Provider: providerName, StatusCode: resp.StatusCode, Message: msg}
	}

	var parsed azureResponse
	if err := json.Unmarshal(resp.Body, &parsed); err != nil {
		return nil, fmt.Errorf("decode azure openai response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return nil, fmt.Errorf("azure openai response has no choices")
	}

	usagePresent := parsed.Usage != nil
	usage := azureUsage{}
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

func buildAzureRequest(req provider.CompletionRequest, stream bool) azureRequest {
	body := azureRequest{
		Messages: make([]azureMessage, len(req.Messages)),
		Stream:   stream,
	}
	for i, msg := range req.Messages {
		body.Messages[i] = mapAzureMessage(msg)
	}
	if len(req.Tools) > 0 {
		body.Tools = make([]azureTool, len(req.Tools))
		for i, tool := range req.Tools {
			body.Tools[i] = azureTool{
				Type: tool.Type,
				Function: azureFunction{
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
		body.StreamOptions = &azureStreamOptions{IncludeUsage: true}
	}
	return body
}

func mapAzureMessage(msg provider.Message) azureMessage {
	out := azureMessage{
		Role:       msg.Role,
		ToolCallID: msg.ToolCallID,
	}
	if msg.Content != "" || len(msg.ToolCalls) == 0 {
		out.Content = stringPtr(msg.Content)
	}
	if len(msg.ToolCalls) > 0 {
		out.ToolCalls = make([]azureToolCall, len(msg.ToolCalls))
		for i, tc := range msg.ToolCalls {
			out.ToolCalls[i] = azureToolCall{
				ID:   tc.ID,
				Type: tc.Type,
				Function: azureToolCallFunction{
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

func deploymentURL(baseURL, deployment, apiVersion string) (string, error) {
	baseURL = strings.TrimRight(baseURL, "/")
	if baseURL == "" {
		return "", fmt.Errorf("azure openai base_url is required")
	}
	if deployment == "" {
		return "", fmt.Errorf("azure openai deployment name is required")
	}
	if apiVersion == "" {
		apiVersion = defaultAPIVersion
	}

	u, err := url.Parse(baseURL)
	if err != nil {
		return "", fmt.Errorf("parse azure openai base_url: %w", err)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/openai/deployments/" + url.PathEscape(deployment) + "/chat/completions"
	q := u.Query()
	q.Set("api-version", apiVersion)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

type azureRequest struct {
	Messages          []azureMessage      `json:"messages"`
	Tools             []azureTool         `json:"tools,omitempty"`
	ToolChoice        json.RawMessage     `json:"tool_choice,omitempty"`
	ParallelToolCalls *bool               `json:"parallel_tool_calls,omitempty"`
	MaxTokens         *int                `json:"max_tokens,omitempty"`
	Temperature       *float64            `json:"temperature,omitempty"`
	TopP              *float64            `json:"top_p,omitempty"`
	PresencePenalty   *float64            `json:"presence_penalty,omitempty"`
	FrequencyPenalty  *float64            `json:"frequency_penalty,omitempty"`
	Stop              []string            `json:"stop,omitempty"`
	ReasoningEffort   string              `json:"reasoning_effort,omitempty"`
	Stream            bool                `json:"stream"`
	StreamOptions     *azureStreamOptions `json:"stream_options,omitempty"`
}

type azureStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type azureTool struct {
	Type     string        `json:"type"`
	Function azureFunction `json:"function"`
}

type azureFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type azureToolCall struct {
	ID       string                `json:"id"`
	Type     string                `json:"type"`
	Function azureToolCallFunction `json:"function"`
}

type azureToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type azureMessage struct {
	Role       string          `json:"role"`
	Content    *string         `json:"content"`
	ToolCalls  []azureToolCall `json:"tool_calls,omitempty"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
}

type azureResponse struct {
	ID      string        `json:"id"`
	Model   string        `json:"model"`
	Choices []azureChoice `json:"choices"`
	Usage   *azureUsage   `json:"usage"`
}

type azureChoice struct {
	Index        int          `json:"index"`
	Message      azureMessage `json:"message"`
	FinishReason string       `json:"finish_reason"`
}

type azureUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type azureError struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}
