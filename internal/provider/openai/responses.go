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

func (p *Provider) Respond(ctx context.Context, req provider.ResponseRequest) (*provider.ResponseResult, error) {
	body := buildOpenAIResponsesRequest(req, false)
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal openai responses request: %w", err)
	}

	resp, err := p.http.Do(ctx, httpx.Request{
		Method:  http.MethodPost,
		URL:     openAIResponsesEndpoint(req.BaseURL),
		Headers: openAIHeaders(req.APIKey),
		Body:    payload,
		Retry:   p.retryPolicy,
		Meta: httpx.Meta{
			Provider:  providerName,
			RequestID: req.RequestID,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("openai responses request failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		msg := string(resp.Body)
		var errBody openaiError
		if json.Unmarshal(resp.Body, &errBody) == nil && errBody.Error.Message != "" {
			msg = errBody.Error.Message
		}
		return nil, &provider.ProviderError{Provider: providerName, StatusCode: resp.StatusCode, Message: msg}
	}

	var parsed openaiResponsesResponse
	if err := json.Unmarshal(resp.Body, &parsed); err != nil {
		return nil, fmt.Errorf("decode openai responses response: %w", err)
	}

	return mapOpenAIResponsesResult(req.RequestID, parsed), nil
}

func (p *Provider) RespondStream(ctx context.Context, req provider.ResponseRequest) (*provider.StreamResponse, error) {
	body := buildOpenAIResponsesRequest(req, true)
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal openai responses request: %w", err)
	}

	resp, err := p.http.DoStream(ctx, httpx.Request{
		Method:  http.MethodPost,
		URL:     openAIResponsesEndpoint(req.BaseURL),
		Headers: openAIHeaders(req.APIKey),
		Body:    payload,
		Retry:   p.retryPolicy,
		Meta: httpx.Meta{
			Provider:  providerName,
			RequestID: req.RequestID,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("openai responses request failed: %w", err)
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

func buildOpenAIResponsesRequest(req provider.ResponseRequest, stream bool) openaiResponsesRequest {
	body := openaiResponsesRequest{
		Model:              req.Model,
		Instructions:       req.Instructions,
		Stream:             stream,
		PreviousResponseID: req.PreviousResponseID,
	}
	if len(req.Input) > 0 {
		body.Input = append([]byte(nil), req.Input...)
	}
	if req.Store != nil {
		body.Store = req.Store
	}
	if len(req.ToolChoice) > 0 {
		body.ToolChoice = append([]byte(nil), req.ToolChoice...)
	}
	if len(req.Tools) > 0 {
		body.Tools = make([]openaiResponsesTool, 0, len(req.Tools))
		for _, tool := range req.Tools {
			t := openaiResponsesTool{
				Type: tool.Type,
				Name: tool.Name,
			}
			if tool.Description != "" {
				t.Description = tool.Description
			}
			if len(tool.Parameters) > 0 {
				t.Parameters = append([]byte(nil), tool.Parameters...)
			}
			if tool.Strict != nil {
				t.Strict = tool.Strict
			}
			body.Tools = append(body.Tools, t)
		}
	}
	if req.Params.MaxOutputTokens != nil {
		body.MaxOutputTokens = req.Params.MaxOutputTokens
	}
	if req.Params.Temperature != nil {
		body.Temperature = req.Params.Temperature
	}
	if req.Params.TopP != nil {
		body.TopP = req.Params.TopP
	}
	if len(req.Params.Stop) > 0 {
		body.Stop = append([]string(nil), req.Params.Stop...)
	}
	if req.Params.ReasoningEffort != "" {
		body.ReasoningEffort = req.Params.ReasoningEffort
	}
	if stream {
		body.StreamOptions = &openaiResponsesStreamOptions{IncludeUsage: true}
	}
	return body
}

func openAIResponsesEndpoint(baseURL string) string {
	baseURL = strings.TrimRight(baseURL, "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return baseURL + "/responses"
}

func mapOpenAIResponsesResult(requestID string, parsed openaiResponsesResponse) *provider.ResponseResult {
	output := make([]provider.ResponseOutputItem, 0, len(parsed.Output))
	for _, item := range parsed.Output {
		out := provider.ResponseOutputItem{
			Type:      item.Type,
			Role:      item.Role,
			CallID:    item.CallID,
			Name:      item.Name,
			Arguments: item.Arguments,
		}
		if len(item.Content) > 0 {
			out.Content = make([]provider.ResponseContentPart, 0, len(item.Content))
			for _, part := range item.Content {
				out.Content = append(out.Content, provider.ResponseContentPart{
					Type: part.Type,
					Text: part.Text,
				})
			}
		}
		output = append(output, out)
	}

	usagePresent := parsed.Usage != nil
	usage := provider.Usage{}
	if usagePresent {
		usage = provider.Usage{
			InputTokens:  parsed.Usage.InputTokens,
			OutputTokens: parsed.Usage.OutputTokens,
			TotalTokens:  parsed.Usage.TotalTokens,
		}
	}

	model := parsed.Model
	return &provider.ResponseResult{
		RequestID:    requestID,
		ID:           parsed.ID,
		Status:       parsed.Status,
		Model:        model,
		Output:       output,
		UsagePresent: usagePresent,
		Usage:        usage,
		CreatedAt:    parsed.CreatedAt,
	}
}

type openaiResponsesRequest struct {
	Model              string                        `json:"model"`
	Input              json.RawMessage               `json:"input,omitempty"`
	Instructions       string                        `json:"instructions,omitempty"`
	Tools              []openaiResponsesTool         `json:"tools,omitempty"`
	ToolChoice         json.RawMessage               `json:"tool_choice,omitempty"`
	Store              *bool                         `json:"store,omitempty"`
	PreviousResponseID string                        `json:"previous_response_id,omitempty"`
	MaxOutputTokens    *int                          `json:"max_output_tokens,omitempty"`
	Temperature        *float64                      `json:"temperature,omitempty"`
	TopP               *float64                      `json:"top_p,omitempty"`
	Stop               []string                      `json:"stop,omitempty"`
	ReasoningEffort    string                        `json:"reasoning_effort,omitempty"`
	Stream             bool                          `json:"stream,omitempty"`
	StreamOptions      *openaiResponsesStreamOptions `json:"stream_options,omitempty"`
}

type openaiResponsesTool struct {
	Type        string          `json:"type"`
	Name        string          `json:"name,omitempty"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
	Strict      *bool           `json:"strict,omitempty"`
}

type openaiResponsesStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type openaiResponsesResponse struct {
	ID        string                  `json:"id"`
	Object    string                  `json:"object"`
	CreatedAt int64                   `json:"created_at"`
	Status    string                  `json:"status"`
	Model     string                  `json:"model"`
	Output    []openaiResponsesOutput `json:"output"`
	Usage     *openaiResponsesUsage   `json:"usage"`
}

type openaiResponsesOutput struct {
	Type      string                   `json:"type"`
	Role      string                   `json:"role,omitempty"`
	Content   []openaiResponsesContent `json:"content,omitempty"`
	CallID    string                   `json:"call_id,omitempty"`
	Name      string                   `json:"name,omitempty"`
	Arguments string                   `json:"arguments,omitempty"`
}

type openaiResponsesContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type openaiResponsesUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
	TotalTokens  int `json:"total_tokens"`
}

func (p *Provider) GetResponse(ctx context.Context, req provider.ResponseLifecycleRequest) (*provider.ResponseResult, error) {
	resp, err := p.http.Do(ctx, httpx.Request{
		Method:  http.MethodGet,
		URL:     openAIResponseByIDEndpoint(req.BaseURL, req.ResponseID),
		Headers: openAIHeaders(req.APIKey),
		Retry:   p.retryPolicy,
		Meta: httpx.Meta{
			Provider:  providerName,
			RequestID: req.RequestID,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("openai get response failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		msg := string(resp.Body)
		return nil, &provider.ProviderError{Provider: providerName, StatusCode: resp.StatusCode, Message: msg}
	}

	var parsed openaiResponsesResponse
	if err := json.Unmarshal(resp.Body, &parsed); err != nil {
		return nil, fmt.Errorf("decode openai response: %w", err)
	}
	return mapOpenAIResponsesResult(req.RequestID, parsed), nil
}

func (p *Provider) DeleteResponse(ctx context.Context, req provider.ResponseLifecycleRequest) error {
	resp, err := p.http.Do(ctx, httpx.Request{
		Method:  http.MethodDelete,
		URL:     openAIResponseByIDEndpoint(req.BaseURL, req.ResponseID),
		Headers: openAIHeaders(req.APIKey),
		Retry:   p.retryPolicy,
		Meta: httpx.Meta{
			Provider:  providerName,
			RequestID: req.RequestID,
		},
	})
	if err != nil {
		return fmt.Errorf("openai delete response failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return &provider.ProviderError{Provider: providerName, StatusCode: resp.StatusCode, Message: string(resp.Body)}
	}
	return nil
}

func openAIResponseByIDEndpoint(baseURL, responseID string) string {
	return openAIResponsesEndpoint(baseURL) + "/" + responseID
}
