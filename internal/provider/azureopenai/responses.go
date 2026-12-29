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

func (p *Provider) Respond(ctx context.Context, req provider.ResponseRequest) (*provider.ResponseResult, error) {
	endpoint, err := responsesURL(req.BaseURL, req.APIVersion)
	if err != nil {
		return nil, err
	}

	payload, err := json.Marshal(buildResponsesBody(req, false))
	if err != nil {
		return nil, fmt.Errorf("marshal azure responses request: %w", err)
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
		return nil, fmt.Errorf("azure openai responses request failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		msg := string(resp.Body)
		var errBody azureError
		if json.Unmarshal(resp.Body, &errBody) == nil && errBody.Error.Message != "" {
			msg = errBody.Error.Message
		}
		return nil, &provider.ProviderError{Provider: providerName, StatusCode: resp.StatusCode, Message: msg}
	}

	var parsed azureResponsesResponse
	if err := json.Unmarshal(resp.Body, &parsed); err != nil {
		return nil, fmt.Errorf("decode azure responses response: %w", err)
	}

	return mapAzureResponsesResult(req.RequestID, parsed), nil
}

func (p *Provider) RespondStream(ctx context.Context, req provider.ResponseRequest) (*provider.StreamResponse, error) {
	endpoint, err := responsesURL(req.BaseURL, req.APIVersion)
	if err != nil {
		return nil, err
	}

	payload, err := json.Marshal(buildResponsesBody(req, true))
	if err != nil {
		return nil, fmt.Errorf("marshal azure responses request: %w", err)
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
		return nil, fmt.Errorf("azure openai responses request failed: %w", err)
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

func responsesURL(baseURL, apiVersion string) (string, error) {
	baseURL = strings.TrimRight(baseURL, "/")
	if baseURL == "" {
		return "", fmt.Errorf("azure openai base_url is required")
	}
	if apiVersion == "" {
		apiVersion = defaultAPIVersion
	}

	u, err := url.Parse(baseURL)
	if err != nil {
		return "", fmt.Errorf("parse azure openai base_url: %w", err)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/openai/v1/responses"
	q := u.Query()
	q.Set("api-version", apiVersion)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func buildResponsesBody(req provider.ResponseRequest, stream bool) map[string]any {
	body := map[string]any{
		"model": req.Model,
	}
	if req.Instructions != "" {
		body["instructions"] = req.Instructions
	}
	if len(req.Input) > 0 {
		body["input"] = json.RawMessage(req.Input)
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, tool := range req.Tools {
			t := map[string]any{"type": tool.Type, "name": tool.Name}
			if tool.Description != "" {
				t["description"] = tool.Description
			}
			if len(tool.Parameters) > 0 {
				t["parameters"] = json.RawMessage(tool.Parameters)
			}
			tools = append(tools, t)
		}
		body["tools"] = tools
	}
	if len(req.ToolChoice) > 0 {
		body["tool_choice"] = json.RawMessage(req.ToolChoice)
	}
	if req.Store != nil {
		body["store"] = *req.Store
	}
	if req.PreviousResponseID != "" {
		body["previous_response_id"] = req.PreviousResponseID
	}
	if req.Params.MaxOutputTokens != nil {
		body["max_output_tokens"] = *req.Params.MaxOutputTokens
	}
	if req.Params.Temperature != nil {
		body["temperature"] = *req.Params.Temperature
	}
	if req.Params.TopP != nil {
		body["top_p"] = *req.Params.TopP
	}
	if len(req.Params.Stop) > 0 {
		body["stop"] = req.Params.Stop
	}
	if req.Params.ReasoningEffort != "" {
		body["reasoning_effort"] = req.Params.ReasoningEffort
	}
	if stream {
		body["stream"] = true
		body["stream_options"] = map[string]bool{"include_usage": true}
	}
	return body
}

func mapAzureResponsesResult(requestID string, parsed azureResponsesResponse) *provider.ResponseResult {
	output := make([]provider.ResponseOutputItem, 0, len(parsed.Output))
	for _, item := range parsed.Output {
		out := provider.ResponseOutputItem{
			Type:      item.Type,
			Role:      item.Role,
			CallID:    item.CallID,
			Name:      item.Name,
			Arguments: item.Arguments,
		}
		for _, part := range item.Content {
			out.Content = append(out.Content, provider.ResponseContentPart{
				Type: part.Type,
				Text: part.Text,
			})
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

	return &provider.ResponseResult{
		RequestID:    requestID,
		ID:           parsed.ID,
		Status:       parsed.Status,
		Model:        parsed.Model,
		Output:       output,
		UsagePresent: usagePresent,
		Usage:        usage,
		CreatedAt:    parsed.CreatedAt,
	}
}

type azureResponsesResponse struct {
	ID        string                 `json:"id"`
	CreatedAt int64                  `json:"created_at"`
	Status    string                 `json:"status"`
	Model     string                 `json:"model"`
	Output    []azureResponsesOutput `json:"output"`
	Usage     *azureResponsesUsage   `json:"usage"`
}

type azureResponsesOutput struct {
	Type      string                  `json:"type"`
	Role      string                  `json:"role,omitempty"`
	Content   []azureResponsesContent `json:"content,omitempty"`
	CallID    string                  `json:"call_id,omitempty"`
	Name      string                  `json:"name,omitempty"`
	Arguments string                  `json:"arguments,omitempty"`
}

type azureResponsesContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type azureResponsesUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
	TotalTokens  int `json:"total_tokens"`
}

// GetResponse retrieves a stored response by ID from Azure OpenAI v1 Responses API.
func (p *Provider) GetResponse(ctx context.Context, req provider.ResponseLifecycleRequest) (*provider.ResponseResult, error) {
	endpoint, err := responseByIDURL(req.BaseURL, req.APIVersion, req.ResponseID)
	if err != nil {
		return nil, err
	}

	resp, err := p.http.Do(ctx, httpx.Request{
		Method: http.MethodGet,
		URL:    endpoint,
		Headers: http.Header{
			"api-key": {req.APIKey},
		},
		Retry: p.retryPolicy,
		Meta: httpx.Meta{
			Provider:  providerName,
			RequestID: req.RequestID,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("azure get response failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		msg := string(resp.Body)
		return nil, &provider.ProviderError{Provider: providerName, StatusCode: resp.StatusCode, Message: msg}
	}

	var parsed azureResponsesResponse
	if err := json.Unmarshal(resp.Body, &parsed); err != nil {
		return nil, fmt.Errorf("decode azure response: %w", err)
	}
	return mapAzureResponsesResult(req.RequestID, parsed), nil
}

// DeleteResponse deletes a stored response by ID.
func (p *Provider) DeleteResponse(ctx context.Context, req provider.ResponseLifecycleRequest) error {
	endpoint, err := responseByIDURL(req.BaseURL, req.APIVersion, req.ResponseID)
	if err != nil {
		return err
	}

	resp, err := p.http.Do(ctx, httpx.Request{
		Method: http.MethodDelete,
		URL:    endpoint,
		Headers: http.Header{
			"api-key": {req.APIKey},
		},
		Retry: p.retryPolicy,
		Meta: httpx.Meta{
			Provider:  providerName,
			RequestID: req.RequestID,
		},
	})
	if err != nil {
		return fmt.Errorf("azure delete response failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return &provider.ProviderError{Provider: providerName, StatusCode: resp.StatusCode, Message: string(resp.Body)}
	}
	return nil
}

func responseByIDURL(baseURL, apiVersion, responseID string) (string, error) {
	baseURL = strings.TrimRight(baseURL, "/")
	if baseURL == "" {
		return "", fmt.Errorf("azure openai base_url is required")
	}
	if apiVersion == "" {
		apiVersion = defaultAPIVersion
	}

	u, err := url.Parse(baseURL)
	if err != nil {
		return "", fmt.Errorf("parse azure openai base_url: %w", err)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/openai/v1/responses/" + url.PathEscape(responseID)
	q := u.Query()
	q.Set("api-version", apiVersion)
	u.RawQuery = q.Encode()
	return u.String(), nil
}
