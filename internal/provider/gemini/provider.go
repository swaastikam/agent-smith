package gemini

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
	providerName   = "gemini"
	defaultBaseURL = "https://generativelanguage.googleapis.com"
)

// TODO(responses-adapter): Cross-provider Responses emulation is intentionally deferred.
// See docs/adr/0008-responses-upstream.md.

type Provider struct {
	http        httpx.Doer
	retryPolicy httpx.RetryPolicy
}

type Option func(*Provider)

func WithRetryPolicy(policy httpx.RetryPolicy) Option {
	return func(p *Provider) {
		if policy != nil {
			p.retryPolicy = policy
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
		"gemini-2.0-flash",
		"gemini-2.0-flash-lite",
		"gemini-1.5-pro",
		"gemini-1.5-flash",
	}
}

func (p *Provider) Complete(ctx context.Context, req provider.CompletionRequest) (*provider.CompletionResponse, error) {
	body := buildGeminiRequest(req)
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal gemini request: %w", err)
	}

	resp, err := p.http.Do(ctx, httpx.Request{
		Method:  http.MethodPost,
		URL:     generateContentURL(req.BaseURL, req.Model),
		Headers: geminiHeaders(req.APIKey),
		Body:    payload,
		Retry:   p.retryPolicy,
		Meta: httpx.Meta{
			Provider:  providerName,
			RequestID: req.RequestID,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("gemini request failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		msg := string(resp.Body)
		var errBody geminiError
		if json.Unmarshal(resp.Body, &errBody) == nil && errBody.Error.Message != "" {
			msg = errBody.Error.Message
		}
		return nil, &provider.ProviderError{Provider: providerName, StatusCode: resp.StatusCode, Message: msg}
	}

	var parsed geminiResponse
	if err := json.Unmarshal(resp.Body, &parsed); err != nil {
		return nil, fmt.Errorf("decode gemini response: %w", err)
	}
	if len(parsed.Candidates) == 0 {
		return nil, fmt.Errorf("gemini response has no candidates")
	}

	content := extractText(parsed.Candidates[0].Content.Parts)
	usagePresent := parsed.UsageMetadata != nil
	usage := geminiUsage{}
	if usagePresent {
		usage = *parsed.UsageMetadata
	}

	return &provider.CompletionResponse{
		RequestID:    req.RequestID,
		Model:        req.Model,
		Content:      content,
		StopReason:   parsed.Candidates[0].FinishReason,
		UsagePresent: usagePresent,
		Usage: provider.Usage{
			InputTokens:  usage.PromptTokenCount,
			OutputTokens: usage.CandidatesTokenCount,
			TotalTokens:  usage.TotalTokenCount,
		},
	}, nil
}

func (p *Provider) Stream(ctx context.Context, req provider.CompletionRequest) (*provider.StreamResponse, error) {
	body := buildGeminiRequest(req)
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal gemini request: %w", err)
	}

	resp, err := p.http.DoStream(ctx, httpx.Request{
		Method:  http.MethodPost,
		URL:     streamGenerateContentURL(req.BaseURL, req.Model),
		Headers: geminiHeaders(req.APIKey),
		Body:    payload,
		Retry:   p.retryPolicy,
		Meta: httpx.Meta{
			Provider:  providerName,
			RequestID: req.RequestID,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("gemini request failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		bodyBytes := provider.ReadStreamErrorBody(resp)
		msg := provider.StreamErrorMessage(bodyBytes, geminiErrorMessage)
		return nil, &provider.ProviderError{Provider: providerName, StatusCode: resp.StatusCode, Message: msg}
	}

	return &provider.StreamResponse{
		Body:     resp.Body,
		Header:   resp.Header.Clone(),
		Provider: providerName,
		Model:    req.Model,
	}, nil
}

func buildGeminiRequest(req provider.CompletionRequest) geminiRequest {
	system, contents := mapMessages(req.Messages)

	out := geminiRequest{Contents: contents}
	if system != "" {
		out.SystemInstruction = &geminiContent{Parts: []geminiPart{{Text: system}}}
	}

	genConfig := geminiGenerationConfig{}
	hasConfig := false
	if req.Params.MaxTokens != nil {
		genConfig.MaxOutputTokens = *req.Params.MaxTokens
		hasConfig = true
	}
	if req.Params.Temperature != nil {
		genConfig.Temperature = req.Params.Temperature
		hasConfig = true
	}
	if req.Params.TopP != nil {
		genConfig.TopP = req.Params.TopP
		hasConfig = true
	}
	if req.Params.TopK != nil {
		genConfig.TopK = req.Params.TopK
		hasConfig = true
	}
	if len(req.Params.Stop) > 0 {
		genConfig.StopSequences = append([]string(nil), req.Params.Stop...)
		hasConfig = true
	}
	if hasConfig {
		out.GenerationConfig = &genConfig
	}

	return out
}

func mapMessages(messages []provider.Message) (string, []geminiContent) {
	system := ""
	contents := make([]geminiContent, 0, len(messages))
	for _, msg := range messages {
		if msg.Role == "system" {
			if system != "" {
				system += "\n"
			}
			system += msg.Content
			continue
		}
		role := mapRole(msg.Role)
		contents = append(contents, geminiContent{
			Role:  role,
			Parts: []geminiPart{{Text: msg.Content}},
		})
	}
	return system, contents
}

func mapRole(role string) string {
	switch role {
	case "assistant":
		return "model"
	default:
		return "user"
	}
}

func extractText(parts []geminiPart) string {
	var out string
	for _, p := range parts {
		if p.Text != "" {
			out += p.Text
		}
	}
	return out
}

func geminiBaseURL(baseURL string) string {
	baseURL = strings.TrimRight(baseURL, "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return baseURL
}

func generateContentURL(baseURL, model string) string {
	return fmt.Sprintf("%s/v1beta/models/%s:generateContent", geminiBaseURL(baseURL), model)
}

func streamGenerateContentURL(baseURL, model string) string {
	return fmt.Sprintf("%s/v1beta/models/%s:streamGenerateContent?alt=sse", geminiBaseURL(baseURL), model)
}

func geminiHeaders(apiKey string) http.Header {
	return http.Header{
		"Content-Type":   {"application/json"},
		"x-goog-api-key": {apiKey},
	}
}

func geminiErrorMessage(body []byte) string {
	var errBody geminiError
	if json.Unmarshal(body, &errBody) == nil && errBody.Error.Message != "" {
		return errBody.Error.Message
	}
	return ""
}

type geminiRequest struct {
	Contents          []geminiContent         `json:"contents"`
	SystemInstruction *geminiContent          `json:"systemInstruction,omitempty"`
	GenerationConfig  *geminiGenerationConfig `json:"generationConfig,omitempty"`
}

type geminiGenerationConfig struct {
	MaxOutputTokens int      `json:"maxOutputTokens,omitempty"`
	Temperature     *float64 `json:"temperature,omitempty"`
	TopP            *float64 `json:"topP,omitempty"`
	TopK            *int     `json:"topK,omitempty"`
	StopSequences   []string `json:"stopSequences,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Text string `json:"text"`
}

type geminiResponse struct {
	Candidates    []geminiCandidate `json:"candidates"`
	UsageMetadata *geminiUsage      `json:"usageMetadata"`
}

type geminiCandidate struct {
	Content      geminiContent `json:"content"`
	FinishReason string        `json:"finishReason"`
}

type geminiUsage struct {
	PromptTokenCount     int `json:"promptTokenCount"`
	CandidatesTokenCount int `json:"candidatesTokenCount"`
	TotalTokenCount      int `json:"totalTokenCount"`
}

type geminiError struct {
	Error struct {
		Message string `json:"message"`
		Code    int    `json:"code"`
	} `json:"error"`
}
