package anthropic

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
	providerName     = "anthropic"
	defaultBaseURL   = "https://api.anthropic.com"
	anthropicVersion = "2023-06-01"
	defaultMaxTokens = 1024
)

// TODO(responses-adapter): Cross-provider Responses emulation is intentionally deferred.
// See docs/adr/0008-responses-upstream.md.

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
		"claude-3-5-sonnet-20241022",
		"claude-3-5-haiku-20241022",
		"claude-3-haiku-20240307",
		"claude-3-opus-20240229",
	}
}

func (p *Provider) Stream(ctx context.Context, req provider.CompletionRequest) (*provider.StreamResponse, error) {
	body := buildAnthropicRequest(req, true)
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal anthropic request: %w", err)
	}

	resp, err := p.http.DoStream(ctx, httpx.Request{
		Method:  http.MethodPost,
		URL:     anthropicEndpoint(req.BaseURL),
		Headers: anthropicHeaders(req.APIKey),
		Body:    payload,
		Retry:   p.retryPolicy,
		Meta: httpx.Meta{
			Provider:  providerName,
			RequestID: req.RequestID,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("anthropic request failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		bodyBytes := provider.ReadStreamErrorBody(resp)
		msg := provider.StreamErrorMessage(bodyBytes, anthropicErrorMessage)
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
	body := buildAnthropicRequest(req, false)
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal anthropic request: %w", err)
	}

	resp, err := p.http.Do(ctx, httpx.Request{
		Method:  http.MethodPost,
		URL:     anthropicEndpoint(req.BaseURL),
		Headers: anthropicHeaders(req.APIKey),
		Body:    payload,
		Retry:   p.retryPolicy,
		Meta: httpx.Meta{
			Provider:  providerName,
			RequestID: req.RequestID,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("anthropic request failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		msg := string(resp.Body)
		var errBody anthropicError
		if json.Unmarshal(resp.Body, &errBody) == nil && errBody.Error.Message != "" {
			msg = errBody.Error.Message
		}
		return nil, &provider.ProviderError{Provider: providerName, StatusCode: resp.StatusCode, Message: msg}
	}

	var parsed anthropicResponse
	if err := json.Unmarshal(resp.Body, &parsed); err != nil {
		return nil, fmt.Errorf("decode anthropic response: %w", err)
	}

	content, toolCalls := parseAnthropicContent(parsed.Content)

	stopReason := parsed.StopReason
	if stopReason == "tool_use" {
		stopReason = "tool_calls"
	}

	usagePresent := parsed.Usage != nil
	usage := anthropicUsage{}
	if usagePresent {
		usage = *parsed.Usage
	}

	return &provider.CompletionResponse{
		RequestID:    req.RequestID,
		Model:        parsed.Model,
		Content:      content,
		ToolCalls:    toolCalls,
		StopReason:   stopReason,
		UsagePresent: usagePresent,
		Usage: provider.Usage{
			InputTokens:  usage.InputTokens,
			OutputTokens: usage.OutputTokens,
			TotalTokens:  usage.InputTokens + usage.OutputTokens,
		},
	}, nil
}

func buildAnthropicRequest(req provider.CompletionRequest, stream bool) anthropicRequest {
	system, messages := extractSystem(req.Messages)

	maxTok := defaultMaxTokens
	if req.Params.MaxTokens != nil {
		maxTok = *req.Params.MaxTokens
	}

	body := anthropicRequest{
		Model:     req.Model,
		MaxTokens: maxTok,
		System:    system,
		Messages:  messages,
		Stream:    stream,
	}
	if len(req.Tools) > 0 {
		body.Tools = mapAnthropicTools(req.Tools)
	}
	if len(req.ToolChoice) > 0 {
		body.ToolChoice = mapAnthropicToolChoice(req.ToolChoice)
	}
	if req.Params.Temperature != nil {
		body.Temperature = req.Params.Temperature
	}
	if req.Params.TopP != nil {
		body.TopP = req.Params.TopP
	}
	if req.Params.TopK != nil {
		body.TopK = req.Params.TopK
	}
	if len(req.Params.Stop) > 0 {
		body.StopSequences = req.Params.Stop
	}
	return body
}

func anthropicEndpoint(baseURL string) string {
	baseURL = strings.TrimRight(baseURL, "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return baseURL + "/v1/messages"
}

func anthropicHeaders(apiKey string) http.Header {
	return http.Header{
		"Content-Type":      {"application/json"},
		"x-api-key":         {apiKey},
		"anthropic-version": {anthropicVersion},
	}
}

func anthropicErrorMessage(body []byte) string {
	var errBody anthropicError
	if json.Unmarshal(body, &errBody) == nil && errBody.Error.Message != "" {
		return errBody.Error.Message
	}
	return ""
}

func extractSystem(messages []provider.Message) (string, []anthropicMessage) {
	system := ""
	filtered := make([]anthropicMessage, 0, len(messages))
	for _, msg := range messages {
		if msg.Role == "system" {
			system = msg.Content
			continue
		}
		filtered = append(filtered, mapAnthropicMessage(msg))
	}
	return system, filtered
}

func mapAnthropicMessage(msg provider.Message) anthropicMessage {
	if msg.Role == "tool" {
		return anthropicMessage{
			Role: "user",
			Content: []anthropicContentBlock{{
				Type:      "tool_result",
				ToolUseID: msg.ToolCallID,
				Content:   msg.Content,
			}},
		}
	}

	if msg.Role == "assistant" && len(msg.ToolCalls) > 0 {
		blocks := make([]anthropicContentBlock, 0, 1+len(msg.ToolCalls))
		if msg.Content != "" {
			blocks = append(blocks, anthropicContentBlock{Type: "text", Text: msg.Content})
		}
		for _, tc := range msg.ToolCalls {
			input := json.RawMessage("{}")
			if tc.Function.Arguments != "" {
				input = json.RawMessage(tc.Function.Arguments)
			}
			blocks = append(blocks, anthropicContentBlock{
				Type:  "tool_use",
				ID:    tc.ID,
				Name:  tc.Function.Name,
				Input: input,
			})
		}
		return anthropicMessage{Role: "assistant", Content: blocks}
	}

	return anthropicMessage{Role: msg.Role, Content: msg.Content}
}

func mapAnthropicTools(tools []provider.Tool) []anthropicToolDef {
	out := make([]anthropicToolDef, len(tools))
	for i, tool := range tools {
		schema := json.RawMessage("{}")
		if len(tool.Function.Parameters) > 0 {
			schema = json.RawMessage(tool.Function.Parameters)
		}
		out[i] = anthropicToolDef{
			Name:        tool.Function.Name,
			Description: tool.Function.Description,
			InputSchema: schema,
		}
	}
	return out
}

func mapAnthropicToolChoice(raw []byte) json.RawMessage {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		switch s {
		case "auto":
			return json.RawMessage(`{"type":"auto"}`)
		case "none":
			return json.RawMessage(`{"type":"none"}`)
		case "required":
			return json.RawMessage(`{"type":"any"}`)
		default:
			return json.RawMessage(raw)
		}
	}

	var openaiChoice struct {
		Type     string `json:"type"`
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if err := json.Unmarshal(raw, &openaiChoice); err == nil && openaiChoice.Type == "function" && openaiChoice.Function.Name != "" {
		mapped, err := json.Marshal(map[string]string{
			"type": "tool",
			"name": openaiChoice.Function.Name,
		})
		if err == nil {
			return json.RawMessage(mapped)
		}
	}

	return json.RawMessage(raw)
}

func parseAnthropicContent(blocks []anthropicContentBlock) (string, []provider.ToolCall) {
	var content strings.Builder
	var toolCalls []provider.ToolCall

	for _, block := range blocks {
		switch block.Type {
		case "text":
			if content.Len() > 0 {
				content.WriteString("\n")
			}
			content.WriteString(block.Text)
		case "tool_use":
			args := "{}"
			if len(block.Input) > 0 {
				compact, err := json.Marshal(json.RawMessage(block.Input))
				if err == nil {
					args = string(compact)
				}
			}
			toolCalls = append(toolCalls, provider.ToolCall{
				ID:   block.ID,
				Type: "function",
				Function: provider.FunctionCall{
					Name:      block.Name,
					Arguments: args,
				},
			})
		}
	}

	return content.String(), toolCalls
}

type anthropicRequest struct {
	Model         string             `json:"model"`
	MaxTokens     int                `json:"max_tokens"`
	System        string             `json:"system,omitempty"`
	Messages      []anthropicMessage `json:"messages"`
	Tools         []anthropicToolDef `json:"tools,omitempty"`
	ToolChoice    json.RawMessage    `json:"tool_choice,omitempty"`
	Temperature   *float64           `json:"temperature,omitempty"`
	TopP          *float64           `json:"top_p,omitempty"`
	TopK          *int               `json:"top_k,omitempty"`
	StopSequences []string           `json:"stop_sequences,omitempty"`
	Stream        bool               `json:"stream"`
}

type anthropicToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type anthropicContentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   string          `json:"content,omitempty"`
}

type anthropicResponse struct {
	ID         string                  `json:"id"`
	Model      string                  `json:"model"`
	Content    []anthropicContentBlock `json:"content"`
	StopReason string                  `json:"stop_reason"`
	Usage      *anthropicUsage         `json:"usage"`
}

type anthropicUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

type anthropicError struct {
	Type  string `json:"type"`
	Error struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}
